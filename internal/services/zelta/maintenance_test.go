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
	"errors"
	"fmt"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"gorm.io/gorm"
)

func enterTestMaintenance(t *testing.T, database *gorm.DB, nodeIDs ...string) {
	t.Helper()
	for _, nodeID := range nodeIDs {
		if err := database.Create(&clusterModels.NodeMaintenance{NodeID: nodeID, State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func exitTestMaintenance(t *testing.T, database *gorm.DB, nodeID string) {
	t.Helper()
	if err := database.Where("node_id = ?", nodeID).Delete(&clusterModels.NodeMaintenance{}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestFailoverTargetsSkipNodesInMaintenance(t *testing.T) {
	database := newZeltaServiceTestDB(t, &clusterModels.ClusterNode{})
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "owner")
	policy := &clusterModels.ReplicationPolicy{OwnerEpoch: 1, Targets: []clusterModels.ReplicationPolicyTarget{
		{NodeID: "node-a", Weight: 200},
		{NodeID: "node-b", Weight: 100},
	}}
	nodes := map[string]clusterModels.ClusterNode{
		"node-a": {NodeUUID: "node-a", Status: "online"},
		"node-b": {NodeUUID: "node-b", Status: "online"},
	}
	pick := func() (string, error) { return service.selectFailoverTarget(policy, "owner", nodes) }

	if got, err := pick(); err != nil || got != "node-a" {
		t.Fatalf("without maintenance = %q, %v", got, err)
	}
	enterTestMaintenance(t, database, "node-a")
	if got, err := pick(); err != nil || got != "node-b" {
		t.Fatalf("with node-a in maintenance = %q, %v", got, err)
	}
	if err := service.requireNodeNotInMaintenance("node-a"); !errors.Is(err, errTargetNodeInMaintenance) {
		t.Fatalf("explicit target in maintenance = %v", err)
	}
	if err := service.requireNodeNotInMaintenance("node-b"); err != nil {
		t.Fatalf("explicit target outside maintenance = %v", err)
	}
	enterTestMaintenance(t, database, "node-b")
	if got, err := pick(); err == nil {
		t.Fatalf("every target in maintenance still picked %q", got)
	}
}

func TestFailoverControllerHoldsOffWhileTheOwnerIsInMaintenance(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationEvent{}, &clusterModels.ClusterNode{})
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "node-local")
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "node-local", Status: "online"},
		{NodeUUID: "node-owner", Status: "offline"},
	} {
		if err := database.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	policies := []clusterModels.ReplicationPolicy{
		{ID: 7101, FailoverMode: clusterModels.ReplicationFailoverAutoForce},
		{ID: 7102, FailoverMode: clusterModels.ReplicationFailoverAutoSafe},
		{ID: 7103, FailoverMode: clusterModels.ReplicationFailoverManual},
	}
	for i := range policies {
		policy := &policies[i]
		policy.Name = fmt.Sprintf("owned-by-a-node-in-maintenance-%d", policy.ID)
		policy.GuestType, policy.GuestID = clusterModels.ReplicationGuestTypeVM, policy.ID
		policy.SourceNodeID, policy.ActiveNodeID, policy.OwnerEpoch, policy.Enabled = "node-owner", "node-owner", 1, true
		policy.ProtectionState = clusterModels.ReplicationProtectionStateArmed
		if err := seedReplicationPolicy(database, policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "node-local", Weight: 100}}); err != nil {
			t.Fatal(err)
		}
		defer service.replicationCountersDelete(policy.ID)
		service.downMissesSet(policy.ID, uint64(replicationFailoverDownMissLimit-1))
	}
	evaluate := func(*clusterModels.ReplicationPolicy) cluster.ReplicationPolicyHAEvaluation {
		return cluster.ReplicationPolicyHAEvaluation{Eligible: true}
	}
	enterTestMaintenance(t, database, "node-owner")

	for range 3 {
		if err := service.runFailoverControllerLeaderTick(t.Context(), evaluate); err != nil {
			t.Fatal(err)
		}
	}
	suppressed := map[uint]int{}
	for _, policy := range policies {
		if got := badgerCounterGet(badgerDownKey(policy.ID)); got != 0 {
			t.Fatalf("policy %d counted %d down ticks while its owner is in maintenance", policy.ID, got)
		}
		var stored clusterModels.ReplicationPolicy
		if err := database.First(&stored, policy.ID).Error; err != nil {
			t.Fatal(err)
		}
		if transitionStateInProgress(stored.TransitionState) || stored.ActiveNodeID != "node-owner" {
			t.Fatalf("policy %d moved while its owner is in maintenance: %+v", policy.ID, stored)
		}
		events, err := service.Cluster.ListReplicationEvents(100, policy.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Message == "owner_in_maintenance_promotion_suppressed" {
				suppressed[policy.ID]++
			}
		}
	}
	if suppressed[7101] != 1 || suppressed[7102] != 1 || suppressed[7103] != 0 {
		t.Fatalf("suppression events = %v, want one each for the automatic policies and none for manual", suppressed)
	}

	exitTestMaintenance(t, database, "node-owner")
	if err := service.runFailoverControllerLeaderTick(t.Context(), evaluate); err != nil {
		t.Fatal(err)
	}
	if got := badgerCounterGet(badgerDownKey(7102)); got != 1 {
		t.Fatalf("down ticks after the exit = %d, want counting to start again", got)
	}
}

