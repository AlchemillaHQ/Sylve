// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/gzfs"
	"github.com/alchemillahq/sylve/internal/config"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"

	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

type blockingJailCreateGuestIdentityChecker struct {
	mu            sync.Mutex
	calls         int
	firstEntered  chan struct{}
	secondEntered chan struct{}
	releaseFirst  chan struct{}
}

func newBlockingJailCreateGuestIdentityChecker() *blockingJailCreateGuestIdentityChecker {
	return &blockingJailCreateGuestIdentityChecker{
		firstEntered:  make(chan struct{}),
		secondEntered: make(chan struct{}),
		releaseFirst:  make(chan struct{}),
	}
}

func (s *blockingJailCreateGuestIdentityChecker) RequireGuestIDAvailable(ctx context.Context, guestID uint) error {
	return s.RequireGuestIDsAvailable(ctx, []uint{guestID})
}

func (s *blockingJailCreateGuestIdentityChecker) RequireGuestIDsAvailable(_ context.Context, _ []uint) error {
	s.mu.Lock()
	s.calls++
	call := s.calls
	s.mu.Unlock()

	switch call {
	case 1:
		close(s.firstEntered)
		<-s.releaseFirst
	case 2:
		close(s.secondEntered)
	}
	return nil
}

func (s *blockingJailCreateGuestIdentityChecker) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type jailCreateTestZFSDataset struct {
	guid       string
	mountpoint string
	owner      string
	policyID   string
}

type jailCreateTestZFSRunner struct {
	mu           sync.Mutex
	datasets     map[string]jailCreateTestZFSDataset
	mountRoot    string
	createCalls  int
	destroyCalls int
}

func newJailCreateTestZFSRunner(t *testing.T, existingDatasets []string) *jailCreateTestZFSRunner {
	t.Helper()
	mountRoot := tempDir(t)
	datasets := make(map[string]jailCreateTestZFSDataset, len(existingDatasets))
	for i, datasetName := range existingDatasets {
		mountpoint := filepath.Join(mountRoot, filepath.FromSlash(strings.TrimPrefix(datasetName, "/")))
		if err := os.MkdirAll(mountpoint, 0o755); err != nil {
			t.Fatalf("create fake dataset mountpoint: %v", err)
		}
		datasets[datasetName] = jailCreateTestZFSDataset{
			guid:       strconv.Itoa(i + 1),
			mountpoint: mountpoint,
		}
	}

	return &jailCreateTestZFSRunner{
		datasets:  datasets,
		mountRoot: mountRoot,
	}
}

func (r *jailCreateTestZFSRunner) getCreateCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.createCalls
}

func (r *jailCreateTestZFSRunner) hasDataset(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.datasets[name]
	return ok
}

func (r *jailCreateTestZFSRunner) Run(_ context.Context, _ io.Reader, stdout, _ io.Writer, name string, args ...string) error {
	if name != "zfs" {
		return fmt.Errorf("unsupported command: %s", name)
	}
	if len(args) == 0 {
		return fmt.Errorf("missing zfs args")
	}

	switch args[0] {
	case "list":
		return r.runList(stdout, args)
	case "get":
		return r.runList(stdout, args)
	case "create":
		return r.runCreate(args)
	case "destroy":
		return r.runDestroy(args)
	default:
		return fmt.Errorf("unsupported zfs subcommand: %s", args[0])
	}
}

func (r *jailCreateTestZFSRunner) runList(stdout io.Writer, args []string) error {
	target := zfsTargetArg(args)
	recursive := slices.Contains(args, "-r")

	r.mu.Lock()
	defer r.mu.Unlock()

	datasets := map[string]any{}
	for datasetName, dataset := range r.datasets {
		if target != "" && datasetName != target {
			if !recursive || !strings.HasPrefix(datasetName, target+"/") {
				continue
			}
		}

		datasets[datasetName] = map[string]any{
			"name": datasetName,
			"pool": jailCreateDatasetPoolName(datasetName),
			"type": string(gzfs.DatasetTypeFilesystem),
			"properties": map[string]any{
				creationOwnerProperty:         map[string]any{"value": dataset.owner, "source": map[string]any{"type": "local", "data": ""}},
				"sylve:replication-policy-id": map[string]any{"value": dataset.policyID, "source": map[string]any{"type": "local", "data": ""}},
				"encryption":                  map[string]any{"value": "off", "source": map[string]any{"type": "default", "data": ""}},
				"guid": map[string]any{
					"value":  dataset.guid,
					"source": map[string]any{"type": "default", "data": ""},
				},
				"mountpoint": map[string]any{
					"value":  dataset.mountpoint,
					"source": map[string]any{"type": "default", "data": ""},
				},
				"used": map[string]any{
					"value":  "0",
					"source": map[string]any{"type": "default", "data": ""},
				},
				"available": map[string]any{
					"value":  "0",
					"source": map[string]any{"type": "default", "data": ""},
				},
				"referenced": map[string]any{
					"value":  "0",
					"source": map[string]any{"type": "default", "data": ""},
				},
				"compressratio": map[string]any{
					"value":  "1.00x",
					"source": map[string]any{"type": "default", "data": ""},
				},
			},
		}
	}

	resp := map[string]any{
		"output_version": map[string]any{
			"command":    "zfs",
			"vers_major": 0,
			"vers_minor": 0,
		},
		"datasets": datasets,
	}

	return json.NewEncoder(stdout).Encode(resp)
}

