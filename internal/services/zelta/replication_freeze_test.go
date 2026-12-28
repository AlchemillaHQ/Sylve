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
	"slices"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestReplicationRunningReportsFollowTheOwnerEpoch(t *testing.T) {
	s := &Service{}
	running, stopped := true, false
	s.recordReplicationRunningReports([]clusterModels.ReplicationLease{
		{PolicyID: 1, OwnerEpoch: 3, GuestRunning: &running},
		{PolicyID: 2, OwnerEpoch: 5, GuestRunning: &stopped},
		{PolicyID: 3, OwnerEpoch: 1},
	})
	if got, ok := s.replicationRunningReport(1, 3); !ok || !got {
		t.Fatalf("policy 1 = %v, %v", got, ok)
	}
	if got, ok := s.replicationRunningReport(2, 5); !ok || got {
		t.Fatalf("policy 2 = %v, %v", got, ok)
	}
	if _, ok := s.replicationRunningReport(1, 4); ok {
		t.Fatal("a report from an older owner epoch must not count")
	}
	if _, ok := s.replicationRunningReport(3, 1); ok {
		t.Fatal("a lease without a report must leave the state unknown")
	}

	s.recordReplicationRunningReports([]clusterModels.ReplicationLease{{PolicyID: 1, OwnerEpoch: 3, GuestRunning: &stopped}})
	if got, ok := s.replicationRunningReport(1, 3); !ok || got {
		t.Fatalf("the newest report wins, got %v, %v", got, ok)
	}
}

func TestReplicationReportedRunning(t *testing.T) {
	reports := map[string]map[uint]bool{"node-1": {7: true, 8: false}}
	if got := replicationReportedRunning(reports, "node-1", 7); got == nil || !*got {
		t.Fatalf("policy 7 = %v", got)
	}
	if got := replicationReportedRunning(reports, "node-1", 8); got == nil || *got {
		t.Fatalf("policy 8 = %v", got)
	}
	if got := replicationReportedRunning(reports, "node-1", 9); got != nil {
		t.Fatalf("an unreported policy must stay unknown, got %v", *got)
	}
	if got := replicationReportedRunning(reports, "node-2", 7); got != nil {
		t.Fatalf("an owner without a token response must stay unknown, got %v", *got)
	}
}

func TestForceKillReplicationJailKeepsTheStopIntent(t *testing.T) {
	for _, tc := range []struct {
		name       string
		running    bool
		stopped    bool
		wantIntent bool
		wantStops  int
	}{
		{name: "stopped on purpose stays stopped", running: false, stopped: true, wantIntent: true},
		{name: "a crashed guest stays restartable", running: false, stopped: false, wantIntent: false},
		{name: "a fenced running guest is restarted later", running: true, stopped: false, wantIntent: false, wantStops: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := testutil.NewSQLiteTestDB(t, &jailModels.Jail{})
			if err := database.Create(&jailModels.Jail{CTID: 42, Name: "guest", IntentionallyStopped: tc.stopped}).Error; err != nil {
				t.Fatal(err)
			}
			jail := &runtimeTruthJailStub{runningStates: []bool{tc.running, tc.running, false}}
			service := &Service{
				DB:                          database,
				Jail:                        jail,
				replicationJailMountCleaner: func(context.Context, uint) error { return nil },
			}
			if err := service.forceKillReplicationJail(t.Context(), 42); err != nil {
				t.Fatal(err)
			}
			var stored jailModels.Jail
			if err := database.Where("ct_id = ?", 42).First(&stored).Error; err != nil {
				t.Fatal(err)
			}
			if stored.IntentionallyStopped != tc.wantIntent || jail.stopCalls != tc.wantStops {
				t.Fatalf("intent=%v stops=%d, want intent=%v stops=%d",
					stored.IntentionallyStopped, jail.stopCalls, tc.wantIntent, tc.wantStops)
			}
		})
	}
}

func TestOwnerOffConfirmationSurvivesTheLeader(t *testing.T) {
	database := testutil.NewSQLiteTestDB(t, &clusterModels.ReplicationPolicy{})
	if err := database.Create(&clusterModels.ReplicationPolicy{
		ID: 9, Name: "p", GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 9,
		TransitionRunID: "claim-9", TransitionOwnerOffRunID: "claim-9",
	}).Error; err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: database}
	if !s.ownerOffConfirmed("claim-9") {
		t.Fatal("a confirmation recorded with the run must count on any leader")
	}
	if s.ownerOffConfirmed("claim-10") {
		t.Fatal("a confirmation belongs to its own run only")
	}
	if err := database.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", 9).
		Update("transition_run_id", "claim-11").Error; err != nil {
		t.Fatal(err)
	}
	if s.ownerOffConfirmed("claim-9") {
		t.Fatal("a stale confirmation must not carry over to a later run")
	}
	s.rememberOwnerOffConfirmation("claim-11")
	if !s.ownerOffConfirmed("claim-11") {
		t.Fatal("the leader's own memory still counts")
	}
}

func TestOwnerOffConfirmationMissingFailsOnlyManualRuns(t *testing.T) {
	notFenced := errors.New("replication_force_previous_owner_not_fenced")
	for _, tc := range []struct {
		reason string
		err    error
		want   bool
	}{
		{"manual_claim", notFenced, true},
		{"manual_force_failover", notFenced, true},
		{"node_down_auto_force", notFenced, false},
		{"manual_claim", errors.New("replication_force_promotion_barrier_not_elapsed"), false},
	} {
		got := replicationOwnerOffConfirmationMissing(tc.err, &clusterModels.ReplicationPolicyTransition{Reason: tc.reason})
		if got != tc.want {
			t.Fatalf("%s / %v = %v, want %v", tc.reason, tc.err, got, tc.want)
		}
	}
}

