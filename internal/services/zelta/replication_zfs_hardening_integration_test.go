// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	"github.com/alchemillahq/sylve/internal/remoteexec"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
)

func runReplicationZFSScript(t *testing.T, script string) (string, error) {
	t.Helper()
	output, err := exec.Command("sh", "-c", script).CombinedOutput()
	return strings.TrimSpace(string(output)), err
}

func scopeLocalDatasetsToPool(t *testing.T, service *Service, pools ...string) {
	t.Helper()
	if service == nil || len(pools) == 0 {
		t.Fatal("scoped local dataset lister requires a service and at least one pool")
	}
	list := func(ctx context.Context, datasetTypes string) ([]string, error) {
		var datasets []string
		for _, pool := range pools {
			pool = strings.TrimSpace(pool)
			if pool == "" {
				return nil, fmt.Errorf("list disposable ZFS pool: pool name is required")
			}
			output, err := exec.CommandContext(
				ctx, "zfs", "list", "-H", "-o", "name", "-r", "-t", datasetTypes, pool,
			).CombinedOutput()
			if err != nil {
				return nil, fmt.Errorf("list disposable ZFS pool %s: %w: %s", pool, err, strings.TrimSpace(string(output)))
			}
			datasets = append(datasets, strings.Fields(string(output))...)
		}
		return datasets, nil
	}
	service.localFilesystemDatasetLister = func(ctx context.Context) ([]string, error) {
		return list(ctx, "filesystem")
	}
	service.localVolumeDatasetLister = func(ctx context.Context) ([]string, error) {
		return list(ctx, "volume")
	}
}

func realZFSDatasetExists(t *testing.T, dataset string) bool {
	t.Helper()
	return exec.Command("zfs", "list", "-H", "-o", "name", dataset).Run() == nil
}

func realZFSSnapshotExists(t *testing.T, dataset, snapshot string) bool {
	t.Helper()
	return exec.Command("zfs", "list", "-H", "-t", "snapshot", dataset+"@"+snapshot).Run() == nil
}

func zfsGetPropertyWithSource(t *testing.T, dataset, property string) string {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value,source", property, dataset).CombinedOutput()
	if err != nil {
		t.Fatalf("zfs get %s %s: %v\n%s", property, dataset, err, output)
	}
	return strings.Join(strings.Fields(string(output)), " ")
}

func setRealZFSProperties(t *testing.T, dataset string, properties map[string]string) {
	t.Helper()
	for property, value := range properties {
		output, err := exec.Command("zfs", "set", property+"="+value, dataset).CombinedOutput()
		if err != nil {
			t.Fatalf("zfs set %s=%s %s: %v\n%s", property, value, dataset, err, string(output))
		}
	}
}

func setRealZFSReadonly(t *testing.T, dataset string) {
	t.Helper()
	output, err := exec.Command("zfs", "list", "-H", "-o", "name", "-r", "-t", "filesystem,volume", dataset).CombinedOutput()
	if err != nil {
		t.Fatalf("zfs list readonly subtree %s: %v\n%s", dataset, err, string(output))
	}
	for _, child := range strings.Fields(string(output)) {
		if setOutput, setErr := exec.Command("zfs", "set", "readonly=on", child).CombinedOutput(); setErr != nil {
			t.Fatalf("zfs set readonly=on %s: %v\n%s", child, setErr, string(setOutput))
		}
	}
}

func TestIntegrationCleanTargetFirstReplicationRealZFSOverSSH(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	hostKey := requireLocalhostSSHHostKey(t, "root@127.0.0.1", "")

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	source := pool + "/source/guest"
	zfstest.EnsureDataset(t, client, source+"/child")
	zfstest.EnsureVolume(t, client, source+"/disk", 8)
	localSnapshot := "manual_before_ha"
	if output, err := exec.Command("zfs", "snapshot", "-r", source+"@"+localSnapshot).CombinedOutput(); err != nil {
		t.Fatalf("create source-local snapshot: %v\n%s", err, output)
	}

	targetRoot := pool + "/replicas"
	targetDataset := targetRoot + "/guest"
	target := &clusterModels.BackupTarget{
		SSHHostKey: hostKey,
		SSHHost:    "root@127.0.0.1",
		SSHPort:    22,
		BackupRoot: targetRoot,
	}
	service := &Service{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if output, err := service.runTargetSSH(ctx, target, "zfs", "version"); err != nil {
		t.Fatalf("production target SSH invocation failed after localhost preflight: %v (%s)", err, output)
	}
	if realZFSDatasetExists(t, targetRoot) {
		t.Fatalf("test target must begin completely absent: %s", targetRoot)
	}
	if exists, output, err := service.remoteDatasetExists(ctx, target, targetRoot); err != nil || exists {
		t.Fatalf("real missing-dataset lookup must report absent: exists=%v err=%v output=%q", exists, err, output)
	}

	snapshot := "ha_first_sync"
	if err := service.CreateReplicationSnapshotGroup(ctx, []string{source}, snapshot); err != nil {
		t.Fatalf("create first-sync snapshot: %v", err)
	}
	manifest, err := service.GetReplicationSnapshotManifest(ctx, []string{source}, snapshot)
	if err != nil || len(manifest) != 1 {
		t.Fatalf("resolve first-sync manifest: entries=%d err=%v", len(manifest), err)
	}
	opts := ReplicationZFSTransferOptions{
		PolicyID:               7,
		RunID:                  "first-sync",
		OwnerEpoch:             1,
		SnapshotName:           snapshot,
		SnapshotGUID:           manifest[0].SnapshotGUID,
		SnapshotAlreadyCreated: true,
		GenerationName:         "first-sync",
	}

	ready, err := service.replicationDatasetGenerationReady(ctx, target, source, "guest", opts)
	if err != nil {
		t.Fatalf("clean target readiness probe must report absence, not an error: %v", err)
	}
	if ready {
		t.Fatal("a completely absent target cannot already be ready")
	}

	staged, output, err := service.ReplicationZFSSendStaged(ctx, target, source, "guest", opts, nil)
	if err != nil {
		readonlyState, _ := exec.Command("zfs", "get", "-H", "-o", "name,value,source", "-r", "-t", "filesystem,volume", "readonly", staged.StagingDataset).CombinedOutput()
		t.Fatalf("first staged replication failed: %v\n%s\nreadonly state:\n%s", err, output, readonlyState)
	}
	if !realZFSDatasetExists(t, targetRoot) {
		t.Fatal("first sync did not create the missing target parent")
	}
	if realZFSDatasetExists(t, targetDataset) {
		t.Fatal("canonical target appeared before promotion")
	}
	for _, dataset := range []string{staged.StagingDataset, staged.StagingDataset + "/child", staged.StagingDataset + "/disk"} {
		if !realZFSDatasetExists(t, dataset) {
			t.Fatalf("staged recursive dataset missing: %s", dataset)
		}
		if !realZFSSnapshotExists(t, dataset, localSnapshot) {
			t.Fatalf("recursive send did not carry source-local snapshot into staging: %s@%s", dataset, localSnapshot)
		}
	}

	if err := service.PromoteStagedReplicationDataset(ctx, target, source, "guest", opts); err != nil {
		t.Fatalf("promote first replication generation: %v", err)
	}
	if realZFSDatasetExists(t, staged.StagingDataset) {
		t.Fatalf("staging dataset remains after promotion: %s", staged.StagingDataset)
	}
	for _, dataset := range []string{targetDataset, targetDataset + "/child", targetDataset + "/disk"} {
		if !realZFSDatasetExists(t, dataset) {
			t.Fatalf("promoted recursive dataset missing: %s", dataset)
		}
		if realZFSSnapshotExists(t, dataset, localSnapshot) {
			t.Fatalf("source-local snapshot survived standby promotion: %s@%s", dataset, localSnapshot)
		}
		if !realZFSSnapshotExists(t, dataset, snapshot) {
			t.Fatalf("HA snapshot was removed during standby pruning: %s@%s", dataset, snapshot)
		}
	}
	for _, dataset := range []string{source, source + "/child", source + "/disk"} {
		if !realZFSSnapshotExists(t, dataset, localSnapshot) {
			t.Fatalf("standby pruning touched source-local snapshot: %s@%s", dataset, localSnapshot)
		}
	}

	readonlyOutput, err := exec.Command(
		"zfs", "get", "-H", "-o", "value", "-r", "-t", "filesystem,volume", "readonly", targetDataset,
	).CombinedOutput()
	if err != nil {
		t.Fatalf("read promoted readonly state: %v\n%s", err, readonlyOutput)
	}
	for _, value := range strings.Fields(string(readonlyOutput)) {
		if value != "on" {
			t.Fatalf("promoted target is not recursively readonly: %q", string(readonlyOutput))
		}
	}

	expected := replicationProvenanceProperties(opts, source, targetDataset, replicationStateReady)
	for property, want := range expected {
		if got := zfsGetProperty(t, targetDataset, property); got != want {
			t.Fatalf("promoted provenance %s=%q, want %q", property, got, want)
		}
	}
	ready, err = service.replicationDatasetGenerationReady(ctx, target, source, "guest", opts)
	if err != nil || !ready {
		t.Fatalf("promoted first generation not ready: ready=%v err=%v", ready, err)
	}
}

func TestIntegrationReplicationSourceSnapshotClonePreflightRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	source := pool + "/source"
	clone := source + "/manual-clone"
	zfstest.EnsureDataset(t, client, source)
	if output, err := exec.Command("zfs", "snapshot", source+"@manual").CombinedOutput(); err != nil {
		t.Fatalf("create source snapshot: %v\n%s", err, output)
	}
	if output, err := exec.Command("zfs", "clone", source+"@manual", clone).CombinedOutput(); err != nil {
		t.Fatalf("create in-tree dependent clone: %v\n%s", err, output)
	}

	err := (&Service{}).preflightReplicationSourceSnapshotClones(context.Background(), source)
	if err == nil {
		t.Fatal("dependent clone did not block full replication preflight")
	}
	for _, expected := range []string{
		"replication_source_snapshot_clone_dependency",
		"snapshot=" + source + "@manual",
		"clone=" + clone,
	} {
		if !strings.Contains(err.Error(), expected) {
			t.Fatalf("preflight error %q does not contain %q", err, expected)
		}
	}
}

