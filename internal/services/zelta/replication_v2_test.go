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
	"errors"
	"testing"
	"time"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
)

func committedOnlyTarget(nodeID, generation string, epoch uint64, verifiedAt time.Time, weight int) clusterModels.ReplicationPolicyTarget {
	readyUntil := verifiedAt.Add(10 * time.Minute)
	return clusterModels.ReplicationPolicyTarget{
		NodeID: nodeID, Weight: weight, Ready: false, OwnerEpoch: epoch,
		GenerationID: generation + "-next", ManifestHash: "manifest-" + generation + "-next",
		RequiredDatasetCount: 2, LastError: "replication_generation_attempt_in_progress",
		CommittedGenerationID: generation, CommittedOwnerEpoch: epoch,
		CommittedManifestHash: "manifest-" + generation, CommittedDatasetCount: 2,
		CommittedVerifiedAt: &verifiedAt, CommittedReadyUntil: &readyUntil,
	}
}

func TestReplicationTargetForcedEvidence(t *testing.T) {
	now := time.Now().UTC()
	legacy := readyReplicationTarget("node-b", "g2", 3, now, now.Add(time.Hour), 100)
	legacy.CommittedGenerationID, legacy.CommittedOwnerEpoch = "g1", 3
	evidence, ok := replicationTargetForcedEvidence(&legacy, 3)
	if !ok || evidence.GenerationID != "g2" {
		t.Fatalf("complete legacy readiness must win, got %+v ok=%v", evidence, ok)
	}

	committed := committedOnlyTarget("node-b", "g1", 3, now, 100)
	evidence, ok = replicationTargetForcedEvidence(&committed, 3)
	if !ok || evidence.GenerationID != "g1" || evidence.ManifestHash != "manifest-g1" || evidence.RootCount != 2 {
		t.Fatalf("committed copy must be usable during a run, got %+v ok=%v", evidence, ok)
	}
	if _, ok := replicationTargetForcedEvidence(&committed, 4); ok {
		t.Fatal("committed evidence from another epoch must not be used")
	}

	promoting := committed
	promoting.PromotingSince = &now
	if _, ok := replicationTargetForcedEvidence(&promoting, 3); ok {
		t.Fatal("a target mid-promote must not be promoted")
	}
	if !replicationTargetMayBePromoted(&promoting, 3) {
		t.Fatal("the fence check must still treat a mid-promote target as promotable")
	}

	empty := clusterModels.ReplicationPolicyTarget{NodeID: "node-c", OwnerEpoch: 3}
	if replicationTargetMayBePromoted(&empty, 3) {
		t.Fatal("a target with no evidence is not promotable")
	}
}

