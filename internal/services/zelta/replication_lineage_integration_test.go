// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/gzfs"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
)

const lineageTestPolicy uint = 990017

type lineageFixture struct {
	pool   string
	source string
	target string
	guidA  string
	guidB  string
}

func runLineageShell(t *testing.T, script string) string {
	t.Helper()
	output, err := runReplicationZFSScript(t, script)
	if err != nil {
		t.Fatalf("shell failed: %v\n%s\nscript:\n%s", err, output, script)
	}
	return output
}

func lineageZFSValue(t *testing.T, dataset, property string) string {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", property, dataset).CombinedOutput()
	if err != nil {
		t.Fatalf("zfs get %s %s: %v\n%s", property, dataset, err, output)
	}
	return strings.TrimSpace(string(output))
}

func requireLineageOwner(t *testing.T, dataset string, snapshots ...string) {
	t.Helper()
	for _, ds := range []string{dataset, dataset + "/zvol-1"} {
		if origin := lineageZFSValue(t, ds, "origin"); origin != "-" {
			t.Fatalf("%s should own its history, origin=%s", ds, origin)
		}
		for _, snapshot := range snapshots {
			if !realZFSSnapshotExists(t, ds, snapshot) {
				t.Fatalf("%s@%s is missing", ds, snapshot)
			}
		}
	}
}

func newLineageFixture(t *testing.T, pool string, client *gzfs.Client, encrypted bool) lineageFixture {
	t.Helper()
	f := lineageFixture{
		pool:   pool,
		source: pool + "/lineage/src/virtual-machines/7",
		target: pool + "/lineage/dst/virtual-machines/7",
	}
	zfstest.EnsureDataset(t, client, pool+"/lineage/src/virtual-machines")
	zfstest.EnsureDataset(t, client, pool+"/lineage/dst/virtual-machines")
	if encrypted {
		cmd := exec.Command("zfs", "create", "-o", "encryption=on", "-o", "keyformat=passphrase",
			"-o", "keylocation=prompt", "-o", "mountpoint=none", f.source)
		cmd.Stdin = strings.NewReader("lineage-test-passphrase\n")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("create encrypted source: %v\n%s", err, output)
		}
	} else {
		zfstest.EnsureDataset(t, client, f.source)
	}
	zfstest.EnsureVolume(t, client, f.source+"/zvol-1", 16)
	send := "zfs send -R"
	if encrypted {
		send = "zfs send --raw -R"
	}
	runLineageShell(t, fmt.Sprintf(`set -eu
dd if=/dev/random of=/dev/zvol/%[1]s/zvol-1 bs=1m count=4 2>/dev/null
zfs snapshot -r %[1]s@ha_a
%[3]s %[1]s@ha_a | zfs recv -u -x mountpoint -o canmount=noauto %[2]s
dd if=/dev/random of=/dev/zvol/%[1]s/zvol-1 bs=1m count=1 seek=1 conv=notrunc 2>/dev/null
zfs snapshot -r %[1]s@ha_b
`, f.source, f.target, send))
	setRealZFSProperties(t, f.target, replicationCurrentStandbySeedProperties(lineageTestPolicy, f.source, f.target))
	setRealZFSReadonly(t, f.target)
	f.guidA = lineageZFSValue(t, f.target+"@ha_a", "guid")
	f.guidB = lineageZFSValue(t, f.source+"@ha_b", "guid")
	return f
}

func (f lineageFixture) options(runID string) ReplicationZFSTransferOptions {
	return ReplicationZFSTransferOptions{
		PolicyID:     lineageTestPolicy,
		RunID:        runID,
		OwnerEpoch:   3,
		SnapshotName: "ha_b",
		SnapshotGUID: f.guidB,
	}
}

func (f lineageFixture) stage(runID string) string    { return f.target + "_gen-" + runID }
func (f lineageFixture) previous(runID string) string { return f.target + "_previous-" + runID }

func (f lineageFixture) seed(t *testing.T, runID string) string {
	t.Helper()
	script := buildSeedReplicationStagingScript(
		f.target,
		f.stage(runID),
		"ha_a",
		f.guidA,
		lineageTestPolicy,
		replicationCurrentStandbySeedProperties(lineageTestPolicy, f.source, f.target),
		replicationProvenanceProperties(f.options(runID), f.source, f.target, replicationStateReceiving),
	)
	return runLineageShell(t, script)
}

