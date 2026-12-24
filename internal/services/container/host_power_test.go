// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
)

type fakeHostContainerOps struct {
	mu            sync.Mutex
	members       []containerModels.Container
	alive         map[uint]bool
	blockStop     map[uint]bool
	stopDelay     map[uint]time.Duration
	stopErr       map[uint]error
	killErr       map[uint]error
	stops         map[uint]uint
	stopOrder     []uint
	kills         []uint
	locks         []uint
	cleaned       []uint
	inFlight      int
	maxConcurrent int
}

func newFakeHostContainerOps() *fakeHostContainerOps {
	return &fakeHostContainerOps{
		alive:     map[uint]bool{},
		blockStop: map[uint]bool{},
		stopDelay: map[uint]time.Duration{},
		stopErr:   map[uint]error{},
		killErr:   map[uint]error{},
		stops:     map[uint]uint{},
	}
}

func (f *fakeHostContainerOps) records(_ context.Context, ocids []uint) ([]containerModels.Container, error) {
	var records []containerModels.Container
	for _, record := range f.members {
		if slices.Contains(ocids, record.OCID) {
			records = append(records, record)
		}
	}
	slices.SortFunc(records, func(a, b containerModels.Container) int {
		return cmp.Or(cmp.Compare(a.StartOrder, b.StartOrder), cmp.Compare(a.OCID, b.OCID))
	})
	return records, nil
}

func (f *fakeHostContainerOps) running(ctx context.Context, ocid uint) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive[ocid], nil
}

func (f *fakeHostContainerOps) stop(ctx context.Context, ocid uint, timeout uint) error {
	f.mu.Lock()
	f.stops[ocid] = timeout
	f.stopOrder = append(f.stopOrder, ocid)
	f.inFlight++
	f.maxConcurrent = max(f.maxConcurrent, f.inFlight)
	block, delay, err := f.blockStop[ocid], f.stopDelay[ocid], f.stopErr[ocid]
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.alive[ocid] = false
	f.mu.Unlock()
	return nil
}

func (f *fakeHostContainerOps) kill(ctx context.Context, ocid uint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kills = append(f.kills, ocid)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.killErr[ocid]; err != nil {
		return err
	}
	f.alive[ocid] = false
	return nil
}

func (f *fakeHostContainerOps) lock(context.Context, <-chan struct{}, uint) func() {
	return func() {}
}

func (f *fakeHostContainerOps) finished(ocid uint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleaned = append(f.cleaned, ocid)
}

func TestStopContainersForHostOutcomes(t *testing.T) {
	ops := newFakeHostContainerOps()
	for _, ocid := range []uint{1, 2, 4} {
		ops.alive[ocid] = true
	}
	ops.stopErr[2] = errors.New("podman_unreachable")
	ops.stopErr[4] = errors.New("podman_unreachable")
	ops.killErr[4] = errors.New("kill_failed")

	results := map[uint]powerServiceInterfaces.StopResult{}
	for _, result := range stopContainersForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{
		{ID: 1, Timeout: 10 * time.Second},
		{ID: 2, Timeout: 10 * time.Second},
		{ID: 3, Timeout: 10 * time.Second},
		{ID: 4, Timeout: 10 * time.Second},
	}, nil, 8) {
		results[result.ID] = result
	}

	if results[1].Err != nil || results[1].Outcome != powerServiceInterfaces.StopOutcomeStopped || ops.stops[1] != 10 {
		t.Fatalf("container 1 = %+v with podman timeout %d, want a graceful 10s stop", results[1], ops.stops[1])
	}
	if results[2].Err != nil || results[2].Outcome != powerServiceInterfaces.StopOutcomeForced {
		t.Fatalf("container 2 = %+v, want forced after the stop error", results[2])
	}
	if results[3].Outcome != powerServiceInterfaces.StopOutcomeAlreadyStopped {
		t.Fatalf("container 3 = %+v, want already stopped", results[3])
	}
	if results[4].Err == nil {
		t.Fatalf("container 4 = %+v, want the kill error", results[4])
	}
}

func TestStopContainersForHostForceAndDeadline(t *testing.T) {
	ops := newFakeHostContainerOps()
	ops.alive[1], ops.blockStop[1] = true, true
	force := make(chan struct{})
	time.AfterFunc(30*time.Millisecond, func() { close(force) })
	results := stopContainersForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{{ID: 1, Timeout: time.Minute}}, force, 8)
	if results[0].Err != nil || results[0].Outcome != powerServiceInterfaces.StopOutcomeForced || len(ops.kills) != 1 {
		t.Fatalf("forced container = %+v, kills %v", results[0], ops.kills)
	}

	ops = newFakeHostContainerOps()
	ops.alive[2] = true
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	results = stopContainersForHost(expired, ops, []powerServiceInterfaces.StopRequest{{ID: 2, Timeout: time.Minute}}, nil, 8)
	if results[0].Outcome != powerServiceInterfaces.StopOutcomeForced || len(ops.stops) != 0 {
		t.Fatalf("past-deadline container = %+v, stops %v; want a kill without a graceful stop", results[0], ops.stops)
	}
}

func shortHostStopKillTimeout(t *testing.T) {
	previous := hostStopKillTimeout
	hostStopKillTimeout = 50 * time.Millisecond
	t.Cleanup(func() { hostStopKillTimeout = previous })
}

