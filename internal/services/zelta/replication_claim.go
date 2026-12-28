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
	"math"
	"slices"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/hashicorp/raft"
)

const replicationClaimReason = "manual_claim"

type ReplicationClaimRequest struct {
	PolicyID        uint   `json:"policyId"`
	TargetNodeID    string `json:"targetNodeId"`
	StartGuest      *bool  `json:"startGuest,omitempty"`
	ConfirmOwnerOff bool   `json:"confirmOwnerOff"`
}

func replicationTransitionIsClaim(transition *clusterModels.ReplicationPolicyTransition) bool {
	return transition != nil && strings.TrimSpace(transition.Reason) == replicationClaimReason
}

func (s *Service) replicationClaimOwnerCleared(
	policy *clusterModels.ReplicationPolicy,
	owner string,
	nodeByID map[string]clusterModels.ClusterNode,
	confirmOwnerOff bool,
) error {
	if confirmOwnerOff {
		return nil
	}
	if freeze, err := s.Cluster.NodeFreezeFor(owner); err == nil && freeze != nil && freeze.GuestsVerifiedStopped {
		return nil
	}
	fence := s.replicationNodeFence(owner)
	if !replicationOwnerFenced(fence) {
		return fmt.Errorf("replication_claim_owner_powered_off_confirmation_required")
	}
	if freeze, err := s.Cluster.NodeFreezeFor(owner); err == nil && freeze != nil {
		return fmt.Errorf("replication_claim_owner_powered_off_confirmation_required")
	}
	node, ok := nodeByID[owner]
	if !ok || node.LastSeenAt == nil || s.now().UTC().Sub(node.LastSeenAt.UTC()) < replicationForcedPromotionWaitFor(fence) {
		return fmt.Errorf("replication_claim_owner_not_offline_long_enough")
	}
	return nil
}