func (r *jailCreateTestZFSRunner) runCreate(args []string) error {
	datasetName := zfsTargetArg(args)
	if datasetName == "" {
		return fmt.Errorf("dataset name missing in create args: %v", args)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.createCalls++
	if _, exists := r.datasets[datasetName]; !exists {
		mountpoint := filepath.Join(r.mountRoot, filepath.FromSlash(strings.TrimPrefix(datasetName, "/")))
		if err := os.MkdirAll(mountpoint, 0o755); err != nil {
			return err
		}
		var owner string
		for _, arg := range args {
			if value, ok := strings.CutPrefix(arg, creationOwnerProperty+"="); ok {
				owner = value
				break
			}
		}
		r.datasets[datasetName] = jailCreateTestZFSDataset{
			guid:       strconv.Itoa(len(r.datasets) + 1),
			mountpoint: mountpoint,
			owner:      owner,
		}
	}

	return nil
}

func (r *jailCreateTestZFSRunner) runDestroy(args []string) error {
	datasetName := zfsTargetArg(args)
	if datasetName == "" {
		return fmt.Errorf("dataset name missing in destroy args: %v", args)
	}

	recursive := false
	for _, arg := range args {
		if arg == "-r" {
			recursive = true
			break
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.destroyCalls++
	delete(r.datasets, datasetName)
	if recursive {
		prefix := datasetName + "/"
		for name := range r.datasets {
			if strings.HasPrefix(name, prefix) {
				delete(r.datasets, name)
			}
		}
	}

	return nil
}

func zfsTargetArg(args []string) string {
	target := ""
	skip := 0

	for i, arg := range args {
		if i == 0 {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}

		switch arg {
		case "-o", "-t":
			skip = 1
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}

		target = arg
	}

	return target
}

func jailCreateDatasetPoolName(datasetName string) string {
	trimmed := strings.TrimPrefix(datasetName, "/")
	if trimmed == "" {
		return ""
	}

	parts := strings.SplitN(trimmed, "/", 2)
	return parts[0]
}

func newJailCreateTestService(db *gorm.DB, runner *jailCreateTestZFSRunner, pools ...string) *Service {
	if err := db.AutoMigrate(&jailModels.JailCreation{}); err != nil {
		panic(err)
	}
	usablePools := make([]*gzfs.ZPool, 0, len(pools))
	for _, poolName := range pools {
		usablePools = append(usablePools, &gzfs.ZPool{Name: poolName})
	}

	return &Service{
		DB:     db,
		System: fakeSystemService{pools: usablePools},
		GZFS: gzfs.NewClient(gzfs.Options{
			Runner:   runner,
			ZFSBin:   "zfs",
			ZpoolBin: "zpool",
			ZDBBin:   "zdb",
		}),
		ctidHashByCTID: make(map[uint]string),
		bootstrapHostReleaseFn: func() (string, error) {
			return "15.1-RELEASE", nil
		},
		bootstrapNowFn: func() time.Time { return bootstrapTestNow },
	}
}

func seedSwitch(t *testing.T, db *gorm.DB, name string) {
	t.Helper()
	if err := db.Create(&networkModels.StandardSwitch{Name: name}).Error; err != nil {
		t.Fatalf("failed to seed switch %q: %v", name, err)
	}
}

func seedBaseDownload(t *testing.T, db *gorm.DB, uuid string, extractedPath string) {
	t.Helper()
	if os.Getenv("SYLVE_DATA_PATH") == "" {
		t.Setenv("SYLVE_DATA_PATH", tempDir(t))
	}
	managedPath := filepath.Join(os.Getenv("SYLVE_DATA_PATH"), "downloads", "extracted", uuid)
	if err := os.MkdirAll(filepath.Dir(managedPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(extractedPath, managedPath); err != nil {
		t.Fatal(err)
	}
	extractedPath = managedPath

	record := utilitiesModels.Downloads{
		UUID:          uuid,
		Path:          filepath.Join(os.Getenv("SYLVE_DATA_PATH"), "downloads", "path", uuid+".txz"),
		Name:          filepath.Base(extractedPath),
		Type:          utilitiesModels.DownloadTypePath,
		URL:           "https://example.invalid/" + uuid,
		Progress:      100,
		Size:          1,
		UType:         utilitiesModels.DownloadUTypeBase,
		ExtractedPath: extractedPath,
		Status:        utilitiesModels.DownloadStatusDone,
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatalf("failed to seed base download row: %v", err)
	}
}

func jailCreateRequest(ctid uint, pool string, baseUUID string) jailServiceInterfaces.CreateJailRequest {
	resourceLimits := false

	return jailServiceInterfaces.CreateJailRequest{
		Name:           fmt.Sprintf("jail-%d", ctid),
		CTID:           &ctid,
		Pool:           pool,
		Base:           baseUUID,
		SwitchName:     "none",
		Type:           jailModels.JailTypeFreeBSD,
		ResourceLimits: &resourceLimits,
	}
}

func TestCreateJailConfigStartsAndStopsFreeBSDRC(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))
	mountPoint := tempDir(t)
	if err := os.MkdirAll(filepath.Join(mountPoint, "etc"), 0755); err != nil {
		t.Fatalf("create test jail etc directory: %v", err)
	}
	db := testutil.NewSQLiteTestDB(t, &jailModels.Jail{})
	service := &Service{DB: db, ctidHashByCTID: make(map[uint]string)}

	config, err := service.CreateJailConfig(jailModels.Jail{
		CTID: 701,
		Name: "config-lifecycle",
		Type: jailModels.JailTypeFreeBSD,
	}, mountPoint)
	if err != nil {
		t.Fatalf("CreateJailConfig: %v", err)
	}
	for _, expected := range []string{
		"exec.start = \"/bin/sh /etc/rc\";",
		"exec.stop = \"/bin/sh /etc/rc.shutdown\";",
		"exec.timeout = 120;",
	} {
		if !strings.Contains(config, expected) {
			t.Fatalf("jail config missing %q:\n%s", expected, config)
		}
	}
	if strings.Count(config, "exec.start") != 1 || strings.Count(config, "exec.stop") != 1 {
		t.Fatalf("FreeBSD lifecycle commands must be emitted exactly once:\n%s", config)
	}
}

func TestCreateJailConfigCustomStartStopReplaceFreeBSDDefaults(t *testing.T) {
	dataPath := tempDir(t)
	t.Setenv("SYLVE_DATA_PATH", dataPath)
	mountPoint := tempDir(t)
	db := testutil.NewSQLiteTestDB(t, &jailModels.Jail{})
	service := &Service{DB: db, ctidHashByCTID: make(map[uint]string)}

	config, err := service.CreateJailConfig(jailModels.Jail{
		CTID: 702,
		Name: "config-custom-lifecycle",
		Type: jailModels.JailTypeFreeBSD,
		JailHooks: []jailModels.JailHooks{
			{Phase: jailModels.JailHookPhaseStart, Enabled: true, Script: "echo custom-start"},
			{Phase: jailModels.JailHookPhaseStop, Enabled: true, Script: "echo custom-stop"},
		},
	}, mountPoint)
	if err != nil {
		t.Fatalf("CreateJailConfig: %v", err)
	}
	for _, expected := range []string{
		"exec.start = \"/usr/local/sylve/scripts/start.sh\";",
		"exec.stop = \"/usr/local/sylve/scripts/stop.sh\";",
	} {
		if strings.Count(config, expected) != 1 {
			t.Fatalf("custom lifecycle command %q must be emitted exactly once:\n%s", expected, config)
		}
	}
	for _, unexpected := range []string{
		"exec.start +=",
		"exec.stop +=",
		defaultFreeBSDJailStartCommand,
		defaultFreeBSDJailStopCommand,
	} {
		if strings.Contains(config, unexpected) {
			t.Fatalf("custom lifecycle config unexpectedly contains %q:\n%s", unexpected, config)
		}
	}

	startScript, err := os.ReadFile(filepath.Join(mountPoint, "usr", "local", "sylve", "scripts", "start.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(startScript), "echo custom-start") {
		t.Fatalf("custom start script was not written:\n%s", startScript)
	}
}

func TestCreateJailConfigNormalizesLegacyDefaultsAndLeavesLinuxUnwired(t *testing.T) {
	dataPath := tempDir(t)
	t.Setenv("SYLVE_DATA_PATH", dataPath)
	db := testutil.NewSQLiteTestDB(t, &jailModels.Jail{})
	service := &Service{DB: db, ctidHashByCTID: make(map[uint]string)}

	freeBSDMount := tempDir(t)
	freeBSDConfig, err := service.CreateJailConfig(jailModels.Jail{
		CTID: 703,
		Name: "config-legacy-lifecycle",
		Type: jailModels.JailTypeFreeBSD,
		JailHooks: []jailModels.JailHooks{
			{Phase: jailModels.JailHookPhaseStart, Enabled: true, Script: defaultFreeBSDJailStartCommand},
			{Phase: jailModels.JailHookPhaseStop, Enabled: true, Script: defaultFreeBSDJailStopCommand},
		},
	}, freeBSDMount)
	if err != nil {
		t.Fatalf("CreateJailConfig FreeBSD: %v", err)
	}
	if strings.Count(freeBSDConfig, "exec.start") != 1 || strings.Count(freeBSDConfig, "exec.stop") != 1 {
		t.Fatalf("legacy hooks were not collapsed to canonical defaults:\n%s", freeBSDConfig)
	}
	legacyStartScript, err := os.ReadFile(filepath.Join(freeBSDMount, "usr", "local", "sylve", "scripts", "start.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacyStartScript), jailUserHookStart) || strings.Contains(string(legacyStartScript), defaultFreeBSDJailStartCommand) {
		t.Fatalf("legacy default remained in the managed start script:\n%s", legacyStartScript)
	}

	linuxConfig, err := service.CreateJailConfig(jailModels.Jail{
		CTID: 704,
		Name: "config-linux-lifecycle",
		Type: jailModels.JailTypeLinux,
	}, tempDir(t))
	if err != nil {
		t.Fatalf("CreateJailConfig Linux: %v", err)
	}
	if strings.Contains(linuxConfig, "exec.start") || strings.Contains(linuxConfig, "exec.stop") {
		t.Fatalf("Linux jail without custom hooks must not receive FreeBSD lifecycle commands:\n%s", linuxConfig)
	}

	linuxCustomConfig, err := service.CreateJailConfig(jailModels.Jail{
		CTID: 705,
		Name: "config-linux-custom-lifecycle",
		Type: jailModels.JailTypeLinux,
		JailHooks: []jailModels.JailHooks{
			{Phase: jailModels.JailHookPhaseStart, Enabled: true, Script: "echo linux-start"},
			{Phase: jailModels.JailHookPhaseStop, Enabled: true, Script: "echo linux-stop"},
		},
	}, tempDir(t))
	if err != nil {
		t.Fatalf("CreateJailConfig Linux custom: %v", err)
	}
	if strings.Count(linuxCustomConfig, "exec.start = "+strconv.Quote(jailStartHookExecPath)+";") != 1 ||
		strings.Count(linuxCustomConfig, "exec.stop = "+strconv.Quote(jailStopHookExecPath)+";") != 1 {
		t.Fatalf("Linux custom lifecycle hooks were not emitted exactly once:\n%s", linuxCustomConfig)
	}
}

func assertModelCount(t *testing.T, db *gorm.DB, model any, want int64, query string, args ...any) {
	t.Helper()

	var count int64
	q := db.Model(model)
	if strings.TrimSpace(query) != "" {
		q = q.Where(query, args...)
	}

	if err := q.Count(&count).Error; err != nil {
		t.Fatalf("failed to count model rows: %v", err)
	}
	if count != want {
		t.Fatalf("expected %d rows, found %d for query %q", want, count, query)
	}
}

func TestValidateCreate(t *testing.T) {
	tests := []struct {
		name         string
		ctid         uint
		existingJail bool // a jail row already uses this CTID
		staleDataset bool // tank/sylve/jails/<ctid> already exists
		change       func(*jailServiceInterfaces.CreateJailRequest)
		wantErr      string // empty means validation passes
	}{
		{name: "existing ctid", ctid: 700, existingJail: true, wantErr: "jail_with_ctid_already_exists"},
		{name: "stale ctid dataset", ctid: 701, staleDataset: true, wantErr: "jail_create_stale_artifacts_detected"},
		{
			name: "resource limits without cores and memory", ctid: 703, wantErr: "resource_limits_require_cores_and_memory",
			change: func(req *jailServiceInterfaces.CreateJailRequest) {
				enabled := true
				req.ResourceLimits = &enabled
			},
		},
		{
			name: "accepts raw ipv4", ctid: 790,
			change: func(req *jailServiceInterfaces.CreateJailRequest) {
				req.SwitchName, req.IPv4Raw = "test-switch", "10.0.0.5/24"
			},
		},
		{
			name: "rejects invalid raw ipv4 cidr", ctid: 791, wantErr: "invalid_ipv4_cidr",
			change: func(req *jailServiceInterfaces.CreateJailRequest) {
				req.SwitchName, req.IPv4Raw = "test-switch", "not-a-cidr"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.NewSQLiteTestDB(
				t,
				&jailModels.Jail{},
				&networkModels.Object{},
				&networkModels.ObjectEntry{},
				&networkModels.StandardSwitch{},
				&networkModels.ManualSwitch{},
				&utilitiesModels.Downloads{},
			)
			seedSwitch(t, db, "test-switch")

			var datasets []string
			if tt.staleDataset {
				datasets = []string{fmt.Sprintf("tank/sylve/jails/%d", tt.ctid)}
			}
			svc := newJailCreateTestService(db, newJailCreateTestZFSRunner(t, datasets), "tank")

			baseDir := filepath.Join(tempDir(t), "base")
			if err := os.MkdirAll(baseDir, 0755); err != nil {
				t.Fatalf("failed to create base directory: %v", err)
			}
			seedBaseDownload(t, db, "base-validate", baseDir)
			if tt.existingJail {
				if err := db.Create(&jailModels.Jail{Name: "existing-jail", CTID: tt.ctid, Type: jailModels.JailTypeFreeBSD}).Error; err != nil {
					t.Fatalf("failed to seed existing jail row: %v", err)
				}
			}

			req := jailCreateRequest(tt.ctid, "tank", "base-validate")
			if tt.change != nil {
				tt.change(&req)
			}
			err := svc.ValidateCreate(context.Background(), req)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("expected validation to pass, got %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("expected %s, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestValidateCreate_RejectsPhaseMarkedBootstrap(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&utilitiesModels.Downloads{},
		&jailModels.JailBootstrap{},
	)

	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, "tank")

	record := jailModels.JailBootstrap{
		Pool:          "tank",
		Dataset:       "tank/sylve/bootstraps/15-0-Base",
		MountPoint:    "/tank/sylve/bootstraps/15-0-Base",
		Name:          "15-0-Base",
		Major:         15,
		Minor:         0,
		BootstrapType: "base",
		Status:        "failed",
		Phase:         "legacy_pkgbase_reset_v2",
	}
	if err := db.Create(&record).Error; err != nil {
		t.Fatalf("failed to seed phase-marked bootstrap: %v", err)
	}

	req := jailCreateRequest(704, "tank", "")
	req.Base = ""
	req.BootstrapName = record.Name
	err := svc.ValidateCreate(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "bootstrap_not_completed") {
		t.Fatalf("expected bootstrap_not_completed, got %v", err)
	}
}

func TestCreateJailStopsBeforeProvisioningWhenGuestIDCheckFails(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&utilitiesModels.Downloads{},
	)
	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, "tank")
	checker := &guestIdentityCheckerStub{err: fmt.Errorf("guest_id_already_in_use")}
	svc.SetGuestIdentityAvailabilityChecker(checker)

	baseDir := filepath.Join(tempDir(t), "base")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatalf("create base directory: %v", err)
	}
	seedBaseDownload(t, db, "base-identity-conflict", baseDir)
	req := jailCreateRequest(702, "tank", "base-identity-conflict")

	err := svc.CreateJail(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "guest_id_already_in_use") {
		t.Fatalf("guest identity rejection error = %v", err)
	}
	if len(checker.batches) != 1 || !slices.Equal(checker.batches[0], []uint{702}) {
		t.Fatalf("identity batches = %v, want one [702] batch", checker.batches)
	}
	runner.mu.Lock()
	createCalls := runner.createCalls
	runner.mu.Unlock()
	if createCalls != 0 {
		t.Fatalf("ZFS create calls after rejected jail create = %d, want 0", createCalls)
	}
	assertModelCount(t, db, &jailModels.Jail{}, 0, "")
}

func TestCreateJail_FailsWhenBaseIsNotDirectoryBeforeProvisioningSideEffects(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&utilitiesModels.Downloads{},
	)

	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, "tank")

	baseFile := filepath.Join(tempDir(t), "base-file")
	if err := os.WriteFile(baseFile, []byte("not-a-directory"), 0644); err != nil {
		t.Fatalf("failed to create base file: %v", err)
	}
	seedBaseDownload(t, db, "base-file-download", baseFile)

	const ctid uint = 702
	req := jailCreateRequest(ctid, "tank", "base-file-download")

	err := svc.CreateJail(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "base_is_not_a_directory") {
		t.Fatalf("expected base_is_not_a_directory error, got %v", err)
	}

	if runner.getCreateCalls() != 0 {
		t.Fatalf("expected no dataset create calls when base precheck fails, got %d", runner.getCreateCalls())
	}

	assertModelCount(t, db, &jailModels.Jail{}, 0, "")
	assertModelCount(t, db, &jailModels.Storage{}, 0, "")
	assertModelCount(t, db, &jailModels.Network{}, 0, "")
}

func TestCreateJail_RefusesMountPointsOutsideTheJail(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))

	db := testutil.NewSQLiteTestDB(
		t,
		&clusterModels.Cluster{},
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&jailModels.JailHooks{},
		&jailModels.JailStats{},
		&jailModels.JailSnapshot{},
		&vmModels.VM{},
		&utilitiesModels.Downloads{},
	)
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}

	const pool = "testpool-fstab-outside"
	baseDir := filepath.Join(tempDir(t), "base")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "README"), []byte("seed"), 0644); err != nil {
		t.Fatal(err)
	}
	seedBaseDownload(t, db, "base-fstab-outside", baseDir)

	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, pool)
	svc.SetGuestIdentityCoordinator(newStandaloneGuestIdentityCoordinator(t, db, "standalone-node"))

	req := jailCreateRequest(771, pool, "base-fstab-outside")
	req.Fstab = "proc\t/proc\tprocfs\trw\t0\t0\n"

	var outside *FstabOutsideJailError
	if err := svc.CreateJail(context.Background(), req); !errors.As(err, &outside) || outside.MountPoint != "/proc" {
		t.Fatalf("create with a mount point outside the jail: %v", err)
	}
	if _, kept := runner.datasets[fmt.Sprintf("%s/sylve/jails/%d", pool, 771)]; kept {
		t.Fatal("the refused jail's dataset was left behind")
	}
	var count int64
	if err := db.Model(&jailModels.Jail{}).Where("ct_id = ?", 771).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("refused jail saved: %d %v", count, err)
	}
}