func TestIntegrationCleanupReplicationSourceSnapshotGroupRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	first := pool + "/source/first"
	second := pool + "/source/second"
	zfstest.EnsureDataset(t, client, first+"/child")
	zfstest.EnsureVolume(t, client, first+"/disk", 8)
	zfstest.EnsureDataset(t, client, second+"/child")
	service := &Service{}
	keepSnapshot := "ha_keep_cleanup"
	failedSnapshot := "ha_failed_cleanup"
	for _, snapshot := range []string{keepSnapshot, failedSnapshot} {
		if err := service.CreateReplicationSnapshotGroup(context.Background(), []string{first, second}, snapshot); err != nil {
			t.Fatalf("create %s snapshot group: %v", snapshot, err)
		}
	}
	if output, err := exec.Command("zfs", "snapshot", "-r", first+"@user_keep").CombinedOutput(); err != nil {
		t.Fatalf("create unrelated user snapshot: %v\n%s", err, output)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := service.cleanupReplicationSourceSnapshotGroup(canceledCtx, []string{first, second}, failedSnapshot); err != nil {
		t.Fatalf("cleanup exact failed snapshot group after cancellation: %v", err)
	}
	for _, dataset := range []string{first, first + "/child", first + "/disk", second, second + "/child"} {
		if realZFSSnapshotExists(t, dataset, failedSnapshot) {
			t.Fatalf("failed generation snapshot remains: %s@%s", dataset, failedSnapshot)
		}
		if !realZFSSnapshotExists(t, dataset, keepSnapshot) {
			t.Fatalf("unrelated HA snapshot was removed: %s@%s", dataset, keepSnapshot)
		}
		if !realZFSDatasetExists(t, dataset) {
			t.Fatalf("source dataset was removed during snapshot cleanup: %s", dataset)
		}
	}
	for _, dataset := range []string{first, first + "/child", first + "/disk"} {
		if !realZFSSnapshotExists(t, dataset, "user_keep") {
			t.Fatalf("unrelated user snapshot was removed: %s@user_keep", dataset)
		}
	}
	if err := service.cleanupReplicationSourceSnapshotGroup(context.Background(), []string{first, second}, failedSnapshot); err != nil {
		t.Fatalf("source snapshot cleanup must be idempotent: %v", err)
	}
}

func TestIntegrationCleanupPolicyOwnedReplicationSnapshotsRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	firstRoot := pool + "/sylve/virtual-machines/812"
	secondRoot := pool + "/secondary/sylve/virtual-machines/812"
	for _, root := range []string{firstRoot, secondRoot} {
		zfstest.EnsureDataset(t, client, root+"/child")
		zfstest.EnsureVolume(t, client, root+"/disk", 8)
	}

	ownedNormal := "ha_replication-812-run-a"
	ownedCatchup := "ha_catchup-812-run-b"
	unrelated := []string{
		"ha_replication-8120-prefix-collision",
		"ha_replication-999-other-policy",
		"ha_0123456789abcdef0123456789abcdef",
		"ha_manual",
		"bk_job-812",
		"sylve-migrate-812",
		"manual_keep",
	}
	for _, root := range []string{firstRoot, secondRoot} {
		for _, snapshot := range append([]string{ownedNormal, ownedCatchup}, unrelated...) {
			if output, err := exec.Command("zfs", "snapshot", "-r", root+"@"+snapshot).CombinedOutput(); err != nil {
				t.Fatalf("create %s@%s: %v\n%s", root, snapshot, err, output)
			}
		}
	}

	service := &Service{}
	if err := service.cleanupLocalReplicationPolicySnapshots(
		context.Background(),
		812,
		4,
		"node-owner",
		[]string{secondRoot, firstRoot, firstRoot},
	); err != nil {
		t.Fatalf("cleanup exact policy snapshots: %v", err)
	}

	for _, root := range []string{firstRoot, secondRoot} {
		for _, dataset := range []string{root, root + "/child", root + "/disk"} {
			if !realZFSDatasetExists(t, dataset) {
				t.Fatalf("snapshot cleanup removed dataset: %s", dataset)
			}
			for _, snapshot := range []string{ownedNormal, ownedCatchup} {
				if realZFSSnapshotExists(t, dataset, snapshot) {
					t.Fatalf("owned snapshot remains: %s@%s", dataset, snapshot)
				}
			}
			for _, snapshot := range unrelated {
				if !realZFSSnapshotExists(t, dataset, snapshot) {
					t.Fatalf("unrelated snapshot was removed: %s@%s", dataset, snapshot)
				}
			}
		}
	}

	if err := service.cleanupLocalReplicationPolicySnapshots(
		context.Background(),
		812,
		4,
		"node-owner",
		[]string{firstRoot, secondRoot, pool + "/missing/sylve/virtual-machines/812"},
	); err != nil {
		t.Fatalf("missing roots and snapshots must be idempotent on retry: %v", err)
	}
}

func TestIntegrationCleanupPolicyOwnedReplicationSnapshotCloneFailsClosedRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	root := pool + "/sylve/virtual-machines/814"
	clone := pool + "/dependent-clone"
	snapshot := "ha_replication-814-cloned"
	zfstest.EnsureDataset(t, client, root+"/child")
	if output, err := exec.Command("zfs", "snapshot", "-r", root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("create policy snapshot: %v\n%s", err, output)
	}
	if output, err := exec.Command("zfs", "clone", root+"@"+snapshot, clone).CombinedOutput(); err != nil {
		t.Fatalf("create dependent clone: %v\n%s", err, output)
	}

	service := &Service{}
	err := service.cleanupLocalReplicationPolicySnapshots(
		context.Background(), 814, 2, "node-owner", []string{root},
	)
	if err == nil {
		t.Fatal("clone dependency did not block policy snapshot cleanup")
	}
	if !realZFSDatasetExists(t, root) || !realZFSDatasetExists(t, root+"/child") ||
		!realZFSDatasetExists(t, clone) || !realZFSSnapshotExists(t, root, snapshot) {
		t.Fatalf("failed cleanup changed protected topology: root=%v child=%v clone=%v snapshot=%v",
			realZFSDatasetExists(t, root),
			realZFSDatasetExists(t, root+"/child"),
			realZFSDatasetExists(t, clone),
			realZFSSnapshotExists(t, root, snapshot),
		)
	}
	if output, err := exec.Command("zfs", "destroy", clone).CombinedOutput(); err != nil {
		t.Fatalf("destroy dependent clone: %v\n%s", err, output)
	}
	if err := service.cleanupLocalReplicationPolicySnapshots(
		context.Background(), 814, 2, "node-owner", []string{root},
	); err != nil {
		t.Fatalf("cleanup after clone removal: %v", err)
	}
	if realZFSSnapshotExists(t, root, snapshot) || !realZFSDatasetExists(t, root) {
		t.Fatalf("retry cleanup result snapshot=%v root=%v",
			realZFSSnapshotExists(t, root, snapshot), realZFSDatasetExists(t, root))
	}
}