func TestForceFailoverSelectionUsesCommittedGeneration(t *testing.T) {
	now := time.Unix(2_000_000_000, 0).UTC()
	s := &Service{}
	s.setReplicationRuntimeClock(&fakeReplicationRuntimeClock{now: now})
	policy := &clusterModels.ReplicationPolicy{
		OwnerEpoch: 2,
		Targets: []clusterModels.ReplicationPolicyTarget{
			committedOnlyTarget("node-old", "old", 2, now.Add(-2*time.Hour), 900),
			committedOnlyTarget("node-new", "new", 2, now.Add(-time.Hour), 10),
			{NodeID: "node-empty", Weight: 1000, OwnerEpoch: 2},
		},
	}
	policy.Targets[1].PromotingSince = nil
	nodes := map[string]clusterModels.ClusterNode{
		"node-old":   {NodeUUID: "node-old", Status: "online"},
		"node-new":   {NodeUUID: "node-new", Status: "online"},
		"node-empty": {NodeUUID: "node-empty", Status: "online"},
	}
	got, err := s.selectFailoverTargetWithReadiness(policy, "owner", nodes, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "node-new" {
		t.Fatalf("selected %q, want the freshest committed copy node-new", got)
	}
	if err := s.validateUnsafeFailoverTargetGeneration(policy, "node-old"); err != nil {
		t.Fatalf("committed copy must satisfy forced validation: %v", err)
	}

	policy.Targets[1].PromotingSince = &now
	if err := s.validateUnsafeFailoverTargetGeneration(policy, "node-new"); err == nil {
		t.Fatal("a target mid-promote must fail forced validation")
	}
}

func TestBindForcedTransitionUsesCommittedGeneration(t *testing.T) {
	now := time.Now().UTC()
	policy := &clusterModels.ReplicationPolicy{
		OwnerEpoch: 5,
		Targets:    []clusterModels.ReplicationPolicyTarget{committedOnlyTarget("node-b", "g7", 5, now, 100)},
	}
	transition := clusterModels.ReplicationPolicyTransition{}
	if err := bindReplicationTransitionGenerationEvidence(policy, "node-b", &transition, false); err != nil {
		t.Fatal(err)
	}
	if transition.GenerationID != "g7" || transition.GenerationManifest != "manifest-g7" ||
		transition.GenerationOwnerEpoch != 5 || transition.GenerationRootCount != 2 {
		t.Fatalf("bound evidence: %+v", transition)
	}
	if err := bindReplicationTransitionGenerationEvidence(policy, "node-b", &transition, false); err != nil {
		t.Fatalf("re-binding the same evidence must succeed: %v", err)
	}
	if err := bindReplicationTransitionGenerationEvidence(policy, "node-b", &clusterModels.ReplicationPolicyTransition{RunID: "run"}, true); err == nil {
		t.Fatal("a safe transition must not fall back to the committed copy")
	}
}

func TestReplicationOwnerMayRunUnfencedConsidersCommittedCopy(t *testing.T) {
	now := time.Now().UTC()
	s := &Service{}
	policy := &clusterModels.ReplicationPolicy{
		ID: 1, OwnerEpoch: 2,
		Targets: []clusterModels.ReplicationPolicyTarget{committedOnlyTarget("node-b", "g1", 2, now, 100)},
	}
	if s.replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("an owner whose replica holds a committed copy must be fenced when it loses authority")
	}
}

func TestReplicationPoolCondition(t *testing.T) {
	for state, want := range map[gzfs.ZPoolState]string{
		"":                           replicationPoolConditionHealthy,
		gzfs.ZPoolStateOnline:        replicationPoolConditionHealthy,
		gzfs.ZPoolStateDegraded:      replicationPoolConditionDegraded,
		gzfs.ZPoolStateFaulted:       replicationPoolConditionBroken,
		gzfs.ZPoolStateUnavailible:   replicationPoolConditionBroken,
		gzfs.ZPoolStateRemoved:       replicationPoolConditionBroken,
		gzfs.ZPoolStateOffline:       replicationPoolConditionBroken,
		gzfs.ZPoolStateCorruptData:   replicationPoolConditionBroken,
		gzfs.ZPoolStateUnknown:       replicationPoolConditionBroken,
		gzfs.ZPoolState("SUSPENDED"): replicationPoolConditionBroken,
	} {
		if got := replicationPoolCondition(state); got != want {
			t.Fatalf("state %q: got %s, want %s", state, got, want)
		}
	}
}