func TestCreateJail_LinuxPersistsResolvConf(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))

	db := testutil.NewSQLiteTestDB(
		t,
		&clusterModels.Cluster{},
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&jailModels.JailHooks{},
		&jailModels.JailStats{},
		&jailModels.JailSnapshot{},
		&vmModels.VM{},
		&utilitiesModels.Downloads{},
	)
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}

	tmp := tempDir(t)
	const pool = "testpool-linux-resolv"

	baseDir := filepath.Join(tmp, "base")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatalf("failed to create base directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "README"), []byte("seed"), 0644); err != nil {
		t.Fatalf("failed to seed base content: %v", err)
	}

	seedBaseDownload(t, db, "base-linux-resolv", baseDir)

	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, pool)
	identity := newStandaloneGuestIdentityCoordinator(t, db, "standalone-node")
	svc.SetGuestIdentityCoordinator(identity)

	const ctid uint = 770
	const resolvConf = "nameserver 1.1.1.1\nnameserver 1.0.0.1\n"
	const hostname = "linux-jail.example.test"

	req := jailCreateRequest(ctid, pool, "base-linux-resolv")
	req.Type = jailModels.JailTypeLinux
	req.ResolvConf = resolvConf
	req.Hostname = hostname
	jailRoot := filepath.Join(runner.mountRoot, pool, "sylve", "jails", strconv.FormatUint(uint64(ctid), 10))
	fstab := "devfs\t" + jailRoot + "/dev\tdevfs\trw\t0\t0\n"
	req.Fstab = fstab

	if err := svc.CreateJail(context.Background(), req); err != nil {
		t.Fatalf("expected linux jail create to succeed, got %v", err)
	}

	var created jailModels.Jail
	if err := db.Where("ct_id = ?", ctid).First(&created).Error; err != nil {
		t.Fatalf("failed to query created jail row: %v", err)
	}
	if created.ResolvConf != resolvConf {
		t.Fatalf("expected resolv_conf %q, got %q", resolvConf, created.ResolvConf)
	}
	if created.Hostname != hostname {
		t.Fatalf("expected hostname %q, got %q", hostname, created.Hostname)
	}

	rootDataset := fmt.Sprintf("%s/sylve/jails/%d", pool, ctid)
	rootMountpoint := runner.datasets[rootDataset].mountpoint
	if created.Fstab != fstab {
		t.Fatalf("fstab = %q, want %q", created.Fstab, fstab)
	}
	resolvPath := filepath.Join(rootMountpoint, "etc", "resolv.conf")
	gotResolv, err := os.ReadFile(resolvPath)
	if err != nil {
		t.Fatalf("failed to read %s: %v", resolvPath, err)
	}
	if string(gotResolv) != resolvConf {
		t.Fatalf("expected resolv.conf content %q, got %q", resolvConf, string(gotResolv))
	}
	if _, err := identity.ReserveGuestIdentities(
		context.Background(), clusterModels.ReplicationGuestTypeVM, []uint{ctid},
	); err == nil || !strings.Contains(err.Error(), clusterModels.ErrGuestIdentityAlreadyInUse.Error()) {
		t.Fatalf("created jail did not retain shared guest ID: %v", err)
	}
}