type crashRestartJail struct {
	jailServiceInterfaces.JailServiceInterface
	t       *testing.T
	root    string
	started []string
}

func (*crashRestartJail) IsJailRunning(uint) (bool, error) { return false, nil }

func (j *crashRestartJail) JailAction(_ int, action string) error {
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", "readonly", j.root).Output()
	if err != nil {
		j.t.Fatalf("read readonly: %v", err)
	}
	j.started = append(j.started, action+" readonly="+strings.TrimSpace(string(output)))
	return nil
}

func TestIntegrationCrashRecoveryUnfencesBeforeRestartRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	installZeltaCounterCache(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	const guestID = 817
	root := fmt.Sprintf("%s/sylve/jails/%d", pool, guestID)
	zfstest.EnsureDataset(t, client, root)
	setRealZFSProperties(t, root, map[string]string{"readonly": "on"})

	database := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{}, &jailModels.Jail{},
	)
	if err := database.Create(&jailModels.Jail{CTID: guestID, Name: "crashed"}).Error; err != nil {
		t.Fatal(err)
	}
	policy := clusterModels.ReplicationPolicy{
		ID: guestID, Name: "crash-restart", GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: guestID,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 1, Enabled: true, CrashRecovery: true,
		ProtectionState: clusterModels.ReplicationProtectionStateArmed,
	}
	if err := database.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	lease := clusterModels.ReplicationLease{
		PolicyID: guestID, GuestType: policy.GuestType, GuestID: guestID,
		OwnerNodeID: "node-a", OwnerEpoch: 1, Version: 2, ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	if err := database.Create(&lease).Error; err != nil {
		t.Fatal(err)
	}

	jail := &crashRestartJail{t: t, root: root}
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "node-a")
	service.GZFS = client
	service.Jail = jail
	scopeLocalDatasetsToPool(t, service, pool)
	grantTestReplicationAuthority(t, service, lease)

	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(jail.started) != 1 || jail.started[0] != "start readonly=off" {
		t.Fatalf("restarts %v, want one start into a writable dataset", jail.started)
	}
}

func TestIntegrationReplicationPolicyDeleteHeldSnapshotKeepsDeletingRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	guestID := uint(813)
	root := fmt.Sprintf("%s/sylve/virtual-machines/%d", pool, guestID)
	child := root + "/disk"
	lineage := fmt.Sprintf("%s/sylve/virtual-machines/%d_gen-stale", pool, guestID)
	snapshot := "ha_replication-813-held"
	zfstest.EnsureDataset(t, client, root)
	zfstest.EnsureVolume(t, client, child, 8)
	zfstest.EnsureDataset(t, client, lineage)
	setRealZFSProperties(t, lineage, map[string]string{
		replicationPropertyPolicyID: strconv.FormatUint(uint64(guestID), 10),
		replicationPropertyRole:     replicationRoleStandby,
	})
	if output, err := exec.Command("zfs", "snapshot", "-r", root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("create held policy snapshot: %v\n%s", err, output)
	}
	const holdTag = "sylve-phase-1c-test"
	if output, err := exec.Command("zfs", "hold", holdTag, root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("hold policy snapshot: %v\n%s", err, output)
	}
	t.Cleanup(func() {
		_ = exec.Command("zfs", "release", holdTag, root+"@"+snapshot).Run()
	})

	database := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationEvent{},
		&clusterModels.ClusterNode{},
		&vmModels.VM{},
	)
	clusterSvc := clusterService.NewClusterService(database, nil, nil).(*clusterService.Service)
	localNodeID := strings.TrimSpace(clusterSvc.LocalNodeID())
	if localNodeID == "" {
		t.Fatal("local node identity unavailable")
	}
	policy := clusterModels.ReplicationPolicy{
		ID: guestID, Name: "held-snapshot-delete", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: guestID, SourceNodeID: localNodeID, ActiveNodeID: localNodeID, OwnerEpoch: 3,
		ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
		TransitionState: clusterModels.ReplicationTransitionStateNone,
	}
	if err := database.Create(&policy).Error; err != nil {
		t.Fatalf("seed policy: %v", err)
	}
	if err := database.Create(&vmModels.VM{RID: guestID, Name: "still-present"}).Error; err != nil {
		t.Fatalf("seed VM metadata: %v", err)
	}
	otherPolicyID := guestID + 1
	if err := database.Create(&[]clusterModels.ReplicationEvent{
		{PolicyID: &policy.ID, EventType: "replication", Status: "success", StartedAt: time.Now().UTC()},
		{PolicyID: &otherPolicyID, EventType: "replication", Status: "success", StartedAt: time.Now().UTC()},
	}).Error; err != nil {
		t.Fatalf("seed events: %v", err)
	}
	policyEvents := func(policyID uint) int64 {
		var count int64
		if err := database.Model(&clusterModels.ReplicationEvent{}).Where("policy_id = ?", policyID).Count(&count).Error; err != nil {
			t.Fatalf("count events: %v", err)
		}
		return count
	}

	service := newTestZeltaService(database)
	service.Cluster = clusterSvc
	service.GZFS = client
	scopeLocalDatasetsToPool(t, service, pool)
	err := service.CleanupReplicationPolicyDeleteLocalBestEffort(context.Background(), policy.ID, policy.OwnerEpoch)
	if err == nil || !strings.Contains(err.Error(), "cleanup_policy_snapshots_failed") {
		t.Fatalf("held snapshot cleanup error=%v", err)
	}
	if !realZFSDatasetExists(t, root) || !realZFSDatasetExists(t, child) ||
		!realZFSSnapshotExists(t, root, snapshot) {
		t.Fatalf("held cleanup changed active guest: root=%v child=%v snapshot=%v",
			realZFSDatasetExists(t, root),
			realZFSDatasetExists(t, child),
			realZFSSnapshotExists(t, root, snapshot),
		)
	}
	if realZFSDatasetExists(t, lineage) {
		t.Fatalf("proven standby lineage cleanup stopped after snapshot failure: %s", lineage)
	}
	var retainedPolicy clusterModels.ReplicationPolicy
	if err := database.First(&retainedPolicy, policy.ID).Error; err != nil ||
		retainedPolicy.ProtectionState != clusterModels.ReplicationProtectionStateDeleting {
		t.Fatalf("held cleanup policy=%+v err=%v", retainedPolicy, err)
	}
	var retainedVM vmModels.VM
	if err := database.First(&retainedVM, "rid = ?", guestID).Error; err != nil || retainedVM.Name != "still-present" {
		t.Fatalf("held cleanup VM metadata=%+v err=%v", retainedVM, err)
	}
	if policyEvents(policy.ID) != 1 {
		t.Fatal("a failed cleanup removed the policy's events")
	}

	if output, err := exec.Command("zfs", "release", holdTag, root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("release policy snapshot hold: %v\n%s", err, output)
	}
	if err := service.CleanupReplicationPolicyDeleteLocalBestEffort(
		context.Background(), policy.ID, policy.OwnerEpoch,
	); err != nil {
		t.Fatalf("cleanup after hold release: %v", err)
	}
	if realZFSSnapshotExists(t, root, snapshot) || realZFSSnapshotExists(t, child, snapshot) ||
		!realZFSDatasetExists(t, root) ||
		!realZFSDatasetExists(t, child) {
		t.Fatalf("retry cleanup result root=%v child=%v root_snapshot=%v child_snapshot=%v",
			realZFSDatasetExists(t, root),
			realZFSDatasetExists(t, child),
			realZFSSnapshotExists(t, root, snapshot),
			realZFSSnapshotExists(t, child, snapshot),
		)
	}
	if err := database.First(&retainedPolicy, policy.ID).Error; err != nil ||
		retainedPolicy.ProtectionState != clusterModels.ReplicationProtectionStateDeleting {
		t.Fatalf("retry cleanup policy=%+v err=%v", retainedPolicy, err)
	}
	if err := database.First(&retainedVM, "rid = ?", guestID).Error; err != nil || retainedVM.Name != "still-present" {
		t.Fatalf("retry cleanup VM metadata=%+v err=%v", retainedVM, err)
	}
	if policyEvents(policy.ID) != 0 || policyEvents(otherPolicyID) != 1 {
		t.Fatalf("events after cleanup: policy=%d other=%d, want 0 and 1", policyEvents(policy.ID), policyEvents(otherPolicyID))
	}
}

