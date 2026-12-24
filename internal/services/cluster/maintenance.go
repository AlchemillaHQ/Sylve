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
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/hashicorp/raft"
)

var ErrNoLeadershipCandidate = errors.New("no_leadership_candidate")

const (
	leadershipTransferWait = 30 * time.Second
	nodeAnswerTimeout      = 5 * time.Second
)

func (s *Service) NodesInMaintenance() (map[string]clusterModels.NodeMaintenance, error) {
	if s == nil {
		return map[string]clusterModels.NodeMaintenance{}, nil
	}
	return clusterModels.NodesInMaintenance(s.DB)
}

func (s *Service) EnterMaintenance(ctx context.Context, entry clusterModels.NodeMaintenance) error {
	return s.proposeMaintenance(ctx, "enter", entry)
}

func (s *Service) UpdateMaintenance(ctx context.Context, update clusterModels.NodeMaintenanceStateUpdate) error {
	return s.proposeMaintenance(ctx, "set_state", update)
}

func (s *Service) ExitMaintenance(ctx context.Context, nodeID string) error {
	return s.proposeMaintenance(ctx, "exit", clusterModels.NodeMaintenanceExit{NodeID: nodeID})
}

func (s *Service) proposeMaintenance(ctx context.Context, action string, payload any) error {
	if s.Raft() == nil {
		return clusterModels.ErrMaintenanceNeedsCluster
	}
	if err := s.Propose(ctx, "node_maintenance", action, payload); err != nil {
		return err
	}
	s.EmitLeftPanelRefreshClusterWide("node_maintenance_" + action)
	return nil
}

func (s *Service) NodeAnswers(ctx context.Context, nodeID string) bool {
	ctx, cancel := context.WithTimeout(ctx, nodeAnswerTimeout)
	defer cancel()
	_, err := callNode[struct{}, ClusterJoinProgress](ctx, s, nodeID, "join-progress", struct{}{}, 0)
	return err == nil
}

func (s *Service) Clustered() bool {
	return s != nil && s.Raft() != nil
}

func (s *Service) LeaderKnown() bool {
	if s == nil || s.Raft() == nil {
		return false
	}
	address, _ := s.Raft().LeaderWithID()
	return address != ""
}

func (s *Service) TransferLeadershipAway(ctx context.Context) error {
	r := s.Raft()
	if r == nil || r.State() != raft.Leader {
		return nil
	}
	future := r.GetConfiguration()
	if err := future.Error(); err != nil {
		return fmt.Errorf("raft_configuration_unavailable: %w", err)
	}
	nodes, err := s.Nodes()
	if err != nil {
		return err
	}
	online := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		online[strings.TrimSpace(node.NodeUUID)] = strings.EqualFold(strings.TrimSpace(node.Status), "online")
	}
	maintenance, err := s.NodesInMaintenance()
	if err != nil {
		return err
	}
	localNodeID := s.LocalNodeID()
	var candidates []raft.Server
	for _, server := range future.Configuration().Servers {
		id := strings.TrimSpace(string(server.ID))
		if server.Suffrage != raft.Voter || id == localNodeID || !online[id] {
			continue
		}
		if _, ok := maintenance[id]; ok {
			continue
		}
		candidates = append(candidates, server)
	}
	if len(candidates) == 0 {
		return ErrNoLeadershipCandidate
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	if err := r.Barrier(raftApplyTimeout).Error(); err != nil {
		return fmt.Errorf("leadership_transfer_barrier_failed: %w", err)
	}
	var transferErr error
	for _, candidate := range candidates {
		transferErr = r.LeadershipTransferToServer(candidate.ID, candidate.Address).Error()
		if transferErr == nil || r.State() != raft.Leader {
			transferErr = nil
			break
		}
	}
	if transferErr != nil {
		return fmt.Errorf("leadership_transfer_failed: %w", transferErr)
	}
	waitCtx, cancel := context.WithTimeout(ctx, leadershipTransferWait)
	defer cancel()
	ticker := time.NewTicker(raftLeaderPollInterval)
	defer ticker.Stop()
	for {
		if address, leaderID := r.LeaderWithID(); address != "" && strings.TrimSpace(string(leaderID)) != localNodeID {
			return nil
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("leadership_transfer_unconfirmed: %w", waitCtx.Err())
		case <-ticker.C:
		}
	}
}