func (f lineageFixture) receive(t *testing.T, runID string, encrypted bool) {
	t.Helper()
	send := "zfs send -R"
	if encrypted {
		send = "zfs send --raw -R"
	}
	properties := replicationProvenanceProperties(f.options(runID), f.source, f.target, replicationStateReceiving)
	var overrides strings.Builder
	for _, property := range sortedReplicationPropertyNames(properties) {
		overrides.WriteString(fmt.Sprintf(" -o %q", property+"="+properties[property]))
	}
	runLineageShell(t, fmt.Sprintf("set -eu\n%s -i @ha_a %s@ha_b | zfs recv -u -x mountpoint -o canmount=noauto%s %s\n",
		send, f.source, overrides.String(), f.stage(runID)))
	setRealZFSReadonly(t, f.stage(runID))
}

func (f lineageFixture) swap(t *testing.T, runID string) map[string]string {
	t.Helper()
	expectedStage := replicationProvenanceProperties(f.options(runID), f.source, f.target, replicationStateStaged)
	setRealZFSProperties(t, f.stage(runID), expectedStage)
	runLineageShell(t, buildPromoteStagedReplicationScript(
		f.stage(runID),
		f.target,
		f.previous(runID),
		expectedStage,
		strconv.FormatUint(uint64(lineageTestPolicy), 10),
	))
	return expectedStage
}

func (f lineageFixture) stagingProof(runID string) map[string]string {
	expected := replicationProvenanceProperties(f.options(runID), f.source, f.target, replicationStateReceiving)
	delete(expected, replicationPropertyState)
	return expected
}

func TestIntegrationCloneSeedReceiveSwapAndRetireRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	output := f.seed(t, "run-1")
	if !strings.Contains(output, "replication_staging_seed_mode:clone") || !strings.Contains(output, "replication_staging_seeded:ha_a:"+f.guidA) {
		t.Fatalf("expected a clone seed:\n%s", output)
	}
	stage := f.stage("run-1")
	if got := lineageZFSValue(t, stage+"@ha_a", "guid"); got != f.guidA {
		t.Fatalf("seeded snapshot guid = %s, want %s", got, f.guidA)
	}
	requireLineageOwner(t, stage, "ha_a")
	if origin := lineageZFSValue(t, f.target, "origin"); origin != stage+"@ha_a" {
		t.Fatalf("current copy origin during the window = %s", origin)
	}
	if got := zfsGetPropertyWithSource(t, stage, replicationPropertyRunID); got != "run-1 local" {
		t.Fatalf("stage provenance = %q", got)
	}
	if got := lineageZFSValue(t, stage+"/zvol-1", "readonly"); got != "on" {
		t.Fatalf("seeded zvol readonly = %s", got)
	}

	f.receive(t, "run-1", false)
	if got := zfsGetPropertyWithSource(t, stage, replicationPropertyRunID); got != "run-1 local" {
		t.Fatalf("stage provenance after the first receive = %q", got)
	}
	f.swap(t, "run-1")
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
	previous := f.previous("run-1")
	if origin := lineageZFSValue(t, previous, "origin"); origin != f.target+"@ha_a" {
		t.Fatalf("retired copy should be a clone of the current copy, origin=%s", origin)
	}

	runLineageShell(t, buildDestroyProvenPreviousReplicationScript(previous, f.target, lineageTestPolicy))
	if realZFSDatasetExists(t, previous) {
		t.Fatalf("retired copy survived retention: %s", previous)
	}
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
}

func TestIntegrationCloneSeedWithEncryptedRawStreamRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, true)
	if status := lineageZFSValue(t, f.target, "keystatus"); status != "unavailable" {
		t.Fatalf("raw replica key status = %s, want unavailable", status)
	}
	if output := f.seed(t, "run-1"); !strings.Contains(output, "replication_staging_seed_mode:clone") {
		t.Fatalf("expected a clone seed for an encrypted replica:\n%s", output)
	}
	f.receive(t, "run-1", true)
	f.swap(t, "run-1")
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
}

func TestIntegrationCloneSeedFallsBackToCopyWithForeignSnapshotsRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	runLineageShell(t, fmt.Sprintf("zfs snapshot %s@manual", f.target))
	output := f.seed(t, "run-1")
	if !strings.Contains(output, "replication_staging_seed_mode:copy") {
		t.Fatalf("a current copy with non-HA snapshots must keep the full copy seed:\n%s", output)
	}
	if origin := lineageZFSValue(t, f.target, "origin"); origin != "-" {
		t.Fatalf("copy seed must leave the current copy untouched, origin=%s", origin)
	}
	if !realZFSSnapshotExists(t, f.target, "manual") {
		t.Fatal("copy seed removed a snapshot from the current copy")
	}
}

