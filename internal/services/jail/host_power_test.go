// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jail

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
)

type fakeHostJailOps struct {
	mu            sync.Mutex
	alive         map[string]bool
	noRecord      map[uint]bool
	removeDelay   map[string]time.Duration
	emergencyErr  map[string]error
	cleaned       []uint
	emergencies   []string
	inFlight      int
	maxConcurrent int
}

func newFakeHostJailOps() *fakeHostJailOps {
	return &fakeHostJailOps{
		alive:        map[string]bool{},
		noRecord:     map[uint]bool{},
		removeDelay:  map[string]time.Duration{},
		emergencyErr: map[string]error{},
	}
}

func jailTestName(ctID uint) string { return fmt.Sprintf("j%d", ctID) }

func (f *fakeHostJailOps) prepare(ctID uint) (jailHostTarget, error) {
	target := jailHostTarget{ctID: ctID, name: jailTestName(ctID), conf: "/dev/null"}
	if !f.noRecord[ctID] {
		target.jail = &jailModels.Jail{CTID: ctID}
	}
	return target, nil
}

func (f *fakeHostJailOps) running(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.alive[name], nil
}

func (f *fakeHostJailOps) remove(ctx context.Context, target jailHostTarget) error {
	f.mu.Lock()
	f.inFlight++
	f.maxConcurrent = max(f.maxConcurrent, f.inFlight)
	delay := f.removeDelay[target.name]
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()
	select {
	case <-time.After(delay):
	case <-ctx.Done():
		return ctx.Err()
	}
	f.mu.Lock()
	f.alive[target.name] = false
	f.mu.Unlock()
	return nil
}

func (f *fakeHostJailOps) emergency(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emergencies = append(f.emergencies, name)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.emergencyErr[name]; err != nil {
		return err
	}
	f.alive[name] = false
	return nil
}

func (f *fakeHostJailOps) finished(target jailHostTarget) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleaned = append(f.cleaned, target.ctID)
}

func jailResults(results []powerServiceInterfaces.StopResult) map[uint]powerServiceInterfaces.StopResult {
	byID := map[uint]powerServiceInterfaces.StopResult{}
	for _, result := range results {
		byID[result.ID] = result
	}
	return byID
}

func TestStopJailsForHostOutcomes(t *testing.T) {
	ops := newFakeHostJailOps()
	for _, ctID := range []uint{1, 2, 4, 5} {
		ops.alive[jailTestName(ctID)] = true
	}
	ops.removeDelay[jailTestName(2)] = time.Minute
	ops.noRecord[4] = true
	ops.removeDelay[jailTestName(5)] = time.Minute
	ops.emergencyErr[jailTestName(5)] = errors.New("jail_remove_failed")

	results := jailResults(stopJailsForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{
		{ID: 1, Timeout: time.Second},
		{ID: 2, Timeout: 30 * time.Millisecond},
		{ID: 3, Timeout: time.Second},
		{ID: 4, Timeout: time.Second},
		{ID: 5, Timeout: 30 * time.Millisecond},
	}, nil, 4))

	want := map[uint]string{
		1: powerServiceInterfaces.StopOutcomeStopped,
		2: powerServiceInterfaces.StopOutcomeForced,
		3: powerServiceInterfaces.StopOutcomeAlreadyStopped,
		4: powerServiceInterfaces.StopOutcomeForced,
	}
	for ctID, outcome := range want {
		if results[ctID].Err != nil || results[ctID].Outcome != outcome {
			t.Fatalf("jail %d = %+v, want %s", ctID, results[ctID], outcome)
		}
	}
	if results[5].Err == nil {
		t.Fatalf("jail 5 = %+v, want the emergency removal error", results[5])
	}
	if len(ops.cleaned) != 4 {
		t.Fatalf("finished = %v, want cleanup for jails 1, 2, 3 and 4", ops.cleaned)
	}
}

