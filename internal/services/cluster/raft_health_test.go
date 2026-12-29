// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"testing"
	"time"

	"github.com/hashicorp/raft"
)

func TestRaftHeartbeatBookkeeping(t *testing.T) {
	s := &Service{}
	s.raftHealth.failing = map[string]time.Time{}
	failing := func(id string) bool {
		_, ok := s.raftHealth.failing[id]
		return ok
	}
	s.recordRaftHeartbeat(raft.Observation{Data: raft.FailedHeartbeatObservation{PeerID: "node-b", LastContact: time.Now()}})
	if !failing("node-b") || failing("node-c") {
		t.Fatal("a failed heartbeat marks only that peer")
	}
	s.recordRaftHeartbeat(raft.Observation{Data: raft.ResumedHeartbeatObservation{PeerID: "node-b"}})
	if failing("node-b") {
		t.Fatal("a resumed heartbeat clears the peer")
	}
	s.recordRaftHeartbeat(raft.Observation{Data: raft.FailedHeartbeatObservation{PeerID: "node-c"}})
	s.recordRaftHeartbeat(raft.Observation{Data: raft.LeaderObservation{LeaderID: "node-a"}})
	if failing("node-c") {
		t.Fatal("a leadership change starts from the new leader's own heartbeats")
	}
	if s.RaftPeerHeartbeatHealthy("node-b") {
		t.Fatal("without Raft leadership no peer is reported healthy")
	}
}