func TestIntegrationFailedAndCrashedCloneSeedsRecoverRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)

	mountpoint := t.TempDir()
	runLineageShell(t, fmt.Sprintf(`set -eu
zfs set mountpoint=%[2]s %[1]s
zfs mount %[1]s 2>/dev/null || true
dd if=/dev/random of=%[2]s/payload bs=1m count=2 2>/dev/null
zfs snapshot -r %[1]s@ha_c
`, f.source, mountpoint))
	for _, cut := range []struct {
		name     string
		snapshot string
	}{
		{"inside the root stream", "ha_c"},
		{"inside a child stream", "ha_b"},
	} {
		runID := "run-fail-" + strings.ReplaceAll(cut.snapshot, "_", "-")
		f.seed(t, runID)
		properties := replicationProvenanceProperties(f.options(runID), f.source, f.target, replicationStateReceiving)
		var overrides strings.Builder
		for _, property := range sortedReplicationPropertyNames(properties) {
			overrides.WriteString(fmt.Sprintf(" -o %q", property+"="+properties[property]))
		}
		truncated := fmt.Sprintf("zfs send -R -i @ha_a %s@%s | head -c 65536 | zfs recv -u -x mountpoint -o canmount=noauto%s %s",
			f.source, cut.snapshot, overrides.String(), f.stage(runID))
		if output, err := runReplicationZFSScript(t, truncated); err == nil {
			t.Fatalf("%s: truncated receive unexpectedly succeeded:\n%s", cut.name, output)
		}
		for property, value := range f.stagingProof(runID) {
			if got := zfsGetPropertyWithSource(t, f.stage(runID), property); got != value+" local" {
				t.Fatalf("%s: failed first receive left %s as %q", cut.name, property, got)
			}
		}
		runLineageShell(t, buildAbortAndDestroyProvenStagingScript(f.stage(runID), f.stagingProof(runID)))
		if realZFSDatasetExists(t, f.stage(runID)) {
			t.Fatalf("%s: failed staging survived cleanup", cut.name)
		}
		requireLineageOwner(t, f.target, "ha_a")
	}

	f.seed(t, "run-fail")
	runLineageShell(t, buildAbortAndDestroyProvenStagingScript(f.stage("run-fail"), f.stagingProof("run-fail")))
	if realZFSDatasetExists(t, f.stage("run-fail")) {
		t.Fatal("failed staging survived cleanup")
	}
	requireLineageOwner(t, f.target, "ha_a")

	f.seed(t, "run-crash-1")
	if realZFSSnapshotExists(t, f.target, "ha_a") {
		t.Fatal("expected the crashed seed to hold the shared snapshots")
	}
	runLineageShell(t, buildCleanupStaleReplicationStagingScript(f.target, lineageTestPolicy, 3, "run-next"))
	if realZFSDatasetExists(t, f.stage("run-crash-1")) {
		t.Fatal("stale staging survived the sweep")
	}
	requireLineageOwner(t, f.target, "ha_a")

	f.seed(t, "run-crash-2")
	output := runLineageShell(t, buildReclaimReplicationLineageScript(f.target, lineageTestPolicy))
	if !strings.Contains(output, "replication_lineage_reclaimed:"+f.target) {
		t.Fatalf("reclaim did not report the current copy:\n%s", output)
	}
	requireLineageOwner(t, f.target, "ha_a")
	if again := runLineageShell(t, buildReclaimReplicationLineageScript(f.target, lineageTestPolicy)); again != "" {
		t.Fatalf("reclaim is not idempotent:\n%s", again)
	}

	if output := f.seed(t, "run-next"); !strings.Contains(output, "replication_staging_seed_mode:clone") {
		t.Fatalf("seed after a reclaimed crash should clone again:\n%s", output)
	}
	f.receive(t, "run-next", false)
	f.swap(t, "run-next")
	runLineageShell(t, buildCleanupStaleReplicationStagingScript(f.target, lineageTestPolicy, 3, "run-next"))
	if realZFSDatasetExists(t, f.stage("run-crash-2")) {
		t.Fatal("older crashed staging survived the sweep")
	}
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
}