func TestCreateJailInheritsHostNetworkOnlyWithInheritSwitch(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))
	db := testutil.NewSQLiteTestDB(t, &clusterModels.Cluster{}, &jailModels.Jail{}, &jailModels.Storage{},
		&jailModels.Network{}, &jailModels.JailHooks{}, &jailModels.JailStats{}, &jailModels.JailSnapshot{},
		&vmModels.VM{}, &utilitiesModels.Downloads{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	baseDir := filepath.Join(tempDir(t), "base")
	if err := os.MkdirAll(filepath.Join(baseDir, "etc"), 0755); err != nil {
		t.Fatal(err)
	}
	seedBaseDownload(t, db, "base-inherit", baseDir)
	const pool = "testpool-inherit"
	svc := newJailCreateTestService(db, newJailCreateTestZFSRunner(t, nil), pool)
	svc.SetGuestIdentityCoordinator(newStandaloneGuestIdentityCoordinator(t, db, "standalone-node"))

	on := true
	for ctid, switchName := range map[uint]string{780: "none", 781: "Inherit"} {
		req := jailCreateRequest(ctid, pool, "base-inherit")
		req.SwitchName, req.InheritIPv4, req.InheritIPv6 = switchName, &on, &on
		if err := svc.CreateJail(context.Background(), req); err != nil {
			t.Fatalf("create with switch %s: %v", switchName, err)
		}
		var created jailModels.Jail
		if err := db.Where("ct_id = ?", ctid).First(&created).Error; err != nil {
			t.Fatal(err)
		}
		want := switchName == "Inherit"
		if created.InheritIPv4 != want || created.InheritIPv6 != want {
			t.Fatalf("switch %s: inherit = %v/%v, want %v", switchName, created.InheritIPv4, created.InheritIPv6, want)
		}
	}
}

func TestCreateJailSerializesConcurrentSameCTIDRequests(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))

	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&jailModels.JailHooks{},
		&jailModels.JailStats{},
		&jailModels.JailSnapshot{},
		&utilitiesModels.Downloads{},
	)
	tmp := tempDir(t)
	const pool = "testpool-concurrent"
	baseDir := filepath.Join(tmp, "base")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatalf("create base directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "README"), []byte("seed"), 0644); err != nil {
		t.Fatalf("seed base content: %v", err)
	}
	seedBaseDownload(t, db, "base-concurrent-create", baseDir)

	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, pool)
	checker := newBlockingJailCreateGuestIdentityChecker()
	svc.SetGuestIdentityAvailabilityChecker(checker)
	var releaseOnce sync.Once
	releaseFirst := func() {
		releaseOnce.Do(func() { close(checker.releaseFirst) })
	}
	defer releaseFirst()

	const ctid uint = 771
	req := jailCreateRequest(ctid, pool, "base-concurrent-create")
	req.Type = jailModels.JailTypeLinux
	results := make(chan error, 2)

	go func() {
		results <- svc.CreateJail(context.Background(), req)
	}()
	select {
	case <-checker.firstEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first create did not reach identity validation")
	}

	go func() {
		results <- svc.CreateJail(context.Background(), req)
	}()
	select {
	case <-checker.secondEntered:
		releaseFirst()
		t.Fatal("second create entered validation before first create completed")
	case <-time.After(250 * time.Millisecond):
	}
	releaseFirst()

	successes := 0
	conflicts := 0
	for range 2 {
		select {
		case err := <-results:
			switch {
			case err == nil:
				successes++
			case strings.Contains(err.Error(), "jail_with_ctid_already_exists"):
				conflicts++
			default:
				t.Fatalf("unexpected concurrent create error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent jail creates did not finish")
		}
	}

	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent results: successes=%d conflicts=%d", successes, conflicts)
	}
	if checker.callCount() != 1 {
		t.Fatalf("identity checks = %d, want 1", checker.callCount())
	}
	if runner.getCreateCalls() != 1 {
		t.Fatalf("ZFS create calls = %d, want 1", runner.getCreateCalls())
	}
	runner.mu.Lock()
	destroyCalls := runner.destroyCalls
	runner.mu.Unlock()
	if destroyCalls != 0 {
		t.Fatalf("ZFS destroy calls = %d, want 0", destroyCalls)
	}
	assertModelCount(t, db, &jailModels.Jail{}, 1, "ct_id = ?", ctid)
	rootDataset := fmt.Sprintf("%s/sylve/jails/%d", pool, ctid)
	if !runner.hasDataset(rootDataset) {
		t.Fatalf("successful jail dataset %q was removed", rootDataset)
	}
}