func TestIntegrationPolicyGenerationCancellationDuringSSHPreflightCleansSourceSnapshotRealZFS(t *testing.T) {
	testPolicyGenerationCancellationCleansSourceSnapshotRealZFS(t, false)
}

func TestIntegrationPolicyGenerationCancellationBeforeFirstProbeCleansSourceSnapshotRealZFS(t *testing.T) {
	testPolicyGenerationCancellationCleansSourceSnapshotRealZFS(t, true)
}

func testPolicyGenerationCancellationCleansSourceSnapshotRealZFS(t *testing.T, bypassSSHPreflight bool) {
	t.Helper()
	zfstest.SkipIfUnavailable(t)
	resetZeltaTestGlobals(t)
	step := "SSH preflight"
	if bypassSSHPreflight {
		step = "first readiness probe"
		ssh, err := exec.LookPath("ssh")
		if err != nil {
			t.Fatal(err)
		}
		preflight, err := remoteexec.NewCommand("zfs", "version")
		if err != nil {
			t.Fatal(err)
		}
		preflightArgument, err := preflight.SSHArgument()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("ZELTA_TEST_SSH_PREFLIGHT_COMMAND", preflightArgument)
		dir := t.TempDir()
		// Let the connectivity preflight succeed, then use real SSH against
		// the cancellation listener for the first dataset readiness probe.
		script := "#!/bin/sh\nfor arg do command=\"$arg\"; done\n" +
			"if [ \"$command\" = \"$ZELTA_TEST_SSH_PREFLIGHT_COMMAND\" ]; then exit 0; fi\n" +
			fmt.Sprintf("exec %q \"$@\"\n", ssh)
		if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	guestID := uint(731)
	source := fmt.Sprintf("%s/sylve/jails/%d", pool, guestID)
	zfstest.EnsureDataset(t, client, source+"/root")
	zfstest.EnsureVolume(t, client, source+"/disk", 8)
	sourceMountpoint := zfsGetProperty(t, source, "mountpoint")
	metadataDir := filepath.Join(sourceMountpoint, ".sylve")
	if err := os.MkdirAll(metadataDir, 0755); err != nil {
		t.Fatalf("create jail metadata directory: %v", err)
	}
	metadata, err := json.Marshal(jailModels.Jail{CTID: guestID})
	if err != nil {
		t.Fatalf("marshal jail metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(metadataDir, "jail.json"), metadata, 0644); err != nil {
		t.Fatalf("write jail metadata: %v", err)
	}

	db := testutil.NewSQLiteTestDB(t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{},
		&clusterModels.ClusterSSHIdentity{},
		&clusterModels.ClusterNode{},
		&clusterModels.Cluster{},
		&jailModels.Jail{},
		&jailModels.Network{},
	)
	if err := db.Create(&jailModels.Jail{CTID: guestID, Name: "replication-cancellation"}).Error; err != nil {
		t.Fatalf("seed replicated jail: %v", err)
	}
	clusterSvc := clusterService.NewClusterService(db, nil, nil).(*clusterService.Service)
	localNodeID := strings.TrimSpace(clusterSvc.LocalNodeID())
	if localNodeID == "" {
		t.Fatal("local node identity unavailable")
	}
	policy := &clusterModels.ReplicationPolicy{
		ID:              731,
		Name:            "cancel-during-" + step,
		GuestType:       clusterModels.ReplicationGuestTypeJail,
		GuestID:         guestID,
		SourceNodeID:    localNodeID,
		ActiveNodeID:    localNodeID,
		OwnerEpoch:      1,
		SourceMode:      clusterModels.ReplicationSourceModeFollowActive,
		FailbackMode:    clusterModels.ReplicationFailbackManual,
		FailoverMode:    clusterModels.ReplicationFailoverManual,
		CronExpr:        "*/5 * * * *",
		Enabled:         true,
		ProtectionState: clusterModels.ReplicationProtectionStateInitializing,
		TransitionState: clusterModels.ReplicationTransitionStateNone,
		Targets: []clusterModels.ReplicationPolicyTarget{
			{NodeID: "target-node", Weight: 100},
		},
	}
	if err := seedReplicationPolicy(db, policy, policy.Targets); err != nil {
		t.Fatalf("seed replication policy: %v", err)
	}
	lease := clusterModels.ReplicationLease{
		PolicyID:    policy.ID,
		GuestType:   policy.GuestType,
		GuestID:     policy.GuestID,
		OwnerNodeID: localNodeID,
		OwnerEpoch:  policy.OwnerEpoch,
		ExpiresAt:   time.Now().UTC().Add(time.Hour),
		Version:     1,
	}
	if err := db.Create(&lease).Error; err != nil {
		t.Fatalf("seed replication lease: %v", err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for %s: %v", step, err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	if err := db.Create(&clusterModels.ClusterSSHIdentity{
		NodeUUID:  "target-node",
		SSHUser:   "root",
		SSHHost:   "127.0.0.1",
		SSHPort:   port,
		PublicKey: testutil.SSHHostKey(t),
	}).Error; err != nil {
		t.Fatalf("seed target SSH identity: %v", err)
	}
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())

	service := NewService(db, nil, clusterSvc, nil, nil, nil, client)
	scopeLocalDatasetsToPool(t, service, pool)
	if err := service.validateLocalReplicationPolicyLease(policy); err == nil ||
		!strings.Contains(err.Error(), "replication_lease_expired") {
		t.Fatalf("a lease without a token must not grant authority: %v", err)
	}
	grantTestReplicationAuthority(t, service, lease)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	probeAccepted := make(chan struct{})
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr == nil {
			cancel()
			_ = connection.Close()
		}
		close(probeAccepted)
	}()

	generationID := "cancel_before_first_probe"
	result, err := service.replicatePolicyGenerationToTarget(
		ctx,
		policy,
		"target-node",
		policy.OwnerEpoch,
		"",
		generationID,
		0,
		replicationTargetNetworkCheck{},
	)
	if err == nil {
		t.Fatalf("expected cancellation during %s to fail the generation", step)
	}
	select {
	case <-probeAccepted:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s: %v", step, err)
	}
	if ctx.Err() == nil {
		t.Fatal("test did not cancel the replication context")
	}
	if errors.Is(err, errReplicationGenerationCommitUncertain) {
		t.Fatalf("unmutated first target was incorrectly rolled back and labeled commit-uncertain: %v", err)
	}
	wantError := "ssh_connection_failed"
	if bypassSSHPreflight {
		wantError = "verify_replication_dataset_generation_" + source + "_failed"
	}
	if !strings.Contains(err.Error(), wantError) {
		t.Fatalf("generation did not fail during %s: %v", step, err)
	}

	snapshot, err := replicationGenerationSnapshotName(policy.ID, generationID)
	if err != nil {
		t.Fatal(err)
	}
	if result.GenerationID != generationID || result.SnapshotName != snapshot || result.RequiredDatasetCount != 1 {
		t.Fatalf("snapshot manifest was not established before cancellation: %#v", result)
	}
	for _, dataset := range []string{source, source + "/root", source + "/disk"} {
		if realZFSSnapshotExists(t, dataset, snapshot) {
			t.Fatalf("certain failed generation leaked source snapshot: %s@%s", dataset, snapshot)
		}
		if !realZFSDatasetExists(t, dataset) {
			t.Fatalf("source dataset was removed during failed-generation cleanup: %s", dataset)
		}
	}
}

