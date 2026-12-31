// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.

package zelta

import (
	"context"
	"fmt"
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
)

func TestReplicationPolicyDeleteAuthority(t *testing.T) {
	base := clusterModels.ReplicationPolicy{
		ID:              41,
		GuestType:       clusterModels.ReplicationGuestTypeVM,
		GuestID:         9,
		ActiveNodeID:    "node-a",
		OwnerEpoch:      7,
		Enabled:         true,
		ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
		TransitionState: clusterModels.ReplicationTransitionStateNone,
	}

	tests := []struct {
		name          string
		mutate        func(*clusterModels.ReplicationPolicy)
		expectedEpoch uint64
		wantError     string
	}{
		{name: "valid", expectedEpoch: 7},
		{name: "stale epoch", expectedEpoch: 6, wantError: "epoch_mismatch"},
		{
			name:          "not deleting",
			expectedEpoch: 7,
			mutate: func(policy *clusterModels.ReplicationPolicy) {
				policy.ProtectionState = clusterModels.ReplicationProtectionStateArmed
			},
			wantError: "policy_not_deleting",
		},
		{
			name:          "transition active",
			expectedEpoch: 7,
			mutate: func(policy *clusterModels.ReplicationPolicy) {
				policy.TransitionState = clusterModels.ReplicationTransitionStatePromoting
			},
			wantError: "transition_in_progress",
		},
		{
			name:          "owner missing",
			expectedEpoch: 7,
			mutate: func(policy *clusterModels.ReplicationPolicy) {
				policy.ActiveNodeID = ""
				policy.SourceNodeID = ""
			},
			wantError: "owner_missing",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := base
			if tt.mutate != nil {
				tt.mutate(&policy)
			}
			err := validateReplicationPolicyDeleteAuthority(&policy, tt.expectedEpoch)
			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("unexpected validation error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
		})
	}
}

func TestDeletingPolicyCancelsTransferAuthority(t *testing.T) {
	db := newZeltaServiceTestDB(
		t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
	)
	policy := clusterModels.ReplicationPolicy{
		ID:              42,
		Name:            "deleting",
		GuestType:       clusterModels.ReplicationGuestTypeVM,
		GuestID:         10,
		ActiveNodeID:    "node-a",
		OwnerEpoch:      8,
		Enabled:         true,
		ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
		TransitionState: clusterModels.ReplicationTransitionStateNone,
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatalf("seed policy: %v", err)
	}

	s := newTestZeltaService(db)
	s.Cluster = clusterService.NewClusterService(db, nil, nil).(*clusterService.Service)
	_, err := s.validateReplicationTransferAuthority(policy.ID, policy.OwnerEpoch, "")
	if err == nil || !strings.Contains(err.Error(), "replication_policy_deleting") {
		t.Fatalf("deleting did not revoke transfer authority: %v", err)
	}
}

func TestReplicationDeleteCleanupStandaloneValidatesLifecycle(t *testing.T) {
	db := newZeltaServiceTestDB(
		t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ClusterNode{},
	)
	policy := clusterModels.ReplicationPolicy{
		ID: 44, Name: "standalone-armed", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: 12, SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 2,
		ProtectionState: clusterModels.ReplicationProtectionStateArmed,
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatalf("seed policy: %v", err)
	}

	s := newTestZeltaService(db)
	s.Cluster = newTestClusterService(db, "node-a")
	err := s.CleanupReplicationPolicyDeleteBestEffort(context.Background(), policy.ID)
	if err == nil || !strings.Contains(err.Error(), "replication_policy_not_deleting") {
		t.Fatalf("standalone cleanup bypassed lifecycle validation: %v", err)
	}
}

func TestReplicationDeleteCleanupRetriesOnlyTransientFailures(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		retryable bool
	}{
		{name: "unanswered", err: fmt.Errorf("call_forward_failed: replication-delete-cleanup: connection refused"), retryable: true},
		{name: "quiescing", err: fmt.Errorf("replication_policy_delete_cleanup_quiescing"), retryable: true},
		{name: "owner epoch moved", err: fmt.Errorf("replication_policy_delete_authority_epoch_mismatch"), retryable: false},
		{name: "not deleting", err: fmt.Errorf("replication_policy_not_deleting"), retryable: false},
		{name: "invalid request", err: fmt.Errorf("invalid_request: policyId and ownerEpoch are required"), retryable: false},
		{name: "invalid policy", err: fmt.Errorf("invalid_policy_id"), retryable: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := replicationPolicyDeleteCleanupRetryable(tt.err); got != tt.retryable {
				t.Fatalf("retryable=%t, want %t", got, tt.retryable)
			}
		})
	}
}

