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
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/hashicorp/raft"
)

func (s *Service) registerCalls(c *cluster.Service) {
	cluster.OnLeader(c, "replication-reassign-owner", s.reassignOwnerCall)
	cluster.OnLeader(c, "replication-failover-enqueue", s.failoverEnqueueCall)
	cluster.OnLeader(c, "replication-lease-renew-now", s.leaseRenewNowCall)
	cluster.OnLeader(c, cluster.CallReplicationClaim, func(ctx context.Context, _ string, req cluster.ReplicationClaimCall) (struct{}, error) {
		return struct{}{}, s.ClaimReplicationPolicy(ctx, ReplicationClaimRequest{
			PolicyID: req.PolicyID, TargetNodeID: req.TargetNodeID, StartGuest: req.StartGuest, ConfirmOwnerOff: req.ConfirmOwnerOff,
		})
	})
	cluster.OnLeader(c, cluster.CallReplicationForceDelete, func(ctx context.Context, _ string, req cluster.ReplicationForceDeleteCall) (struct{}, error) {
		return struct{}{}, s.ForceDeleteReplicationPolicy(ctx, ReplicationForceDeleteRequest{
			PolicyID: req.PolicyID, RequestedBy: req.RequestedBy, Reason: req.Reason, ConfirmOwnerLost: req.ConfirmOwnerLost,
		})
	})
	cluster.OnNode(c, "replication-authority-token", s.replicationAuthorityTokenCall)
	cluster.OnNode(c, "replication-claim-probe", s.replicationClaimProbeCall)
	cluster.OnNode(c, "replication-run", func(ctx context.Context, _ string, req transitionRequest) (struct{}, error) {
		return struct{}{}, s.EnqueueReplicationPolicyRun(ctx, req.PolicyID)
	})
	cluster.OnNode(c, "replication-activate", s.activateCall)
	cluster.OnNode(c, "replication-demote", s.demoteCall)
	cluster.OnNode(c, "replication-catchup", s.catchupCall)
	cluster.OnNode(c, "replication-runtime-state", s.runtimeStateCall)
	cluster.OnNode(c, "replication-delete-cleanup", s.deleteCleanupCall)
	cluster.OnNode(c, "replication-guest-pools", func(_ context.Context, _ string, req replicationGuestPoolsRequest) ([]string, error) {
		return s.replicationGuestPools(&clusterModels.ReplicationPolicy{GuestType: req.GuestType, GuestID: req.GuestID})
	})
	cluster.OnNode(c, "replication-pool-usage", func(ctx context.Context, _ string, req replicationPoolUsageRequest) (map[string]int, error) {
		return s.localPoolUsage(ctx, req.Pools)
	})
	cluster.OnNode(c, "replication-quarantine-list", func(ctx context.Context, _ string, _ struct{}) ([]ReplicationQuarantineEntry, error) {
		return s.ListLocalReplicationQuarantine(ctx)
	})
	cluster.OnNode(c, "replication-quarantine-purge", func(ctx context.Context, _ string, req replicationQuarantinePurgeRequest) (struct{}, error) {
		return struct{}{}, s.PurgeLocalReplicationQuarantine(ctx, req.Dataset)
	})
	cluster.OnNode(c, "replication-tombstone-reconcile", func(ctx context.Context, _ string, _ struct{}) (struct{}, error) {
		return struct{}{}, s.reconcileReplicationTombstones(ctx)
	})
	cluster.OnNode(c, "migration-interlock-applied", func(_ context.Context, _ string, req migrationInterlockRequest) (struct{}, error) {
		return struct{}{}, s.migrationInterlockApplied(req)
	})
}

type transitionRequest struct {
	PolicyID        uint   `json:"policyId"`
	OwnerEpoch      uint64 `json:"ownerEpoch,omitempty"`
	TransitionRunID string `json:"transitionRunId,omitempty"`
	DesiredRunning  *bool  `json:"desiredRunning,omitempty"`
	TargetNodeID    string `json:"targetNodeId,omitempty"`
	GenerationID    string `json:"generationId,omitempty"`
}

func (r transitionRequest) validate() error {
	if r.PolicyID == 0 || r.OwnerEpoch == 0 || strings.TrimSpace(r.TransitionRunID) == "" {
		return fmt.Errorf("invalid_request: policyId, ownerEpoch and transitionRunId are required")
	}
	return nil
}

func (s *Service) activateCall(ctx context.Context, _ string, req transitionRequest) (struct{}, error) {
	if err := req.validate(); err != nil {
		return struct{}{}, err
	}
	return struct{}{}, s.ActivateReplicationPolicyForTransition(ctx, req.PolicyID, req.OwnerEpoch, req.TransitionRunID, req.DesiredRunning)
}

func (s *Service) demoteCall(ctx context.Context, _ string, req transitionRequest) (struct{}, error) {
	if err := req.validate(); err != nil {
		return struct{}{}, err
	}
	return struct{}{}, s.DemoteReplicationPolicyForTransition(ctx, req.PolicyID, req.OwnerEpoch, req.TransitionRunID)
}

