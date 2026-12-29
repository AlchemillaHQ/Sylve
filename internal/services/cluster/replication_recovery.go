// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"context"
	"fmt"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
)

func (s *Service) AbortReplicationPolicyTransition(abort clusterModels.ReplicationPolicyTransitionAbort) error {
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}
	return s.apply("replication_policy_transition", "abort", abort)
}

func (s *Service) ForceDeleteReplicationPolicy(payload clusterModels.ReplicationPolicyForceDelete) error {
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}
	return s.apply("replication_policy", "force_delete", payload)
}

func (s *Service) CancelReplicationPolicyDelete(payload clusterModels.ReplicationPolicyCancelDelete) error {
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}
	return s.apply("replication_protection_state", "cancel_delete", payload)
}

func (s *Service) RemoveReplicationPolicyTarget(payload clusterModels.ReplicationPolicyTargetRemoval) error {
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}
	return s.apply("replication_policy_target", "remove", payload)
}

func (s *Service) AbandonReplicationRunOperation(payload clusterModels.ReplicationRunOperationAbandon) error {
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}
	return s.apply("replication_policy_schedule", "abandon", payload)
}

func (s *Service) ReplicationPolicyTombstones() ([]clusterModels.ReplicationPolicyTombstone, error) {
	return clusterModels.ReplicationPolicyTombstones(s.DB)
}

func (s *Service) ReplicationPolicyTombstoneFor(policyID uint) (*clusterModels.ReplicationPolicyTombstone, error) {
	return clusterModels.ReplicationPolicyTombstoneFor(s.DB, policyID)
}

func (s *Service) ReplicationClaimsForGuest(guestType string, guestID uint) ([]clusterModels.ReplicationClaim, error) {
	return clusterModels.ReplicationClaimsForGuest(s.DB, guestType, guestID)
}

func (s *Service) releasePeerReplicationRoles(ctx context.Context, nodeID string) {
	if !s.ClusterProtocolAtLeast(clusterModels.ReplicationRecoveryProtocol) {
		return
	}
	db := s.DB.WithContext(ctx)
	var owned []clusterModels.ReplicationPolicy
	if err := db.Where("active_node_id = ? OR (TRIM(COALESCE(active_node_id, '')) = '' AND source_node_id = ?)", nodeID, nodeID).
		Find(&owned).Error; err != nil {
		logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("peer_removal_owned_policies_scan_failed")
		return
	}
	ownedPolicies := make(map[uint]bool, len(owned))
	ownedGuests := make(map[string]bool, len(owned))
	for _, policy := range owned {
		ownedPolicies[policy.ID] = true
		ownedGuests[fmt.Sprintf("%s:%d", policy.GuestType, policy.GuestID)] = true
	}
	var targets []clusterModels.ReplicationPolicyTarget
	if err := db.Where("node_id = ?", nodeID).Order("policy_id ASC").Find(&targets).Error; err != nil {
		logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("peer_removal_replication_targets_scan_failed")
	}
	for _, target := range targets {
		if err := s.RemoveReplicationPolicyTarget(clusterModels.ReplicationPolicyTargetRemoval{
			PolicyID: target.PolicyID, NodeID: nodeID,
		}); err != nil {
			logger.L.Info().Err(err).Uint("policy_id", target.PolicyID).Str("node_id", nodeID).
				Msg("peer_removal_replication_target_kept")
			continue
		}
		logger.L.Info().Uint("policy_id", target.PolicyID).Str("node_id", nodeID).Msg("peer_removal_replication_target_removed")
	}
	var runs []clusterModels.ReplicationRunOperation
	if err := db.Where("holder_node_id = ?", nodeID).Order("policy_id ASC").Find(&runs).Error; err != nil {
		logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("peer_removal_replication_runs_scan_failed")
	}
	for _, run := range runs {
		if ownedPolicies[run.PolicyID] {
			continue
		}
		if err := s.AbandonReplicationRunOperation(clusterModels.ReplicationRunOperationAbandon{
			PolicyID: run.PolicyID, Token: run.Token, OwnerEpoch: run.OwnerEpoch,
		}); err != nil {
			logger.L.Info().Err(err).Uint("policy_id", run.PolicyID).Str("node_id", nodeID).
				Msg("peer_removal_replication_run_kept")
		}
	}
	var operations []clusterModels.ReplicationGuestOperation
	if err := db.Where("owner_node_id = ?", nodeID).Find(&operations).Error; err != nil {
		logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("peer_removal_guest_operations_scan_failed")
	}
	for _, operation := range operations {
		if ownedGuests[fmt.Sprintf("%s:%d", operation.GuestType, operation.GuestID)] {
			continue
		}
		if err := s.AbandonReplicationGuestOperation(clusterModels.ReplicationGuestOperationAbandon{
			GuestType: operation.GuestType, GuestID: operation.GuestID, Token: operation.Token, Reason: "peer_removed",
		}); err != nil {
			logger.L.Info().Err(err).Str("token", operation.Token).Str("node_id", nodeID).
				Msg("peer_removal_guest_operation_kept")
		}
	}
}

const (
	CallReplicationClaim       = "replication-claim"
	CallReplicationForceDelete = "replication-force-delete"
	CallReplicationHADisarm    = "replication-ha-disarm"
	CallReplicationHAArm       = "replication-ha-arm"
)

type ReplicationClaimCall struct {
	PolicyID        uint   `json:"policyId"`
	TargetNodeID    string `json:"targetNodeId"`
	StartGuest      *bool  `json:"startGuest,omitempty"`
	ConfirmOwnerOff bool   `json:"confirmOwnerOff"`
}

type ReplicationForceDeleteCall struct {
	PolicyID         uint   `json:"policyId"`
	RequestedBy      string `json:"requestedBy"`
	Reason           string `json:"reason"`
	ConfirmOwnerLost bool   `json:"confirmOwnerLost"`
}

func (s *Service) requireReplicationReadinessIssuer(issuer string, policyID uint) error {
	issuer = strings.TrimSpace(issuer)
	if issuer == strings.TrimSpace(s.LocalNodeID()) {
		return nil
	}
	var policy clusterModels.ReplicationPolicy
	if err := s.DB.Select("id", "source_node_id", "active_node_id").First(&policy, policyID).Error; err != nil {
		return err
	}
	owner := strings.TrimSpace(policy.ActiveNodeID)
	if owner == "" {
		owner = strings.TrimSpace(policy.SourceNodeID)
	}
	if issuer == "" || issuer != owner {
		return fmt.Errorf("replication_readiness_issuer_not_owner")
	}
	return nil
}

type ReplicationTargetPoolCheck func(guestType string, guestID uint, ownerNodeID string, targetNodeIDs []string) error

func (s *Service) SetReplicationTargetPoolCheck(check ReplicationTargetPoolCheck) {
	s.replicationTargetPoolCheck = check
}