func TestReplicationDeleteCleanupGuardsQuiesceAndRelease(t *testing.T) {
	policy := &clusterModels.ReplicationPolicy{
		ID:        43,
		GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID:   11,
	}
	s := newTestZeltaService(newZeltaServiceTestDB(t))

	if !s.acquireReplication(policy.ID) {
		t.Fatal("failed to seed active replication guard")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if release, err := s.acquireReplicationDeleteCleanupGuards(cancelled, policy); err == nil ||
		release != nil || !strings.Contains(err.Error(), "delete_cleanup_quiescing") {
		t.Fatalf("expected retriable quiescence error, release=%v err=%v", release != nil, err)
	}
	s.releaseReplication(policy.ID)

	release, err := s.acquireReplicationDeleteCleanupGuards(context.Background(), policy)
	if err != nil {
		t.Fatalf("acquire cleanup guards: %v", err)
	}
	if s.acquireReplication(policy.ID) {
		t.Fatal("cleanup did not hold the replication guard")
	}
	if ok, _ := s.acquireWorkloadOperation(policy.GuestType, policy.GuestID, "competing"); ok {
		t.Fatal("cleanup did not hold the workload guard")
	}
	release()

	if !s.acquireReplication(policy.ID) {
		t.Fatal("replication guard was not released")
	}
	s.releaseReplication(policy.ID)
	if ok, _ := s.acquireWorkloadOperation(policy.GuestType, policy.GuestID, "after_cleanup"); !ok {
		t.Fatal("workload guard was not released")
	}
	s.releaseWorkloadOperation(policy.GuestType, policy.GuestID)
}

func TestReplicationDeleteFinishesOnlyPastOfflineTargets(t *testing.T) {
	fx := SetupZeltaClusterFixture(t, 1)
	db := fx.DB
	policy := clusterModels.ReplicationPolicy{
		ID: 46, Name: "offline-target", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: 46, SourceNodeID: fx.LocalNodeID, ActiveNodeID: fx.LocalNodeID, OwnerEpoch: 3,
		ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	fx.SeedClusterNode(&clusterModels.ClusterNode{NodeUUID: "node-b", Status: "offline"})
	fx.SeedClusterNode(&clusterModels.ClusterNode{NodeUUID: "node-c", Status: "online"})
	s := fx.NewZeltaService()

	for _, tc := range []struct {
		name    string
		err     error
		wantErr string
	}{
		{name: "owner failed", err: &ReplicationPolicyDeleteCleanupError{OwnerFailed: true, FailedNodes: []string{fx.LocalNodeID}}, wantErr: "owner_cleanup_failed"},
		{name: "online target failed", err: &ReplicationPolicyDeleteCleanupError{FailedNodes: []string{"node-b", "node-c"}}, wantErr: "failed_target_online: node-c"},
		{name: "unstructured error", err: fmt.Errorf("replication_policy_delete_cleanup_partial_failure: x"), wantErr: "partial_failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.FinishReplicationPolicyDeleteWithOfflineTargets(policy.ID, tc.err, "admin"); err == nil ||
				!strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			var count int64
			if err := db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", policy.ID).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("a refused finish removed the policy: count %d err %v", count, err)
			}
		})
	}

	offline := &ReplicationPolicyDeleteCleanupError{FailedNodes: []string{"node-b"}, Detail: "node-b: dial refused"}
	if err := s.FinishReplicationPolicyDeleteWithOfflineTargets(policy.ID, offline, "admin"); err != nil {
		t.Fatalf("finish past an offline target: %v", err)
	}
	var count int64
	if err := db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", policy.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("policy count after finish = %d err %v", count, err)
	}
	var tombstone clusterModels.ReplicationPolicyTombstone
	if err := db.First(&tombstone, "policy_id = ?", policy.ID).Error; err != nil ||
		tombstone.OwnerNodeID != fx.LocalNodeID || !strings.Contains(tombstone.Reason, "node-b") {
		t.Fatalf("tombstone = %+v err %v, want one naming the offline target", tombstone, err)
	}
}