func TestReplicationPoolHealthAction(t *testing.T) {
	manual := clusterModels.ReplicationFailoverManual
	safe := clusterModels.ReplicationFailoverAutoSafe
	force := clusterModels.ReplicationFailoverAutoForce
	degraded := replicationPoolConditionDegraded
	broken := replicationPoolConditionBroken
	cases := []struct {
		name        string
		mode        string
		condition   string
		sustained   bool
		optIn       bool
		coolingDown bool
		want        replicationPoolAction
	}{
		{"healthy clears", force, replicationPoolConditionHealthy, false, false, false, replicationPoolActionClear},
		{"brief fault waits", force, broken, false, false, false, replicationPoolActionNone},
		{"degraded warns by default", force, degraded, true, false, false, replicationPoolActionWarnDegraded},
		{"degraded opt-in hands off", safe, degraded, true, true, false, replicationPoolActionHandoff},
		{"degraded opt-in respects cooldown", force, degraded, true, true, true, replicationPoolActionWarnDegraded},
		{"degraded opt-in ignored for manual", manual, degraded, true, true, false, replicationPoolActionWarnDegraded},
		{"broken manual warns", manual, broken, true, false, false, replicationPoolActionWarnBroken},
		{"broken auto_safe warns", safe, broken, true, false, false, replicationPoolActionWarnBroken},
		{"broken auto_force relinquishes", force, broken, true, false, false, replicationPoolActionRelinquish},
	}
	for _, tc := range cases {
		if got := replicationPoolHealthAction(tc.mode, tc.condition, tc.sustained, tc.optIn, tc.coolingDown); got != tc.want {
			t.Fatalf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestCapacityHandoffTargetSkipsFullReplicas(t *testing.T) {
	db := newZeltaServiceTestDB(t, &clusterModels.ClusterNode{})
	s := newTestZeltaService(db)
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "owner", Hostname: "owner", Status: "online", DiskUsage: 95},
		{NodeUUID: "heavy", Hostname: "heavy", Status: "online", DiskUsage: 85},
		{NodeUUID: "roomy", Hostname: "roomy", Status: "online", DiskUsage: 40},
		{NodeUUID: "down", Hostname: "down", Status: "offline", DiskUsage: 1},
	} {
		if err := db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	policy := &clusterModels.ReplicationPolicy{
		ActiveNodeID: "owner", SourceNodeID: "owner", OwnerEpoch: 1,
		Targets: []clusterModels.ReplicationPolicyTarget{
			{NodeID: "heavy", Weight: 500},
			{NodeID: "down", Weight: 400},
			{NodeID: "roomy", Weight: 100},
		},
	}
	got, err := s.capacityHandoffTarget(policy, 90)
	if err != nil {
		t.Fatal(err)
	}
	if got != "roomy" {
		t.Fatalf("got %q, want the online replica below the threshold minus margin", got)
	}
	got, err = s.capacityHandoffTarget(policy, 45)
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Fatalf("got %q, want no target when every replica is too full", got)
	}
}

func loadAttemptTarget(t *testing.T, s *Service, id uint) clusterModels.ReplicationPolicyTarget {
	t.Helper()
	var target clusterModels.ReplicationPolicyTarget
	if err := s.DB.First(&target, id).Error; err != nil {
		t.Fatal(err)
	}
	return target
}

func seedCommittedCopy(t *testing.T, s *Service, target clusterModels.ReplicationPolicyTarget, promoting bool) {
	t.Helper()
	updates := map[string]any{
		"committed_generation_id": target.GenerationID,
		"committed_owner_epoch":   target.OwnerEpoch,
		"committed_manifest_hash": target.ManifestHash,
		"committed_dataset_count": target.RequiredDatasetCount,
		"committed_verified_at":   target.LastVerifiedAt,
		"committed_ready_until":   target.ReadyUntil,
	}
	if promoting {
		updates["promoting_since"] = time.Now().UTC()
	}
	if err := s.DB.Model(&clusterModels.ReplicationPolicyTarget{}).Where("id = ?", target.ID).
		Updates(updates).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplicationTargetAttemptRecordsCommittedCopy(t *testing.T) {
	service, policy, target, event := newReplicationAttemptTestFixture(t, true)
	if _, err := service.runReplicationTargetGenerationAttempt(policy, target, event.ID,
		func() (replicationGenerationTransferResult, error) {
			return replicationGenerationTransferResult{
				GenerationID: "generation-new", ManifestHash: "manifest-new",
				RequiredDatasetCount: 1, CompletedDatasetCount: 1, promoteMarked: true,
			}, nil
		}); err != nil {
		t.Fatal(err)
	}
	stored := loadAttemptTarget(t, service, target.ID)
	if stored.CommittedGenerationID != "generation-new" || stored.CommittedManifestHash != "manifest-new" ||
		stored.CommittedDatasetCount != 1 || stored.PromotingSince != nil {
		t.Fatalf("committed copy not recorded: %+v", stored)
	}
}

func TestReplicationTargetAttemptFailureKeepsCommittedCopy(t *testing.T) {
	service, policy, target, event := newReplicationAttemptTestFixture(t, true)
	seedCommittedCopy(t, service, target, false)
	if _, err := service.runReplicationTargetGenerationAttempt(policy, target, event.ID,
		func() (replicationGenerationTransferResult, error) {
			return replicationGenerationTransferResult{GenerationID: "generation-new"}, errFakeTransfer
		}); err == nil {
		t.Fatal("expected the attempt to fail")
	}
	stored := loadAttemptTarget(t, service, target.ID)
	if stored.Ready {
		t.Fatal("a failed attempt must leave legacy readiness cleared")
	}
	evidence, ok := replicationTargetForcedEvidence(&stored, policy.OwnerEpoch)
	if !ok || evidence.GenerationID != "generation-old" {
		t.Fatalf("a failed attempt must keep the last committed copy usable, got %+v ok=%v target=%+v", evidence, ok, stored)
	}
}

func TestReplicationTargetAttemptSettlesPromoteOnlyWhenRollbackProven(t *testing.T) {
	for _, proven := range []bool{true, false} {
		service, policy, target, event := newReplicationAttemptTestFixture(t, true)
		seedCommittedCopy(t, service, target, true)
		_, err := service.runReplicationTargetGenerationAttempt(policy, target, event.ID,
			func() (replicationGenerationTransferResult, error) {
				return replicationGenerationTransferResult{
					GenerationID: "generation-new", promoteMarked: true, rollbackProven: proven,
				}, errFakeTransfer
			})
		if err == nil {
			t.Fatal("expected the attempt to fail")
		}
		stored := loadAttemptTarget(t, service, target.ID)
		if proven && stored.PromotingSince != nil {
			t.Fatal("a proven rollback must settle the promote marker")
		}
		if !proven && stored.PromotingSince == nil {
			t.Fatal("an unproven rollback must leave the promote marker set")
		}
	}
}

var errFakeTransfer = errors.New("fake_transfer_failed")

func TestCapacityHandoffTargetUsesTheGuestPoolOnEachTarget(t *testing.T) {
	db := newZeltaServiceTestDB(t, &clusterModels.ClusterNode{})
	s := newTestZeltaService(db)
	jail := jailModels.Jail{CTID: 186, Name: "pool-aware", Hostname: "pool-aware"}
	if err := db.Create(&jail).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&jailModels.Storage{JailID: jail.ID, Pool: "tank", GUID: "pool-aware-tank", Name: "root", IsBase: true}).Error; err != nil {
		t.Fatal(err)
	}
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "owner", Hostname: "owner", Status: "online", DiskUsage: 95},
		{NodeUUID: "light-node-full-pool", Hostname: "a", Status: "online", DiskUsage: 20},
		{NodeUUID: "busy-node-roomy-pool", Hostname: "b", Status: "online", DiskUsage: 85},
	} {
		if err := db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	poolUsage := map[string]map[string]int{
		"light-node-full-pool": {"tank": 95},
		"busy-node-roomy-pool": {"tank": 30},
	}
	s.remotePoolUsage = func(_ context.Context, nodeID string, pools []string) (map[string]int, error) {
		if len(pools) != 1 || pools[0] != "tank" {
			t.Fatalf("asked %s about pools %v, want the guest's pool", nodeID, pools)
		}
		return poolUsage[nodeID], nil
	}
	policy := &clusterModels.ReplicationPolicy{
		GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: jail.CTID,
		ActiveNodeID: "owner", SourceNodeID: "owner", OwnerEpoch: 1,
		Targets: []clusterModels.ReplicationPolicyTarget{
			{NodeID: "light-node-full-pool", Weight: 100},
			{NodeID: "busy-node-roomy-pool", Weight: 100},
		},
	}
	got, err := s.capacityHandoffTarget(policy, 90)
	if err != nil {
		t.Fatal(err)
	}
	if got != "busy-node-roomy-pool" {
		t.Fatalf("got %q, want the target whose guest pool has room", got)
	}
}