func TestReplicationReadonlyAlreadyFenced(t *testing.T) {
	for _, tc := range []struct {
		output string
		want   bool
	}{
		{"on\tlocal\non\tinherited from zroot/sylve/jails/140\non\tlocal\n", true},
		{"on\tlocal\n", true},
		{"on\tinherited from zroot/sylve\non\tlocal\n", false},
		{"on\tlocal\noff\tlocal\n", false},
		{"off\tdefault\n", false},
		{"", false},
	} {
		if got := replicationReadonlyAlreadyFenced(tc.output); got != tc.want {
			t.Fatalf("%q = %v, want %v", tc.output, got, tc.want)
		}
	}
}

func TestReplicationFreezeVerified(t *testing.T) {
	verifiedThisBoot := &clusterModels.ReplicationNodeFreeze{BootID: "boot-a", GuestsVerifiedStopped: true}
	unverified := &clusterModels.ReplicationNodeFreeze{BootID: "boot-a"}
	for _, tc := range []struct {
		name       string
		allStopped bool
		unknown    bool
		existing   *clusterModels.ReplicationNodeFreeze
		bootID     string
		want       bool
	}{
		{"every guest seen stopped", true, false, nil, "boot-a", true},
		{"a guest seen running", false, false, verifiedThisBoot, "boot-a", false},
		{"a running guest beats an unknown one", false, true, verifiedThisBoot, "boot-a", false},
		{"unknown keeps a verification from this boot", true, true, verifiedThisBoot, "boot-a", true},
		{"unknown without an earlier verification", true, true, unverified, "boot-a", false},
		{"unknown with a verification from another boot", true, true, verifiedThisBoot, "boot-b", false},
		{"unknown and no freeze yet", true, true, nil, "boot-a", false},
	} {
		if got := replicationFreezeVerified(tc.allStopped, tc.unknown, tc.existing, tc.bootID); got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestReplicationRunRepublishIsThrottled(t *testing.T) {
	start := time.Date(2045, time.January, 1, 0, 0, 0, 0, time.UTC)
	clock := &fakeReplicationRuntimeClock{now: start}
	s := &Service{}
	s.setReplicationRuntimeClock(clock)
	var published []string
	s.replicationOperationEnqueue = func(_ context.Context, _ string, payload any) error {
		published = append(published, payload.(replicationJobPayload).OperationToken)
		return nil
	}
	if err := s.enqueueReplicationRunOperation(t.Context(), replicationJobPayload{PolicyID: 1, OperationToken: "tok"}); err != nil {
		t.Fatal(err)
	}
	if !s.replicationRunPublishedRecently("tok") {
		t.Fatal("a token just published must count as recent")
	}
	clock.mu.Lock()
	clock.now = start.Add(replicationRunRepublishInterval - time.Second)
	clock.mu.Unlock()
	if !s.replicationRunPublishedRecently("tok") {
		t.Fatal("still inside the republish window")
	}
	clock.mu.Lock()
	clock.now = start.Add(replicationRunRepublishInterval)
	clock.mu.Unlock()
	if s.replicationRunPublishedRecently("tok") {
		t.Fatal("after the window the token must be republished")
	}
	if s.replicationRunPublishedRecently("other") {
		t.Fatal("an unpublished token is never recent")
	}
	s.replicationOperationEnqueue = func(context.Context, string, any) error { return errors.New("queue down") }
	if err := s.enqueueReplicationRunOperation(t.Context(), replicationJobPayload{OperationToken: "failed"}); err == nil {
		t.Fatal("expected the enqueue error")
	}
	if s.replicationRunPublishedRecently("failed") {
		t.Fatal("a failed publish must not be recorded")
	}
}

func TestForeignReplicationRoots(t *testing.T) {
	properties := map[string]map[string]string{
		"tank/sylve/jails/7": {replicationPropertyPolicyID: "42", replicationPropertyRole: replicationRoleStandby},
		"tank/sylve/jails/8": {replicationPropertyPolicyID: "41", replicationPropertyRole: replicationRoleStandby},
		"tank/sylve/jails/9": {replicationPropertyPolicyID: "42"},
	}
	got := foreignReplicationRoots(
		[]string{"tank/sylve/jails/7", "tank/sylve/jails/8", "tank/sylve/jails/9", "tank/sylve/jails/10"},
		properties, 42,
	)
	want := []string{"tank/sylve/jails/8", "tank/sylve/jails/9", "tank/sylve/jails/10"}
	if !slices.Equal(got, want) {
		t.Fatalf("foreign roots = %v, want %v", got, want)
	}
}

func TestDestroyPlanLeavesTree(t *testing.T) {
	inside := "destroy\ttank/sylve/jails/7@ha_1\ndestroy\ttank/sylve/jails/7/child\nreclaim\t1024\n"
	if got := destroyPlanLeavesTree(inside, "tank/sylve/jails/7"); got != "" {
		t.Fatalf("a plan inside the tree was refused: %q", got)
	}
	clone := inside + "destroy\ttank/sylve/jails/70@x\ndestroy\ttank/other/clone\n"
	if got := destroyPlanLeavesTree(clone, "tank/sylve/jails/7"); got != "tank/sylve/jails/70" {
		t.Fatalf("a sibling with a shared prefix must count as outside, got %q", got)
	}
}