func TestAutoFailbackWaitsForTheSourceToLeaveMaintenance(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationEvent{}, &clusterModels.ClusterNode{})
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "node-local")
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "node-local", Status: "online"},
		{NodeUUID: "node-home", Status: "online"},
	} {
		if err := database.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	policy := clusterModels.ReplicationPolicy{ID: 7201, Name: "failed-over", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 7201,
		SourceNodeID: "node-home", ActiveNodeID: "node-local", OwnerEpoch: 2, Enabled: true,
		FailoverMode: clusterModels.ReplicationFailoverAutoSafe, FailbackMode: clusterModels.ReplicationFailbackAuto,
		ProtectionState: clusterModels.ReplicationProtectionStateArmed}
	if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "node-home", Weight: 100}}); err != nil {
		t.Fatal(err)
	}
	markTestTargetReady(t, database, policy.ID, "node-home", policy.OwnerEpoch)
	defer service.replicationCountersDelete(policy.ID)
	evaluate := func(*clusterModels.ReplicationPolicy) cluster.ReplicationPolicyHAEvaluation {
		return cluster.ReplicationPolicyHAEvaluation{Eligible: true}
	}
	hits := func() uint64 { return badgerCounterGet(fmt.Sprintf("%s%d", badgerKeyFailbackHits, policy.ID)) }

	enterTestMaintenance(t, database, "node-home")
	for range replicationFailbackHitLimit + 1 {
		if err := service.runFailoverControllerLeaderTick(t.Context(), evaluate); err != nil {
			t.Fatal(err)
		}
	}
	if got := hits(); got != 0 {
		t.Fatalf("failback counted %d hits toward a source in maintenance", got)
	}
	exitTestMaintenance(t, database, "node-home")
	if err := service.runFailoverControllerLeaderTick(t.Context(), evaluate); err != nil {
		t.Fatal(err)
	}
	if got := hits(); got != 1 {
		t.Fatalf("failback hits after the source left maintenance = %d, want 1", got)
	}
}

func markTestTargetReady(t *testing.T, database *gorm.DB, policyID uint, nodeID string, epoch uint64) {
	t.Helper()
	target := completeReplicationTarget(nodeID, epoch)
	if err := database.Model(&clusterModels.ReplicationPolicyTarget{}).
		Where("policy_id = ? AND node_id = ?", policyID, nodeID).Updates(&target).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAutoFailbackNeedsAReadyReplicaAndAnAutomaticMode(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationEvent{}, &clusterModels.ClusterNode{})
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "node-local")
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "node-local", Status: "online"},
		{NodeUUID: "node-home", Status: "online"},
		{NodeUUID: "node-elsewhere", Status: "online"},
	} {
		if err := database.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		id       uint
		mode     string
		source   string
		ready    bool
		wantHits uint64
	}{
		{id: 7211, mode: clusterModels.ReplicationFailoverAutoSafe, source: "node-home", ready: false, wantHits: 0},
		{id: 7212, mode: clusterModels.ReplicationFailoverManual, source: "node-home", ready: true, wantHits: 0},
		{id: 7213, mode: clusterModels.ReplicationFailoverAutoSafe, source: "node-elsewhere", ready: true, wantHits: 0},
		{id: 7214, mode: clusterModels.ReplicationFailoverAutoSafe, source: "node-home", ready: true, wantHits: 1},
	}
	for _, tc := range cases {
		policy := clusterModels.ReplicationPolicy{ID: tc.id, Name: fmt.Sprintf("failback-%d", tc.id),
			GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: tc.id,
			SourceNodeID: tc.source, ActiveNodeID: "node-local", OwnerEpoch: 2, Enabled: true,
			FailoverMode: tc.mode, FailbackMode: clusterModels.ReplicationFailbackAuto,
			ProtectionState: clusterModels.ReplicationProtectionStateArmed}
		if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "node-home", Weight: 100}}); err != nil {
			t.Fatal(err)
		}
		if tc.ready {
			markTestTargetReady(t, database, policy.ID, "node-home", policy.OwnerEpoch)
		}
		defer service.replicationCountersDelete(policy.ID)
	}
	evaluate := func(*clusterModels.ReplicationPolicy) cluster.ReplicationPolicyHAEvaluation {
		return cluster.ReplicationPolicyHAEvaluation{Eligible: true}
	}
	if err := service.runFailoverControllerLeaderTick(t.Context(), evaluate); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		if got := badgerCounterGet(fmt.Sprintf("%s%d", badgerKeyFailbackHits, tc.id)); got != tc.wantHits {
			t.Fatalf("policy %d failback hits = %d, want %d", tc.id, got, tc.wantHits)
		}
	}
}

