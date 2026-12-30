// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func newWorkerTestService(leader *atomic.Bool) *Service {
	s := &Service{runningTransitions: make(map[uint]struct{})}
	s.transitionLeaderCheck = leader.Load
	return s
}

func waitFor(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTransitionWorkersCapTransfersButNotPromotions(t *testing.T) {
	var leader atomic.Bool
	leader.Store(true)
	s := newWorkerTestService(&leader)
	release := make(chan struct{})
	var running atomic.Int32
	block := func(context.Context) error {
		running.Add(1)
		<-release
		running.Add(-1)
		return nil
	}
	for id := uint(1); id <= replicationTransferWorkerLimit; id++ {
		if !s.startPolicyTransitionWorker(id, replicationLaneTransfer, "transfer", block) {
			t.Fatalf("transfer worker %d did not start", id)
		}
	}
	if s.startPolicyTransitionWorker(99, replicationLaneTransfer, "transfer", block) {
		t.Fatal("a fifth transfer worker must wait for a free slot")
	}
	if s.IsPolicyTransitionRunning(99) {
		t.Fatal("a refused worker must not keep the policy lock")
	}
	for id := uint(100); id < 110; id++ {
		if !s.startPolicyTransitionWorker(id, replicationLanePromotion, "promotion", block) {
			t.Fatalf("promotion %d was held back by busy transfers", id)
		}
	}
	if s.startPolicyTransitionWorker(100, replicationLanePromotion, "promotion", block) {
		t.Fatal("a second worker for the same policy must be refused")
	}
	waitFor(t, "all workers running", func() bool { return running.Load() == replicationTransferWorkerLimit+10 })
	close(release)
	waitFor(t, "workers finished", func() bool { return running.Load() == 0 && !s.IsPolicyTransitionRunning(1) })
	if !s.startPolicyTransitionWorker(99, replicationLaneTransfer, "transfer", func(context.Context) error { return nil }) {
		t.Fatal("a freed transfer slot must be reusable")
	}
}

func TestTransitionWorkersNeedLeadershipAndStopWithIt(t *testing.T) {
	var leader atomic.Bool
	s := newWorkerTestService(&leader)
	if s.startPolicyTransitionWorker(1, replicationLanePromotion, "promotion", func(context.Context) error { return nil }) {
		t.Fatal("a follower must not start transition workers")
	}
	leader.Store(true)
	cancelled := make(chan error, 1)
	if !s.startPolicyTransitionWorker(1, replicationLanePromotion, "promotion", func(ctx context.Context) error {
		<-ctx.Done()
		cancelled <- ctx.Err()
		return ctx.Err()
	}) {
		t.Fatal("the leader must start workers")
	}
	leader.Store(false)
	s.transitionWorkers.stop()
	select {
	case err := <-cancelled:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("worker context ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("losing leadership must cancel running workers")
	}
	waitFor(t, "lock released", func() bool { return !s.IsPolicyTransitionRunning(1) })
}

func TestReplicationTransitionLaneFor(t *testing.T) {
	for _, tc := range []struct {
		state  string
		unsafe bool
		want   replicationTransitionLane
	}{
		{clusterModels.ReplicationTransitionStateDemoting, false, replicationLaneTransfer},
		{clusterModels.ReplicationTransitionStateCatchup, false, replicationLaneTransfer},
		{clusterModels.ReplicationTransitionStateDemoting, true, replicationLanePromotion},
		{clusterModels.ReplicationTransitionStatePromoting, false, replicationLanePromotion},
		{clusterModels.ReplicationTransitionStateRollingBack, false, replicationLanePromotion},
	} {
		policy := &clusterModels.ReplicationPolicy{TransitionState: tc.state, TransitionAllowUnsafe: tc.unsafe}
		if got := replicationTransitionLaneFor(policy); got != tc.want {
			t.Fatalf("%s unsafe=%v lane=%v want %v", tc.state, tc.unsafe, got, tc.want)
		}
	}
}

func TestReplicationTransportError(t *testing.T) {
	if !replicationTransportError(errors.New("call_forward_failed: replication-catchup: dial tcp: connection refused")) {
		t.Fatal("a failed forward is a transport error")
	}
	if replicationTransportError(errors.New("replication_lease_expired")) || replicationTransportError(nil) {
		t.Fatal("remote handler errors are not retried")
	}
}

func TestReplicationActivationStepCommitted(t *testing.T) {
	for state, want := range map[string]bool{
		clusterModels.ReplicationTransitionStatePromoting:   true,
		clusterModels.ReplicationTransitionStateRollingBack: true,
		clusterModels.ReplicationTransitionStateDemoting:    false,
		clusterModels.ReplicationTransitionStateCatchup:     false,
	} {
		if got := replicationActivationStepCommitted(state); got != want {
			t.Fatalf("%s = %v, want %v", state, got, want)
		}
	}
}
