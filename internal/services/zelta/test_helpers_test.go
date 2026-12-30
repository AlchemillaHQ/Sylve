// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

const (
	fakeSSHHelperBinaryEnv = "ZELTA_TEST_HELPER_BINARY"
	fakeSSHScenarioFileEnv = "ZELTA_TEST_SSH_SCENARIO_FILE"
	fakeSSHStateFileEnv    = "ZELTA_TEST_SSH_STATE_FILE"
	fakeSSHLogFileEnv      = "ZELTA_TEST_SSH_LOG_FILE"
	fakeSSHHelperModeEnv   = "ZELTA_TEST_FAKE_SSH"
)

type fakeSSHResponse struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
}

func fakeSSHHostKey() string { return os.Getenv("ZELTA_TEST_SSH_HOST_KEY") }

type fakeSSHScenario struct {
	Responses map[string][]fakeSSHResponse `json:"responses"`
	Default   *fakeSSHResponse             `json:"default,omitempty"`
}

type fakeSSHHarness struct {
	t            *testing.T
	scenarioFile string
	stateFile    string
	logFile      string
}

func resetZeltaTestGlobals(t *testing.T) {
	t.Helper()

	origSSHKeyDir := SSHKeyDirectory
	origInstallDir := ZeltaInstallDir
	SSHKeyDirectory = ""
	ZeltaInstallDir = ""

	t.Cleanup(func() {
		SSHKeyDirectory = origSSHKeyDir
		ZeltaInstallDir = origInstallDir
	})
}

