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
)

func TestReadinessV3OrdersByTheOwnersClock(t *testing.T) {
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	if got := fsm.Protocol("replication_target_readiness", "update_v3"); got != ReplicationReadinessClockProtocol || ClusterProtocol < got {
		t.Fatalf("update_v3 protocol=%d ClusterProtocol=%d", got, ClusterProtocol)
	}

	db := newClusterModelTestDB(t)
	leaderStamp := time.Now().UTC()
	if err := db.Create(&ReplicationPolicy{
		ID: 3, Name: "clock", GuestType: ReplicationGuestTypeJail, GuestID: 30,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 2, CronExpr: "* * * * *", Enabled: true,
		ProtectionState: ReplicationProtectionStateInitializing,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationPolicyTarget{
		PolicyID: 3, NodeID: "node-b", Weight: 100, OwnerEpoch: 2, UpdatedAt: leaderStamp,
	}).Error; err != nil {
		t.Fatal(err)
	}
	ownerClock := leaderStamp.Add(-30 * time.Second)
	update := ReplicationTargetReadinessUpdate{PolicyID: 3, NodeID: "node-b", ExpectedOwnerEpoch: 2, EvaluatedAt: ownerClock}

	first := update
	if err := updateReplicationTargetReadinessV3(db, &first); err != nil {
		t.Fatalf("v3 must accept an owner whose clock lags the leader: %v", err)
	}
	older := update
	older.EvaluatedAt = ownerClock.Add(-time.Second)
	older.LastError = "older"
	if err := updateReplicationTargetReadinessV3(db, &older); err == nil || !strings.Contains(err.Error(), "readiness_stale") {
		t.Fatalf("v3 still rejects an older evaluation from the same owner, got %v", err)
	}
	newer := update
	newer.EvaluatedAt = ownerClock.Add(time.Second)
	if err := updateReplicationTargetReadinessV3(db, &newer); err != nil {
		t.Fatalf("a newer evaluation is accepted: %v", err)
	}
	var target ReplicationPolicyTarget
	if err := db.First(&target, "policy_id = ? AND node_id = ?", 3, "node-b").Error; err != nil {
		t.Fatal(err)
	}
	if target.ReadinessEvaluatedAt == nil || !target.ReadinessEvaluatedAt.Equal(NormalizeCommandTime(newer.EvaluatedAt)) {
		t.Fatalf("readiness_evaluated_at = %v", target.ReadinessEvaluatedAt)
	}
}

func TestReadinessOrderingSurvivesAPolicyEditThatKeepsReadiness(t *testing.T) {
	db := newClusterModelTestDB(t)
	policy := ReplicationPolicy{
		ID: 4, Name: "edit", GuestType: ReplicationGuestTypeJail, GuestID: 40,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 2, CronExpr: "* * * * *", Enabled: true,
		ProtectionState: ReplicationProtectionStateInitializing,
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationPolicyTarget{PolicyID: 4, NodeID: "node-b", Weight: 100, OwnerEpoch: 2}).Error; err != nil {
		t.Fatal(err)
	}
	evaluated := time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	newer := ReplicationTargetReadinessUpdate{
		PolicyID: 4, NodeID: "node-b", ExpectedOwnerEpoch: 2, EvaluatedAt: evaluated, LastError: "target_unreachable",
	}
	if err := updateReplicationTargetReadinessV3(db, &newer); err != nil {
		t.Fatal(err)
	}

	policy.Description = "renamed only"
	edit := ReplicationPolicyPayload{Policy: policy, Targets: []ReplicationPolicyTarget{{NodeID: "node-b", Weight: 100}}, ExpectedOwnerEpoch: 2}
	if err := updateReplicationPolicy(db, &edit); err != nil {
		t.Fatal(err)
	}
	var target ReplicationPolicyTarget
	if err := db.First(&target, "policy_id = ? AND node_id = ?", 4, "node-b").Error; err != nil {
		t.Fatal(err)
	}
	if target.ReadinessEvaluatedAt == nil || !target.ReadinessEvaluatedAt.Equal(evaluated) {
		t.Fatalf("an edit that keeps readiness must keep its evaluation time, got %v", target.ReadinessEvaluatedAt)
	}

	older := ReplicationTargetReadinessUpdate{
		PolicyID: 4, NodeID: "node-b", ExpectedOwnerEpoch: 2, EvaluatedAt: evaluated.Add(-time.Minute), LastError: "older",
	}
	if err := updateReplicationTargetReadinessV3(db, &older); err == nil || !strings.Contains(err.Error(), "readiness_stale") {
		t.Fatalf("an evaluation older than the kept one must stay stale after the edit, got %v", err)
	}
}
