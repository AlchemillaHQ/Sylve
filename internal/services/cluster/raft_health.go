// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"strings"
	"sync"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/hashicorp/raft"
)

type raftHeartbeatHealth struct {
	mu      sync.Mutex
	failing map[string]time.Time
	stop    func()
}

func (s *Service) watchRaftHeartbeats(r *raft.Raft) {
	observations := make(chan raft.Observation, 64)
	observer := raft.NewObserver(observations, false, func(o *raft.Observation) bool {
		switch o.Data.(type) {
		case raft.FailedHeartbeatObservation, raft.ResumedHeartbeatObservation, raft.LeaderObservation:
			return true
		}
		return false
	})
	done := make(chan struct{})
	s.raftHealth.mu.Lock()
	if s.raftHealth.stop != nil {
		s.raftHealth.stop()
	}
	s.raftHealth.failing = make(map[string]time.Time)
	s.raftHealth.stop = func() {
		r.DeregisterObserver(observer)
		close(done)
	}
	s.raftHealth.mu.Unlock()
	r.RegisterObserver(observer)
	go func() {
		for {
			select {
			case <-done:
				return
			case observation := <-observations:
				s.recordRaftHeartbeat(observation)
			}
		}
	}()
}

func (s *Service) recordRaftHeartbeat(observation raft.Observation) {
	s.raftHealth.mu.Lock()
	defer s.raftHealth.mu.Unlock()
	switch data := observation.Data.(type) {
	case raft.FailedHeartbeatObservation:
		if _, failing := s.raftHealth.failing[string(data.PeerID)]; !failing {
			s.raftHealth.failing[string(data.PeerID)] = data.LastContact
		}
	case raft.ResumedHeartbeatObservation:
		delete(s.raftHealth.failing, string(data.PeerID))
	case raft.LeaderObservation:
		s.raftHealth.failing = make(map[string]time.Time)
	}
}

func (s *Service) RaftPeerHeartbeatHealthy(nodeID string) bool {
	nodeID = strings.TrimSpace(nodeID)
	r := s.Raft()
	if nodeID == "" || r == nil || r.State() != raft.Leader {
		return false
	}
	future := r.GetConfiguration()
	if future.Error() != nil {
		return false
	}
	member := false
	for _, server := range future.Configuration().Servers {
		if string(server.ID) == nodeID {
			member = true
			break
		}
	}
	if !member {
		return false
	}
	s.raftHealth.mu.Lock()
	defer s.raftHealth.mu.Unlock()
	_, failing := s.raftHealth.failing[nodeID]
	return !failing
}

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