func (s *Service) ClaimReplicationPolicy(ctx context.Context, request ReplicationClaimRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if request.PolicyID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	if s.Cluster.Raft() != nil && s.Cluster.Raft().State() != raft.Leader {
		return fmt.Errorf("not_leader")
	}
	if !s.replicationHAProtocolOK() {
		return fmt.Errorf("cluster_protocol_outdated")
	}
	if !s.replicationHAArmed() {
		return clusterModels.ErrReplicationHADisarmed
	}
	policy, err := s.Cluster.GetReplicationPolicyByID(request.PolicyID)
	if err != nil {
		return err
	}
	if policy == nil {
		return fmt.Errorf("replication_policy_not_found")
	}
	if !policy.Enabled {
		return fmt.Errorf("replication_policy_disabled")
	}
	if !replicationPolicyAcceptsNewTransition(policy) {
		return fmt.Errorf("replication_policy_not_available_for_transition")
	}
	owner := strings.TrimSpace(replicationPolicyOwnerNode(policy))
	epoch := replicationPolicyOwnerEpoch(policy)
	if owner == "" || epoch == 0 {
		return fmt.Errorf("replication_policy_owner_missing")
	}
	if epoch == math.MaxUint64 {
		return fmt.Errorf("replication_owner_epoch_exhausted")
	}
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return err
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	if nodeOnlineByID(nodeByID, owner) {
		return fmt.Errorf("replication_claim_owner_online_use_move")
	}
	quorumOK, quorumErr := s.hasFailoverQuorum(nodeByID)
	if quorumErr != nil {
		return fmt.Errorf("force_failover_quorum_check_failed: %w", quorumErr)
	}
	if !quorumOK {
		return fmt.Errorf("force_failover_requires_quorum")
	}
	if err := s.replicationClaimOwnerCleared(policy, owner, nodeByID, request.ConfirmOwnerOff); err != nil {
		return err
	}

	targetNodeID := strings.TrimSpace(request.TargetNodeID)
	if targetNodeID == "" {
		targetNodeID, err = s.selectFailoverTargetWithReadiness(policy, owner, nodeByID, true, true)
		if err != nil {
			return err
		}
	}
	if targetNodeID == owner {
		return fmt.Errorf("replication_target_same_as_owner")
	}
	if !replicationPolicyHasTargetNode(policy, targetNodeID) {
		return fmt.Errorf("replication_target_not_configured_for_policy")
	}
	if !nodeOnlineByID(nodeByID, targetNodeID) {
		return fmt.Errorf("replication_target_node_offline")
	}
	if err := s.requireNodeNotInMaintenance(targetNodeID); err != nil {
		return err
	}
	if err := s.resolveClaimTargetPromote(ctx, policy, targetNodeID); err != nil {
		return err
	}
	if policy, err = s.Cluster.GetReplicationPolicyByID(policy.ID); err != nil {
		return err
	}
	if replicationPolicyOwnerEpoch(policy) != epoch || strings.TrimSpace(replicationPolicyOwnerNode(policy)) != owner {
		return fmt.Errorf("replication_owner_epoch_changed")
	}
	if err := s.validateUnsafeFailoverTargetGeneration(policy, targetNodeID); err != nil {
		return err
	}
	if err := s.abandonDeadOwnerGuestOperation(policy, owner); err != nil {
		return err
	}

	desiredRunning := false
	if request.StartGuest != nil {
		desiredRunning = *request.StartGuest
	} else if freeze, freezeErr := s.Cluster.NodeFreezeFor(owner); freezeErr == nil && freeze != nil {
		desiredRunning = slices.Contains(clusterModels.ParseReplicationPolicyIDs(freeze.RunningPolicies), policy.ID)
	} else if reported, ok := s.replicationRunningReport(policy.ID, epoch); ok {
		desiredRunning = reported
	}
	runID := fmt.Sprintf("claim-%d-%s", policy.ID, compactNowToken())
	if request.ConfirmOwnerOff {
		s.rememberOwnerOffConfirmation(runID)
	}
	requestedAt := s.now().UTC()
	transition := clusterModels.ReplicationPolicyTransition{
		State:                clusterModels.ReplicationTransitionStateDemoting,
		RunID:                runID,
		Reason:               replicationClaimReason,
		SourceNodeID:         owner,
		TargetNodeID:         targetNodeID,
		OwnerEpoch:           epoch,
		RequestedAt:          &requestedAt,
		AllowUnsafe:          true,
		MovePinnedSource:     true,
		TriggerValidationRun: true,
		OriginalSourceNodeID: strings.TrimSpace(policy.SourceNodeID),
		OriginalRunning:      &desiredRunning,
	}
	if err := bindReplicationTransitionGenerationEvidence(policy, targetNodeID, &transition, false); err != nil {
		return err
	}
	if err := s.Cluster.BeginReplicationPolicyTransition(clusterModels.ReplicationPolicyTransitionBegin{
		PolicyID:           policy.ID,
		ExpectedOwnerEpoch: epoch,
		Transition:         transition,
		ProtectionState:    clusterModels.ReplicationProtectionStateSuspended,
		Claim:              true,
		OwnerOffConfirmed:  request.ConfirmOwnerOff,
	}); err != nil {
		return err
	}
	enqueueCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.EnqueueJSON(enqueueCtx, replicationFailoverJobQueueName, replicationFailoverJobPayload{
		PolicyID:         policy.ID,
		RunID:            runID,
		TargetNodeID:     targetNodeID,
		Mode:             replicationFailoverRequestForce,
		ConfirmDataLoss:  true,
		MovePinnedSource: true,
		ConfirmOwnerOff:  request.ConfirmOwnerOff,
	}); err != nil {
		reloaded, loadErr := s.Cluster.GetReplicationPolicyByID(policy.ID)
		if loadErr == nil && reloaded != nil {
			return s.failPolicyTransition(reloaded, fmt.Errorf("replication_claim_enqueue_failed: %w", err))
		}
		return fmt.Errorf("replication_claim_enqueue_failed: %w", err)
	}
	logger.L.Warn().Uint("policy_id", policy.ID).Str("from", owner).Str("to", targetNodeID).
		Bool("start_guest", desiredRunning).Bool("owner_off_confirmed", request.ConfirmOwnerOff).
		Msg("replication_policy_claim_requested")
	return nil
}

