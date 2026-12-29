// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/replicationguard"
	"gorm.io/gorm"
)

func markCommittedGeneration(t *testing.T, db *gorm.DB, nodeID string, promoting bool) {
	t.Helper()
	now := time.Now().UTC()
	updates := map[string]any{
		"ready":                   false,
		"generation_id":           "generation-2",
		"manifest_hash":           "manifest-2",
		"completed_dataset_count": 0,
		"last_verified_at":        nil,
		"ready_until":             nil,
		"last_error":              "replication_generation_commit_in_progress",
		"committed_generation_id": "generation-1",
		"committed_owner_epoch":   uint64(1),
		"committed_manifest_hash": "manifest-1",
		"committed_dataset_count": 2,
		"committed_verified_at":   now.Add(-time.Minute),
		"committed_ready_until":   now.Add(time.Hour),
	}
	if promoting {
		updates["promoting_since"] = now
	}
	if err := db.Model(&ReplicationPolicyTarget{}).
		Where("policy_id = ? AND node_id = ?", 1, nodeID).
		Updates(updates).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplicationOwnershipTransitionV2AcceptsCommittedGeneration(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	markCommittedGeneration(t, db, "node-2", false)

	v1 := payload
	if err := applyReplicationOwnershipTransition(db, &v1); err == nil ||
		!strings.Contains(err.Error(), "replication_force_target_generation_changed") {
		t.Fatalf("v1 commit should only trust the legacy readiness columns, got %v", err)
	}
	v2 := payload
	if err := applyReplicationOwnershipTransitionV2(db, &v2); err != nil {
		t.Fatalf("v2 commit should accept the committed generation: %v", err)
	}
	var policy ReplicationPolicy
	if err := db.Preload("Targets").First(&policy, 1).Error; err != nil {
		t.Fatal(err)
	}
	if policy.ActiveNodeID != "node-2" || policy.OwnerEpoch != 2 {
		t.Fatalf("ownership not moved: %+v", policy)
	}
	for _, target := range policy.Targets {
		if target.CommittedGenerationID != "" || target.CommittedOwnerEpoch != 0 || target.PromotingSince != nil {
			t.Fatalf("rotated target kept committed evidence from the old epoch: %+v", target)
		}
	}
}

func TestReplicationOwnershipTransitionV2RejectsPromotingTarget(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	markCommittedGeneration(t, db, "node-2", true)

	if err := applyReplicationOwnershipTransitionV2(db, &payload); err == nil ||
		!strings.Contains(err.Error(), "replication_force_target_generation_changed") {
		t.Fatalf("a target mid-promote must not be promoted, got %v", err)
	}
	if err := db.Model(&ReplicationPolicyTarget{}).Where("policy_id = ?", 1).
		Updates(map[string]any{
			"ready": true, "generation_id": "generation-1", "manifest_hash": "manifest-1",
			"completed_dataset_count": 2, "last_verified_at": time.Now().UTC(),
			"ready_until": time.Now().UTC().Add(time.Hour),
		}).Error; err != nil {
		t.Fatal(err)
	}
	if err := applyReplicationOwnershipTransitionV2(db, &payload); err == nil {
		t.Fatal("legacy readiness must not override an unresolved promote")
	}
}

func TestReplicationOwnershipTransitionV2AbandonsPreviousRunSlot(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	now := time.Now().UTC()
	if err := db.Create(&ReplicationRunOperation{
		PolicyID: 1, Token: "slot-1", State: "running", HolderNodeID: "node-1",
		ScheduleRevision: 3, OwnerEpoch: 1, AcquiredAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	payload := ownershipCommitPayload()
	if err := applyReplicationOwnershipTransitionV2(db, &payload); err != nil {
		t.Fatalf("commit: %v", err)
	}
	var slots int64
	db.Model(&ReplicationRunOperation{}).Where("policy_id = ?", 1).Count(&slots)
	if slots != 0 {
		t.Fatalf("previous owner's run slot was not released")
	}
	var receipt ScheduledRunReceipt
	if err := db.Where("token = ?", "slot-1").First(&receipt).Error; err != nil {
		t.Fatalf("abandoned slot has no receipt: %v", err)
	}
	if receipt.Applied || receipt.Status != "interrupted" || receipt.HolderNodeID != "node-1" {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	err := CompleteReplicationPolicyRunTxn(db, &ReplicationPolicyRunResult{
		PolicyID: 1, Token: "slot-1", HolderNodeID: "node-1", ScheduleRevision: 3,
		OwnerEpoch: 1, LastStatus: "success", CompletedAt: now.Add(time.Minute),
	})
	if err == nil || !strings.Contains(err.Error(), "scheduled_run_receipt_token_conflict") {
		t.Fatalf("a late result for the abandoned slot must be rejected permanently, got %v", err)
	}
}

func seedReadinessPolicy(t *testing.T, db *gorm.DB) {
	t.Helper()
	policy := replicationGuestOperationPolicy(1, 101, true)
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationPolicyTarget{PolicyID: 1, NodeID: "node-b", Weight: 100}).Error; err != nil {
		t.Fatal(err)
	}
}

func readTarget(t *testing.T, db *gorm.DB) ReplicationPolicyTarget {
	t.Helper()
	var target ReplicationPolicyTarget
	if err := db.Where("policy_id = ? AND node_id = ?", 1, "node-b").First(&target).Error; err != nil {
		t.Fatal(err)
	}
	return target
}

func TestReplicationTargetReadinessV2CommittedOps(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{})
	seedReadinessPolicy(t, db)
	base := time.Now().UTC().Truncate(time.Second)
	step := 0
	at := func() time.Time {
		step++
		return base.Add(time.Duration(step) * time.Second)
	}
	verified := base
	readyUntil := base.Add(time.Hour)

	evaluatedAt := at()
	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: evaluatedAt,
		Ready: true, GenerationID: "g1", ManifestHash: "m1",
		RequiredDatasetCount: 2, CompletedDatasetCount: 2,
		LastVerifiedAt: &verified, ReadyUntil: &readyUntil,
		Committed: ReplicationTargetCommittedRecord,
	}); err != nil {
		t.Fatalf("record: %v", err)
	}
	target := readTarget(t, db)
	if target.CommittedGenerationID != "g1" || target.CommittedManifestHash != "m1" ||
		target.CommittedDatasetCount != 2 || target.CommittedOwnerEpoch != 1 ||
		target.CommittedVerifiedAt == nil || target.CommittedReadyUntil == nil {
		t.Fatalf("committed evidence not recorded: %+v", target)
	}
	if !target.UpdatedAt.UTC().Equal(NormalizeCommandTime(evaluatedAt)) {
		t.Fatalf("updated_at %s must come from the command, not the local clock", target.UpdatedAt)
	}

	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		LastError: "replication_generation_attempt_in_progress",
	}); err != nil {
		t.Fatalf("in progress: %v", err)
	}
	target = readTarget(t, db)
	if target.Ready || target.CommittedGenerationID != "g1" {
		t.Fatalf("an attempt must clear legacy readiness and keep the committed copy: %+v", target)
	}

	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		Committed: ReplicationTargetCommittedPromoting,
	}); err != nil {
		t.Fatalf("promoting: %v", err)
	}
	if readTarget(t, db).PromotingSince == nil {
		t.Fatal("promoting marker not set")
	}

	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		Committed: ReplicationTargetCommittedSettled,
	}); err != nil {
		t.Fatalf("settled: %v", err)
	}
	target = readTarget(t, db)
	if target.PromotingSince != nil || target.CommittedGenerationID != "g1" {
		t.Fatalf("settle must clear the marker and keep the committed copy: %+v", target)
	}

	if err := updateReplicationTargetReadiness(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		Committed: ReplicationTargetCommittedClear,
	}); err != nil {
		t.Fatalf("v1: %v", err)
	}
	if readTarget(t, db).CommittedGenerationID != "g1" {
		t.Fatal("the v1 handler must ignore the committed op")
	}

	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		Committed: ReplicationTargetCommittedClear,
	}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	target = readTarget(t, db)
	if target.CommittedGenerationID != "" || target.CommittedVerifiedAt != nil {
		t.Fatalf("clear left committed evidence: %+v", target)
	}

	if err := updateReplicationTargetReadinessV2(db, &ReplicationTargetReadinessUpdate{
		PolicyID: 1, NodeID: "node-b", ExpectedOwnerEpoch: 1, EvaluatedAt: at(),
		GenerationID: "g2", ManifestHash: "m2", RequiredDatasetCount: 2,
		Committed: ReplicationTargetCommittedRecord,
	}); err == nil {
		t.Fatal("record must require a ready assessment")
	}
}