func TestIntegrationAbortAndDestroyProvenStagingRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	expected := map[string]string{
		replicationPropertyPolicyID:   "7",
		replicationPropertyRunID:      "run-7",
		replicationPropertyOwnerEpoch: "3",
	}
	proven := pool + "/replication/guest_gen-proven"
	zfstest.EnsureDataset(t, client, proven)
	setRealZFSProperties(t, proven, expected)

	if output, err := runReplicationZFSScript(t, buildAbortAndDestroyProvenStagingScript(proven, expected)); err != nil {
		t.Fatalf("proven staging cleanup failed: %v\n%s", err, output)
	}
	if realZFSDatasetExists(t, proven) {
		t.Fatalf("proven staging dataset still exists: %s", proven)
	}

	foreign := pool + "/replication/guest_gen-foreign"
	zfstest.EnsureDataset(t, client, foreign)
	setRealZFSProperties(t, foreign, map[string]string{
		replicationPropertyPolicyID:   "7",
		replicationPropertyRunID:      "another-run",
		replicationPropertyOwnerEpoch: "3",
	})
	output, err := runReplicationZFSScript(t, buildAbortAndDestroyProvenStagingScript(foreign, expected))
	if err == nil || !strings.Contains(output, "replication_provenance_mismatch_before_abort") {
		t.Fatalf("foreign staging cleanup did not fail closed: err=%v output=%q", err, output)
	}
	if !realZFSDatasetExists(t, foreign) {
		t.Fatalf("foreign staging dataset was destroyed: %s", foreign)
	}
}

func TestIntegrationCleanupStaleReplicationStagingRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	target := pool + "/replication/guest"
	zfstest.EnsureDataset(t, client, target)
	base := map[string]string{
		replicationPropertyPolicyID:   "7",
		replicationPropertyTarget:     target,
		replicationPropertyRole:       replicationRoleStandby,
		replicationPropertyOwnerEpoch: "3",
		replicationPropertyState:      replicationStateReceiving,
	}

	stale := target + "_gen-stale"
	zfstest.EnsureDataset(t, client, stale)
	staleProperties := copyReplicationProperties(base)
	staleProperties[replicationPropertyRunID] = "run-stale"
	setRealZFSProperties(t, stale, staleProperties)

	kept := target + "_gen-current"
	zfstest.EnsureDataset(t, client, kept)
	keptProperties := copyReplicationProperties(base)
	keptProperties[replicationPropertyRunID] = "run-current"
	setRealZFSProperties(t, kept, keptProperties)

	foreign := target + "_gen-foreign"
	zfstest.EnsureDataset(t, client, foreign)
	foreignProperties := copyReplicationProperties(base)
	foreignProperties[replicationPropertyPolicyID] = "999"
	foreignProperties[replicationPropertyRunID] = "run-foreign"
	setRealZFSProperties(t, foreign, foreignProperties)

	script := buildCleanupStaleReplicationStagingScript(target, 7, 3, "run-current")
	if output, err := runReplicationZFSScript(t, script); err != nil {
		t.Fatalf("stale staging sweep failed: %v\n%s", err, output)
	}
	if realZFSDatasetExists(t, stale) {
		t.Fatalf("proven stale staging generation still exists: %s", stale)
	}
	if !realZFSDatasetExists(t, kept) {
		t.Fatalf("current staging generation was destroyed: %s", kept)
	}
	if !realZFSDatasetExists(t, foreign) {
		t.Fatalf("foreign staging generation was destroyed: %s", foreign)
	}
}

func TestIntegrationPromoteAndRollbackStagedReplicationRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	target := pool + "/replication/guest"
	stage := target + "_gen-run-next"
	previous := target + "_previous-run-next"
	blocker := pool + "/snapshot-clone-blocker"
	zfstest.EnsureDataset(t, client, target+"/old-child")
	zfstest.EnsureDataset(t, client, stage+"/new-child")
	for _, snapshot := range []string{"manual_stage", "ha_next"} {
		if output, err := exec.Command("zfs", "snapshot", "-r", stage+"@"+snapshot).CombinedOutput(); err != nil {
			t.Fatalf("create staged %s snapshot: %v\n%s", snapshot, err, output)
		}
	}
	if output, err := exec.Command("zfs", "clone", stage+"@manual_stage", blocker).CombinedOutput(); err != nil {
		t.Fatalf("create dependent clone: %v\n%s", err, output)
	}
	setRealZFSProperties(t, target, map[string]string{
		replicationPropertyPolicyID: "7",
		replicationPropertyRole:     replicationRoleStandby,
	})
	setRealZFSReadonly(t, target)

	opts := ReplicationZFSTransferOptions{
		PolicyID:     7,
		RunID:        "run-next",
		OwnerEpoch:   4,
		SnapshotName: "ha_next",
		SnapshotGUID: "12345",
	}
	expectedStage := replicationProvenanceProperties(opts, pool+"/source", target, replicationStateStaged)
	setRealZFSProperties(t, stage, expectedStage)
	setRealZFSReadonly(t, stage)

	promote := buildPromoteStagedReplicationScript(stage, target, previous, expectedStage, "7")
	output, err := runReplicationZFSScript(t, promote)
	if err == nil || !strings.Contains(output, "replication_staging_snapshot_destroy_failed") {
		t.Fatalf("dependent user snapshot did not fail promotion closed: err=%v\n%s", err, output)
	}
	if !realZFSDatasetExists(t, stage) || !realZFSDatasetExists(t, target) || realZFSDatasetExists(t, previous) {
		t.Fatalf("failed pruning changed promotion topology: stage=%v target=%v previous=%v",
			realZFSDatasetExists(t, stage), realZFSDatasetExists(t, target), realZFSDatasetExists(t, previous))
	}
	if !realZFSDatasetExists(t, blocker) {
		t.Fatal("exact snapshot pruning destroyed a dependent clone")
	}
	if destroyOutput, destroyErr := exec.Command("zfs", "destroy", blocker).CombinedOutput(); destroyErr != nil {
		t.Fatalf("destroy dependent clone: %v\n%s", destroyErr, destroyOutput)
	}
	if output, err := runReplicationZFSScript(t, promote); err != nil {
		t.Fatalf("real ZFS promotion failed: %v\n%s", err, output)
	}
	if realZFSDatasetExists(t, stage) || !realZFSDatasetExists(t, target) || !realZFSDatasetExists(t, previous) {
		t.Fatalf("unexpected post-promotion topology: stage=%v target=%v previous=%v",
			realZFSDatasetExists(t, stage), realZFSDatasetExists(t, target), realZFSDatasetExists(t, previous))
	}
	if got := zfsGetProperty(t, target, replicationPropertyState); got != replicationStateReady {
		t.Fatalf("promoted generation state=%q, want %q", got, replicationStateReady)
	}
	for _, dataset := range []string{target, target + "/new-child"} {
		if realZFSSnapshotExists(t, dataset, "manual_stage") {
			t.Fatalf("non-HA staged snapshot survived promotion: %s@manual_stage", dataset)
		}
		if !realZFSSnapshotExists(t, dataset, "ha_next") {
			t.Fatalf("HA staged snapshot was pruned: %s@ha_next", dataset)
		}
	}

	expectedCurrent := copyReplicationProperties(expectedStage)
	expectedCurrent[replicationPropertyState] = replicationStateReady
	rollback := buildRollbackPromotedReplicationScript(stage, target, previous, expectedCurrent, "7")
	if output, err := runReplicationZFSScript(t, rollback); err != nil {
		t.Fatalf("real ZFS rollback failed: %v\n%s", err, output)
	}
	if !realZFSDatasetExists(t, stage) || !realZFSDatasetExists(t, target) || realZFSDatasetExists(t, previous) {
		t.Fatalf("unexpected post-rollback topology: stage=%v target=%v previous=%v",
			realZFSDatasetExists(t, stage), realZFSDatasetExists(t, target), realZFSDatasetExists(t, previous))
	}
	if !realZFSDatasetExists(t, target+"/old-child") {
		t.Fatal("rollback did not restore the previous generation")
	}
	if !realZFSDatasetExists(t, stage+"/new-child") {
		t.Fatal("rollback did not retain the rejected generation for recovery")
	}
}