func (s *Service) abandonDeadOwnerGuestOperation(policy *clusterModels.ReplicationPolicy, owner string) error {
	var operation clusterModels.ReplicationGuestOperation
	result := s.DB.Where("guest_type = ? AND guest_id = ?", strings.TrimSpace(policy.GuestType), policy.GuestID).
		Limit(1).Find(&operation)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	if strings.TrimSpace(operation.OwnerNodeID) != owner {
		return fmt.Errorf("replication_claim_guest_operation_held_by_live_node")
	}
	return s.Cluster.AbandonReplicationGuestOperation(clusterModels.ReplicationGuestOperationAbandon{
		GuestType: operation.GuestType,
		GuestID:   operation.GuestID,
		Token:     operation.Token,
		Reason:    "claim",
	})
}

const (
	replicationClaimProbeSettled   = "settled"
	replicationClaimProbeCommitted = "committed"
	replicationClaimProbePromoted  = "promoted"
	replicationClaimProbeMixed     = "mixed"
)

type replicationClaimProbeRequest struct {
	PolicyID   uint   `json:"policyId"`
	OwnerEpoch uint64 `json:"ownerEpoch"`
}

type replicationClaimProbeResponse struct {
	Outcome string   `json:"outcome"`
	Roots   []string `json:"roots,omitempty"`
}

func (s *Service) replicationClaimProbeCall(
	ctx context.Context,
	_ string,
	req replicationClaimProbeRequest,
) (replicationClaimProbeResponse, error) {
	return s.probeReplicationClaimTarget(ctx, req)
}

func (s *Service) probeReplicationClaimTarget(
	ctx context.Context,
	req replicationClaimProbeRequest,
) (replicationClaimProbeResponse, error) {
	if req.PolicyID == 0 || req.OwnerEpoch == 0 {
		return replicationClaimProbeResponse{}, fmt.Errorf("invalid_request: policyId and ownerEpoch are required")
	}
	policy, err := s.Cluster.GetReplicationPolicyByID(req.PolicyID)
	if err != nil {
		return replicationClaimProbeResponse{}, err
	}
	if replicationPolicyOwnerEpoch(policy) != req.OwnerEpoch {
		return replicationClaimProbeResponse{}, fmt.Errorf("replication_owner_epoch_changed")
	}
	target := replicationPolicyTargetByNode(policy, s.Cluster.LocalNodeID())
	if target == nil {
		return replicationClaimProbeResponse{}, fmt.Errorf("replication_target_not_configured_for_policy")
	}
	if target.PromotingSince == nil {
		return replicationClaimProbeResponse{Outcome: replicationClaimProbeSettled}, nil
	}
	if replicationTargetCommittedComplete(target, req.OwnerEpoch) {
		committed := replicationGenerationEvidence{
			GenerationID: strings.TrimSpace(target.CommittedGenerationID),
			OwnerEpoch:   target.CommittedOwnerEpoch,
			ManifestHash: strings.TrimSpace(target.CommittedManifestHash),
			RootCount:    target.CommittedDatasetCount,
		}
		if s.verifyLocalReplicationGeneration(ctx, policy, committed, "on") == nil {
			return replicationClaimProbeResponse{Outcome: replicationClaimProbeCommitted}, nil
		}
	}
	if target.OwnerEpoch == req.OwnerEpoch && target.RequiredDatasetCount > 0 {
		promoting := replicationGenerationEvidence{
			GenerationID: strings.TrimSpace(target.GenerationID),
			OwnerEpoch:   target.OwnerEpoch,
			ManifestHash: strings.TrimSpace(target.ManifestHash),
			RootCount:    target.RequiredDatasetCount,
		}
		if s.verifyLocalReplicationGeneration(ctx, policy, promoting, "on") == nil {
			return replicationClaimProbeResponse{Outcome: replicationClaimProbePromoted}, nil
		}
	}
	return replicationClaimProbeResponse{
		Outcome: replicationClaimProbeMixed,
		Roots:   s.describeLocalReplicationRoots(ctx, policy),
	}, nil
}