func newZeltaServiceTestDB(t *testing.T, migrateModels ...any) *gorm.DB {
	t.Helper()
	migrateModels = append(append(clusterModels.ReplicatedModels(), migrateModels...),
		&clusterModels.ScheduledRunResultOutbox{},
		&clusterModels.Cluster{},
		&jailModels.JailCreation{},
		&jailModels.Jail{},
		&jailModels.Storage{},
		&vmModels.VM{},
		&vmModels.Storage{},
		&vmModels.VMStorageDataset{},
		&utilitiesModels.Downloads{},
		&utilitiesModels.Upload{},
	)

	db := testutil.NewSQLiteTestDB(t, migrateModels...)
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestZeltaService(db *gorm.DB) *Service {
	return &Service{
		DB:                 db,
		Cluster:            newTestClusterService(db, ""),
		runningJobs:        make(map[uint]struct{}),
		queuedJobs:         make(map[uint]struct{}),
		runningReplication: make(map[uint]struct{}),
		runningTransitions: make(map[uint]struct{}),
		poolDownMisses:     make(map[string]int),
		runningWorkloadOp:  make(map[string]string),
	}
}

func newFakeSSHHarness(t *testing.T) *fakeSSHHarness {
	t.Helper()

	resetZeltaTestGlobals(t)

	dir := t.TempDir()
	SSHKeyDirectory = filepath.Join(dir, "keys")
	if err := os.MkdirAll(SSHKeyDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZELTA_TEST_SSH_HOST_KEY", testutil.SSHHostKey(t))
	scriptPath := filepath.Join(dir, "ssh")
	scenarioPath := filepath.Join(dir, "scenario.json")
	statePath := filepath.Join(dir, "state.json")
	logPath := filepath.Join(dir, "calls.log")

	script := `#!/bin/sh
set -eu
: "${ZELTA_TEST_HELPER_BINARY:?}"
: "${ZELTA_TEST_SSH_SCENARIO_FILE:?}"
: "${ZELTA_TEST_SSH_STATE_FILE:?}"
: "${ZELTA_TEST_SSH_LOG_FILE:?}"
export ZELTA_TEST_FAKE_SSH=1
exec "$ZELTA_TEST_HELPER_BINARY" -test.run TestZeltaFakeSSHHelperProcess -- "$@"
`
	if err := os.WriteFile(scriptPath, []byte(script), 0755); err != nil {
		t.Fatalf("failed to write fake ssh script: %v", err)
	}

	h := &fakeSSHHarness{
		t:            t,
		scenarioFile: scenarioPath,
		stateFile:    statePath,
		logFile:      logPath,
	}
	h.SetScenario(fakeSSHScenario{Responses: map[string][]fakeSSHResponse{}})

	t.Setenv(fakeSSHHelperBinaryEnv, os.Args[0])
	t.Setenv(fakeSSHScenarioFileEnv, scenarioPath)
	t.Setenv(fakeSSHStateFileEnv, statePath)
	t.Setenv(fakeSSHLogFileEnv, logPath)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return h
}

func seedBackupTargetHostTrust(t *testing.T, database *gorm.DB, target *clusterModels.BackupTarget, keys ...string) {
	t.Helper()
	if err := database.AutoMigrate(&clusterModels.BackupTargetSSHHostTrust{}); err != nil {
		t.Fatal(err)
	}
	endpoint, err := clusterModels.BackupTargetSSHEndpointFingerprint(target)
	if err != nil {
		t.Fatal(err)
	}
	change := clusterModels.BackupTargetSSHHostTrustChange{TargetID: target.ID, EndpointFingerprint: endpoint,
		PublicKey: testutil.SSHHostKey(t), OccurredAt: time.Now().UTC()}
	if len(keys) > 0 {
		change.PublicKey = keys[0]
	}
	if err := clusterModels.ApplyBackupTargetSSHHostTrustTxn(database, "initialize_v1", &change); err != nil {
		t.Fatal(err)
	}
}

func (h *fakeSSHHarness) SetScenario(s fakeSSHScenario) {
	h.t.Helper()

	if s.Responses == nil {
		s.Responses = map[string][]fakeSSHResponse{}
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		h.t.Fatalf("failed to marshal fake ssh scenario: %v", err)
	}
	if err := os.WriteFile(h.scenarioFile, data, 0600); err != nil {
		h.t.Fatalf("failed to write fake ssh scenario file: %v", err)
	}

	if err := os.WriteFile(h.stateFile, []byte("{}"), 0600); err != nil {
		h.t.Fatalf("failed to initialize fake ssh state file: %v", err)
	}
	if err := os.WriteFile(h.logFile, nil, 0600); err != nil {
		h.t.Fatalf("failed to initialize fake ssh log file: %v", err)
	}
	if err := os.WriteFile(h.logFile+".args", nil, 0600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *fakeSSHHarness) Calls() []string {
	h.t.Helper()

	data, err := os.ReadFile(h.logFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		h.t.Fatalf("failed to read fake ssh log file: %v", err)
	}

	raw := strings.TrimSpace(string(data))
	if raw == "" {
		return nil
	}

	return strings.Split(raw, "\n")
}

func TestZeltaFakeSSHHelperProcess(_ *testing.T) {
	if os.Getenv(fakeSSHHelperModeEnv) != "1" {
		return
	}

	args, err := fakeSSHExtractArgs(os.Args)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(2)
	}

	commandSuffix := fakeSSHCommandSuffix(args)
	if commandSuffix == "" {
		_, _ = fmt.Fprintln(os.Stderr, "fake_ssh_missing_command_suffix")
		os.Exit(2)
	}

	if err := fakeSSHAppendLog(os.Getenv(fakeSSHLogFileEnv), commandSuffix); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_log_append_failed: %v", err))
		os.Exit(2)
	}
	serializedArgs, err := json.Marshal(args)
	if err != nil {
		os.Exit(2)
	}
	if err := fakeSSHAppendLog(os.Getenv(fakeSSHLogFileEnv)+".args", string(serializedArgs)); err != nil {
		os.Exit(2)
	}

	scenario, err := fakeSSHLoadScenario(os.Getenv(fakeSSHScenarioFileEnv))
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_scenario_load_failed: %v", err))
		os.Exit(2)
	}

	key, responses, ok := fakeSSHMatchResponses(scenario.Responses, commandSuffix)
	var response fakeSSHResponse
	if !ok {
		if scenario.Default == nil {
			_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_no_scenario_for_command: %s", commandSuffix))
			os.Exit(97)
		}
		response = *scenario.Default
	} else {
		state, loadErr := fakeSSHLoadState(os.Getenv(fakeSSHStateFileEnv))
		if loadErr != nil {
			_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_state_load_failed: %v", loadErr))
			os.Exit(2)
		}

		nextIndex := state[key]
		if nextIndex >= len(responses) {
			_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_response_exhausted key=%s index=%d", key, nextIndex))
			os.Exit(98)
		}

		response = responses[nextIndex]
		state[key] = nextIndex + 1
		if writeErr := fakeSSHWriteState(os.Getenv(fakeSSHStateFileEnv), state); writeErr != nil {
			_, _ = fmt.Fprintln(os.Stderr, fmt.Sprintf("fake_ssh_state_write_failed: %v", writeErr))
			os.Exit(2)
		}
	}

	if response.Stdout != "" {
		_, _ = os.Stdout.WriteString(response.Stdout)
	}
	var learningPath, alias string
	for _, arg := range args {
		if strings.HasPrefix(arg, "UserKnownHostsFile=") {
			learningPath, _ = strconv.Unquote(strings.TrimPrefix(arg, "UserKnownHostsFile="))
		}
		if strings.HasPrefix(arg, "HostKeyAlias=") {
			alias = strings.TrimPrefix(arg, "HostKeyAlias=")
		}
	}
	for _, arg := range args {
		if arg == "StrictHostKeyChecking=accept-new" && learningPath != "" {
			if err := os.WriteFile(learningPath, []byte(alias+" "+os.Getenv("ZELTA_TEST_SSH_HOST_KEY")+"\n"), 0600); err != nil {
				os.Exit(2)
			}
		}
	}
	if response.Stderr != "" {
		_, _ = os.Stderr.WriteString(response.Stderr)
	}

	os.Exit(response.ExitCode)
}