func TestIntegrationColdStartDatabaseFailureFencesCanonicalGuestsRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()

	vmRoot := pool + "/sylve/virtual-machines/701"
	jailRoot := pool + "/sylve/jails/702"
	unrelated := pool + "/ordinary-data"
	backupLike := pool + "/backups/sylve/virtual-machines/703"
	suffixedGuest := pool + "/sylve/virtual-machines/704_backup"
	nestedNamespace := pool + "/tenant/sylve/jails/705"
	zfstest.EnsureDataset(t, client, vmRoot+"/disk")
	zfstest.EnsureDataset(t, client, jailRoot+"/root")
	zfstest.EnsureDataset(t, client, unrelated)
	zfstest.EnsureDataset(t, client, backupLike+"/disk")
	zfstest.EnsureDataset(t, client, suffixedGuest+"/disk")
	zfstest.EnsureDataset(t, client, nestedNamespace+"/root")

	db := testutil.NewSQLiteTestDB(t, &clusterModels.ReplicationPolicy{})
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("open underlying test DB: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close underlying test DB: %v", err)
	}
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())

	svc := &Service{
		DB:      db,
		Cluster: clusterService.NewClusterService(db, nil, nil).(*clusterService.Service),
		GZFS:    client,
	}
	scopeLocalDatasetsToPool(t, svc, pool)
	svc.replaceReplicationFenceCache(map[uint]replicationFenceObservation{
		77: {
			Policy: clusterModels.ReplicationPolicy{
				ID: 77, GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 703,
				Enabled: true, ActiveNodeID: "node-a", SourceNodeID: "node-a", OwnerEpoch: 1,
			},
		},
	})
	if err := svc.selfFenceExpiredLeases(t.Context()); err == nil {
		t.Fatal("closed policy database unexpectedly returned success")
	}

	for _, dataset := range []string{vmRoot, vmRoot + "/disk", jailRoot, jailRoot + "/root"} {
		if got := zfsGetProperty(t, dataset, "readonly"); got != "on" {
			t.Fatalf("cold-start watchdog left %s writable: readonly=%q", dataset, got)
		}
	}
	for _, dataset := range []string{unrelated, backupLike, backupLike + "/disk", suffixedGuest, suffixedGuest + "/disk", nestedNamespace, nestedNamespace + "/root"} {
		if got := zfsGetProperty(t, dataset, "readonly"); got != "off" {
			t.Fatalf("cold-start watchdog fenced noncanonical dataset %s: readonly=%q", dataset, got)
		}
	}
}

func TestIntegrationColdStartEmergencyReadonlyRestoredAfterPolicyRecoveryRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())

	unprotectedRoot := pool + "/sylve/virtual-machines/706"
	preexistingReadonlyRoot := pool + "/sylve/jails/707"
	zfstest.EnsureDataset(t, client, unprotectedRoot+"/disk")
	zfstest.EnsureDataset(t, client, preexistingReadonlyRoot+"/root")
	setRealZFSReadonly(t, preexistingReadonlyRoot)
	previousReadonly := map[string]string{}
	for _, dataset := range []string{unprotectedRoot, unprotectedRoot + "/disk", preexistingReadonlyRoot, preexistingReadonlyRoot + "/root"} {
		previousReadonly[dataset] = zfsGetPropertyWithSource(t, dataset, "readonly")
	}

	coldService := &Service{GZFS: client}
	scopeLocalDatasetsToPool(t, coldService, pool)
	if err := coldService.selfFenceAllCanonicalGuests(t.Context(), "node-a"); err != nil {
		t.Fatalf("cold-start canonical fencing failed: %v", err)
	}
	for _, dataset := range []string{unprotectedRoot, unprotectedRoot + "/disk", preexistingReadonlyRoot, preexistingReadonlyRoot + "/root"} {
		if got := zfsGetProperty(t, dataset, "readonly"); got != "on" {
			t.Fatalf("emergency fence left %s writable: readonly=%q", dataset, got)
		}
	}
	changes, err := loadDurableReplicationEmergencyReadonlyChanges()
	if err != nil {
		t.Fatalf("load emergency readonly journal: %v", err)
	}
	if len(changes) != 4 {
		t.Fatalf("emergency readonly journal entries = %d, want every root and child", len(changes))
	}
	guestTokens := map[string]string{}
	for key, change := range changes {
		if change.DatasetGUID == "" || change.FenceToken == "" || change.Dataset == "" {
			t.Fatalf("journal entry lacks GUID/token/path: %s=%+v", key, change)
		}
		guestKey := replicationGuestKey(change.GuestType, change.GuestID)
		if existing := guestTokens[guestKey]; existing != "" && existing != change.FenceToken {
			t.Fatalf("guest journal has multiple fence tokens: %#v", guestTokens)
		}
		guestTokens[guestKey] = change.FenceToken
	}
	if guestTokens[replicationGuestKey(clusterModels.ReplicationGuestTypeVM, 706)] ==
		guestTokens[replicationGuestKey(clusterModels.ReplicationGuestTypeJail, 707)] {
		t.Fatal("different guests reused the same emergency fence token")
	}

	// Moving the dataset after the emergency fence exercises GUID-bound retry:
	// restoration must follow the original object and never trust the old path.
	movedRoot := pool + "/moved-vm-706"
	if output, renameErr := exec.Command("zfs", "rename", unprotectedRoot, movedRoot).CombinedOutput(); renameErr != nil {
		t.Fatalf("rename emergency-fenced dataset: %v\n%s", renameErr, output)
	}

	fx := SetupZeltaClusterFixture(t, 2)
	migrationTargetNodeID := fx.Nodes[1].id
	vmFenceToken := guestTokens[replicationGuestKey(clusterModels.ReplicationGuestTypeVM, 706)]
	if err := fx.ClusterSvc.AcquireReplicationGuestOperation(clusterModels.ReplicationGuestOperationAcquire{
		GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 706,
		Operation: clusterModels.ReplicationGuestOperationEmergencyRestore,
		Token:     emergencyRestoreOperationToken(vmFenceToken), OwnerNodeID: fx.LocalNodeID,
	}); err != nil {
		t.Fatalf("seed crash-retry emergency restore guard: %v", err)
	}
	migrationToken := "migration:test:jail-707"
	if err := fx.ClusterSvc.AcquireReplicationGuestOperation(clusterModels.ReplicationGuestOperationAcquire{
		GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 707,
		Operation: clusterModels.ReplicationGuestOperationMigration,
		Token:     migrationToken, OwnerNodeID: fx.LocalNodeID, TargetNodeID: migrationTargetNodeID, TaskID: 707,
	}); err != nil {
		t.Fatalf("seed migration guard: %v", err)
	}
	if err := fx.ClusterSvc.SealReplicationGuestOperation(clusterModels.ReplicationGuestOperationTransition{
		GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 707,
		Operation: clusterModels.ReplicationGuestOperationMigration, Token: migrationToken,
	}); err != nil {
		t.Fatalf("seal migration guard: %v", err)
	}
	recoveredService := fx.NewZeltaService()
	recoveredService.GZFS = client
	scopeLocalDatasetsToPool(t, recoveredService, pool)
	if err := recoveredService.selfFenceExpiredLeases(t.Context()); err != nil {
		t.Fatalf("first policy recovery pass failed: %v", err)
	}
	for _, dataset := range []string{movedRoot, movedRoot + "/disk"} {
		if got := zfsGetProperty(t, dataset, "readonly"); got != "off" {
			t.Fatalf("unprotected dataset %s remained readonly after recovery: %q", dataset, got)
		}
	}
	changes, err = loadDurableReplicationEmergencyReadonlyChanges()
	if err != nil {
		t.Fatalf("reload migration-deferred emergency journal: %v", err)
	}
	if len(changes) != 2 {
		t.Fatalf("migration-deferred journal entries = %d, want jail root and child", len(changes))
	}
	for _, change := range changes {
		if change.GuestType != clusterModels.ReplicationGuestTypeJail || change.GuestID != 707 {
			t.Fatalf("restored guest remained in deferred journal: %+v", change)
		}
	}
	if err := fx.ClusterSvc.CompleteReplicationGuestOperation(clusterModels.ReplicationGuestOperationTransition{
		GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 707,
		Operation: clusterModels.ReplicationGuestOperationMigration,
		Token:     migrationToken, TargetNodeID: migrationTargetNodeID,
	}); err != nil {
		t.Fatalf("complete migration guard: %v", err)
	}
	if err := recoveredService.selfFenceExpiredLeases(t.Context()); err != nil {
		t.Fatalf("second policy recovery pass failed: %v", err)
	}
	for _, dataset := range []string{preexistingReadonlyRoot, preexistingReadonlyRoot + "/root"} {
		if got := zfsGetProperty(t, dataset, "readonly"); got != "on" {
			t.Fatalf("preexisting readonly state changed for %s: %q", dataset, got)
		}
	}
	changes, err = loadDurableReplicationEmergencyReadonlyChanges()
	if err != nil {
		t.Fatalf("reload emergency readonly journal: %v", err)
	}
	if len(changes) != 0 {
		t.Fatalf("restored emergency readonly journal not cleared: %#v", changes)
	}
	for oldDataset, previous := range previousReadonly {
		dataset := oldDataset
		if oldDataset == unprotectedRoot || strings.HasPrefix(oldDataset, unprotectedRoot+"/") {
			dataset = movedRoot + strings.TrimPrefix(oldDataset, unprotectedRoot)
		}
		got := zfsGetPropertyWithSource(t, dataset, "readonly")
		gotFields, previousFields := strings.Fields(got), strings.Fields(previous)
		gotSource := strings.Join(gotFields[1:], " ")
		previousSource := strings.Join(previousFields[1:], " ")
		if gotFields[0] != previousFields[0] ||
			replicationZFSPropertySourceKind(gotSource) != replicationZFSPropertySourceKind(previousSource) {
			t.Fatalf("readonly provenance changed for %s: got %q want %q", dataset, got, previous)
		}
		if got := zfsGetProperty(t, dataset, replicationEmergencyReadonlyProp); got != "-" {
			t.Fatalf("emergency marker remained on %s: %q", dataset, got)
		}
	}
	var operationCount int64
	if err := fx.DB.Model(&clusterModels.ReplicationGuestOperation{}).Count(&operationCount).Error; err != nil {
		t.Fatalf("count emergency restore operations: %v", err)
	}
	if operationCount != 0 {
		t.Fatalf("crash-retry emergency restore guard remained: %d", operationCount)
	}
}