func TestValidateCreate_RejectsBootstrapNewerThanHost(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&jailModels.JailBootstrap{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.StandardSwitch{},
		&networkModels.ManualSwitch{},
		&utilitiesModels.Downloads{},
	)
	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, "tank")
	svc.bootstrapHostReleaseFn = func() (string, error) { return "15.0-RELEASE", nil }

	if err := db.Create(&jailModels.JailBootstrap{
		Pool:          "tank",
		Dataset:       "tank/sylve/bootstraps/15-1-Base",
		MountPoint:    "/tank/sylve/bootstraps/15-1-Base",
		Name:          "15-1-Base",
		Major:         15,
		Minor:         1,
		BootstrapType: "base",
		Status:        "completed",
	}).Error; err != nil {
		t.Fatalf("seed bootstrap: %v", err)
	}

	ctid := uint(789)
	err := svc.ValidateCreate(context.Background(), jailServiceInterfaces.CreateJailRequest{
		Name:          "newer-bootstrap",
		CTID:          &ctid,
		Pool:          "tank",
		BootstrapName: "15-1-Base",
		SwitchName:    "none",
		Type:          jailModels.JailTypeFreeBSD,
	})
	if err == nil || !strings.Contains(err.Error(), "bootstrap_version_newer_than_host") {
		t.Fatalf("expected bootstrap host compatibility rejection, got %v", err)
	}
}

