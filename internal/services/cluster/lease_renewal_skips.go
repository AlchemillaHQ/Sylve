// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
)

func (s *Service) logReplicationLeaseRenewalSkips(renewals []clusterModels.ReplicationLease) {
	for _, lease := range renewals {
		reason, err := clusterModels.ReplicationLeaseRenewalSkipReason(s.DB, lease)
		if err != nil {
			logger.L.Debug().Err(err).Uint("policy_id", lease.PolicyID).Msg("replication_lease_renewal_skip_check_failed")
			continue
		}
		previous, _ := s.leaseRenewalSkips.Load(lease.PolicyID)
		if previous == nil {
			previous = ""
		}
		if previous.(string) == reason {
			continue
		}
		if reason == "" {
			s.leaseRenewalSkips.Delete(lease.PolicyID)
			logger.L.Info().Uint("policy_id", lease.PolicyID).Str("owner_node_id", lease.OwnerNodeID).
				Str("previous_reason", previous.(string)).Msg("replication_lease_renewal_applies_again")
			continue
		}
		s.leaseRenewalSkips.Store(lease.PolicyID, reason)
		logger.L.Info().Uint("policy_id", lease.PolicyID).Str("owner_node_id", lease.OwnerNodeID).
			Uint64("owner_epoch", lease.OwnerEpoch).Uint64("version", lease.Version).Str("reason", reason).
			Msg("replication_lease_renewal_would_be_skipped")
	}
}
