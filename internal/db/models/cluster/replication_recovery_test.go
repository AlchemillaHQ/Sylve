// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestReplicationRecoveryActionsRequireProtocol9(t *testing.T) {
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	if ClusterProtocol < ReplicationRecoveryProtocol || ReplicationRecoveryProtocol != 9 {
		t.Fatalf("ClusterProtocol=%d ReplicationRecoveryProtocol=%d", ClusterProtocol, ReplicationRecoveryProtocol)
	}
	for _, action := range [][2]string{
		{"replication_policy_transition", "abort"},
		{"replication_policy", "force_delete"},
		{"replication_protection_state", "cancel_delete"},
		{"replication_policy_target", "remove"},
		{"replication_policy_schedule", "abandon"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got != ReplicationRecoveryProtocol {
			t.Fatalf("%s/%s protocol=%d", action[0], action[1], got)
		}
	}
}

func TestAbortReplicationPolicyTransition(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	abort := ReplicationPolicyTransitionAbort{PolicyID: 1, RunID: "run-1", ExpectedOwnerEpoch: 1, Error: "catchup_failed"}

	notDemoted := abort
	if err := abortReplicationPolicyTransitionTxn(db, &notDemoted); err == nil ||
		!strings.Contains(err.Error(), "replication_transition_predecessor_mismatch") {
		t.Fatalf("nothing to roll back before the owner was demoted, got %v", err)
	}
	demotedAt := time.Now().UTC()
	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).Update("transition_demoted_at", demotedAt).Error; err != nil {
		t.Fatal(err)
	}

	wrongRun := abort
	wrongRun.RunID = "run-2"
	if err := abortReplicationPolicyTransitionTxn(db, &wrongRun); err == nil ||
		!strings.Contains(err.Error(), "replication_transition_run_mismatch") {
		t.Fatalf("an abort for another run must be refused, got %v", err)
	}
	wrongEpoch := abort
	wrongEpoch.ExpectedOwnerEpoch = 2
	if err := abortReplicationPolicyTransitionTxn(db, &wrongEpoch); err == nil ||
		!strings.Contains(err.Error(), "replication_transition_predecessor_mismatch") {
		t.Fatalf("an abort after ownership changed must be refused, got %v", err)
	}

	if err := abortReplicationPolicyTransitionTxn(db, &abort); err != nil {
		t.Fatal(err)
	}
	var policy ReplicationPolicy
	if err := db.First(&policy, 1).Error; err != nil {
		t.Fatal(err)
	}
	if policy.TransitionState != ReplicationTransitionStateRollingBack || policy.TransitionError != "catchup_failed" {
		t.Fatalf("aborted policy = state %q error %q", policy.TransitionState, policy.TransitionError)
	}
	if !ReplicationTransitionAbortedBeforePromotion(&policy) {
		t.Fatal("an aborted run with the source still owning is a pre-promotion rollback")
	}
	replay := abort
	if err := abortReplicationPolicyTransitionTxn(db, &replay); err != nil {
		t.Fatalf("replaying the abort must be idempotent: %v", err)
	}
	if !replicationTransitionStateAdvanceAllowed(policy.TransitionState, ReplicationTransitionStateFailed) {
		t.Fatal("a committed rollback must be allowed to finish as failed")
	}
}

