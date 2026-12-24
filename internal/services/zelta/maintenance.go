// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"errors"
	"fmt"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
)

var errTargetNodeInMaintenance = errors.New("target_node_in_maintenance")

func (s *Service) nodesInMaintenance() (map[string]clusterModels.NodeMaintenance, error) {
	if s.Cluster == nil {
		return map[string]clusterModels.NodeMaintenance{}, nil
	}
	entries, err := s.Cluster.NodesInMaintenance()
	if err != nil {
		return nil, fmt.Errorf("node_maintenance_lookup_failed: %w", err)
	}
	return entries, nil
}

func (s *Service) requireNodeNotInMaintenance(nodeID string) error {
	entries, err := s.nodesInMaintenance()
	if err != nil {
		return err
	}
	if _, ok := entries[strings.TrimSpace(nodeID)]; ok {
		return errTargetNodeInMaintenance
	}
	return nil
}

func (s *Service) demoteGracefully() bool {
	inMaintenance, err := s.localNodeInMaintenance()
	if err != nil {
		logger.L.Warn().Err(err).Msg("replication_demote_maintenance_lookup_failed_stopping_hard")
		return false
	}
	return inMaintenance
}

func (s *Service) nodeInMaintenance(nodeID string) bool {
	entries, err := s.nodesInMaintenance()
	if err != nil {
		logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("replication_node_maintenance_lookup_failed")
		return false
	}
	_, ok := entries[strings.TrimSpace(nodeID)]
	return ok
}

func (s *Service) localNodeInMaintenance() (bool, error) {
	if s.Cluster == nil {
		return false, nil
	}
	nodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if nodeID == "" {
		return false, nil
	}
	entries, err := s.nodesInMaintenance()
	if err != nil {
		return false, err
	}
	_, ok := entries[nodeID]
	return ok, nil
}

func (s *Service) MaintenanceHandoffTargets(policyID uint) (string, []string, error) {
	policy, err := s.Cluster.GetReplicationPolicyByID(policyID)
	if err != nil {
		return "", nil, err
	}
	if policy == nil {
		return "", nil, fmt.Errorf("replication_policy_not_found")
	}
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return "", nil, err
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	maintenance, err := s.nodesInMaintenance()
	if err != nil {
		return "", nil, err
	}
	owner := replicationPolicyOwnerNode(policy)
	eligible := []string{}
	for _, target := range policy.Targets {
		nodeID := strings.TrimSpace(target.NodeID)
		if _, inMaintenance := maintenance[nodeID]; nodeID == owner || inMaintenance || !nodeOnlineByID(nodeByID, nodeID) {
			continue
		}
		eligible = append(eligible, nodeID)
	}
	best, err := s.selectFailoverTarget(policy, owner, nodeByID)
	if err != nil {
		return "", eligible, nil
	}
	return best, eligible, nil
}

func (s *Service) RequestMaintenanceHandoff(policyID uint, targetNodeID string) error {
	return s.enqueueFailoverToLeader(policyID, targetNodeID, replicationFailoverRequestSafe, false, false)
}
