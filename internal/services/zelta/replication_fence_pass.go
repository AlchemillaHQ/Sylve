// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

type replicationDatasetListingKey struct{}

type replicationDatasetListing struct {
	mu     sync.Mutex
	names  []string
	listed bool
}

func withReplicationDatasetListing(ctx context.Context) context.Context {
	return context.WithValue(ctx, replicationDatasetListingKey{}, &replicationDatasetListing{})
}

func (s *Service) listLocalFilesystemDatasets(ctx context.Context) ([]string, error) {
	listing, _ := ctx.Value(replicationDatasetListingKey{}).(*replicationDatasetListing)
	if listing == nil {
		return s.listLocalFilesystemDatasetsUncached(ctx)
	}
	listing.mu.Lock()
	defer listing.mu.Unlock()
	if !listing.listed {
		names, err := s.listLocalFilesystemDatasetsUncached(ctx)
		if err != nil {
			return nil, err
		}
		listing.names, listing.listed = names, true
	}
	return slices.Clone(listing.names), nil
}

func (s *Service) persistReplicationFenceObservations(observations map[uint]replicationFenceObservation) error {
	data, err := json.Marshal(observations)
	if err != nil {
		return err
	}
	if bytes.Equal(data, s.fenceObservationsWritten) {
		return nil
	}
	if err := persistDurableReplicationFenceObservations(observations); err != nil {
		return err
	}
	s.fenceObservationsWritten = data
	return nil
}

func forgetReplicationDatasetListing(ctx context.Context) {
	if listing, _ := ctx.Value(replicationDatasetListingKey{}).(*replicationDatasetListing); listing != nil {
		listing.mu.Lock()
		listing.names, listing.listed = nil, false
		listing.mu.Unlock()
	}
}

func (s *Service) ReplicationLocalAuthorityValid(policyID uint, ownerEpoch uint64) bool {
	if s.replicationTokenAuthorityValid(policyID, ownerEpoch) {
		return true
	}
	if s.replicationTokenRegime() {
		return false
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	s.replicationFenceMu.Lock()
	defer s.replicationFenceMu.Unlock()
	authority, ok := s.replicationLeaseAuthorities[policyID]
	return ok && authority.ownerNodeID == localNodeID && authority.ownerEpoch == ownerEpoch &&
		!authority.authorityDeadline.IsZero() && s.now().Before(authority.authorityDeadline)
}

func (s *Service) emergencyReadonlyRestoreAllowed(
	policies []clusterModels.ReplicationPolicy,
	guestType string,
	guestID uint,
) bool {
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	for i := range policies {
		policy := &policies[i]
		if !policy.Enabled || policy.GuestID != guestID || !strings.EqualFold(policy.GuestType, guestType) {
			continue
		}
		return replicationPolicyOwnerNode(policy) == localNodeID &&
			s.ReplicationLocalAuthorityValid(policy.ID, replicationPolicyOwnerEpoch(policy))
	}
	return true
}

func (s *Service) localOwnedRunningReportWithin(ctx context.Context) map[uint]bool {
	s.fencing.mu.Lock()
	cached := maps.Clone(s.fencing.ownedRunning)
	fresh := s.fencing.ownedRunning != nil && s.now().Sub(s.fencing.ownedRunningAt) < replicationFencingRunningMaxAge
	busy := s.fencing.ownedRunningBusy
	if !fresh && !busy {
		s.fencing.ownedRunningBusy = true
	}
	s.fencing.mu.Unlock()
	if fresh || busy {
		return cached
	}
	done := make(chan map[uint]bool, 1)
	go func() {
		reportCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), replicationRunningReportRefresh)
		defer cancel()
		report := s.localOwnedRunningReport(reportCtx)
		s.fencing.mu.Lock()
		s.fencing.ownedRunningBusy = false
		s.fencing.mu.Unlock()
		done <- report
	}()
	timer := time.NewTimer(replicationRunningReportBudget)
	defer timer.Stop()
	select {
	case report := <-done:
		return report
	case <-timer.C:
		return cached
	}
}