func (s *Service) catchupCall(ctx context.Context, _ string, req transitionRequest) (struct{}, error) {
	if err := req.validate(); err != nil {
		return struct{}{}, err
	}
	return struct{}{}, s.CatchupReplicationPolicyToNodeForTransition(
		ctx, req.PolicyID, req.TargetNodeID, req.OwnerEpoch, req.TransitionRunID, req.GenerationID,
	)
}

func (s *Service) runtimeStateCall(ctx context.Context, _ string, req transitionRequest) (bool, error) {
	if err := req.validate(); err != nil {
		return false, err
	}
	return s.ReplicationPolicyRuntimeState(ctx, req.PolicyID, req.OwnerEpoch, req.TransitionRunID)
}

func (s *Service) deleteCleanupCall(ctx context.Context, _ string, req transitionRequest) (struct{}, error) {
	if req.PolicyID == 0 || req.OwnerEpoch == 0 {
		return struct{}{}, fmt.Errorf("invalid_request: policyId and ownerEpoch are required")
	}
	return struct{}{}, s.CleanupReplicationPolicyDeleteLocalBestEffort(ctx, req.PolicyID, req.OwnerEpoch)
}

type migrationInterlockRequest struct {
	GuestType    string `json:"guestType"`
	GuestID      uint   `json:"guestId"`
	State        string `json:"state"`
	Token        string `json:"token"`
	TargetNodeID string `json:"targetNodeId"`
}

func (s *Service) migrationInterlockApplied(req migrationInterlockRequest) error {
	var operation clusterModels.ReplicationGuestOperation
	if err := s.DB.Where("guest_type = ? AND guest_id = ?", req.GuestType, req.GuestID).
		First(&operation).Error; err != nil {
		return err
	}
	if operation.Operation != clusterModels.ReplicationGuestOperationMigration || operation.State != req.State ||
		strings.TrimSpace(operation.Token) != req.Token || strings.TrimSpace(operation.TargetNodeID) != req.TargetNodeID {
		return fmt.Errorf("migration_interlock_not_applied")
	}
	return nil
}

func (s *Service) callNode(ctx context.Context, nodeID, name string, req any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := cluster.CallNode[any, struct{}](ctx, s.Cluster, nodeID, name, req)
	return err
}

// Only for calls that are safe to repeat.
func (s *Service) callNodeWithRetry(ctx context.Context, nodeID, name string, req any, timeout time.Duration) error {
	budgetCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var err error
	for attempt := 0; attempt < replicationControlForwardAttempts; attempt++ {
		_, err = cluster.CallNode[any, struct{}](budgetCtx, s.Cluster, nodeID, name, req)
		if err == nil || !replicationTransportError(err) || budgetCtx.Err() != nil {
			return err
		}
		if attempt < replicationControlForwardAttempts-1 {
			timer := time.NewTimer(replicationControlForwardBackoff * time.Duration(attempt+1))
			select {
			case <-budgetCtx.Done():
				timer.Stop()
				return err
			case <-timer.C:
			}
		}
	}
	return err
}

func replicationTransportError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "call_forward_failed")
}

func (s *Service) callLeader(ctx context.Context, name string, req any) error {
	ctx, cancel := context.WithTimeout(ctx, replicationControlDefaultTimeout)
	defer cancel()
	_, err := cluster.CallLeader[any, struct{}](ctx, s.Cluster, name, req)
	return err
}

// Only for calls that are safe to repeat.
func (s *Service) callLeaderWithRetry(ctx context.Context, name string, req any) error {
	answered := func(err error) bool { return !leaderCallUnanswered(err) }
	return retryCall(ctx, replicationControlDefaultTimeout, answered, func(ctx context.Context) error {
		_, err := cluster.CallLeader[any, struct{}](ctx, s.Cluster, name, req)
		return err
	})
}

// retryCall repeats a call that is safe to repeat until it succeeds, ctx ends,
// or final reports an answer that another attempt won't change.
func retryCall(
	ctx context.Context,
	timeout time.Duration,
	final func(error) bool,
	call func(context.Context) error,
) error {
	var err error
	for attempt := 0; attempt < replicationControlForwardAttempts; attempt++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		err = call(callCtx)
		cancel()
		if err == nil || (final != nil && final(err)) {
			return err
		}
		if attempt < replicationControlForwardAttempts-1 {
			timer := time.NewTimer(replicationControlForwardBackoff * time.Duration(attempt+1))
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return err
}

func leaderCallUnanswered(err error) bool {
	return errors.Is(err, raft.ErrNotLeader) || errors.Is(err, raft.ErrRaftShutdown) ||
		errors.Is(err, raft.ErrLeadershipLost) || strings.Contains(err.Error(), "call_forward_failed")
}
