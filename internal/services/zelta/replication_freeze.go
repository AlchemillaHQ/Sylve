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
	"fmt"
	"slices"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const (
	replicationFreezeCommitTimeout = 10 * time.Second
	replicationHAArmingGrace       = replicationLeaseTTL
)

func (s *Service) replicationHAProtocolOK() bool {
	return s.Cluster != nil && !s.Cluster.Standalone() &&
		s.Cluster.ClusterProtocolAtLeast(clusterModels.ReplicationHAProtocol)
}

func (s *Service) localReplicationFreeze() *clusterModels.ReplicationNodeFreeze {
	if s.Cluster == nil {
		return nil
	}
	freeze, err := s.Cluster.NodeFreezeFor(s.Cluster.LocalNodeID())
	if err != nil {
		return nil
	}
	return freeze
}

func (s *Service) replicationLocalFrozenFor(policy *clusterModels.ReplicationPolicy) bool {
	if policy == nil || s.Cluster == nil {
		return false
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if strings.TrimSpace(replicationPolicyOwnerNode(policy)) != localNodeID {
		return false
	}
	return s.localReplicationFreeze() != nil
}

func (s *Service) replicationHAState() clusterModels.ReplicationHAState {
	if s.Cluster == nil {
		return clusterModels.ReplicationHAState{State: clusterModels.ReplicationHAStateArmed}
	}
	state, err := s.Cluster.ReplicationHAState()
	if err != nil {
		return clusterModels.ReplicationHAState{State: clusterModels.ReplicationHAStateArmed}
	}
	return state
}

func (s *Service) replicationHAArmed() bool {
	return s.replicationHAState().State == clusterModels.ReplicationHAStateArmed
}

func (s *Service) ownedReplicationPolicies(ctx context.Context, localNodeID string) ([]clusterModels.ReplicationPolicy, error) {
	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.WithContext(ctx).Where("enabled = ?", true).Find(&policies).Error; err != nil {
		return nil, err
	}
	owned := policies[:0]
	for i := range policies {
		if strings.TrimSpace(replicationPolicyOwnerNode(&policies[i])) == localNodeID {
			owned = append(owned, policies[i])
		}
	}
	return owned, nil
}

type ReplicationFreezeResult struct {
	Frozen          bool
	RunningPolicies []uint
	VerifiedStopped bool
}

func (s *Service) FreezeLocalReplication(ctx context.Context, reason string) (ReplicationFreezeResult, error) {
	result := ReplicationFreezeResult{}
	if s == nil || s.Cluster == nil || !s.replicationHAProtocolOK() {
		return result, nil
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if localNodeID == "" {
		return result, fmt.Errorf("replication_freeze_local_node_id_unavailable")
	}
	policies, err := s.ownedReplicationPolicies(ctx, localNodeID)
	if err != nil {
		return result, err
	}
	if len(policies) == 0 && s.localReplicationFreeze() == nil {
		return result, nil
	}
	running := make([]uint, 0, len(policies))
	allStopped, unknown := true, false
	for _, policy := range policies {
		isRunning, runErr := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID)
		if runErr != nil {
			unknown = true
			logger.L.Warn().Err(runErr).Uint("policy_id", policy.ID).Msg("replication_freeze_guest_state_unknown")
			continue
		}
		if isRunning {
			allStopped = false
			running = append(running, policy.ID)
		}
	}
	bootID, _ := utils.HostBootID()
	existing := s.localReplicationFreeze()
	verified := replicationFreezeVerified(allStopped, unknown, existing, bootID)
	if existing != nil {
		running = append(running, clusterModels.ParseReplicationPolicyIDs(existing.RunningPolicies)...)
	}
	slices.Sort(running)
	running = slices.Compact(running)
	if ctx == nil {
		ctx = context.Background()
	}
	commitCtx, cancel := context.WithTimeout(ctx, replicationFreezeCommitTimeout)
	defer cancel()
	s.fencing.mu.Lock()
	previouslyFrozen := s.fencing.frozeThisProcess
	s.fencing.frozeThisProcess = true
	s.fencing.mu.Unlock()
	if err := s.Cluster.ProposeNodeFreeze(commitCtx, clusterModels.ReplicationNodeFreeze{
		NodeID:                localNodeID,
		Reason:                strings.TrimSpace(reason),
		BootID:                bootID,
		RunningPolicies:       clusterModels.FormatReplicationPolicyIDs(running),
		GuestsVerifiedStopped: verified,
	}); err != nil {
		s.fencing.mu.Lock()
		s.fencing.frozeThisProcess = previouslyFrozen
		s.fencing.mu.Unlock()
		return result, fmt.Errorf("replication_freeze_commit_failed: %w", err)
	}
	if !s.waitLocalReplicationFreeze(commitCtx, bootID, clusterModels.FormatReplicationPolicyIDs(running), verified) {
		s.fencing.mu.Lock()
		s.fencing.frozeThisProcess = previouslyFrozen
		s.fencing.mu.Unlock()
		return result, fmt.Errorf("replication_freeze_not_applied_locally")
	}
	logger.L.Info().Str("reason", reason).Int("running", len(running)).Bool("guests_verified_stopped", verified).
		Msg("replication_node_frozen")
	return ReplicationFreezeResult{Frozen: true, RunningPolicies: running, VerifiedStopped: verified}, nil
}

func (s *Service) FreezeForHostPower(ctx context.Context, reason string) (bool, error) {
	result, err := s.FreezeLocalReplication(ctx, "host_power_"+strings.TrimSpace(reason))
	return result.Frozen, err
}

func (s *Service) FreezeReplicationForStop(ctx context.Context) bool {
	if s == nil || s.Cluster == nil {
		return false
	}
	result, err := s.FreezeLocalReplication(ctx, "sylve_stop")
	if err != nil {
		logger.L.Warn().Err(err).Msg("replication_freeze_failed_stopping_guests_instead")
		return false
	}
	return result.Frozen
}

func (s *Service) ShutdownReplicationWithFreeze(ctx context.Context, frozen bool) (bool, error) {
	if s == nil || s.Cluster == nil {
		return false, nil
	}
	if !frozen {
		return false, s.ShutdownReplicationFencing(ctx)
	}
	if s.Fencer == nil {
		return true, nil
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	s.publishReplicationFenceState(ctx, localNodeID, clusterModels.NodeFenceStateDisarming)
	if err := s.Fencer.Disarm(ctx); err != nil {
		return true, fmt.Errorf("replication_freeze_disarm_failed: %w", err)
	}
	s.fencing.mu.Lock()
	s.fencing.armed = false
	s.fencing.mu.Unlock()
	s.publishReplicationFenceState(ctx, localNodeID, clusterModels.NodeFenceStateDisarmed)
	s.Fencer.Shutdown(ctx)
	return true, nil
}

func (s *Service) publishReplicationFenceState(ctx context.Context, localNodeID, state string) {
	if s.Fencer == nil {
		return
	}
	current := s.replicationNodeFence(localNodeID)
	if current == nil {
		return
	}
	desired := s.desiredReplicationFenceRecord(localNodeID, s.Fencer.Availability())
	desired.State = state
	if replicationFenceRecordsEqual(*current, desired) {
		return
	}
	desired.Generation = current.Generation + 1
	publishCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.Cluster.ProposeNodeFence(publishCtx, desired); err != nil {
		logger.L.Debug().Err(err).Str("state", state).Msg("replication_fence_state_publish_failed")
	}
}

func (s *Service) replicationFrozenForShutdown() bool {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	return s.fencing.frozeThisProcess
}

func (s *Service) UnfreezeLocalReplication(ctx context.Context) error {
	if s == nil || s.Cluster == nil || s.localReplicationFreeze() == nil {
		return nil
	}
	commitCtx, cancel := context.WithTimeout(ctx, replicationFreezeCommitTimeout)
	defer cancel()
	if err := s.Cluster.ProposeNodeUnfreeze(commitCtx, s.Cluster.LocalNodeID()); err != nil {
		return fmt.Errorf("replication_unfreeze_failed: %w", err)
	}
	s.fencing.mu.Lock()
	s.fencing.frozeThisProcess = false
	s.fencing.mu.Unlock()
	logger.L.Info().Msg("replication_node_unfrozen")
	return nil
}

func (s *Service) completeReplicationUnfreeze(ctx context.Context, localNodeID string) error {
	freeze := s.localReplicationFreeze()
	if freeze == nil {
		return nil
	}
	if s.replicationFrozenForShutdown() {
		return nil
	}
	policies, err := s.ownedReplicationPolicies(ctx, localNodeID)
	if err != nil {
		return err
	}
	for i := range policies {
		if err := s.validateLocalReplicationPolicyLease(&policies[i]); err != nil {
			return fmt.Errorf("replication_unfreeze_waiting_for_authority: %w", err)
		}
	}
	commitCtx, cancel := context.WithTimeout(ctx, replicationFreezeCommitTimeout)
	defer cancel()
	if err := s.Cluster.ProposeNodeUnfreeze(commitCtx, localNodeID); err != nil {
		return fmt.Errorf("replication_unfreeze_failed: %w", err)
	}
	logger.L.Info().Int("policies", len(policies)).Msg("replication_node_unfrozen")
	restart := clusterModels.ParseReplicationPolicyIDs(freeze.RunningPolicies)
	for i := range policies {
		policy := policies[i]
		if !slices.Contains(restart, policy.ID) {
			continue
		}
		if running, runErr := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID); runErr != nil || running {
			continue
		}
		if s.heldStoppedByHostPower(policy.GuestType, policy.GuestID) {
			continue
		}
		err := s.unfenceReplicationGuestDatasetsIfNeeded(ctx, &policy)
		if err == nil {
			err = s.restartReplicationGuestLocally(ctx, policy.GuestType, policy.GuestID)
		}
		if err != nil {
			logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_unfreeze_guest_restart_failed")
			continue
		}
		logger.L.Info().Uint("policy_id", policy.ID).Msg("replication_unfreeze_guest_restarted")
	}
	return nil
}

func (s *Service) advanceReplicationHAArming(ctx context.Context) {
	state := s.replicationHAState()
	if state.State != clusterModels.ReplicationHAStateArming {
		return
	}
	ready := s.now().Sub(state.UpdatedAt) >= replicationHAArmingGrace
	if !ready {
		ready = s.replicationOwnersReportArmed(ctx)
	}
	if !ready {
		return
	}
	if err := s.Cluster.ArmReplicationHA(clusterModels.ReplicationHAChange{RequestedBy: "leader"}); err != nil {
		logger.L.Warn().Err(err).Msg("replication_ha_arm_failed")
		return
	}
	logger.L.Info().Msg("replication_ha_armed")
}

func (s *Service) replicationOwnersReportArmed(ctx context.Context) bool {
	fences, err := s.Cluster.NodeFences()
	if err != nil {
		return false
	}
	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.WithContext(ctx).
		Where("enabled = ? AND failover_mode = ?", true, clusterModels.ReplicationFailoverAutoForce).
		Find(&policies).Error; err != nil {
		return false
	}
	for i := range policies {
		policy := &policies[i]
		running, known := s.replicationRunningReport(policy.ID, replicationPolicyOwnerEpoch(policy))
		if !known {
			return false
		}
		if !running {
			continue
		}
		fence, ok := fences[strings.TrimSpace(replicationPolicyOwnerNode(policy))]
		if !ok || fence.State != clusterModels.NodeFenceStateArmed {
			return false
		}
	}
	return true
}

func (s *Service) waitLocalReplicationFreeze(ctx context.Context, bootID, running string, verified bool) bool {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if freeze := s.localReplicationFreeze(); freeze != nil && freeze.BootID == strings.TrimSpace(bootID) &&
			freeze.RunningPolicies == running && freeze.GuestsVerifiedStopped == verified {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

func replicationFreezeVerified(
	allStopped, unknown bool,
	existing *clusterModels.ReplicationNodeFreeze,
	bootID string,
) bool {
	if !allStopped {
		return false
	}
	if !unknown {
		return true
	}
	return existing != nil && existing.GuestsVerifiedStopped && existing.BootID == strings.TrimSpace(bootID)
}

func (s *Service) replicationRecoveryProtocolOK() bool {
	return s.Cluster != nil && !s.Cluster.Standalone() &&
		s.Cluster.ClusterProtocolAtLeast(clusterModels.ReplicationRecoveryProtocol)
}

func replicationErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func replicationActivationStepCommitted(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case clusterModels.ReplicationTransitionStatePromoting, clusterModels.ReplicationTransitionStateRollingBack:
		return true
	}
	return false
}
