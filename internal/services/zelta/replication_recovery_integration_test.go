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
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
	"gorm.io/gorm"
)

type tombstoneJailStub struct {
	stubJailService
	db      *gorm.DB
	retired []uint
}

func (s *tombstoneJailStub) RetireJailLocalMetadata(_ context.Context, ctID uint, _ bool) error {
	s.retired = append(s.retired, ctID)
	return s.db.Where("ct_id = ?", ctID).Delete(&jailModels.Jail{}).Error
}

func realZFSProperty(t *testing.T, dataset, property string) string {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", property, dataset).CombinedOutput()
	if err != nil {
		t.Fatalf("zfs get %s %s: %v\n%s", property, dataset, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestIntegrationReplicationTombstoneReconcileRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := newZeltaServiceTestDB(t)
	newService := func(jails *tombstoneJailStub) *Service {
		service := newTestZeltaService(db)
		service.GZFS = client
		service.Cluster.NodeID = "node-local"
		service.Jail = jails
		scopeLocalDatasetsToPool(t, service, pool)
		return service
	}
	jails := &tombstoneJailStub{db: db}
	service := newService(jails)

	seed := func(policyID, guestID uint, owner string, provenance bool) string {
		root := fmt.Sprintf("%s/sylve/jails/%d", pool, guestID)
		zfstest.EnsureDataset(t, client, root)
		zfstest.EnsureDataset(t, client, root+"/data")
		if provenance {
			setRealZFSProperties(t, root, map[string]string{
				replicationPropertyPolicyID:   fmt.Sprint(policyID),
				replicationPropertyRole:       replicationRoleStandby,
				replicationPropertyOwnerEpoch: "4",
			})
		}
		if output, err := exec.Command("zfs", "set", "readonly=on", root).CombinedOutput(); err != nil {
			t.Fatalf("fence %s: %v\n%s", root, err, output)
		}
		if err := db.Create(&clusterModels.ReplicationPolicyTombstone{
			PolicyID: policyID, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: guestID,
			OwnerNodeID: owner, OwnerEpoch: 4, ForcedAt: time.Now().UTC(),
		}).Error; err != nil {
			t.Fatal(err)
		}
		return root
	}

	ownerRoot := seed(901, 901, "node-local", true)
	targetRoot := seed(902, 902, "node-dead", true)
	sibling := func(root string, policyID uint) string {
		name := fmt.Sprintf("%s_previous-replication-%d-old-1", root, policyID)
		zfstest.EnsureDataset(t, client, name)
		setRealZFSProperties(t, name, map[string]string{
			replicationPropertyPolicyID: fmt.Sprint(policyID),
			replicationPropertyRole:     replicationRoleStandby,
		})
		return name
	}
	ownerSibling := sibling(ownerRoot, 901)
	if output, err := exec.Command("zfs", "snapshot", ownerRoot+"@ha_replication-901-old-1").CombinedOutput(); err != nil {
		t.Fatalf("snapshot: %v\n%s", err, output)
	}
	targetSibling := sibling(targetRoot, 902)
	staleRoot := seed(903, 903, "node-dead", false)
	unrelatedRoot := seed(904, 904, "node-dead", false)
	if err := db.Create(&jailModels.Jail{CTID: 903, Name: "stale"}).Error; err != nil {
		t.Fatal(err)
	}
	protectedRoot := seed(905, 905, "node-dead", true)
	if err := db.Create(&clusterModels.ReplicationPolicy{
		ID: 906, Name: "new", GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 905,
		SourceNodeID: "node-other", ActiveNodeID: "node-other", OwnerEpoch: 1, CronExpr: "* * * * *", Enabled: true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	restoredRoot := fmt.Sprintf("%s/sylve/jails/907", pool)
	zfstest.EnsureDataset(t, client, restoredRoot)
	if err := db.Create(&jailModels.Jail{CTID: 907, Name: "restored"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&clusterModels.ReplicationPolicyTombstone{
		PolicyID: 907, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 907,
		OwnerNodeID: "node-dead", OwnerEpoch: 4, ForcedAt: time.Now().UTC().Add(-time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := service.reconcileReplicationTombstones(context.Background()); err != nil {
		t.Fatal(err)
	}

	if realZFSDatasetExists(t, ownerRoot+"@ha_replication-901-old-1") {
		t.Fatal("the released guest must not keep the force-deleted policy's snapshots")
	}
	if !realZFSDatasetExists(t, ownerRoot) || realZFSProperty(t, ownerRoot, "readonly") != "off" ||
		realZFSProperty(t, ownerRoot, replicationPropertyPolicyID) != "-" {
		t.Fatal("the force-deleted owner must keep its guest, unfenced and without replication provenance")
	}
	if realZFSDatasetExists(t, targetRoot) || !realZFSDatasetExists(t, targetRoot+"_orphaned-902/data") ||
		realZFSProperty(t, targetRoot+"_orphaned-902", replicationQuarantinePropKind) != ReplicationQuarantineKindOrphaned ||
		realZFSProperty(t, targetRoot+"_orphaned-902", replicationPropertyPolicyID) != "-" {
		t.Fatal("a target's replica must be quarantined as orphaned with its provenance removed")
	}
	for name, policyID := range map[string]uint{ownerSibling: 901, targetSibling: 902} {
		if realZFSDatasetExists(t, name) || !realZFSDatasetExists(t, fmt.Sprintf("%s_orphaned-%d", name, policyID)) {
			t.Fatalf("lineage left by the force-deleted policy must be quarantined: %s", name)
		}
	}
	if realZFSDatasetExists(t, staleRoot) || !realZFSDatasetExists(t, staleRoot+"_orphaned-903") {
		t.Fatal("a stale former owner's copy must be quarantined even without provenance")
	}
	if len(jails.retired) != 1 || jails.retired[0] != 903 {
		t.Fatalf("retired jails = %v, want the stale owner's record only", jails.retired)
	}
	if !realZFSDatasetExists(t, unrelatedRoot) || realZFSProperty(t, unrelatedRoot, "readonly") != "on" {
		t.Fatal("a root without the policy's provenance and no local guest must be left alone")
	}
	if !realZFSDatasetExists(t, protectedRoot) {
		t.Fatal("a guest protected again by a new policy must be left to that policy")
	}
	if !realZFSDatasetExists(t, restoredRoot) {
		t.Fatal("a guest created after the force delete must be left alone")
	}

	if err := service.reconcileReplicationTombstones(context.Background()); err != nil {
		t.Fatalf("a second pass must be a no-op: %v", err)
	}

	handled, err := loadHandledReplicationTombstones()
	if err != nil {
		t.Fatalf("load handled tombstones: %v", err)
	}
	for _, policyID := range []uint{901, 902, 903, 904, 905, 907} {
		if _, ok := handled[policyID]; !ok {
			t.Fatalf("handled tombstones %v lack policy %d", handled, policyID)
		}
	}

	zfstest.EnsureDataset(t, client, staleRoot)
	if err := db.Create(&jailModels.Jail{CTID: 903, Name: "back"}).Error; err != nil {
		t.Fatal(err)
	}
	restarted := &tombstoneJailStub{db: db}
	if err := newService(restarted).reconcileReplicationTombstones(context.Background()); err != nil {
		t.Fatalf("a pass after a restart must be a no-op: %v", err)
	}
	if !realZFSDatasetExists(t, staleRoot) || len(restarted.retired) != 0 {
		t.Fatalf("a handled tombstone ran again after a restart: retired %v", restarted.retired)
	}
}

func TestReplicationGuestClaimedAway(t *testing.T) {
	db := newZeltaServiceTestDB(t)
	service := newTestZeltaService(db)
	tombstone := &clusterModels.ReplicationPolicyTombstone{
		PolicyID: 7, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 70, OwnerNodeID: "node-a", OwnerEpoch: 5,
	}
	if err := db.Create(&clusterModels.ReplicationClaim{
		PolicyID: 7, OwnerEpoch: 5, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 70,
		ClaimedBy: "node-a", ClaimedFrom: "node-b", ClaimedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if away, err := service.replicationGuestClaimedAway(tombstone, "node-a"); err != nil || away {
		t.Fatalf("a claim onto the owner itself doesn't take the guest away: %v %v", away, err)
	}
	if err := db.Create(&clusterModels.ReplicationClaim{
		PolicyID: 7, OwnerEpoch: 6, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 70,
		ClaimedBy: "node-c", ClaimedFrom: "node-a", ClaimedAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if away, err := service.replicationGuestClaimedAway(tombstone, "node-a"); err != nil || !away {
		t.Fatalf("a later claim by another node takes the guest away: %v %v", away, err)
	}
}

func TestRetentionOnlyPrunesThePolicysOwnSnapshots(t *testing.T) {
	names := []string{
		"ha_catchup-6493726811619531-failover-6493726811619531-my7j0nox",
		"ha_replication-3470569530953539-my7jyqog-1",
		"ha_replication-6493726811619531-my7j55yo-1",
		"ha_replication-6493726811619531-my7jiw00-1",
		"manual-snapshot",
	}
	got := policyReplicationSnapshots(names, 3470569530953539)
	if len(got) != 1 || got[0] != "ha_replication-3470569530953539-my7jyqog-1" {
		t.Fatalf("a force-deleted policy's snapshots must never count toward another policy's retention: %v", got)
	}
}

func TestIntegrationPolicySnapshotCleanupBatchesAndFallsBackRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	service := newTestZeltaService(newZeltaServiceTestDB(t))
	service.GZFS = client
	scopeLocalDatasetsToPool(t, service, pool)

	root := fmt.Sprintf("%s/sylve/jails/771", pool)
	zfstest.EnsureDataset(t, client, root)
	snapshots := []string{"ha_replication-771-aa-1", "ha_replication-771-ab-1", "ha_replication-771-ac-1"}
	for _, name := range snapshots {
		if output, err := exec.Command("zfs", "snapshot", root+"@"+name).CombinedOutput(); err != nil {
			t.Fatalf("snapshot: %v\n%s", err, output)
		}
	}
	if err := service.cleanupLocalReplicationPolicySnapshots(context.Background(), 771, 3, "node-local", []string{root}); err != nil {
		t.Fatal(err)
	}
	for _, name := range snapshots {
		if realZFSDatasetExists(t, root+"@"+name) {
			t.Fatalf("batch cleanup left %s", name)
		}
	}

	for _, name := range snapshots {
		if output, err := exec.Command("zfs", "snapshot", root+"@"+name).CombinedOutput(); err != nil {
			t.Fatalf("snapshot: %v\n%s", err, output)
		}
	}
	if output, err := exec.Command("zfs", "clone", root+"@"+snapshots[1], root+"_pinned").CombinedOutput(); err != nil {
		t.Fatalf("clone: %v\n%s", err, output)
	}
	err := service.cleanupLocalReplicationPolicySnapshots(context.Background(), 771, 3, "node-local", []string{root})
	if err == nil {
		t.Fatal("a snapshot pinned by a clone can't be destroyed and must be reported")
	}
	if realZFSDatasetExists(t, root+"@"+snapshots[0]) || realZFSDatasetExists(t, root+"@"+snapshots[2]) ||
		!realZFSDatasetExists(t, root+"@"+snapshots[1]) {
		t.Fatal("when the batch fails, the fallback still removes every snapshot it can")
	}
}

func TestIntegrationUnlistedReplicaCopiesAreQuarantinedAfterAGraceRealZFS(t *testing.T) {
	zfstest.SkipIfUnavailable(t)

	pool, client, cleanup := zfstest.SharedPool(t)
	defer cleanup()
	db := newZeltaServiceTestDB(t)
	service := newTestZeltaService(db)
	service.GZFS = client
	service.Cluster.NodeID = "node-local"
	scopeLocalDatasetsToPool(t, service, pool)

	seed := func(guestID uint, targets []string) string {
		root := fmt.Sprintf("%s/sylve/jails/%d", pool, guestID)
		zfstest.EnsureDataset(t, client, root)
		snapshot := fmt.Sprintf("ha_replication-%d-run-1", guestID)
		if output, err := exec.Command("zfs", "snapshot", root+"@"+snapshot).CombinedOutput(); err != nil {
			t.Fatalf("snapshot: %v\n%s", err, output)
		}
		setRealZFSProperties(t, root, map[string]string{
			replicationPropertyPolicyID: fmt.Sprint(guestID),
			replicationPropertyRole:     replicationRoleStandby,
			replicationPropertySnapshot: snapshot,
		})
		policy := clusterModels.ReplicationPolicy{
			ID: guestID, Name: fmt.Sprint(guestID), GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: guestID,
			SourceNodeID: "node-owner", ActiveNodeID: "node-owner", OwnerEpoch: 2, Enabled: true,
		}
		for _, nodeID := range targets {
			policy.Targets = append(policy.Targets, clusterModels.ReplicationPolicyTarget{NodeID: nodeID, Weight: 100})
		}
		if err := db.Create(&policy).Error; err != nil {
			t.Fatal(err)
		}
		return root
	}
	listed := seed(951, []string{"node-local", "node-other"})
	unlisted := seed(952, []string{"node-other"})
	registered := seed(953, []string{"node-other"})
	if err := db.Create(&jailModels.Jail{CTID: 953, Name: "registered"}).Error; err != nil {
		t.Fatal(err)
	}

	moved, err := service.quarantineUnlistedReplicaCopies(t.Context(), time.Now())
	if err != nil || len(moved) != 0 {
		t.Fatalf("a recently updated replica was quarantined: moved %v err %v", moved, err)
	}

	moved, err = service.quarantineUnlistedReplicaCopies(t.Context(), time.Now().Add(replicationUnlistedReplicaGrace+time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[0] != unlisted+"_orphaned-952" {
		t.Fatalf("moved %v, want only the replica of a policy that no longer lists this node", moved)
	}
	for _, root := range []string{listed, registered} {
		if !realZFSDatasetExists(t, root) {
			t.Fatalf("%s was quarantined", root)
		}
	}
}
