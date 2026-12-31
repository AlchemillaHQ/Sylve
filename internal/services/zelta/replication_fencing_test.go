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
	"encoding/json"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/fencing"
)

func newFencingTestService(t *testing.T) (*Service, *fakeReplicationRuntimeClock) {
	t.Helper()
	db := newZeltaServiceTestDB(t)
	service := newTestZeltaService(db)
	service.Cluster.NodeID = "node-a"
	clock := &fakeReplicationRuntimeClock{now: time.Date(2045, time.January, 1, 0, 0, 0, 0, time.UTC)}
	service.setReplicationRuntimeClock(clock)
	return service, clock
}

func seedFencingLease(t *testing.T, s *Service, policyID uint, epoch, version uint64) {
	t.Helper()
	lease := clusterModels.ReplicationLease{
		PolicyID: policyID, GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: policyID + 100,
		OwnerNodeID: "node-a", OwnerEpoch: epoch, ExpiresAt: time.Now().UTC().Add(time.Minute), Version: version,
	}
	if err := s.DB.Create(&lease).Error; err != nil {
		t.Fatal(err)
	}
}

func leaseCommand(t *testing.T, leases ...clusterModels.ReplicationLease) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(leases)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func grantTestReplicationAuthority(t *testing.T, s *Service, lease clusterModels.ReplicationLease) {
	t.Helper()
	lease.AuthorityToken = s.IssueReplicationAuthorityToken()
	s.observeReplicationLeaseCommand("upsert_batch_v2", leaseCommand(t, lease))
}

func TestReplicationAuthorityTokensGrantFromIssueTime(t *testing.T) {
	service, clock := newFencingTestService(t)
	seedFencingLease(t, service, 1, 3, 5)
	seedFencingLease(t, service, 2, 3, 9)

	issuedAt := clock.Now()
	token := service.IssueReplicationAuthorityToken()
	clock.Sleep(5 * time.Second)

	service.observeReplicationLeaseCommand("upsert_batch_v2", leaseCommand(t,
		clusterModels.ReplicationLease{PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 3, Version: 5, AuthorityToken: token},
		clusterModels.ReplicationLease{PolicyID: 2, OwnerNodeID: "node-a", OwnerEpoch: 3, Version: 8, AuthorityToken: token},
	))
	if got := service.replicationTokenAuthorityDeadline(1, 3); !got.Equal(issuedAt.Add(replicationLeaseTTL)) {
		t.Fatalf("authority must run from the token's issue time, got %s want %s", got, issuedAt.Add(replicationLeaseTTL))
	}
	if !service.replicationTokenAuthorityDeadline(2, 3).IsZero() {
		t.Fatal("an entry the FSM skipped (version mismatch) must not grant authority")
	}
	if service.replicationTokenAuthorityValid(1, 4) {
		t.Fatal("authority is bound to the owner epoch")
	}

	service.observeReplicationLeaseCommand("upsert_batch_v2", leaseCommand(t,
		clusterModels.ReplicationLease{PolicyID: 2, OwnerNodeID: "node-a", OwnerEpoch: 3, Version: 9, AuthorityToken: "replayed-from-an-old-process"},
	))
	if !service.replicationTokenAuthorityDeadline(2, 3).IsZero() {
		t.Fatal("a token this process never issued must not grant authority")
	}

	clock.Sleep(replicationLeaseTTL)
	if service.replicationTokenAuthorityValid(1, 3) {
		t.Fatal("authority must lapse at issue time plus the lease TTL")
	}
}

func TestReplicationLeaseAuthorityNeedsAToken(t *testing.T) {
	service, _ := newFencingTestService(t)
	lease := clusterModels.ReplicationLease{PolicyID: 1, OwnerNodeID: "node-a", OwnerEpoch: 2, Version: 8}
	seedFencingLease(t, service, 1, 2, 8)
	if service.observeReplicationLeaseAuthority(1, "node-a", 2, &lease) {
		t.Fatal("a lease without a token granted authority")
	}
	grantTestReplicationAuthority(t, service, lease)
	if !service.observeReplicationLeaseAuthority(1, "node-a", 2, &lease) {
		t.Fatal("a fresh token grants authority")
	}
	service.invalidateAllReplicationLeaseAuthorities()
	if service.observeReplicationLeaseAuthority(1, "node-a", 2, &lease) {
		t.Fatal("authority survived invalidation")
	}
}