func seedLeasePolicies(t *testing.T, db *gorm.DB, guestIDs ...uint) {
	t.Helper()
	for i, guestID := range guestIDs {
		policy := replicationGuestOperationPolicy(uint(i+1), guestID, true)
		policy.Name = "lease-" + strings.Repeat("x", i+1)
		if err := db.Create(&policy).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func leaseFor(policyID, guestID uint, owner string, version uint64) ReplicationLease {
	return ReplicationLease{
		PolicyID: policyID, GuestType: ReplicationGuestTypeVM, GuestID: guestID,
		OwnerNodeID: owner, OwnerEpoch: 1, ExpiresAt: time.Now().Add(time.Minute), Version: version,
	}
}

func TestReplicationLeaseBatchV2SkipsInvalidEntries(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationLease{}, &ReplicationGuestOperation{})
	replicationguard.MarkGuestOperationSchemaReady(db)
	seedLeasePolicies(t, db, 100, 200, 300, 400)
	now := time.Now().UTC()
	for _, operation := range []ReplicationGuestOperation{
		{GuestType: ReplicationGuestTypeVM, GuestID: 200, Operation: ReplicationGuestOperationMigration,
			State: "acquired", Token: "migrate", OwnerNodeID: "node-a", TargetNodeID: "node-b", AcquiredAt: now},
		{GuestType: ReplicationGuestTypeVM, GuestID: 300, Operation: ReplicationGuestOperationRestore,
			State: "acquired", Token: "restore-own", OwnerNodeID: "node-a", TargetNodeID: "node-a", AcquiredAt: now},
		{GuestType: ReplicationGuestTypeVM, GuestID: 400, Operation: ReplicationGuestOperationRestore,
			State: "acquired", Token: "restore-other", OwnerNodeID: "node-z", TargetNodeID: "node-z", AcquiredAt: now},
	} {
		if err := db.Create(&operation).Error; err != nil {
			t.Fatal(err)
		}
	}

	batch := []ReplicationLease{
		leaseFor(1, 100, "node-a", 5),
		leaseFor(2, 200, "node-a", 5),
		leaseFor(3, 300, "node-a", 5),
		leaseFor(4, 400, "node-a", 5),
		leaseFor(1, 999, "node-a", 6),
	}
	v1 := append([]ReplicationLease(nil), batch...)
	err := db.Transaction(func(tx *gorm.DB) error {
		for i := range v1 {
			if err := upsertReplicationLease(tx, &v1[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		t.Fatal("v1 batch semantics must still fail on a guest operation")
	}

	if err := upsertReplicationLeasesBatchV2(db, &batch); err != nil {
		t.Fatalf("v2 batch: %v", err)
	}
	var leases []ReplicationLease
	if err := db.Order("policy_id").Find(&leases).Error; err != nil {
		t.Fatal(err)
	}
	got := map[uint]uint64{}
	for _, lease := range leases {
		got[lease.PolicyID] = lease.Version
	}
	if len(got) != 2 || got[1] != 5 || got[3] != 5 {
		t.Fatalf("expected renewals for policies 1 and 3 only, got %v", got)
	}

	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).Update("relinquished_owner_epoch", 1).Error; err != nil {
		t.Fatal(err)
	}
	relinquished := []ReplicationLease{leaseFor(1, 100, "node-a", 9)}
	if err := upsertReplicationLeasesBatchV2(db, &relinquished); err != nil {
		t.Fatal(err)
	}
	var lease ReplicationLease
	db.Where("policy_id = ?", 1).First(&lease)
	if lease.Version != 5 {
		t.Fatalf("a relinquished epoch must not be renewed, version=%d", lease.Version)
	}
}

func TestReplicationLeaseRelinquishAndReclaim(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationLease{})
	seedLeasePolicies(t, db, 100)
	if err := db.Create(&ReplicationLease{
		PolicyID: 1, GuestType: ReplicationGuestTypeVM, GuestID: 100,
		OwnerNodeID: "node-a", OwnerEpoch: 1, Version: 3, ExpiresAt: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}

	if err := relinquishReplicationLease(db, &ReplicationLeaseRelinquish{
		PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 1,
	}); err == nil {
		t.Fatal("relinquish must require a verified stopped guest")
	}
	if err := relinquishReplicationLease(db, &ReplicationLeaseRelinquish{
		PolicyID: 1, OwnerNodeID: "node-b", OwnerEpoch: 1, GuestStopped: true,
	}); err == nil || !strings.Contains(err.Error(), "replication_relinquish_owner_mismatch") {
		t.Fatalf("only the owner may relinquish, got %v", err)
	}
	if err := relinquishReplicationLease(db, &ReplicationLeaseRelinquish{
		PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 1, GuestStopped: true, Reason: "pool_tank_faulted",
	}); err != nil {
		t.Fatalf("relinquish: %v", err)
	}
	var policy ReplicationPolicy
	db.First(&policy, 1)
	var lease ReplicationLease
	db.Where("policy_id = ?", 1).First(&lease)
	if policy.RelinquishedOwnerEpoch != 1 || lease.ExpiresAt.After(time.Now()) || lease.Version != 3 {
		t.Fatalf("relinquish not applied: policy=%+v lease=%+v", policy, lease)
	}

	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).
		Update("transition_state", ReplicationTransitionStateDemoting).Error; err != nil {
		t.Fatal(err)
	}
	if err := relinquishReplicationLease(db, &ReplicationLeaseRelinquish{
		PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 1, Reclaim: true,
	}); err == nil {
		t.Fatal("reclaim must be refused while a transition is in flight")
	}
	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).
		Update("transition_state", ReplicationTransitionStateNone).Error; err != nil {
		t.Fatal(err)
	}
	if err := relinquishReplicationLease(db, &ReplicationLeaseRelinquish{
		PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 1, Reclaim: true,
	}); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	db.First(&policy, 1)
	if policy.RelinquishedOwnerEpoch != 0 {
		t.Fatalf("reclaim did not clear the marker: %+v", policy)
	}
}

func TestReplicationPolicyV1IgnoresV2Fields(t *testing.T) {
	db := newClusterModelTestDB(t,
		&ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &ReplicationGuestOperation{},
		&ReplicationGuestOperationReceipt{}, &ReplicationEvent{}, &GuestIdentityClaim{},
	)
	policy := replicationGuestOperationPolicy(1, 101, true)
	policy.PoolDegradedFailover = true
	policy.RelinquishedOwnerEpoch = 7
	if err := upsertReplicationPolicy(db, &policy, []ReplicationPolicyTarget{{
		NodeID: "node-b", CommittedGenerationID: "payload", CommittedOwnerEpoch: 1,
	}}); err != nil {
		t.Fatal(err)
	}
	var stored ReplicationPolicy
	db.Preload("Targets").First(&stored, 1)
	if stored.PoolDegradedFailover || stored.RelinquishedOwnerEpoch != 0 {
		t.Fatalf("v1 create took v2 fields from the payload: %+v", stored)
	}
	if stored.Targets[0].CommittedGenerationID != "" {
		t.Fatalf("committed evidence came from the payload: %+v", stored.Targets[0])
	}

	policy.PoolDegradedFailover = true
	if err := upsertReplicationPolicyVersion(db, &policy, []ReplicationPolicyTarget{{NodeID: "node-b"}}, true); err != nil {
		t.Fatal(err)
	}
	db.First(&stored, 1)
	if !stored.PoolDegradedFailover || stored.RelinquishedOwnerEpoch != 0 {
		t.Fatalf("v2 create: %+v", stored)
	}

	now := time.Now().UTC()
	if err := db.Model(&ReplicationPolicyTarget{}).Where("policy_id = ?", 1).Updates(map[string]any{
		"committed_generation_id": "g1", "committed_owner_epoch": 1, "committed_manifest_hash": "m1",
		"committed_dataset_count": 1, "committed_verified_at": now, "committed_ready_until": now.Add(time.Hour),
	}).Error; err != nil {
		t.Fatal(err)
	}
	edit := ReplicationPolicyPayload{Policy: policy, Targets: []ReplicationPolicyTarget{{NodeID: "node-b", Weight: 100}}, ExpectedOwnerEpoch: 1}
	edit.Policy.PoolDegradedFailover = false
	if err := updateReplicationPolicy(db, &edit); err != nil {
		t.Fatal(err)
	}
	db.Preload("Targets").First(&stored, 1)
	if !stored.PoolDegradedFailover {
		t.Fatal("v1 update must not write the v2 column")
	}
	if stored.Targets[0].CommittedGenerationID != "g1" {
		t.Fatalf("an unchanged target lost its committed copy: %+v", stored.Targets[0])
	}

	edit.Targets = []ReplicationPolicyTarget{{NodeID: "node-b", Weight: 50}}
	if err := updateReplicationPolicyVersion(db, &edit, true); err != nil {
		t.Fatal(err)
	}
	db.Preload("Targets").First(&stored, 1)
	if stored.PoolDegradedFailover {
		t.Fatal("v2 update must write the v2 column")
	}
	if stored.Targets[0].CommittedGenerationID != "" {
		t.Fatalf("a reconfigured target kept its committed copy: %+v", stored.Targets[0])
	}
}

func TestReplicationV2ActionsRequireProtocol6(t *testing.T) {
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	if ClusterProtocol < ReplicationV2Protocol || ReplicationV2Protocol != 6 {
		t.Fatalf("ClusterProtocol=%d ReplicationV2Protocol=%d", ClusterProtocol, ReplicationV2Protocol)
	}
	for _, action := range [][2]string{
		{"replication_lease", "upsert_batch_v2"},
		{"replication_lease", "relinquish"},
		{"replication_target_readiness", "update_v2"},
		{"replication_ownership_transition", "commit_v2"},
		{"replication_policy", "create_v2"},
		{"replication_policy", "update_v2"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got != ReplicationV2Protocol {
			t.Fatalf("%s/%s protocol=%d", action[0], action[1], got)
		}
	}
	for _, action := range [][2]string{
		{"replication_lease", "upsert_batch"},
		{"replication_target_readiness", "update"},
		{"replication_ownership_transition", "commit"},
		{"replication_policy", "create"},
		{"replication_policy", "update"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got != 1 {
			t.Fatalf("%s/%s protocol=%d, want 1", action[0], action[1], got)
		}
	}
}

func TestReplicationLeaseRenewalSkipReasonMatchesTheFSM(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationLease{}, &ReplicationGuestOperation{})
	replicationguard.MarkGuestOperationSchemaReady(db)
	seedLeasePolicies(t, db, 100, 200)
	if err := db.Create(&ReplicationGuestOperation{GuestType: ReplicationGuestTypeVM, GuestID: 200,
		Operation: ReplicationGuestOperationMigration, State: "acquired", Token: "migrate",
		OwnerNodeID: "node-a", TargetNodeID: "node-b", AcquiredAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lease ReplicationLease
		want  string
	}{
		{leaseFor(1, 100, "node-a", 5), ""},
		{leaseFor(1, 100, "node-b", 5), "owner_mismatch"},
		{leaseFor(1, 999, "node-a", 5), "policy_mismatch"},
		{leaseFor(2, 200, "node-a", 5), "guest_operation_in_progress"},
		{leaseFor(9, 100, "node-a", 5), "policy_missing"},
	} {
		got, err := ReplicationLeaseRenewalSkipReason(db, tc.lease)
		if err != nil || got != tc.want {
			t.Fatalf("policy %d owner %s: got %q (%v), want %q", tc.lease.PolicyID, tc.lease.OwnerNodeID, got, err, tc.want)
		}
	}
	batch := []ReplicationLease{leaseFor(1, 100, "node-a", 5)}
	if err := upsertReplicationLeasesBatchV2(db, &batch); err != nil {
		t.Fatal(err)
	}
	if got, _ := ReplicationLeaseRenewalSkipReason(db, leaseFor(1, 100, "node-a", 5)); got != "stale_lease_version" {
		t.Fatalf("a repeated version is skipped, got %q", got)
	}
	var count int64
	db.Model(&ReplicationLease{}).Count(&count)
	if count != 1 {
		t.Fatalf("the skip check must not write, leases=%d", count)
	}
}