func TestIntegrationRollbackAfterCloneSeedReclaimsRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	f.seed(t, "run-1")
	f.receive(t, "run-1", false)
	expectedStage := f.swap(t, "run-1")

	expectedCurrent := copyReplicationProperties(expectedStage)
	expectedCurrent[replicationPropertyState] = replicationStateReady
	runLineageShell(t, buildRollbackPromotedReplicationScript(
		f.stage("run-1"),
		f.target,
		f.previous("run-1"),
		expectedCurrent,
		strconv.FormatUint(uint64(lineageTestPolicy), 10),
	))
	requireLineageOwner(t, f.target, "ha_a")
	if realZFSSnapshotExists(t, f.target, "ha_b") {
		t.Fatal("rollback kept the new generation in the current copy")
	}
	runLineageShell(t, buildAbortAndDestroyProvenStagingScript(f.stage("run-1"), f.stagingProof("run-1")))
	if realZFSDatasetExists(t, f.stage("run-1")) {
		t.Fatal("rolled-back generation survived cleanup")
	}
	requireLineageOwner(t, f.target, "ha_a")
}

func TestIntegrationLineageReleaseRefusesForeignCloneRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	f.seed(t, "run-1")
	f.receive(t, "run-1", false)
	foreign := pool + "/lineage/foreign"
	runLineageShell(t, fmt.Sprintf("zfs clone %s/zvol-1@ha_b %s", f.stage("run-1"), foreign))

	output, err := runReplicationZFSScript(t, buildAbortAndDestroyProvenStagingScript(f.stage("run-1"), f.stagingProof("run-1")))
	if err == nil || !strings.Contains(output, "replication_lineage_foreign_clone:"+foreign) {
		t.Fatalf("a foreign clone must stop the destroy: err=%v\n%s", err, output)
	}
	for _, dataset := range []string{f.stage("run-1"), foreign, f.target} {
		if !realZFSDatasetExists(t, dataset) {
			t.Fatalf("refused destroy removed %s", dataset)
		}
	}
	runLineageShell(t, "zfs destroy "+foreign)
}

func TestIntegrationPolicyDeleteKeepsLiveDatasetDependingOnCrashedSeedRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	f.seed(t, "run-1")
	f.receive(t, "run-1", false)
	f.swap(t, "run-1")
	f.seed(t, "run-crash")

	s := &Service{GZFS: client}
	scopeLocalDatasetsToPool(t, s, pool)
	ctx := context.Background()

	err := s.destroyLocalDatasetIncludingDependentsWithRetry(ctx, f.stage("run-crash"), 1, time.Millisecond, []string{f.target})
	if err == nil || !strings.Contains(err.Error(), "dataset_destroy_with_dependents_refused") {
		t.Fatalf("destroy -R through the live dataset must be refused, err=%v", err)
	}
	if !realZFSDatasetExists(t, f.target) {
		t.Fatal("refused destroy removed the live dataset")
	}

	if err := s.reclaimLocalReplicationLineage(ctx, []string{f.target}, lineageTestPolicy); err != nil {
		t.Fatalf("reclaim before policy delete: %v", err)
	}
	if err := s.cleanupLocalReplicationDatasetsByProvenance(ctx, lineageTestPolicy, []string{f.target}); err != nil {
		t.Fatalf("policy delete cleanup: %v", err)
	}
	for _, sibling := range []string{f.stage("run-crash"), f.previous("run-1")} {
		if realZFSDatasetExists(t, sibling) {
			t.Fatalf("policy delete left %s", sibling)
		}
	}
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
}

func TestIntegrationOwnerRemovesItsRetiredCopiesRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	f := newLineageFixture(t, pool, client, false)
	f.seed(t, "run-1")
	f.receive(t, "run-1", false)
	f.swap(t, "run-1")
	unproven := f.target + "_previous-unproven"
	zfstest.EnsureDataset(t, client, unproven)

	s := &Service{GZFS: client}
	scopeLocalDatasetsToPool(t, s, pool)
	ctx := context.Background()
	if !s.localSnapshotPinnedByLineage(ctx, f.target, "ha_a") {
		t.Fatal("the retired copy's origin should count as pinned by lineage")
	}
	if err := s.destroyLocalSnapshotBestEffort(ctx, f.target, "ha_a"); err == nil || !isLocalDatasetHasDependentClonesError(err) {
		t.Fatalf("expected a dependent clones error, got %v", err)
	}

	s.cleanupLocalRetiredReplicationLineage(ctx, lineageTestPolicy, []string{f.target})
	if realZFSDatasetExists(t, f.previous("run-1")) {
		t.Fatal("owner kept its proven retired copy")
	}
	if !realZFSDatasetExists(t, unproven) {
		t.Fatal("owner removed a sibling without provenance")
	}
	if s.localSnapshotPinnedByLineage(ctx, f.target, "ha_a") {
		t.Fatal("snapshot still pinned after the retired copy was removed")
	}
	requireLineageOwner(t, f.target, "ha_a", "ha_b")
}