func TestIntegrationVMReplicationSourceRejectsEnabledFilesystemStorageRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	managedRoot := pool + "/sylve/virtual-machines/703"
	zfstest.EnsureDataset(t, client, managedRoot)

	db := testutil.NewSQLiteTestDB(t,
		&clusterModels.BackupTarget{},
		&clusterModels.ReplicationPolicy{},
		&vmModels.VM{},
		&vmModels.Storage{},
		&vmModels.VMStorageDataset{},
		&vmModels.Network{},
		&vmModels.VMCPUPinning{},
	)
	vm := vmModels.VM{RID: 703, Name: "filesystem-eligibility"}
	if err := db.Create(&vm).Error; err != nil {
		t.Fatalf("create VM: %v", err)
	}
	if err := db.Create(&vmModels.Storage{
		VMID: vm.ID, Name: "disk", Type: vmModels.VMStorageTypeZVol, Pool: pool, Enable: true,
	}).Error; err != nil {
		t.Fatalf("create managed storage: %v", err)
	}
	shareDataset := vmModels.VMStorageDataset{Pool: "zroot", Name: "zroot/9p"}
	if err := db.Create(&shareDataset).Error; err != nil {
		t.Fatalf("create share dataset metadata: %v", err)
	}
	share := vmModels.Storage{
		VMID: vm.ID, Name: "share", Type: vmModels.VMStorageTypeFilesystem,
		Pool: "zroot", Enable: true, DatasetID: &shareDataset.ID,
	}
	if err := db.Create(&share).Error; err != nil {
		t.Fatalf("create filesystem storage: %v", err)
	}

	driver := vmReplicationGuestDriver{service: &Service{DB: db, GZFS: client}}
	if _, err := driver.sourceDatasets(t.Context(), vm.RID); !errors.Is(err, errReplicationVMFilesystemStorageUnsupported) {
		t.Fatalf("enabled filesystem storage did not reject replication source: %v", err)
	}
	if err := db.Model(&share).Update("enable", false).Error; err != nil {
		t.Fatalf("disable filesystem storage: %v", err)
	}
	datasets, err := driver.sourceDatasets(t.Context(), vm.RID)
	if err != nil {
		t.Fatalf("disabled filesystem storage still blocked replication: %v", err)
	}
	if len(datasets) != 1 || datasets[0] != managedRoot {
		t.Fatalf("filesystem pool leaked into replication roots: %v", datasets)
	}
}

func TestIntegrationRestoredVMFilesystemEligibilityCheckedWhileReadonlyRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	svc := &Service{GZFS: client}

	writeMetadata := func(root string, rid uint, enabled bool) {
		zfstest.EnsureDataset(t, client, root)
		mountpoint := zfsGetProperty(t, root, "mountpoint")
		metaDir := filepath.Join(mountpoint, ".sylve")
		if err := os.MkdirAll(metaDir, 0755); err != nil {
			t.Fatalf("create metadata directory: %v", err)
		}
		metadata, err := json.Marshal(vmModels.VM{
			RID: rid,
			Storages: []vmModels.Storage{
				{Type: vmModels.VMStorageTypeFilesystem, Enable: enabled, Pool: pool},
			},
		})
		if err != nil {
			t.Fatalf("marshal VM metadata: %v", err)
		}
		if err := os.WriteFile(filepath.Join(metaDir, "vm.json"), metadata, 0644); err != nil {
			t.Fatalf("write VM metadata: %v", err)
		}
		setRealZFSReadonly(t, root)
	}

	enabledRoot := pool + "/sylve/virtual-machines/704"
	writeMetadata(enabledRoot, 704, true)
	if err := svc.requireRestoredVMReplicationStorageEligibility(t.Context(), enabledRoot, 704); !errors.Is(err, errReplicationVMFilesystemStorageUnsupported) {
		t.Fatalf("enabled restored filesystem share was accepted: %v", err)
	}
	if got := zfsGetProperty(t, enabledRoot, "readonly"); got != "on" {
		t.Fatalf("eligibility check made invalid standby writable: readonly=%q", got)
	}

	disabledRoot := pool + "/sylve/virtual-machines/705"
	writeMetadata(disabledRoot, 705, false)
	if err := svc.requireRestoredVMReplicationStorageEligibility(t.Context(), disabledRoot, 705); err != nil {
		t.Fatalf("disabled restored filesystem share was rejected: %v", err)
	}
	if got := zfsGetProperty(t, disabledRoot, "readonly"); got != "on" {
		t.Fatalf("eligibility check changed standby readonly state: %q", got)
	}
}

func copyReplicationProperties(source map[string]string) map[string]string {
	copy := make(map[string]string, len(source))
	for key, value := range source {
		copy[key] = value
	}
	return copy
}

