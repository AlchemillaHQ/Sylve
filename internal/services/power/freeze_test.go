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
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
)

type fakeFreezer struct {
	log       *callLog
	mu        sync.Mutex
	reasons   []string
	failures  []error
	unfreezes int
}

func (f *fakeFreezer) FreezeForHostPower(_ context.Context, reason string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reasons = append(f.reasons, reason)
	if len(f.failures) > 0 {
		err := f.failures[0]
		f.failures = f.failures[1:]
		if err != nil {
			return false, err
		}
	}
	f.log.add("freeze:" + reason)
	return true, nil
}

func (f *fakeFreezer) UnfreezeLocalReplication(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unfreezes++
	f.log.add("unfreeze")
	return nil
}

func (f *fakeFreezer) state() ([]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reasons), f.unfreezes
}

func (h *harness) frozen() *fakeFreezer {
	h.t.Helper()
	h.clustered(false)
	freezer := &fakeFreezer{log: h.log}
	h.service.freeze = freezer
	return freezer
}

func TestRebootFreezesBeforeTheDrainAndConfirmsAfter(t *testing.T) {
	h := newHarness(t)
	h.seed()
	freezer := h.frozen()
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	steps := h.log.all()
	if len(steps) < 3 || steps[0] != "freeze:reboot" || steps[len(steps)-1] != "freeze:reboot" {
		t.Fatalf("freeze must wrap the drain, got %v", steps)
	}
	if reasons, unfreezes := freezer.state(); len(reasons) != 2 || unfreezes != 0 {
		t.Fatalf("freezes %v, unfreezes %d", reasons, unfreezes)
	}
}

func TestDrainDoesNotFreeze(t *testing.T) {
	h := newHarness(t)
	h.seed()
	freezer := h.frozen()
	op, err := h.service.Drain(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitStatus(op.ID, models.PowerStatusSuccess)
	if reasons, _ := freezer.state(); len(reasons) != 0 {
		t.Fatalf("a drain keeps the node running and must not freeze, got %v", reasons)
	}
}

func TestRebootFreezeFailureAsksWhenAutoForceGuestsAreOwned(t *testing.T) {
	h := newHarness(t)
	h.seed()
	freezer := h.frozen()
	freezer.failures = []error{errors.New("no_quorum")}
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	if err := h.db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", policyID).
		Update("failover_mode", clusterModels.ReplicationFailoverAutoForce).Error; err != nil {
		t.Fatal(err)
	}
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if !strings.Contains(view.Message, "Couldn't freeze replication on this node: no_quorum") {
		t.Fatalf("message = %q", view.Message)
	}
	if steps := h.log.all(); len(steps) != 0 {
		t.Fatalf("no guest may stop before the freeze is settled, got %v", steps)
	}
	if err := h.service.Resume(op.ID, DecisionRetry); err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if steps := h.log.all(); steps[0] != "freeze:reboot" {
		t.Fatalf("retry must freeze before stopping guests, got %v", steps)
	}
}

func TestRebootFreezeFailureWithoutAutoForceGuestsContinues(t *testing.T) {
	h := newHarness(t)
	h.seed()
	freezer := h.frozen()
	freezer.failures = []error{errors.New("no_quorum"), errors.New("no_quorum")}
	h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if reasons, _ := freezer.state(); len(reasons) != 2 {
		t.Fatalf("freeze attempts = %v", reasons)
	}
}

func TestCancelledRebootUnfreezes(t *testing.T) {
	h := newHarness(t)
	h.seed()
	freezer := h.frozen()
	release := make(chan struct{})
	h.containers.stopFn = func(_ context.Context, request powerServiceInterfaces.StopRequest, _ <-chan struct{}) powerServiceInterfaces.StopResult {
		<-release
		return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	}
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	<-h.containers.started
	if err := h.service.Cancel(op.ID); err != nil {
		t.Fatal(err)
	}
	close(release)
	h.waitStatus(op.ID, models.PowerStatusCancelled)
	if _, unfreezes := freezer.state(); unfreezes != 1 {
		t.Fatalf("a cancelled reboot must unfreeze the node, unfreezes=%d", unfreezes)
	}
}

func TestPreflightSuggestsHandoffFromTheShutdownPolicy(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cluster, _ := h.clustered(false)
	h.service.freeze = &fakeFreezer{log: h.log}
	for i := range cluster.nodes {
		cluster.nodes[i].Protocol = clusterModels.ReplicationHAProtocol
	}
	h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	for _, tc := range []struct {
		action  string
		handoff bool
	}{
		{models.PowerActionReboot, false},
		{models.PowerActionPoweroff, true},
	} {
		preflight, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: tc.action})
		if err != nil {
			t.Fatal(err)
		}
		if preflight.ShutdownPolicy != clusterModels.HAShutdownPolicyConditional || preflight.SuggestHandoff != tc.handoff {
			t.Fatalf("%s: policy %q handoff %v", tc.action, preflight.ShutdownPolicy, preflight.SuggestHandoff)
		}
		if !slices.ContainsFunc(preflight.Warnings, func(w Warning) bool { return w.Kind == WarningProtectedGuestsFrozen }) {
			t.Fatalf("%s: warnings %+v", tc.action, preflight.Warnings)
		}
	}
}