func (s *Service) describeLocalReplicationRoots(ctx context.Context, policy *clusterModels.ReplicationPolicy) []string {
	datasets, err := s.findLocalGuestDatasets(ctx, policy.GuestType, policy.GuestID)
	if err != nil {
		return []string{"local datasets unreadable: " + err.Error()}
	}
	roots := make([]string, 0, len(datasets))
	for _, dataset := range datasets {
		runID, _ := readLocalReplicationProperty(ctx, dataset, replicationPropertyRunID)
		state, _ := readLocalReplicationProperty(ctx, dataset, replicationPropertyState)
		roots = append(roots, fmt.Sprintf("%s generation=%s state=%s", dataset, runID, state))
	}
	return roots
}

func (s *Service) resolveClaimTargetPromote(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	targetNodeID string,
) error {
	target := replicationPolicyTargetByNode(policy, targetNodeID)
	if target == nil || target.PromotingSince == nil {
		return nil
	}
	epoch := replicationPolicyOwnerEpoch(policy)
	request := replicationClaimProbeRequest{PolicyID: policy.ID, OwnerEpoch: epoch}
	var probe replicationClaimProbeResponse
	var err error
	if targetNodeID == strings.TrimSpace(s.Cluster.LocalNodeID()) {
		probe, err = s.probeReplicationClaimTarget(ctx, request)
	} else {
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		probe, err = cluster.CallNodeNow[replicationClaimProbeRequest, replicationClaimProbeResponse](
			probeCtx, s.Cluster, targetNodeID, "replication-claim-probe", request,
		)
		cancel()
	}
	if err != nil {
		return fmt.Errorf("replication_claim_target_probe_failed: %w", err)
	}
	now := s.now().UTC()
	update := clusterModels.ReplicationTargetReadinessUpdate{
		PolicyID:             policy.ID,
		NodeID:               targetNodeID,
		ExpectedOwnerEpoch:   epoch,
		EvaluatedAt:          now,
		GenerationID:         strings.TrimSpace(target.GenerationID),
		ManifestHash:         strings.TrimSpace(target.ManifestHash),
		RequiredDatasetCount: target.RequiredDatasetCount,
	}
	switch probe.Outcome {
	case replicationClaimProbeSettled:
		return nil
	case replicationClaimProbeCommitted:
		update.LastError = "replication_generation_promote_abandoned"
		update.Committed = clusterModels.ReplicationTargetCommittedSettled
	case replicationClaimProbePromoted:
		readyUntil := replicationTargetReadyUntil(policy, now)
		update.Ready = true
		update.CompletedDatasetCount = target.RequiredDatasetCount
		update.LastVerifiedAt = &now
		update.ReadyUntil = &readyUntil
		update.Committed = clusterModels.ReplicationTargetCommittedRecord
	default:
		return fmt.Errorf("replication_claim_target_promote_partial: %s", strings.Join(probe.Roots, "; "))
	}
	if err := s.publishReplicationTargetReadiness(update); err != nil {
		return fmt.Errorf("replication_claim_target_settle_failed: %w", err)
	}
	logger.L.Warn().Uint("policy_id", policy.ID).Str("target", targetNodeID).Str("outcome", probe.Outcome).
		Msg("replication_claim_target_promote_resolved")
	return nil
}