func (h *fakeSSHHarness) Arguments() [][]string {
	h.t.Helper()
	content, err := os.ReadFile(h.logFile + ".args")
	if err != nil {
		h.t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		if line == "" {
			continue
		}
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			h.t.Fatal(err)
		}
		calls = append(calls, args)
	}
	return calls
}

func fakeSSHExtractArgs(args []string) ([]string, error) {
	for i, arg := range args {
		if arg != "--" {
			continue
		}
		if i+1 >= len(args) {
			return nil, fmt.Errorf("fake_ssh_missing_args")
		}
		return args[i+1:], nil
	}
	return nil, fmt.Errorf("fake_ssh_missing_separator")
}

func fakeSSHCommandSuffix(args []string) string {
	// Skip ssh options and host so the scenario key can target command suffix only.
	i := 0
	for i < len(args) {
		arg := args[i]

		if fakeSSHOptionRequiresValue(arg) {
			i += 2
			continue
		}
		if strings.HasPrefix(arg, "-") {
			i++
			continue
		}

		// Host argument consumed.
		i++
		break
	}

	if i >= len(args) {
		return ""
	}

	command := strings.Join(args[i:], " ")
	if argv, ok := fakeSSHDecodedArgv(command); ok {
		return strings.Join(argv, " ")
	}
	return command
}

func fakeSSHDecodedArgv(command string) ([]string, bool) {
	const prefix = `/bin/sh -c 'eval "$(/usr/bin/printf %s "$1" | /usr/bin/base64 -d)"' sh `
	if !strings.HasPrefix(command, prefix) {
		return nil, false
	}
	encoded := strings.TrimPrefix(command, prefix)
	script, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	return fakeSSHParseRenderedArgv(string(script))
}

func fakeSSHParseRenderedArgv(script string) ([]string, bool) {
	if !strings.HasPrefix(script, "exec ") {
		return nil, false
	}
	script = strings.TrimPrefix(script, "exec ")
	argv := make([]string, 0, 8)
	for len(script) > 0 {
		if script[0] != '\'' {
			return nil, false
		}
		script = script[1:]
		var arg strings.Builder
		for {
			end := strings.IndexByte(script, '\'')
			if end < 0 {
				return nil, false
			}
			arg.WriteString(script[:end])
			script = script[end+1:]
			if script == "" || script[0] == ' ' {
				break
			}
			if !strings.HasPrefix(script, "\"'\"'") {
				return nil, false
			}
			arg.WriteByte('\'')
			script = script[4:]
		}
		argv = append(argv, arg.String())
		if script == "" {
			break
		}
		script = script[1:]
	}
	return argv, len(argv) > 0
}

func fakeSSHOptionRequiresValue(option string) bool {
	switch option {
	case "-o", "-p", "-i":
		return true
	default:
		return false
	}
}

func fakeSSHAppendLog(path, line string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("log_path_required")
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
	}()

	_, err = f.WriteString(line + "\n")
	return err
}

