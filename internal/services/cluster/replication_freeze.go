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
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func (s *Service) ProposeNodeFreeze(ctx context.Context, freeze clusterModels.ReplicationNodeFreeze) error {
	freeze.NodeID = strings.TrimSpace(freeze.NodeID)
	return s.Propose(ctx, "replication_node", "freeze", freeze)
}

func (s *Service) ProposeNodeUnfreeze(ctx context.Context, nodeID string) error {
	return s.Propose(ctx, "replication_node", "unfreeze", clusterModels.ReplicationNodeUnfreeze{NodeID: strings.TrimSpace(nodeID)})
}

func (s *Service) NodeFreezes() (map[string]clusterModels.ReplicationNodeFreeze, error) {
	return clusterModels.ReplicationNodeFreezes(s.DB)
}

func (s *Service) NodeFreezeFor(nodeID string) (*clusterModels.ReplicationNodeFreeze, error) {
	return clusterModels.ReplicationNodeFreezeFor(s.DB, nodeID)
}

func (s *Service) ReplicationHAState() (clusterModels.ReplicationHAState, error) {
	return clusterModels.CurrentReplicationHAState(s.DB)
}

func (s *Service) DisarmReplicationHA(change clusterModels.ReplicationHAChange) error {
	return s.apply("replication_ha", "disarm", change)
}

func (s *Service) StartArmingReplicationHA(change clusterModels.ReplicationHAChange) error {
	return s.apply("replication_ha", "arming", change)
}

func (s *Service) ArmReplicationHA(change clusterModels.ReplicationHAChange) error {
	return s.apply("replication_ha", "arm", change)
}

func (s *Service) AbandonReplicationGuestOperation(abandon clusterModels.ReplicationGuestOperationAbandon) error {
	return s.apply("replication_guest_operation", "abandon", abandon)
}

func (s *Service) SetHAShutdownPolicy(policy string) error {
	return s.apply("cluster_option", "set_ha_shutdown_policy", clusterModels.ClusterHAShutdownPolicy{Policy: strings.TrimSpace(policy)})
}

func (s *Service) HAShutdownPolicy() string {
	return clusterModels.HAShutdownPolicy(s.DB)
}