func TestValidateCreate_RejectsEndOfLifeBootstrap(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&jailModels.JailBootstrap{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.StandardSwitch{},
		&networkModels.ManualSwitch{},
		&utilitiesModels.Downloads{},
	)
	dataset := "tank/sylve/bootstraps/15-0-Base"
	runner := newJailCreateTestZFSRunner(t, []string{dataset})
	svc := newJailCreateTestService(db, runner, "tank")
	svc.bootstrapNowFn = func() time.Time { return afterBootstrap150EOL }

	if err := db.Create(&jailModels.JailBootstrap{
		Pool:          "tank",
		Dataset:       dataset,
		MountPoint:    runner.datasets[dataset].mountpoint,
		Name:          "15-0-Base",
		Major:         15,
		Minor:         0,
		BootstrapType: "base",
		Status:        "completed",
	}).Error; err != nil {
		t.Fatalf("seed bootstrap: %v", err)
	}

	ctid := uint(790)
	err := svc.ValidateCreate(context.Background(), jailServiceInterfaces.CreateJailRequest{
		Name:          "eol-bootstrap",
		CTID:          &ctid,
		Pool:          "tank",
		BootstrapName: "15-0-Base",
		SwitchName:    "none",
		Type:          jailModels.JailTypeFreeBSD,
	})
	if err == nil || !strings.Contains(err.Error(), "bootstrap_version_eol") {
		t.Fatalf("expected end-of-life bootstrap rejection, got %v", err)
	}
}