func TestStopContainersForHostKillsAfterAGracefulStopOutlastingTheKillTimeout(t *testing.T) {
	shortHostStopKillTimeout(t)
	slow := 4 * hostStopKillTimeout
	check := func(name string, ctx context.Context, force <-chan struct{}, setup func(*fakeHostContainerOps)) {
		ops := newFakeHostContainerOps()
		ops.alive[1] = true
		setup(ops)
		results := stopContainersForHost(ctx, ops, []powerServiceInterfaces.StopRequest{{ID: 1, Timeout: time.Minute}}, force, 8)
		if results[0].Err != nil || results[0].Outcome != powerServiceInterfaces.StopOutcomeForced ||
			!slices.Equal(ops.kills, []uint{1}) || !slices.Equal(ops.cleaned, []uint{1}) {
			t.Fatalf("%s: container = %+v, kills %v, finished %v; want a forced stop with cleanup", name, results[0], ops.kills, ops.cleaned)
		}
	}
	blocking := func(f *fakeHostContainerOps) { f.blockStop[1] = true }

	force := make(chan struct{})
	time.AfterFunc(slow, func() { close(force) })
	check("force", context.Background(), force, blocking)

	deadline, cancel := context.WithTimeout(context.Background(), slow)
	defer cancel()
	check("deadline", deadline, nil, blocking)

	check("stop error", context.Background(), nil, func(f *fakeHostContainerOps) {
		f.stopDelay[1], f.stopErr[1] = slow, errors.New("podman_unreachable")
	})
}

func stackStopRequests(ops *fakeHostContainerOps, block bool, delay time.Duration) []powerServiceInterfaces.StopRequest {
	requests := []powerServiceInterfaces.StopRequest{}
	for _, member := range ops.members {
		ops.alive[member.OCID], ops.blockStop[member.OCID], ops.stopDelay[member.OCID] = true, block, delay
		requests = append(requests, powerServiceInterfaces.StopRequest{ID: member.OCID, Timeout: time.Minute})
	}
	return requests
}

func TestStopContainersForHostStopsAStackInReverseMemberOrder(t *testing.T) {
	ops := newFakeHostContainerOps()
	ops.members = []containerModels.Container{
		{OCID: 1, Stack: "web", StartOrder: 1},
		{OCID: 2, Stack: "web"},
		{OCID: 3, Stack: "web"},
	}
	requests := stackStopRequests(ops, false, 20*time.Millisecond)
	results := stopContainersForHost(context.Background(), ops, requests, nil, 8)
	for i, result := range results {
		if result.ID != requests[i].ID || result.Err != nil || result.Outcome != powerServiceInterfaces.StopOutcomeStopped {
			t.Fatalf("result %d = %+v, want a graceful stop of %d", i, result, requests[i].ID)
		}
	}
	if !slices.Equal(ops.stopOrder, []uint{1, 3, 2}) || ops.maxConcurrent != 1 {
		t.Fatalf("stop order %v with %d at once, want 1, 3, 2 one at a time", ops.stopOrder, ops.maxConcurrent)
	}
}

func TestStopContainersForHostRunsSeparateStacksInParallel(t *testing.T) {
	ops := newFakeHostContainerOps()
	ops.members = []containerModels.Container{
		{OCID: 1, Stack: "web"},
		{OCID: 2, Stack: "web"},
		{OCID: 3, Stack: "db"},
		{OCID: 4, Stack: "db"},
		{OCID: 5},
	}
	requests := stackStopRequests(ops, false, 100*time.Millisecond)
	for _, result := range stopContainersForHost(context.Background(), ops, requests, nil, 8) {
		if result.Err != nil || result.Outcome != powerServiceInterfaces.StopOutcomeStopped {
			t.Fatalf("result = %+v", result)
		}
	}
	if ops.maxConcurrent != 3 {
		t.Fatalf("max concurrent stops = %d, want both stacks and the standalone container at once", ops.maxConcurrent)
	}
	before := func(a, b uint) bool { return slices.Index(ops.stopOrder, a) < slices.Index(ops.stopOrder, b) }
	if !before(2, 1) || !before(4, 3) {
		t.Fatalf("stop order %v, want each stack in reverse", ops.stopOrder)
	}
}

func TestStopContainersForHostForceReachesTheRestOfAStack(t *testing.T) {
	ops := newFakeHostContainerOps()
	ops.members = []containerModels.Container{
		{OCID: 1, Stack: "web"},
		{OCID: 2, Stack: "web"},
		{OCID: 3, Stack: "web"},
	}
	requests := stackStopRequests(ops, true, 0)
	force := make(chan struct{})
	time.AfterFunc(50*time.Millisecond, func() { close(force) })
	started := time.Now()
	for _, result := range stopContainersForHost(context.Background(), ops, requests, force, 8) {
		if result.Err != nil || result.Outcome != powerServiceInterfaces.StopOutcomeForced {
			t.Fatalf("result = %+v, want forced", result)
		}
	}
	if !slices.Equal(ops.stopOrder, []uint{3}) || !slices.Equal(ops.kills, []uint{3, 2, 1}) {
		t.Fatalf("graceful stops %v, kills %v; want only 3 stopped gracefully, then all killed in reverse", ops.stopOrder, ops.kills)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("forced stack stop took %s", elapsed)
	}
}

func TestContainerStartRefusedWhilePowerOperationDrains(t *testing.T) {
	s := &Service{}
	s.SetStartAdmission(func() error { return powerServiceInterfaces.ErrHostPowerOperationActive })
	if err := s.start(context.Background(), containerModels.Container{OCID: 7, Pool: "zroot"}); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("start error = %v, want node_power_operation_active", err)
	}
}
