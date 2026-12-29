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
	"sync"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/hashicorp/raft"
)

type replicationTransitionLane int

const (
	replicationLanePromotion replicationTransitionLane = iota
	replicationLaneTransfer
)

const (
	replicationTransferWorkerLimit = 4
	replicationLeaderWatchInterval = time.Second
)

type replicationTransitionWorkers struct {
	mu       sync.Mutex
	parent   context.Context
	ctx      context.Context
	cancel   context.CancelFunc
	transfer chan struct{}
}

func (w *replicationTransitionWorkers) context() context.Context {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx == nil || w.ctx.Err() != nil {
		parent := w.parent
		if parent == nil {
			parent = context.Background()
		}
		w.ctx, w.cancel = context.WithCancel(parent)
	}
	return w.ctx
}

func (w *replicationTransitionWorkers) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancel != nil {
		w.cancel()
	}
	w.ctx, w.cancel = nil, nil
}

func (w *replicationTransitionWorkers) slots() chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.transfer == nil {
		w.transfer = make(chan struct{}, replicationTransferWorkerLimit)
	}
	return w.transfer
}

func (s *Service) replicationLocalIsLeader() bool {
	if s.transitionLeaderCheck != nil {
		return s.transitionLeaderCheck()
	}
	return s.Cluster != nil && s.Cluster.Raft() != nil && s.Cluster.Raft().State() == raft.Leader
}

func (s *Service) runReplicationLeaderWatch(ctx context.Context) {
	s.transitionWorkers.mu.Lock()
	s.transitionWorkers.parent = ctx
	s.transitionWorkers.mu.Unlock()
	defer s.transitionWorkers.stop()
	ticker := time.NewTicker(replicationLeaderWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.replicationLocalIsLeader() {
				s.transitionWorkers.stop()
			}
		}
	}
}

func replicationTransitionLaneFor(policy *clusterModels.ReplicationPolicy) replicationTransitionLane {
	if policy == nil || policy.TransitionAllowUnsafe {
		return replicationLanePromotion
	}
	switch strings.ToLower(strings.TrimSpace(policy.TransitionState)) {
	case clusterModels.ReplicationTransitionStateDemoting, clusterModels.ReplicationTransitionStateCatchup:
		return replicationLaneTransfer
	}
	return replicationLanePromotion
}

func (s *Service) startPolicyTransitionWorker(
	policyID uint,
	lane replicationTransitionLane,
	name string,
	run func(context.Context) error,
) bool {
	if !s.replicationLocalIsLeader() || !s.acquirePolicyTransition(policyID) {
		return false
	}
	var slots chan struct{}
	if lane == replicationLaneTransfer {
		slots = s.transitionWorkers.slots()
		select {
		case slots <- struct{}{}:
		default:
			s.releasePolicyTransition(policyID)
			return false
		}
	}
	ctx := s.transitionWorkers.context()
	go func() {
		defer func() {
			if slots != nil {
				<-slots
			}
			s.releasePolicyTransition(policyID)
		}()
		admittedCtx, release, err := s.enterMutation(ctx)
		if err != nil {
			logger.L.Debug().Err(err).Uint("policy_id", policyID).Str("worker", name).Msg("replication_transition_worker_not_admitted")
			return
		}
		defer release()
		if err := run(admittedCtx); err != nil && !isReplicationPolicyTransitionRunningError(err) {
			logger.L.Warn().Err(err).Uint("policy_id", policyID).Str("worker", name).Msg("replication_transition_worker_failed")
		}
	}()
	return true
}

func (s *Service) observeUnsafeTransitionBarrier(policy *clusterModels.ReplicationPolicy) {
	if policy == nil || !policy.TransitionAllowUnsafe || policy.TransitionDemotedAt != nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(policy.TransitionState)) {
	case clusterModels.ReplicationTransitionStateDemoting, clusterModels.ReplicationTransitionStateCatchup:
	default:
		return
	}
	owner := strings.TrimSpace(policy.TransitionSourceNodeID)
	if owner == "" || policy.TransitionOwnerEpoch == 0 {
		return
	}
	if _, _, err := s.evaluateForcedPromotionBarrier(policy.ID, owner, policy.TransitionOwnerEpoch); err != nil {
		logger.L.Debug().Err(err).Uint("policy_id", policy.ID).Msg("replication_unsafe_transition_barrier_observation_failed")
	}
}

const (
	replicationTransferAuthorityPoll      = time.Second
	replicationTransferAuthorityReadGrace = 10 * time.Second
)

var errReplicationAuthorityReadFailed = errors.New("replication_authority_read_failed")

const (
	replicationReasonPoolDegradedHandoff = "pool_degraded_handoff"
	replicationReasonPoolCapacityHandoff = "pool_capacity_handoff"
	replicationReasonMaintenanceHandoff  = "maintenance_handoff"
	replicationReasonCrashHandoff        = "crash_handoff"
)

func replicationHandoffReason(requested string, unsafe bool) string {
	switch requested = strings.TrimSpace(requested); requested {
	case replicationReasonPoolDegradedHandoff, replicationReasonPoolCapacityHandoff,
		replicationReasonMaintenanceHandoff, replicationReasonCrashHandoff:
		return requested
	}
	if unsafe {
		return "manual_force_failover"
	}
	return "manual_failover"
}

func (s *Service) emergencyStopLocalJail(ctID uint) error {
	stopper, ok := s.Jail.(interface{ EmergencyStopJailRuntime(uint) error })
	if !ok {
		return fmt.Errorf("emergency_jail_stop_unavailable")
	}
	return stopper.EmergencyStopJailRuntime(ctID)
}

const (
	replicationRunningReportBudget  = 500 * time.Millisecond
	replicationRunningReportRefresh = 30 * time.Second
)

func (s *Service) replicationFailureBackoff(policyID uint) time.Duration {
	var statuses []string
	if err := s.DB.Model(&clusterModels.ReplicationEvent{}).
		Where("policy_id = ? AND event_type = ? AND status IN ?", policyID, "replication",
			[]string{replicationEventStatusSuccess, replicationEventStatusFailed, replicationEventStatusDegraded}).
		Order("id DESC").Limit(3).Pluck("status", &statuses).Error; err != nil {
		return replicationRetryBackoff(1)
	}
	failures := 0
	for _, status := range statuses {
		if status != replicationEventStatusFailed {
			break
		}
		failures++
	}
	return replicationRetryBackoff(failures)
}

func replicationRetryBackoff(failures int) time.Duration {
	switch {
	case failures <= 1:
		return 5 * time.Minute
	case failures == 2:
		return 10 * time.Minute
	default:
		return 30 * time.Minute
	}
}
