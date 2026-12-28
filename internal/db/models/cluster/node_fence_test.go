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
)

func TestSetNodeFenceValidatesAndOrdersGenerations(t *testing.T) {
	db := newClusterModelTestDB(t, &NodeFence{})
	invalid := []NodeFence{
		{NodeID: "node-1", Mode: "software", State: "sleeping", Generation: 1},
		{NodeID: "node-1", Mode: "laser", State: NodeFenceStateStandby, Generation: 1},
		{NodeID: "node-1", Mode: NodeFenceModeNone, State: NodeFenceStateArmed, Generation: 1},
		{NodeID: "node-1", Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed, Generation: 1},
		{NodeID: "node-1", Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, EffectiveMs: -1, Generation: 1},
		{NodeID: "", Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, Generation: 1},
	}
	for _, entry := range invalid {
		if err := setNodeFenceTxn(db, &entry); err == nil {
			t.Fatalf("accepted invalid fence %+v", entry)
		}
	}

	armed := NodeFence{
		NodeID: "node-1", Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed,
		EffectiveMs: 17000, Generation: 1, Kernel: "16.0-CURRENT",
	}
	if err := setNodeFenceTxn(db, &armed); err != nil {
		t.Fatal(err)
	}
	stale := armed
	stale.State = NodeFenceStateStandby
	if err := setNodeFenceTxn(db, &stale); !errors.Is(err, ErrStaleNodeFence) {
		t.Fatalf("a repeated generation must be stale, got %v", err)
	}
	stale.Generation = 2
	if err := setNodeFenceTxn(db, &stale); err != nil {
		t.Fatal(err)
	}
	fence, err := NodeFenceFor(db, "node-1")
	if err != nil || fence == nil {
		t.Fatalf("fence = %+v, %v", fence, err)
	}
	if fence.State != NodeFenceStateStandby || fence.Generation != 2 || fence.Effective() != 17*time.Second {
		t.Fatalf("fence not updated: %+v", fence)
	}
	if !fence.Available() {
		t.Fatal("a software standby fence is available")
	}
}

func TestReplicationOwnershipTransitionV3RequiresFencedPreviousOwner(t *testing.T) {
	db := newClusterModelTestDB(t,
		&ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{}, &NodeFence{},
	)
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)

	unfenced := payload
	if err := applyReplicationOwnershipTransitionV3(db, &unfenced); err == nil ||
		!strings.Contains(err.Error(), "replication_force_previous_owner_not_fenced") {
		t.Fatalf("an unsafe commit against an unfenced owner must be refused, got %v", err)
	}

	standby := NodeFence{
		NodeID: payload.ExpectedActiveNodeID, Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby,
		EffectiveMs: 17000, Generation: 1,
	}
	if err := setNodeFenceTxn(db, &standby); err != nil {
		t.Fatal(err)
	}
	onStandby := payload
	if err := applyReplicationOwnershipTransitionV3(db, &onStandby); err == nil ||
		!strings.Contains(err.Error(), "replication_force_previous_owner_not_fenced") {
		t.Fatalf("a standby owner is not fenced, got %v", err)
	}

	confirmed := payload
	confirmed.OwnerOffConfirmed = true
	if err := applyReplicationOwnershipTransitionV3(db, &confirmed); err != nil {
		t.Fatalf("the power-off confirmation must allow the commit: %v", err)
	}
}

func TestReplicationOwnershipTransitionV3AcceptsArmedOwner(t *testing.T) {
	db := newClusterModelTestDB(t,
		&ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{}, &NodeFence{},
	)
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	armed := NodeFence{
		NodeID: payload.ExpectedActiveNodeID, Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed,
		EffectiveMs: 17000, Generation: 1,
	}
	if err := setNodeFenceTxn(db, &armed); err != nil {
		t.Fatal(err)
	}
	if err := applyReplicationOwnershipTransitionV3(db, &payload); err != nil {
		t.Fatalf("an armed owner allows the unsafe commit: %v", err)
	}
}

func TestReplicationOwnershipTransitionV2IgnoresFencing(t *testing.T) {
	db := newClusterModelTestDB(t,
		&ReplicationPolicy{}, &ReplicationPolicyTarget{}, &ReplicationLease{}, &GuestIdentityClaim{}, &NodeFence{},
	)
	seedControlPlanePolicy(t, db)
	payload := unsafeOwnershipCommitPayload(t, db)
	if err := applyReplicationOwnershipTransitionV2(db, &payload); err != nil {
		t.Fatalf("v2 must keep its semantics without fence records: %v", err)
	}
}

func TestNodeFenceActionsRequireProtocol7(t *testing.T) {
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	if ClusterProtocol < NodeFenceProtocol || NodeFenceProtocol != 7 {
		t.Fatalf("ClusterProtocol=%d NodeFenceProtocol=%d", ClusterProtocol, NodeFenceProtocol)
	}
	for _, action := range [][2]string{
		{"cluster_node_fence", "set"},
		{"replication_ownership_transition", "commit_v3"},
	} {
		if got := fsm.Protocol(action[0], action[1]); got != NodeFenceProtocol {
			t.Fatalf("%s/%s protocol=%d", action[0], action[1], got)
		}
	}
}

func TestForgetClusterMemberDropsItsFence(t *testing.T) {
	db := newClusterModelTestDB(t, &NodeFence{}, &NodeMaintenance{}, &ClusterSSHIdentity{}, &GuestIdentityClaim{})
	fence := NodeFence{NodeID: "node-9", Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, EffectiveMs: 17000, Generation: 1}
	if err := setNodeFenceTxn(db, &fence); err != nil {
		t.Fatal(err)
	}
	if err := forgetClusterMemberTxn(db, &ClusterMemberRemoval{NodeID: "node-9"}); err != nil {
		t.Fatal(err)
	}
	if found, err := NodeFenceFor(db, "node-9"); err != nil || found != nil {
		t.Fatalf("fence survived forget: %+v, %v", found, err)
	}
}
