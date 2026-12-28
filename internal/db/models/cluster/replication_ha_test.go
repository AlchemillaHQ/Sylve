// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestReplicationHAActionsRequireProtocol8(t *testing.T) {
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	if ClusterProtocol < ReplicationHAProtocol || ReplicationHAProtocol != 8 {
		t.Fatalf("ClusterProtocol=%d ReplicationHAProtocol=%d", ClusterProtocol, ReplicationHAProtocol)
	}
	for _, action := range [][2]string{
		{"replication_node", "freeze"},
		{"replication_node", "unfreeze"},
		{"replication_ha", "disarm"},
		{"replication_ha", "arming"},
		{"replication_ha", "arm"},
		{"replication_policy_transition", "begin_v2"},
		{"replication_ownership_transition", "commit_v4"},
		{"replication_guest_operation", "abandon"},
		{"cluster_option", "set_ha_shutdown_policy"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got != ReplicationHAProtocol {
			t.Fatalf("%s/%s protocol=%d", action[0], action[1], got)
		}
	}
	for _, action := range [][2]string{
		{"replication_policy_transition", "begin"},
		{"replication_ownership_transition", "commit_v3"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got >= ReplicationHAProtocol {
			t.Fatalf("shipped action %s/%s moved to protocol %d", action[0], action[1], got)
		}
	}
}

func TestReplicationNodeFreezeRoundTrip(t *testing.T) {
	db := newClusterModelTestDB(t)
	first := ReplicationNodeFreeze{NodeID: "node-3", Reason: "sylve_stop", BootID: "boot-a", RunningPolicies: "3,1,1"}
	if err := freezeReplicationNodeTxn(db, &first); err != nil {
		t.Fatal(err)
	}
	frozen, err := ReplicationNodeFreezeFor(db, "node-3")
	if err != nil || frozen == nil {
		t.Fatalf("freeze = %+v, %v", frozen, err)
	}
	if frozen.RunningPolicies != "1,3" || frozen.GuestsVerifiedStopped {
		t.Fatalf("freeze not normalized: %+v", frozen)
	}
	requestedAt := frozen.RequestedAt

	again := ReplicationNodeFreeze{NodeID: "node-3", Reason: "host_power_reboot", BootID: "boot-a", GuestsVerifiedStopped: true}
	if err := freezeReplicationNodeTxn(db, &again); err != nil {
		t.Fatal(err)
	}
	frozen, _ = ReplicationNodeFreezeFor(db, "node-3")
	if !frozen.RequestedAt.Equal(requestedAt) || !frozen.GuestsVerifiedStopped || frozen.Reason != "host_power_reboot" {
		t.Fatalf("refreeze must keep the first request time and take the new state: %+v", frozen)
	}

	if err := unfreezeReplicationNodeTxn(db, &ReplicationNodeUnfreeze{NodeID: "node-3"}); err != nil {
		t.Fatal(err)
	}
	if frozen, err := ReplicationNodeFreezeFor(db, "node-3"); err != nil || frozen != nil {
		t.Fatalf("unfreeze left %+v, %v", frozen, err)
	}
	if err := freezeReplicationNodeTxn(db, &ReplicationNodeFreeze{NodeID: " "}); err == nil {
		t.Fatal("a freeze without a node must be refused")
	}
}

func TestReplicationNodeFreezeRefusedDuringUnsafeTransition(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	unsafeOwnershipCommitPayload(t, db)
	err := freezeReplicationNodeTxn(db, &ReplicationNodeFreeze{NodeID: "node-1"})
	if err == nil || !strings.Contains(err.Error(), "replication_freeze_unsafe_transition_in_progress") {
		t.Fatalf("freezing a node losing ownership unsafely must be refused, got %v", err)
	}
	if err := freezeReplicationNodeTxn(db, &ReplicationNodeFreeze{NodeID: "node-3"}); err != nil {
		t.Fatalf("an unrelated node may freeze: %v", err)
	}
}

func seedFrozenOwner(t *testing.T, db *gorm.DB, verifiedStopped bool) {
	t.Helper()
	now := time.Now().UTC()
	if err := db.Create(&ReplicationNodeFreeze{
		NodeID: "node-1", Reason: "sylve_stop", GuestsVerifiedStopped: verifiedStopped,
		RequestedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplicationOwnershipTransitionV4RefusesFrozenOwnerWithoutClaim(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	armed := NodeFence{NodeID: "node-1", Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed, EffectiveMs: 17000, Generation: 1}
	if err := setNodeFenceTxn(db, &armed); err != nil {
		t.Fatal(err)
	}
	seedFrozenOwner(t, db, false)

	plain := payload
	if err := applyReplicationOwnershipTransitionV4(db, &plain); !errors.Is(err, ErrReplicationPreviousFrozen) {
		t.Fatalf("an unsafe commit against a frozen owner needs Claim, got %v", err)
	}

	claim := payload
	claim.Claim = true
	if err := applyReplicationOwnershipTransitionV4(db, &claim); err != nil {
		t.Fatalf("a claim against a frozen, fenced owner must commit: %v", err)
	}
	claims, err := ReplicationClaimsForGuest(db, ReplicationGuestTypeVM, 100)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims = %+v, %v", claims, err)
	}
	if claims[0].ClaimedFrom != "node-1" || claims[0].ClaimedBy != "node-2" || claims[0].PolicyID != 1 {
		t.Fatalf("claim tombstone wrong: %+v", claims[0])
	}
}

func TestReplicationOwnershipTransitionV4ClaimOnVerifiedStoppedFreezeNeedsNoFence(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	seedFrozenOwner(t, db, false)

	unverified := payload
	unverified.Claim = true
	if err := applyReplicationOwnershipTransitionV4(db, &unverified); err == nil ||
		!strings.Contains(err.Error(), "replication_force_previous_owner_not_fenced") {
		t.Fatalf("a claim on a running freeze needs a fence or the power-off confirmation, got %v", err)
	}

	if err := db.Model(&ReplicationNodeFreeze{}).Where("node_id = ?", "node-1").
		Update("guests_verified_stopped", true).Error; err != nil {
		t.Fatal(err)
	}
	verified := payload
	verified.Claim = true
	if err := applyReplicationOwnershipTransitionV4(db, &verified); err != nil {
		t.Fatalf("a claim on a verified-stopped freeze must commit: %v", err)
	}
}

func TestReplicationOwnershipTransitionV4ClaimRequiresUnsafe(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	payload := ownershipCommitPayload()
	payload.Claim = true
	if err := applyReplicationOwnershipTransitionV4(db, &payload); err == nil ||
		!strings.Contains(err.Error(), "replication_claim_requires_unsafe_transition") {
		t.Fatalf("a claim must be an unsafe transition, got %v", err)
	}
}

func TestReplicationOwnershipTransitionV4RefusedWhileDisarmed(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	if err := saveReplicationHAState(db, ReplicationHAStateDisarmed, ReplicationHAModeFreeze, &ReplicationHAChange{}); err != nil {
		t.Fatal(err)
	}
	payload := ownershipCommitPayload()
	if err := applyReplicationOwnershipTransitionV4(db, &payload); !errors.Is(err, ErrReplicationHADisarmed) {
		t.Fatalf("commit_v4 must wait for HA to be armed, got %v", err)
	}
	v3 := ownershipCommitPayload()
	if err := applyReplicationOwnershipTransitionV3(db, &v3); err != nil {
		t.Fatalf("commit_v3 keeps its semantics: %v", err)
	}
}

func TestReplicationHADisarmAndRearm(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedControlPlanePolicy(t, db)
	state, err := CurrentReplicationHAState(db)
	if err != nil || state.State != ReplicationHAStateArmed {
		t.Fatalf("default state = %+v, %v", state, err)
	}
	if err := disarmReplicationHATxn(db, &ReplicationHAChange{}); err == nil ||
		!strings.Contains(err.Error(), "replication_ha_disarm_transition_in_progress") {
		t.Fatalf("disarm during a transition must be refused, got %v", err)
	}
	if err := db.Model(&ReplicationPolicy{}).Where("id = ?", 1).
		Update("transition_state", ReplicationTransitionStateCompleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := disarmReplicationHATxn(db, &ReplicationHAChange{Mode: "sideways"}); err == nil {
		t.Fatal("an unknown disarm mode must be refused")
	}
	if err := disarmReplicationHATxn(db, &ReplicationHAChange{RequestedBy: "admin", Reason: "switch work"}); err != nil {
		t.Fatal(err)
	}
	state, _ = CurrentReplicationHAState(db)
	if state.State != ReplicationHAStateDisarmed || state.Mode != ReplicationHAModeFreeze || state.RequestedBy != "admin" {
		t.Fatalf("disarmed state = %+v", state)
	}
	if err := armReplicationHATxn(db, &ReplicationHAChange{}); err == nil {
		t.Fatal("arm must go through arming first")
	}
	if err := armingReplicationHATxn(db, &ReplicationHAChange{RequestedBy: "admin"}); err != nil {
		t.Fatal(err)
	}
	state, _ = CurrentReplicationHAState(db)
	if state.State != ReplicationHAStateArming || state.Mode != ReplicationHAModeFreeze {
		t.Fatalf("arming state = %+v", state)
	}
	if err := armReplicationHATxn(db, &ReplicationHAChange{RequestedBy: "leader"}); err != nil {
		t.Fatal(err)
	}
	state, _ = CurrentReplicationHAState(db)
	if state.State != ReplicationHAStateArmed || state.Mode != "" {
		t.Fatalf("armed state = %+v", state)
	}
	if err := armingReplicationHATxn(db, &ReplicationHAChange{}); err != nil {
		t.Fatal(err)
	}
	if state, _ = CurrentReplicationHAState(db); state.State != ReplicationHAStateArmed {
		t.Fatalf("arming an armed cluster must be a no-op, got %+v", state)
	}
}

func seedIdlePolicy(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&ReplicationPolicy{
		ID: 7, Name: "idle", GuestType: ReplicationGuestTypeJail, GuestID: 77,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 2,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverManual, CronExpr: "*/5 * * * *", Enabled: true,
		ProtectionState: ReplicationProtectionStateArmed, TransitionState: ReplicationTransitionStateCompleted,
	}).Error; err != nil {
		t.Fatal(err)
	}
}

func idleBegin(unsafe bool) ReplicationPolicyTransitionBegin {
	now := time.Now().UTC()
	return ReplicationPolicyTransitionBegin{
		PolicyID: 7, ExpectedOwnerEpoch: 2, ProtectionState: ReplicationProtectionStateSuspended,
		Transition: ReplicationPolicyTransition{
			State: ReplicationTransitionStateDemoting, RunID: "run-ha",
			SourceNodeID: "node-a", TargetNodeID: "node-b", OwnerEpoch: 2, RequestedAt: &now,
			AllowUnsafe: unsafe,
		},
	}
}

func TestBeginReplicationPolicyTransitionV2Guards(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdlePolicy(t, db)
	if err := saveReplicationHAState(db, ReplicationHAStateArming, ReplicationHAModeFreeze, &ReplicationHAChange{}); err != nil {
		t.Fatal(err)
	}
	safe := idleBegin(false)
	if err := beginReplicationPolicyTransitionV2(db, &safe); !errors.Is(err, ErrReplicationHADisarmed) {
		t.Fatalf("begin_v2 must wait for HA to be armed, got %v", err)
	}
	if err := saveReplicationHAState(db, ReplicationHAStateArmed, "", &ReplicationHAChange{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ReplicationNodeFreeze{NodeID: "node-a", RequestedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	unsafe := idleBegin(true)
	if err := beginReplicationPolicyTransitionV2(db, &unsafe); !errors.Is(err, ErrReplicationPreviousFrozen) {
		t.Fatalf("an unsafe begin against a frozen owner needs Claim, got %v", err)
	}
	if err := beginReplicationPolicyTransitionV2(db, &safe); err != nil {
		t.Fatalf("a safe move off a frozen, online owner stays allowed: %v", err)
	}

	claimDB := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdlePolicy(t, claimDB)
	if err := claimDB.Create(&ReplicationNodeFreeze{NodeID: "node-a", RequestedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
	claim := idleBegin(true)
	claim.Claim = true
	if err := beginReplicationPolicyTransitionV2(claimDB, &claim); err != nil {
		t.Fatalf("a claim must pass the freeze guard: %v", err)
	}
}

func TestAbandonReplicationGuestOperationNeedsReleasedHolder(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{})
	seedIdlePolicy(t, db)
	if err := db.Create(&ReplicationGuestOperation{
		GuestType: ReplicationGuestTypeJail, GuestID: 77, Operation: ReplicationGuestOperationRestore,
		State: "running", Token: "token-1", OwnerNodeID: "node-a", TargetNodeID: "node-a",
		TaskID: 1, AcquiredAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	abandon := ReplicationGuestOperationAbandon{GuestType: ReplicationGuestTypeJail, GuestID: 77, Token: "token-1", Reason: "claim"}
	if err := abandonReplicationGuestOperationTxn(db, &abandon); err == nil ||
		!strings.Contains(err.Error(), "replication_guest_operation_holder_still_active") {
		t.Fatalf("an active owner's lock must not be dropped, got %v", err)
	}
	wrong := abandon
	wrong.Token = "token-2"
	if err := abandonReplicationGuestOperationTxn(db, &wrong); err == nil ||
		!strings.Contains(err.Error(), "replication_guest_operation_token_mismatch") {
		t.Fatalf("a stale token must be refused, got %v", err)
	}
	armed := NodeFence{NodeID: "node-a", Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed, EffectiveMs: 17000, Generation: 1}
	if err := setNodeFenceTxn(db, &armed); err != nil {
		t.Fatal(err)
	}
	if err := abandonReplicationGuestOperationTxn(db, &abandon); err != nil {
		t.Fatalf("a fenced holder's lock may be dropped: %v", err)
	}
	var count int64
	if err := db.Model(&ReplicationGuestOperation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("operation survived abandon: count=%d err=%v", count, err)
	}
}

func TestHAShutdownPolicy(t *testing.T) {
	db := newClusterModelTestDB(t, &ClusterOption{})
	if got := HAShutdownPolicy(db); got != HAShutdownPolicyConditional {
		t.Fatalf("default policy = %q", got)
	}
	if err := setHAShutdownPolicyTxn(db, &ClusterHAShutdownPolicy{Policy: "reboot-anyway"}); err == nil {
		t.Fatal("an unknown policy must be refused")
	}
	if err := setHAShutdownPolicyTxn(db, &ClusterHAShutdownPolicy{Policy: HAShutdownPolicyHandoff}); err != nil {
		t.Fatal(err)
	}
	if got := HAShutdownPolicy(db); got != HAShutdownPolicyHandoff {
		t.Fatalf("policy = %q", got)
	}
}

func TestForgetClusterMemberDropsItsFreeze(t *testing.T) {
	db := newClusterModelTestDB(t, &NodeFence{}, &NodeMaintenance{}, &ClusterSSHIdentity{}, &GuestIdentityClaim{})
	if err := freezeReplicationNodeTxn(db, &ReplicationNodeFreeze{NodeID: "node-9"}); err != nil {
		t.Fatal(err)
	}
	if err := forgetClusterMemberTxn(db, &ClusterMemberRemoval{NodeID: "node-9"}); err != nil {
		t.Fatal(err)
	}
	if found, err := ReplicationNodeFreezeFor(db, "node-9"); err != nil || found != nil {
		t.Fatalf("freeze survived forget: %+v, %v", found, err)
	}
}

func TestBeginReplicationPolicyTransitionV2PersistsOwnerOffConfirmation(t *testing.T) {
	db := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdlePolicy(t, db)
	begin := idleBegin(true)
	begin.OwnerOffConfirmed = true
	if err := beginReplicationPolicyTransitionV2(db, &begin); err != nil {
		t.Fatal(err)
	}
	checkpoint := idleBegin(true)
	if err := beginReplicationPolicyTransitionV2(db, &checkpoint); err != nil {
		t.Fatalf("a checkpoint of the same run must replay: %v", err)
	}
	var policy ReplicationPolicy
	if err := db.First(&policy, 7).Error; err != nil {
		t.Fatal(err)
	}
	if policy.TransitionOwnerOffRunID != "run-ha" {
		t.Fatalf("confirmation run = %q, want run-ha", policy.TransitionOwnerOffRunID)
	}

	safeDB := newClusterModelTestDB(t, &ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{})
	seedIdlePolicy(t, safeDB)
	safe := idleBegin(false)
	safe.OwnerOffConfirmed = true
	if err := beginReplicationPolicyTransitionV2(safeDB, &safe); err != nil {
		t.Fatal(err)
	}
	if err := safeDB.First(&policy, 7).Error; err != nil || policy.TransitionOwnerOffRunID != "" {
		t.Fatalf("a safe move must not record a confirmation: %q, %v", policy.TransitionOwnerOffRunID, err)
	}
}