func TestAbortRefusedAfterPromotion(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).Updates(map[string]any{
		"transition_state":      ReplicationTransitionStatePromoting,
		"transition_demoted_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	abort := ReplicationPolicyTransitionAbort{PolicyID: 1, RunID: "run-1", ExpectedOwnerEpoch: 1}
	if err := abortReplicationPolicyTransitionTxn(db, &abort); err == nil ||
		!strings.Contains(err.Error(), "replication_transition_invalid_predecessor_state") {
		t.Fatalf("a promoted run can't be aborted, got %v", err)
	}
	promoted := ReplicationPolicy{
		TransitionState:        ReplicationTransitionStateRollingBack,
		ActiveNodeID:           "node-1",
		TransitionSourceNodeID: "node-2",
		TransitionTargetNodeID: "node-1",
	}
	if ReplicationTransitionAbortedBeforePromotion(&promoted) {
		t.Fatal("a rollback after promotion has the target as owner, not the source")
	}
}

func seedIdleRecoveryPolicy(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Now().UTC()
	if err := db.Create(&ReplicationPolicy{
		ID: 7, Name: "lost-owner", GuestType: ReplicationGuestTypeJail, GuestID: 77,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 3,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverManual, CronExpr: "*/5 * * * *", Enabled: true,
		ProtectionState: ReplicationProtectionStateDeleting, TransitionState: ReplicationTransitionStateCompleted,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, node := range []string{"node-b", "node-c"} {
		if err := db.Create(&ReplicationPolicyTarget{
			PolicyID: 7, NodeID: node, Weight: 100, Ready: true, GenerationID: "g1", OwnerEpoch: 3, ManifestHash: "m1",
			RequiredDatasetCount: 1, CompletedDatasetCount: 1, LastVerifiedAt: &now, ReadyUntil: ptrTime(now.Add(time.Hour)),
			CommittedGenerationID: "g1", CommittedOwnerEpoch: 3, CommittedManifestHash: "m1", CommittedDatasetCount: 1,
			CommittedVerifiedAt: &now, CommittedReadyUntil: ptrTime(now.Add(time.Hour)),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestForceDeleteReleasesTheDeadOwner(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedIdleRecoveryPolicy(t, db)
	now := time.Now().UTC()
	if err := db.Create(&ReplicationRunOperation{
		PolicyID: 7, Token: "slot-1", HolderNodeID: "node-a", OwnerEpoch: 3,
		State: ReplicationRunOperationRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationGuestOperation{
		GuestType: ReplicationGuestTypeJail, GuestID: 77, Operation: ReplicationGuestOperationRestore,
		State: "running", Token: "op-1", OwnerNodeID: "node-a", TargetNodeID: "node-a", TaskID: 1, AcquiredAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationLease{
		PolicyID: 7, GuestType: ReplicationGuestTypeJail, GuestID: 77, OwnerNodeID: "node-a", OwnerEpoch: 3,
		Version: 4, ExpiresAt: now.Add(time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	stale := ReplicationPolicyForceDelete{PolicyID: 7, ExpectedOwnerEpoch: 2}
	if err := forceDeleteReplicationPolicyTxn(db, &stale); err == nil ||
		!strings.Contains(err.Error(), "replication_policy_owner_epoch_mismatch") {
		t.Fatalf("a stale force delete must be refused, got %v", err)
	}
	if err := forceDeleteReplicationPolicyTxn(db, &ReplicationPolicyForceDelete{
		PolicyID: 7, ExpectedOwnerEpoch: 3, RequestedBy: "admin", Reason: "owner lost",
	}); err != nil {
		t.Fatal(err)
	}
	for name, model := range map[string]any{
		"policy": &ReplicationPolicy{}, "targets": &ReplicationPolicyTarget{}, "leases": &ReplicationLease{},
		"run slots": &ReplicationRunOperation{}, "guest operations": &ReplicationGuestOperation{},
	} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("%s left behind: %d %v", name, count, err)
		}
	}
	var receipt ScheduledRunReceipt
	if err := db.First(&receipt, "token = ?", "slot-1").Error; err != nil || receipt.Status != "interrupted" {
		t.Fatalf("the abandoned run slot needs an interrupted receipt: %+v %v", receipt, err)
	}
	tombstones, err := ReplicationPolicyTombstones(db)
	if err != nil || len(tombstones) != 1 {
		t.Fatalf("tombstones = %+v %v", tombstones, err)
	}
	if got := tombstones[0]; got.OwnerNodeID != "node-a" || got.OwnerEpoch != 3 || got.GuestID != 77 || got.RequestedBy != "admin" {
		t.Fatalf("tombstone = %+v", got)
	}
}

func TestCancelDeleteResetsReadiness(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdleRecoveryPolicy(t, db)
	if err := cancelDeleteReplicationPolicyTxn(db, &ReplicationPolicyCancelDelete{PolicyID: 7, ExpectedOwnerEpoch: 3}); err != nil {
		t.Fatal(err)
	}
	var policy ReplicationPolicy
	if err := db.Preload("Targets").First(&policy, 7).Error; err != nil {
		t.Fatal(err)
	}
	if policy.ProtectionState != ReplicationProtectionStateInitializing {
		t.Fatalf("protection = %q", policy.ProtectionState)
	}
	for _, target := range policy.Targets {
		if target.Ready || target.CommittedGenerationID != "" || target.CommittedOwnerEpoch != 0 {
			t.Fatalf("target kept its evidence after cancel: %+v", target)
		}
	}
	if err := cancelDeleteReplicationPolicyTxn(db, &ReplicationPolicyCancelDelete{PolicyID: 7, ExpectedOwnerEpoch: 3}); err == nil ||
		!strings.Contains(err.Error(), "replication_policy_not_deleting") {
		t.Fatalf("cancel needs a deleting policy, got %v", err)
	}
}

func TestRemoveReplicationPolicyTarget(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdleRecoveryPolicy(t, db)
	if err := removeReplicationPolicyTargetTxn(db, &ReplicationPolicyTargetRemoval{PolicyID: 7, NodeID: "node-a"}); err == nil ||
		!strings.Contains(err.Error(), "replication_target_removal_node_has_other_role") {
		t.Fatalf("the owner is not a removable target, got %v", err)
	}
	if err := removeReplicationPolicyTargetTxn(db, &ReplicationPolicyTargetRemoval{PolicyID: 7, NodeID: "node-z"}); err != nil {
		t.Fatalf("removing a node that isn't a target is a no-op: %v", err)
	}
	if err := removeReplicationPolicyTargetTxn(db, &ReplicationPolicyTargetRemoval{PolicyID: 7, NodeID: "node-b"}); err != nil {
		t.Fatal(err)
	}
	var policy ReplicationPolicy
	if err := db.Preload("Targets").First(&policy, 7).Error; err != nil {
		t.Fatal(err)
	}
	if len(policy.Targets) != 1 || policy.ProtectionState != ReplicationProtectionStateDeleting {
		t.Fatalf("after removing one target: targets=%d protection=%q", len(policy.Targets), policy.ProtectionState)
	}
	if err := removeReplicationPolicyTargetTxn(db, &ReplicationPolicyTargetRemoval{PolicyID: 7, NodeID: "node-c"}); err != nil {
		t.Fatalf("a lost last target must be removable so the policy can still be deleted: %v", err)
	}
	if err := db.Preload("Targets").First(&policy, 7).Error; err != nil {
		t.Fatal(err)
	}
	if len(policy.Targets) != 0 || policy.ProtectionState != ReplicationProtectionStateDeleting {
		t.Fatalf("a deleting policy stays deleting: targets=%d protection=%q", len(policy.Targets), policy.ProtectionState)
	}
}

func TestRemoveLastTargetLeavesPolicyInitializing(t *testing.T) {
	db := newClusterModelTestDB(t)
	seedIdleRecoveryPolicy(t, db)
	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 7).
		Update("protection_state", ReplicationProtectionStateArmed).Error; err != nil {
		t.Fatal(err)
	}
	for _, node := range []string{"node-b", "node-c"} {
		if err := removeReplicationPolicyTargetTxn(db, &ReplicationPolicyTargetRemoval{PolicyID: 7, NodeID: node}); err != nil {
			t.Fatal(err)
		}
	}
	var policy ReplicationPolicy
	if err := db.First(&policy, 7).Error; err != nil {
		t.Fatal(err)
	}
	if policy.ProtectionState != ReplicationProtectionStateInitializing {
		t.Fatalf("a policy with no targets left is not protected, got %q", policy.ProtectionState)
	}
}

func TestAbandonReplicationRunOperation(t *testing.T) {
	db := newClusterModelTestDB(t)
	seedIdleRecoveryPolicy(t, db)
	if err := db.Create(&ReplicationRunOperation{
		PolicyID: 7, Token: "slot-1", HolderNodeID: "node-a", OwnerEpoch: 3,
		State: ReplicationRunOperationRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	abandon := ReplicationRunOperationAbandon{PolicyID: 7, Token: "slot-1", OwnerEpoch: 3}
	if err := abandonReplicationRunOperationTxn(db, &abandon); err == nil ||
		!strings.Contains(err.Error(), "replication_run_operation_holder_still_active") {
		t.Fatalf("the live owner's run slot must not be abandoned, got %v", err)
	}
	wrongEpoch := abandon
	wrongEpoch.OwnerEpoch = 2
	if err := abandonReplicationRunOperationTxn(db, &wrongEpoch); err == nil ||
		!strings.Contains(err.Error(), "replication_run_operation_epoch_mismatch") {
		t.Fatalf("an abandon for another epoch must be refused, got %v", err)
	}
	if err := db.Create(&NodeFence{NodeID: "node-a", State: NodeFenceStateArmed}).Error; err != nil {
		t.Fatal(err)
	}
	if err := abandonReplicationRunOperationTxn(db, &abandon); err != nil {
		t.Fatalf("an armed-fenced holder's slot can be abandoned: %v", err)
	}
	var count int64
	if err := db.Model(&ReplicationRunOperation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("run slot left = %d %v", count, err)
	}
	var receipt ScheduledRunReceipt
	if err := db.First(&receipt, "token = ?", "slot-1").Error; err != nil ||
		receipt.Status != "interrupted" || receipt.Applied {
		t.Fatalf("receipt = %+v %v", receipt, err)
	}
	if err := abandonReplicationRunOperationTxn(db, &abandon); err != nil {
		t.Fatalf("replaying the abandon must be a no-op: %v", err)
	}
}

func TestAbandonRunOperationOfFormerOwner(t *testing.T) {
	db := newClusterModelTestDB(t)
	seedIdleRecoveryPolicy(t, db)
	if err := db.Create(&ReplicationRunOperation{
		PolicyID: 7, Token: "slot-old", HolderNodeID: "node-b", OwnerEpoch: 2,
		State: ReplicationRunOperationRunning,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := abandonReplicationRunOperationTxn(db, &ReplicationRunOperationAbandon{PolicyID: 7, Token: "slot-old", OwnerEpoch: 2}); err != nil {
		t.Fatalf("a former owner's slot can be abandoned: %v", err)
	}
}