func fakeSSHLoadScenario(path string) (fakeSSHScenario, error) {
	var scenario fakeSSHScenario
	if strings.TrimSpace(path) == "" {
		return scenario, fmt.Errorf("scenario_path_required")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return scenario, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		scenario.Responses = map[string][]fakeSSHResponse{}
		return scenario, nil
	}

	if err := json.Unmarshal(data, &scenario); err != nil {
		return scenario, err
	}
	if scenario.Responses == nil {
		scenario.Responses = map[string][]fakeSSHResponse{}
	}
	return scenario, nil
}

func fakeSSHMatchResponses(
	responses map[string][]fakeSSHResponse,
	command string,
) (string, []fakeSSHResponse, bool) {
	if seq, ok := responses[command]; ok {
		return command, seq, true
	}

	matches := make([]string, 0, len(responses))
	for key := range responses {
		if key == "" {
			continue
		}
		if strings.HasSuffix(command, key) {
			matches = append(matches, key)
		}
	}
	if len(matches) == 0 {
		return "", nil, false
	}

	sort.Slice(matches, func(i, j int) bool {
		if len(matches[i]) == len(matches[j]) {
			return matches[i] < matches[j]
		}
		return len(matches[i]) > len(matches[j])
	})

	key := matches[0]
	return key, responses[key], true
}

func fakeSSHLoadState(path string) (map[string]int, error) {
	state := map[string]int{}
	if strings.TrimSpace(path) == "" {
		return state, fmt.Errorf("state_path_required")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return state, nil
		}
		return state, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return map[string]int{}, err
	}
	return state, nil
}

func fakeSSHWriteState(path string, state map[string]int) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("state_path_required")
	}

	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func newTestClusterService(db *gorm.DB, nodeID string) *clusterService.Service {
	if err := db.AutoMigrate(&clusterModels.Cluster{}, &jailModels.Jail{}, &jailModels.JailCreation{}); err != nil {
		panic(err)
	}
	service := clusterService.NewClusterService(db, nil, nil).(*clusterService.Service)
	service.NodeID = nodeID
	_ = service.ReopenMutations()
	return service
}

func seedReplicationPolicy(db *gorm.DB, policy *clusterModels.ReplicationPolicy, targets []clusterModels.ReplicationPolicyTarget) error {
	fsm := clusterModels.NewFSMDispatcher(db)
	clusterModels.RegisterDefaultHandlers(fsm)
	data, err := json.Marshal(clusterModels.ReplicationPolicyPayload{Policy: *policy, Targets: targets})
	if err != nil {
		return err
	}
	cmd := clusterModels.Command{Type: "replication_policy", Action: "create_v2", Data: data}
	if err := clusterModels.PrepareCommand(&cmd, time.Now()); err != nil {
		return err
	}
	return fsm.ApplyLocal(cmd)
}

func snapshotNames(snapshots []SnapshotInfo) []string {
	names := make([]string, 0, len(snapshots))
	for _, snapshot := range snapshots {
		names = append(names, snapshot.Name)
	}
	return names
}

func parseExactSnapshotGUID(output, expectedSnapshot string) (string, error) {
	fields := strings.Fields(strings.TrimSpace(output))
	if len(fields) != 2 || fields[0] != expectedSnapshot || fields[1] == "-" {
		return "", fmt.Errorf("unexpected snapshot listing %q", output)
	}
	return fields[1], nil
}

// Unchanged runs are skipped, so tests that back up twice must change data in between.
func changeDataset(t *testing.T, dataset string) {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", "type,mountpoint,mounted", dataset).Output()
	fields := strings.Fields(string(output))
	if err != nil || len(fields) != 3 {
		t.Fatalf("inspect %s: %v: %s", dataset, err, output)
	}
	if fields[0] == "volume" {
		if output, err := exec.Command(
			"dd", "if=/dev/urandom", "of=/dev/zvol/"+dataset, "bs=4k", "count=1", "conv=notrunc",
		).CombinedOutput(); err != nil {
			t.Fatalf("write %s: %v: %s", dataset, err, output)
		}
		return
	}
	dir := fields[1]
	if fields[2] != "yes" {
		dir = t.TempDir()
		if output, err := exec.Command("mount", "-t", "zfs", dataset, dir).CombinedOutput(); err != nil {
			t.Fatalf("mount %s: %v: %s", dataset, err, output)
		}
		defer exec.Command("umount", dir).Run()
	}
	name := filepath.Join(dir, fmt.Sprintf(".change-%d", time.Now().UnixNano()))
	if err := os.WriteFile(name, []byte("change"), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