func TestIntegrationReplicationPolicyDeleteNonOwnerKeepsForeignGuestRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	database := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationEvent{},
		&clusterModels.ClusterNode{},
		&vmModels.VM{},
	)
	clusterSvc := clusterService.NewClusterService(database, nil, nil).(*clusterService.Service)
	localNodeID := strings.TrimSpace(clusterSvc.LocalNodeID())
	if localNodeID == "" {
		t.Fatal("local node identity unavailable")
	}
	service := newTestZeltaService(database)
	service.Cluster = clusterSvc
	service.GZFS = client
	scopeLocalDatasetsToPool(t, service, pool)

	for _, tc := range []struct {
		guestID uint
		proven  bool
	}{
		{guestID: 814, proven: true},
		{guestID: 815, proven: false},
	} {
		root := fmt.Sprintf("%s/sylve/virtual-machines/%d", pool, tc.guestID)
		child := root + "/disk"
		zfstest.EnsureDataset(t, client, root)
		zfstest.EnsureVolume(t, client, child, 8)
		if tc.proven {
			setRealZFSProperties(t, root, map[string]string{
				replicationPropertyPolicyID: strconv.FormatUint(uint64(tc.guestID), 10),
				replicationPropertyRole:     replicationRoleStandby,
			})
		}
		policy := clusterModels.ReplicationPolicy{
			ID: tc.guestID, Name: fmt.Sprintf("non-owner-%d", tc.guestID), GuestType: clusterModels.ReplicationGuestTypeVM,
			GuestID: tc.guestID, SourceNodeID: "node-elsewhere", ActiveNodeID: "node-elsewhere", OwnerEpoch: 2,
			ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
			TransitionState: clusterModels.ReplicationTransitionStateNone,
		}
		if err := database.Create(&policy).Error; err != nil {
			t.Fatalf("seed policy: %v", err)
		}
		if err := database.Create(&vmModels.VM{RID: tc.guestID, Name: fmt.Sprintf("vm-%d", tc.guestID)}).Error; err != nil {
			t.Fatalf("seed VM metadata: %v", err)
		}
		if err := service.CleanupReplicationPolicyDeleteLocalBestEffort(context.Background(), policy.ID, policy.OwnerEpoch); err != nil {
			t.Fatalf("guest %d cleanup: %v", tc.guestID, err)
		}
		exists := realZFSDatasetExists(t, root)
		if tc.proven && exists {
			t.Fatalf("the proven standby replica %s survived delete cleanup", root)
		}
		if !tc.proven && (!exists || !realZFSDatasetExists(t, child)) {
			t.Fatalf("delete cleanup destroyed foreign guest data %s (root=%v child=%v)",
				root, exists, realZFSDatasetExists(t, child))
		}
		if !tc.proven {
			var vm vmModels.VM
			if err := database.First(&vm, "rid = ?", tc.guestID).Error; err != nil {
				t.Fatalf("foreign guest metadata was retired: %v", err)
			}
		}
	}
}

func TestIntegrationReturnedSourceDivergenceDefersWhenTheEpochIsUnreadable(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	service := newTestZeltaService(newZeltaServiceTestDB(t))
	service.GZFS = client
	scopeLocalDatasetsToPool(t, service, pool)

	policy := &clusterModels.ReplicationPolicy{
		ID: 817, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 817, OwnerEpoch: 9,
		TransitionGenerationID: "replication-817-defer-1",
	}
	snapshot, err := replicationGenerationSnapshotName(policy.ID, policy.TransitionGenerationID)
	if err != nil {
		t.Fatal(err)
	}
	root := fmt.Sprintf("%s/sylve/jails/817", pool)
	zfstest.EnsureDataset(t, client, root+"/data")
	if output, err := exec.Command("zfs", "snapshot", "-r", root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("snapshot: %v\n%s", err, output)
	}
	mountpoint, err := exec.Command("zfs", "get", "-H", "-o", "value", "mountpoint", root+"/data").Output()
	if err != nil {
		t.Fatalf("mountpoint: %v", err)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(string(mountpoint)), "late-write"), make([]byte, 128*1024), 0o600); err != nil {
		t.Fatalf("write after snapshot: %v", err)
	}
	_ = exec.Command("sync").Run()

	diverged, reason, err := service.divergedReplicationRoots(context.Background(), policy, []string{root})
	if err != nil || len(diverged) != 1 || !strings.HasPrefix(reason, "written_since_shared_snapshot") {
		t.Fatalf("a returned source without replication properties must still be checked: %v %q %v", diverged, reason, err)
	}

	diverged, _, err = service.divergedReplicationRoots(context.Background(), policy, []string{root + "-renamed-away"})
	if err == nil || len(diverged) != 0 || !strings.Contains(err.Error(), "replication_divergence_epoch_read_failed") {
		t.Fatalf("an unreadable owner epoch must defer instead of reaching the divergence check: %v %v", diverged, err)
	}
}

func TestIntegrationReturnedSourceDivergenceAndQuarantineRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	service := newTestZeltaService(newZeltaServiceTestDB(t))
	service.GZFS = client
	scopeLocalDatasetsToPool(t, service, pool)

	policy := &clusterModels.ReplicationPolicy{
		ID: 816, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 816, OwnerEpoch: 9,
		TransitionGenerationID: "replication-816-quarantine-1",
	}
	snapshot, err := replicationGenerationSnapshotName(policy.ID, policy.TransitionGenerationID)
	if err != nil {
		t.Fatal(err)
	}
	root := fmt.Sprintf("%s/sylve/jails/816", pool)
	zfstest.EnsureDataset(t, client, root)
	zfstest.EnsureDataset(t, client, root+"/data")
	setRealZFSProperties(t, root, map[string]string{
		replicationPropertyPolicyID:   "816",
		replicationPropertyRole:       replicationRoleStandby,
		replicationPropertyOwnerEpoch: "8",
	})
	if output, err := exec.Command("zfs", "snapshot", "-r", root+"@"+snapshot).CombinedOutput(); err != nil {
		t.Fatalf("snapshot: %v\n%s", err, output)
	}

	diverged, reason, err := service.divergedReplicationRoots(context.Background(), policy, []string{root})
	if err != nil || len(diverged) != 0 {
		t.Fatalf("an untouched copy must not count as diverged: %v %q %v", diverged, reason, err)
	}

	mountpoint, err := exec.Command("zfs", "get", "-H", "-o", "value", "mountpoint", root+"/data").Output()
	if err != nil {
		t.Fatalf("mountpoint: %v", err)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(string(mountpoint)), "late-write"), make([]byte, 128*1024), 0o600); err != nil {
		t.Fatalf("write after snapshot: %v", err)
	}
	_ = exec.Command("sync").Run()
	diverged, reason, err = service.divergedReplicationRoots(context.Background(), policy, []string{root})
	if err != nil || len(diverged) != 1 || !strings.HasPrefix(reason, "written_since_shared_snapshot") {
		t.Fatalf("a copy written after the shared snapshot must count as diverged: %v %q %v", diverged, reason, err)
	}

	fresh := *policy
	fresh.OwnerEpoch = 8
	if skipped, _, err := service.divergedReplicationRoots(context.Background(), &fresh, []string{root}); err != nil || len(skipped) != 0 {
		t.Fatalf("a replica stamped with the current owner epoch must be skipped: %v %v", skipped, err)
	}

	moved, err := service.quarantineLocalReplicationRoots(context.Background(), diverged, ReplicationQuarantineKindDiverged, policy, 9)
	if err != nil || len(moved) != 1 || moved[0] != root+"_diverged-9" {
		t.Fatalf("quarantine = %v, %v", moved, err)
	}
	if realZFSDatasetExists(t, root) || !realZFSDatasetExists(t, moved[0]+"/data") {
		t.Fatalf("quarantine must move the whole tree away from the canonical name")
	}
	if found, _ := service.findLocalGuestDatasets(context.Background(), policy.GuestType, policy.GuestID); len(found) != 0 {
		t.Fatalf("a quarantined copy must not look like the guest: %v", found)
	}
	provenance, err := service.readLocalReplicationProperties(context.Background(), replicationPropertyPolicyID, replicationPropertyRole)
	if err != nil {
		t.Fatal(err)
	}
	if values := provenance[moved[0]]; len(values) != 0 {
		t.Fatalf("quarantined data still carries replication provenance: %v", values)
	}
	entries, err := service.ListLocalReplicationQuarantine(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var entry *ReplicationQuarantineEntry
	for i := range entries {
		if entries[i].Dataset == moved[0] {
			entry = &entries[i]
		}
	}
	if entry == nil || entry.Kind != ReplicationQuarantineKindDiverged || entry.PolicyID != 816 ||
		entry.GuestType != clusterModels.ReplicationGuestTypeJail || entry.GuestID != 816 || entry.Epoch != 9 || entry.UsedBytes == 0 {
		t.Fatalf("quarantine listing = %+v", entries)
	}
	if err := service.PurgeLocalReplicationQuarantine(context.Background(), root+"_unknown"); err == nil {
		t.Fatal("purging a dataset that isn't quarantined must be refused")
	}
	if err := service.PurgeLocalReplicationQuarantine(context.Background(), moved[0]); err != nil {
		t.Fatal(err)
	}
	if realZFSDatasetExists(t, moved[0]) {
		t.Fatal("purge left the quarantined data behind")
	}
}
