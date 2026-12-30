// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"context"
	"fmt"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
)

type ReplicationFreezer interface {
	FreezeForHostPower(ctx context.Context, reason string) (bool, error)
	UnfreezeLocalReplication(ctx context.Context) error
}

func (s *Service) freezer() ReplicationFreezer {
	if s.freeze == nil || !s.clustered() {
		return nil
	}
	return s.freeze
}

func hostGoesDown(action string) bool {
	switch action {
	case models.PowerActionReboot, models.PowerActionPoweroff, models.PowerActionHostShutdown:
		return true
	}
	return false
}

func (s *Service) freezeReplication(a *activeOperation, op *models.PowerOperation) error {
	freezer := s.freezer()
	if freezer == nil || !hostGoesDown(op.Action) {
		return nil
	}
	for {
		ctx, cancel := context.WithTimeout(context.Background(), proposalTimeout)
		frozen, err := freezer.FreezeForHostPower(ctx, op.Action)
		cancel()
		if err == nil {
			if frozen {
				a.setFrozen(true)
			}
			return nil
		}
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_replication_freeze_failed")
		if a.budget() || !s.ownsAutoForcePolicies() {
			return nil
		}
		decision, waitErr := s.awaitChoice(a, op, fmt.Sprintf(
			"Couldn't freeze replication on this node: %v. If the node goes down unfrozen, other nodes fail its protected guests over.", err))
		if waitErr != nil {
			return waitErr
		}
		switch decision {
		case DecisionRetry:
			continue
		case DecisionSkip:
			return nil
		default:
			return errAborted
		}
	}
}

func (s *Service) confirmReplicationFreeze(a *activeOperation, op *models.PowerOperation) {
	freezer := s.freezer()
	if freezer == nil || !hostGoesDown(op.Action) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), proposalTimeout)
	defer cancel()
	frozen, err := freezer.FreezeForHostPower(ctx, op.Action)
	if err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_replication_freeze_confirm_failed")
		return
	}
	if frozen {
		a.setFrozen(true)
	}
}

func (s *Service) releaseReplicationFreeze(a *activeOperation, op *models.PowerOperation) {
	freezer := s.freezer()
	if freezer == nil || !a.isFrozen() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), proposalTimeout)
	defer cancel()
	if err := freezer.UnfreezeLocalReplication(ctx); err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_replication_unfreeze_failed")
		return
	}
	a.setFrozen(false)
}

func (s *Service) ownsAutoForcePolicies() bool {
	policies, err := s.ownedPolicies(context.Background())
	if err != nil {
		return true
	}
	for _, policy := range policies {
		if policy.FailoverMode == clusterModels.ReplicationFailoverAutoForce {
			return true
		}
	}
	return false
}

func (s *Service) shutdownPolicy() string {
	if !s.clustered() {
		return ""
	}
	return clusterModels.HAShutdownPolicy(s.DB)
}

func suggestsMaintenance(policy, action string) bool {
	switch policy {
	case clusterModels.HAShutdownPolicyHandoff:
		return action == models.PowerActionReboot || action == models.PowerActionPoweroff
	case clusterModels.HAShutdownPolicyConditional:
		return action == models.PowerActionPoweroff
	}
	return false
}

func (s *Service) freezeSupported() bool {
	if s.freezer() == nil {
		return false
	}
	nodes, err := s.cluster.Nodes()
	if err != nil || len(nodes) == 0 {
		return false
	}
	for _, node := range nodes {
		if node.Protocol < clusterModels.ReplicationHAProtocol {
			return false
		}
	}
	return true
}