func seedArmedPolicy(t *testing.T, s *Service, id uint, guestID uint) {
	t.Helper()
	verified := time.Now().UTC()
	policy := clusterModels.ReplicationPolicy{
		ID: id, Name: "policy", GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: guestID,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 4, Enabled: true,
		SourceMode: clusterModels.ReplicationSourceModeFollowActive, FailbackMode: clusterModels.ReplicationFailbackManual,
		FailoverMode: clusterModels.ReplicationFailoverAutoForce, ProtectionState: clusterModels.ReplicationProtectionStateArmed,
		Targets: []clusterModels.ReplicationPolicyTarget{committedOnlyTarget("node-b", "generation-1", 4, verified, 100)},
	}
	if err := s.DB.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplicationFencingCoverageCarriesEachRunningGuestsDeadline(t *testing.T) {
	service, clock := newFencingTestService(t)
	seedArmedPolicy(t, service, 1, 101)
	seedArmedPolicy(t, service, 2, 102)
	seedArmedPolicy(t, service, 3, 103)
	now := clock.Now()
	service.fencing.authorities = map[uint]replicationTokenAuthority{
		1: {ownerEpoch: 4, deadline: now.Add(18 * time.Second)},
		2: {ownerEpoch: 4, deadline: now.Add(12 * time.Second)},
		3: {ownerEpoch: 4, deadline: now.Add(2 * time.Second)},
	}

	policies, err := service.armedReplicationPolicies(t.Context(), "node-a")
	if err != nil || len(policies) != 3 {
		t.Fatalf("policies = %d, %v", len(policies), err)
	}
	running := map[uint]bool{1: true, 2: true, 3: false}
	coverage := service.replicationFencingCoverage(policies, running)
	if len(coverage) != 2 {
		t.Fatalf("stopped guests are not covered, got %d entries", len(coverage))
	}
	want := map[uint]time.Duration{1: 18 * time.Second, 2: 12 * time.Second}
	for _, covered := range coverage {
		if got := covered.deadline.Sub(now); got != want[covered.policy.ID] {
			t.Fatalf("policy %d deadline = %s, want %s", covered.policy.ID, got, want[covered.policy.ID])
		}
	}

	service.noteProtectedGuestStarting(clusterModels.ReplicationGuestTypeJail, 103)
	coverage = service.replicationFencingCoverage(policies, running)
	if len(coverage) != 3 {
		t.Fatal("a guest that is starting is covered before it shows up as running")
	}
}

func TestReplicationFencingGraceKeepsInheritedDeadline(t *testing.T) {
	service, clock := newFencingTestService(t)
	seedArmedPolicy(t, service, 1, 101)
	inherited := clock.Now().Add(9 * time.Second)
	service.fencing.grace = map[uint]struct{}{1: {}}
	service.fencing.graceUntil = inherited
	policies, err := service.armedReplicationPolicies(t.Context(), "node-a")
	if err != nil {
		t.Fatal(err)
	}
	coverage := service.replicationFencingCoverage(policies, map[uint]bool{1: true})
	if len(coverage) != 1 || !coverage[0].deadline.Equal(inherited) {
		t.Fatalf("a restarted process keeps the previous deadline until fresh authority arrives: %+v", coverage)
	}
	clock.Sleep(10 * time.Second)
	coverage = service.replicationFencingCoverage(policies, map[uint]bool{1: true})
	if len(coverage) != 1 || coverage[0].deadline.After(clock.Now()) {
		t.Fatal("once the inherited deadline passes the guest is lapsed")
	}
}

func TestReplicationForcedPromotionWaitCoversTheWatchdog(t *testing.T) {
	software := &clusterModels.NodeFence{Mode: clusterModels.NodeFenceModeSoftware, State: clusterModels.NodeFenceStateArmed,
		EffectiveMs: fencing.EffectiveTimeout(fencing.ModeSoftware, nil, fencing.DefaultTimeout).Milliseconds()}
	hardware := &clusterModels.NodeFence{Mode: clusterModels.NodeFenceModeHardware, State: clusterModels.NodeFenceStateArmed,
		EffectiveMs: fencing.EffectiveTimeout(fencing.ModeHardware, []string{"ichwd"}, fencing.DefaultTimeout).Milliseconds()}
	for _, fence := range []*clusterModels.NodeFence{nil, software, hardware} {
		wait := replicationForcedPromotionWaitFor(fence)
		if wait < replicationForcedPromotionWait {
			t.Fatalf("wait %s is below the 52 s floor", wait)
		}
		if fence == nil {
			continue
		}
		latestFence := replicationLeaseTTL + fence.Effective()
		if latestFence+replicationAuthorityObservation >= wait {
			t.Fatalf("owner may still run %s after the leader's first offline tick, wait is %s", latestFence, wait)
		}
	}
	if got := replicationForcedPromotionWaitFor(hardware); got < 66*time.Second {
		t.Fatalf("an ichwd owner needs about 66 s, got %s", got)
	}
}

func TestReplicationForcedPromotionNeedsAnArmedOwner(t *testing.T) {
	service, _ := newFencingTestService(t)
	policy := &clusterModels.ReplicationPolicy{ID: 7, ActiveNodeID: "node-a", OwnerEpoch: 3, Enabled: true}
	auto := &clusterModels.ReplicationPolicyTransition{RunID: "run-auto", Reason: "node_down_auto_force"}
	manual := &clusterModels.ReplicationPolicyTransition{RunID: "run-manual", Reason: "manual_force_failover"}

	if err := service.requireForcedPromotionFence(policy, "node-a", auto); err == nil ||
		!strings.Contains(err.Error(), "not_fenced") {
		t.Fatalf("an owner without a fence record must block forced promotion, got %v", err)
	}
	service.rememberOwnerOffConfirmation("run-manual")
	service.rememberOwnerOffConfirmation("run-auto")
	if err := service.requireForcedPromotionFence(policy, "node-a", manual); err != nil {
		t.Fatalf("a manual force with the power-off confirmation proceeds: %v", err)
	}
	if err := service.requireForcedPromotionFence(policy, "node-a", auto); err == nil {
		t.Fatal("automatic force never relies on a power-off confirmation")
	}
	armed := clusterModels.NodeFence{NodeID: "node-a", Mode: clusterModels.NodeFenceModeSoftware,
		State: clusterModels.NodeFenceStateArmed, EffectiveMs: 17000, Generation: 1}
	if err := service.DB.Create(&armed).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.requireForcedPromotionFence(policy, "node-a", auto); err != nil {
		t.Fatalf("an armed owner allows automatic force: %v", err)
	}
}

func TestDesiredReplicationFenceRecord(t *testing.T) {
	service, _ := newFencingTestService(t)
	available := fencing.Availability{Available: true, Mode: fencing.ModeSoftware, Effective: 17 * time.Second, Kernel: "16.0-CURRENT"}
	if record := service.desiredReplicationFenceRecord("node-a", available); record.State != clusterModels.NodeFenceStateStandby ||
		record.EffectiveMs != 17000 {
		t.Fatalf("idle node = %+v", record)
	}
	service.fencing.armed = true
	if record := service.desiredReplicationFenceRecord("node-a", available); record.State != clusterModels.NodeFenceStateArmed {
		t.Fatalf("armed node = %+v", record)
	}
	service.fencing.armed = false
	unavailable := fencing.Availability{Mode: fencing.ModeNone, Reason: fencing.ReasonWatchdogdRunning}
	if record := service.desiredReplicationFenceRecord("node-a", unavailable); record.State != clusterModels.NodeFenceStateUnavailable ||
		record.Reason != fencing.ReasonWatchdogdRunning {
		t.Fatalf("unavailable node = %+v", record)
	}
}

type shutdownOrderFencer struct {
	replicationFencer
	loopStopped func() bool
	disarms     []bool
}

func (f *shutdownOrderFencer) Availability() fencing.Availability { return fencing.Availability{} }

func (f *shutdownOrderFencer) Disarm(context.Context) error {
	f.disarms = append(f.disarms, f.loopStopped())
	return nil
}

func (f *shutdownOrderFencer) Shutdown(context.Context) {}

func TestShutdownKeepsFeedingTheWatchdogUntilDisarm(t *testing.T) {
	db := newZeltaServiceTestDB(t)
	service := newTestZeltaService(db)
	service.Cluster = newTestClusterService(db, "node-a")
	fencer := &shutdownOrderFencer{}
	service.Fencer = fencer

	signal, cancel := context.WithCancel(t.Context())
	service.startReplicationFencingLoop(signal)
	done := service.fencing.loopDone
	fencer.loopStopped = func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	if fencer.loopStopped() {
		t.Fatal("the watchdog feeder stopped with the shutdown signal, before disarm")
	}

	frozen, err := service.ShutdownReplicationWithFreeze(t.Context(), true)
	if err != nil || !frozen {
		t.Fatalf("frozen shutdown = %t, %v", frozen, err)
	}
	if len(fencer.disarms) != 1 || !fencer.disarms[0] {
		t.Fatalf("disarms = %v, want one disarm after the feeder stopped", fencer.disarms)
	}
}