func TestCreationRollback_RemovesOwnedArtifactsAndOnlyAutoCreatedMACs(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))

	db := testutil.NewSQLiteTestDB(
		t,
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&jailModels.JailHooks{},
		&jailModels.JailStats{},
		&jailModels.JailSnapshot{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.ObjectResolution{},
		&networkModels.DHCPStaticLease{},
		&vmModels.Network{},
	)

	const ctid uint = 740
	rootDataset := fmt.Sprintf("tank/sylve/jails/%d", ctid)
	runner := newJailCreateTestZFSRunner(t, []string{rootDataset})
	svc := newJailCreateTestService(db, runner, "tank")

	autoMAC := networkModels.Object{Name: "auto-mac-740", Type: "Mac"}
	if err := db.Create(&autoMAC).Error; err != nil {
		t.Fatalf("failed to seed auto MAC object: %v", err)
	}
	if err := db.Create(&networkModels.ObjectEntry{ObjectID: autoMAC.ID, Value: "02:00:00:00:74:00"}).Error; err != nil {
		t.Fatalf("failed to seed auto MAC entry: %v", err)
	}
	if err := db.Create(&networkModels.ObjectResolution{ObjectID: autoMAC.ID, ResolvedIP: "192.0.2.74"}).Error; err != nil {
		t.Fatalf("failed to seed auto MAC resolution: %v", err)
	}

	userMAC := networkModels.Object{Name: "user-mac-740", Type: "Mac"}
	if err := db.Create(&userMAC).Error; err != nil {
		t.Fatalf("failed to seed user MAC object: %v", err)
	}
	if err := db.Create(&networkModels.ObjectEntry{ObjectID: userMAC.ID, Value: "02:00:00:00:74:01"}).Error; err != nil {
		t.Fatalf("failed to seed user MAC entry: %v", err)
	}

	jail := jailModels.Jail{
		Name:            "jail-740",
		CTID:            ctid,
		Type:            jailModels.JailTypeFreeBSD,
		CreationPending: true,
	}
	if err := db.Create(&jail).Error; err != nil {
		t.Fatalf("failed to seed jail row: %v", err)
	}

	if err := db.Create(&jailModels.Storage{
		JailID: jail.ID,
		Pool:   "tank",
		GUID:   "guid-jail-740",
		Name:   "Base Filesystem",
		IsBase: true,
	}).Error; err != nil {
		t.Fatalf("failed to seed jail storage row: %v", err)
	}

	if err := db.Create(&jailModels.Network{
		JailID:     jail.ID,
		Name:       "Initial",
		SwitchID:   1,
		SwitchType: "manual",
		MacID:      &autoMAC.ID,
	}).Error; err != nil {
		t.Fatalf("failed to seed jail network row: %v", err)
	}

	if err := db.Create(&jailModels.JailHooks{
		JailID:  jail.ID,
		Phase:   jailModels.JailHookPhaseStart,
		Enabled: true,
		Script:  "echo test",
	}).Error; err != nil {
		t.Fatalf("failed to seed jail hook row: %v", err)
	}

	if err := db.Create(&jailModels.JailStats{
		JailID:      jail.ID,
		CPUUsage:    0.1,
		MemoryUsage: 0.2,
	}).Error; err != nil {
		t.Fatalf("failed to seed jail stats row: %v", err)
	}

	if err := db.Create(&jailModels.JailSnapshot{
		JailID:       jail.ID,
		CTID:         ctid,
		Name:         "snap-1",
		SnapshotName: "jail-740@snap-1",
		RootDataset:  rootDataset,
	}).Error; err != nil {
		t.Fatalf("failed to seed jail snapshot row: %v", err)
	}

	jailsPath, err := config.GetJailsPath()
	if err != nil {
		t.Fatalf("failed to resolve jails path: %v", err)
	}

	jailDir := filepath.Join(jailsPath, fmt.Sprintf("%d", ctid))
	if err := os.MkdirAll(jailDir, 0755); err != nil {
		t.Fatalf("failed to seed jail runtime directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(jailDir, "740.conf"), []byte("config"), 0644); err != nil {
		t.Fatalf("failed to seed jail runtime config file: %v", err)
	}

	activeCTID := ctid
	op := jailModels.JailCreation{ID: "owned-cleanup", CTID: ctid, ActiveCTID: &activeCTID, State: "{}", Request: "{}", Phase: "configuring"}
	if err := db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	dataset := runner.datasets[rootDataset]
	dataset.owner = op.ID
	runner.datasets[rootDataset] = dataset
	if err := os.WriteFile(filepath.Join(jailDir, ".creation-operation"), []byte(op.ID), 0600); err != nil {
		t.Fatal(err)
	}
	state := creationState{JailID: jail.ID, ConfigDir: jailDir, AutoObjectIDs: []uint{autoMAC.ID}, Datasets: []creationDataset{{Name: rootDataset, GUID: dataset.guid}}}
	for range 2 {
		if err := svc.failCreation(t.Context(), &op, &state, fmt.Errorf("injected_failure")); err != nil {
			t.Fatal(err)
		}
	}

	if _, statErr := os.Stat(jailDir); !os.IsNotExist(statErr) {
		t.Fatalf("expected jail runtime directory to be removed, statErr=%v", statErr)
	}

	if runner.hasDataset(rootDataset) {
		t.Fatalf("expected jail root dataset %q to be removed by rollback cleanup", rootDataset)
	}

	assertModelCount(t, db, &jailModels.Jail{}, 0, "ct_id = ?", ctid)
	assertModelCount(t, db, &jailModels.Storage{}, 0, "jid = ?", jail.ID)
	assertModelCount(t, db, &jailModels.Network{}, 0, "jid = ?", jail.ID)
	assertModelCount(t, db, &jailModels.JailHooks{}, 0, "jid = ?", jail.ID)
	assertModelCount(t, db, &jailModels.JailStats{}, 0, "jid = ?", jail.ID)
	assertModelCount(t, db, &jailModels.JailSnapshot{}, 0, "jid = ?", jail.ID)

	assertModelCount(t, db, &networkModels.Object{}, 0, "id = ?", autoMAC.ID)
	assertModelCount(t, db, &networkModels.ObjectEntry{}, 0, "object_id = ?", autoMAC.ID)
	assertModelCount(t, db, &networkModels.ObjectResolution{}, 0, "object_id = ?", autoMAC.ID)

	assertModelCount(t, db, &networkModels.Object{}, 1, "id = ?", userMAC.ID)
	assertModelCount(t, db, &networkModels.ObjectEntry{}, 1, "object_id = ?", userMAC.ID)
}

func TestCreateJail_PostCommitFailureCleansResidualArtifacts(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", tempDir(t))

	db := testutil.NewSQLiteTestDB(
		t,
		&clusterModels.Cluster{},
		&jailModels.Jail{},
		&jailModels.Storage{},
		&jailModels.Network{},
		&jailModels.JailHooks{},
		&jailModels.JailStats{},
		&jailModels.JailSnapshot{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.ObjectResolution{},
		&networkModels.DHCPStaticLease{},
		&vmModels.VM{},
		&vmModels.Network{},
		&utilitiesModels.Downloads{},
	)
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}

	tmp := tempDir(t)
	const pool = "testpool-post-commit-failure"

	const ctid uint = 760
	rootDataset := fmt.Sprintf("%s/sylve/jails/%d", pool, ctid)
	runner := newJailCreateTestZFSRunner(t, nil)
	svc := newJailCreateTestService(db, runner, pool)
	identity := newStandaloneGuestIdentityCoordinator(t, db, "standalone-node")
	svc.SetGuestIdentityCoordinator(identity)

	baseDir := filepath.Join(tmp, "base")
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		t.Fatalf("failed to create base directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "README"), []byte("seed"), 0644); err != nil {
		t.Fatalf("failed to seed base content: %v", err)
	}
	seedBaseDownload(t, db, "base-post-commit-failure", baseDir)

	req := jailCreateRequest(ctid, pool, "base-post-commit-failure")
	err := svc.CreateJail(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "failed_to_sync_created_jail_network") {
		t.Fatalf("expected post-commit network sync error, got %v", err)
	}

	assertModelCount(t, db, &jailModels.Jail{}, 0, "ct_id = ?", ctid)
	assertModelCount(t, db, &jailModels.Storage{}, 0, "")
	assertModelCount(t, db, &jailModels.Network{}, 0, "")

	if runner.hasDataset(rootDataset) {
		t.Fatalf("expected rollback to remove root dataset %q after post-commit failure", rootDataset)
	}
	reused, reserveErr := identity.ReserveGuestIdentities(
		context.Background(), clusterModels.ReplicationGuestTypeVM, []uint{ctid},
	)
	if reserveErr != nil {
		t.Fatalf("reuse ID after jail rollback: %v", reserveErr)
	}
	if releaseErr := identity.ReleaseGuestIdentities(context.Background(), reused); releaseErr != nil {
		t.Fatalf("release reuse probe: %v", releaseErr)
	}
}