func TestStopJailsForHostAlreadyStoppedFinishes(t *testing.T) {
	ops := newFakeHostJailOps()
	ops.noRecord[2] = true
	results := jailResults(stopJailsForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{
		{ID: 1, Timeout: time.Second},
		{ID: 2, Timeout: time.Second},
	}, nil, 4))
	for _, ctID := range []uint{1, 2} {
		if results[ctID].Err != nil || results[ctID].Outcome != powerServiceInterfaces.StopOutcomeAlreadyStopped {
			t.Fatalf("jail %d = %+v, want already stopped", ctID, results[ctID])
		}
	}
	if !slices.Equal(ops.cleaned, []uint{1}) {
		t.Fatalf("finished = %v, want cleanup only for jail 1, which has a record", ops.cleaned)
	}
}

func TestStopJailsForHostFallbackOutlastsTheEmergencyTimeout(t *testing.T) {
	previous := hostStopEmergencyTimeout
	hostStopEmergencyTimeout = 50 * time.Millisecond
	t.Cleanup(func() { hostStopEmergencyTimeout = previous })
	slow := 4 * hostStopEmergencyTimeout

	check := func(name string, ctx context.Context, force <-chan struct{}, delay time.Duration, outcome string, emergencies int) {
		ops := newFakeHostJailOps()
		ops.alive[jailTestName(1)] = true
		ops.removeDelay[jailTestName(1)] = delay
		results := stopJailsForHost(ctx, ops, []powerServiceInterfaces.StopRequest{{ID: 1, Timeout: time.Minute}}, force, 4)
		if results[0].Err != nil || results[0].Outcome != outcome || len(ops.emergencies) != emergencies || !slices.Equal(ops.cleaned, []uint{1}) {
			t.Fatalf("%s: jail = %+v, emergencies %v, finished %v; want %s with cleanup", name, results[0], ops.emergencies, ops.cleaned, outcome)
		}
	}

	check("slow graceful stop", context.Background(), nil, slow, powerServiceInterfaces.StopOutcomeStopped, 0)

	force := make(chan struct{})
	time.AfterFunc(slow, func() { close(force) })
	check("force", context.Background(), force, time.Minute, powerServiceInterfaces.StopOutcomeForced, 1)

	deadline, cancel := context.WithTimeout(context.Background(), slow)
	defer cancel()
	check("deadline", deadline, nil, time.Minute, powerServiceInterfaces.StopOutcomeForced, 1)
}

func TestStopJailsForHostRunsConcurrentlyWithinTheCap(t *testing.T) {
	ops := newFakeHostJailOps()
	requests := []powerServiceInterfaces.StopRequest{}
	for ctID := uint(1); ctID <= 6; ctID++ {
		ops.alive[jailTestName(ctID)] = true
		ops.removeDelay[jailTestName(ctID)] = 50 * time.Millisecond
		requests = append(requests, powerServiceInterfaces.StopRequest{ID: ctID, Timeout: time.Second})
	}
	started := time.Now()
	results := stopJailsForHost(context.Background(), ops, requests, nil, 2)
	for _, result := range results {
		if result.Err != nil || result.Outcome != powerServiceInterfaces.StopOutcomeStopped {
			t.Fatalf("result = %+v", result)
		}
	}
	if ops.maxConcurrent != 2 {
		t.Fatalf("max concurrent removals = %d, want 2", ops.maxConcurrent)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("six 50ms stops with two slots took %s", elapsed)
	}
}

func TestStopJailsForHostForce(t *testing.T) {
	ops := newFakeHostJailOps()
	ops.alive[jailTestName(1)] = true
	ops.removeDelay[jailTestName(1)] = time.Minute
	force := make(chan struct{})
	time.AfterFunc(30*time.Millisecond, func() { close(force) })
	results := stopJailsForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{{ID: 1, Timeout: time.Minute}}, force, 4)
	if results[0].Err != nil || results[0].Outcome != powerServiceInterfaces.StopOutcomeForced {
		t.Fatalf("forced jail = %+v", results[0])
	}
	if len(ops.emergencies) != 1 {
		t.Fatalf("emergencies = %v, want one", ops.emergencies)
	}
}

func TestJailStartRefusedWhilePowerOperationDrains(t *testing.T) {
	s := &Service{}
	s.SetStartAdmission(func() error { return powerServiceInterfaces.ErrHostPowerOperationActive })
	for _, action := range []string{"start", "restart"} {
		if err := s.jailAction(7, action, ""); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
			t.Fatalf("%s error = %v, want node_power_operation_active", action, err)
		}
	}
}
