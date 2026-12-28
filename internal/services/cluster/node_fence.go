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
	"encoding/json"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func (s *Service) ProposeNodeFence(ctx context.Context, fence clusterModels.NodeFence) error {
	fence.NodeID = strings.TrimSpace(fence.NodeID)
	return s.Propose(ctx, "cluster_node_fence", "set", fence)
}

func (s *Service) NodeFences() (map[string]clusterModels.NodeFence, error) {
	return clusterModels.NodeFences(s.DB)
}

func (s *Service) NodeFenceFor(nodeID string) (*clusterModels.NodeFence, error) {
	return clusterModels.NodeFenceFor(s.DB, nodeID)
}

func (s *Service) OnCommandApplied(commandType string, fn func(action string, data json.RawMessage)) {
	if s == nil || s.fsm == nil {
		return
	}
	s.fsm.AfterApplyCommand(commandType, fn)
}

func (s *Service) ClusterProtocolAtLeast(protocol int) bool {
	if s == nil || s.Standalone() || s.Raft() == nil {
		return false
	}
	return s.requireMemberProtocol(s.Raft(), protocol) == nil
}

const ReplicationHAReasonAutoForceNoFencing = "auto_force_inactive_no_fencing"

func (s *Service) applyReplicationFencingHAState(policy *clusterModels.ReplicationPolicy) {
	if policy == nil || !policy.Enabled || policy.FailoverMode != clusterModels.ReplicationFailoverAutoForce {
		return
	}
	owner := strings.TrimSpace(policy.ActiveNodeID)
	if owner == "" {
		owner = strings.TrimSpace(policy.SourceNodeID)
	}
	missing, err := s.replicationNodesWithoutFencing(owner, policy.Targets)
	if err != nil || len(missing) == 0 {
		return
	}
	policy.HADegraded = true
	appendBackupJobRunnerRebindHAReason(policy, ReplicationHAReasonAutoForceNoFencing)
}