func TestCrashRecoveryStandsDownInMaintenance(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ClusterNode{}, &jailModels.Jail{})
	policy := clusterModels.ReplicationPolicy{ID: 7301, Name: "crashed", GuestType: clusterModels.ReplicationGuestTypeJail,
		GuestID: 301, SourceNodeID: "owner", ActiveNodeID: "owner", OwnerEpoch: 1, Enabled: true,
		CrashRecovery: true, CrashRestartMax: 3, FailoverMode: clusterModels.ReplicationFailoverAutoSafe, CronExpr: "* * * * *"}
	if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "target", Weight: 100}}); err != nil {
		t.Fatal(err)
	}
	lease := clusterModels.ReplicationLease{PolicyID: policy.ID, OwnerNodeID: "owner", OwnerEpoch: 1, Version: 2, ExpiresAt: time.Now().Add(time.Hour)}
	if err := database.Create(&lease).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&jailModels.Jail{CTID: policy.GuestID, Name: "crashed"}).Error; err != nil {
		t.Fatal(err)
	}
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "owner")
	service.Jail = &stubJailService{}
	grantTestReplicationAuthority(t, service, lease)
	defer service.replicationCountersDelete(policy.ID)

	enterTestMaintenance(t, database, "owner")
	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := badgerCounterGet(badgerCrashKey(policy.ID)); got != 0 {
		t.Fatalf("crash recovery counted %d misses on a node in maintenance", got)
	}
	exitTestMaintenance(t, database, "owner")
	_ = service.recoverCrashedReplicationGuests(t.Context())
	if got := badgerCounterGet(badgerCrashKey(policy.ID)); got != 1 {
		t.Fatalf("crash misses after the exit = %d, want 1", got)
	}
}

func TestIntegrationMaintenanceDemoteWaitsForTheShutdown(t *testing.T) {
	fx, leader, follower := newCallsFixture(t)
	var budgets []time.Duration
	for _, node := range fx.Nodes {
		node.cService.SetPeerRequest(func(ctx context.Context, _, _ string, _ []byte, _ map[string]string) (int, []byte, error) {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Error("demote forwarded without a deadline")
			}
			budgets = append(budgets, time.Until(deadline))
			return 0, nil, errors.New("connection refused")
		})
	}
	service := &Service{DB: leader.db, Cluster: leader.cService}

	_ = service.forwardDemoteReplicationPolicyWithin(t.Context(), follower.id, 999, 1, "run-1", replicationDemoteTimeout)
	if len(budgets) == 0 || budgets[0] < time.Hour {
		t.Fatalf("demote budgets = %v, want over an hour for a graceful guest stop", budgets)
	}

	if service.nodeInMaintenance(follower.id) {
		t.Fatal("follower reported in maintenance before entering")
	}
	enterTestMaintenance(t, leader.db, follower.id)
	if !service.nodeInMaintenance(follower.id) || service.nodeInMaintenance(leader.id) {
		t.Fatal("maintenance lookup for the demote owner is wrong")
	}
}

func TestHostPowerOperationPausesZeltaWork(t *testing.T) {
	s := &Service{}
	s.SetHostPowerAdmission(func() error { return powerServiceInterfaces.ErrHostPowerOperationActive })

	if err := s.recoverCrashedReplicationGuests(context.Background()); err != nil {
		t.Fatalf("crash recovery during a drain = %v, want a silent skip", err)
	}
	if err := s.handleReplicationJob(context.Background(), replicationJobPayload{PolicyID: 1}); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("replication job = %v, want a retryable refusal", err)
	}
	if err := s.handleBackupJobQueue(context.Background(), backupJobPayload{JobID: 1}); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("backup job = %v, want a retryable refusal", err)
	}
	if err := s.handleRestoreJobQueue(context.Background(), restoreJobPayload{JobID: 1}); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("restore job = %v, want a retryable refusal", err)
	}
}
