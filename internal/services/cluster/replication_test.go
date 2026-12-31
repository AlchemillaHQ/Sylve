// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"errors"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
)

func TestReplicationGuestOwnerMatchesDetectsAmbiguousOwners(t *testing.T) {
	resources := []clusterServiceInterfaces.NodeResources{
		{NodeUUID: "node-b", VMs: []libvirtServiceInterfaces.SimpleList{{RID: 42}}},
		{NodeUUID: "node-a", VMs: []libvirtServiceInterfaces.SimpleList{{RID: 42}}},
		{NodeUUID: "node-c", Jails: []jailServiceInterfaces.SimpleList{{CTID: 77}}},
	}

	vmOwners := replicationGuestOwnerMatches(resources, clusterModels.ReplicationGuestTypeVM, 42)
	if len(vmOwners) != 2 || vmOwners[0] != "node-a" || vmOwners[1] != "node-b" {
		t.Fatalf("expected both sorted VM owners, got %v", vmOwners)
	}
	jailOwners := replicationGuestOwnerMatches(resources, clusterModels.ReplicationGuestTypeJail, 77)
	if len(jailOwners) != 1 || jailOwners[0] != "node-c" {
		t.Fatalf("expected exact jail owner, got %v", jailOwners)
	}
	missing := replicationGuestOwnerMatches(resources, clusterModels.ReplicationGuestTypeVM, 999)
	if len(missing) != 0 {
		t.Fatalf("expected no owner, got %v", missing)
	}
}

func TestRequireReplicationVMStorageEligibility(t *testing.T) {
	resources := []clusterServiceInterfaces.NodeResources{
		{
			NodeUUID: "node-a",
			VMs: []libvirtServiceInterfaces.SimpleList{
				{RID: 42},
				{RID: 43, HasEnabledFilesystemStorage: true},
			},
		},
	}

	if err := requireReplicationVMStorageEligibility(resources, "node-a", 42); err != nil {
		t.Fatalf("eligible VM was rejected: %v", err)
	}
	if err := requireReplicationVMStorageEligibility(resources, "node-a", 43); err == nil || err.Error() != ReplicationVMFilesystemStorageUnsupported {
		t.Fatalf("enabled filesystem storage was not rejected: %v", err)
	}
	if err := requireReplicationVMStorageEligibility(resources, "node-a", 999); !errors.Is(err, errReplicationVMNotListed) {
		t.Fatalf("missing VM capability evidence = %v, want the unlisted error", err)
	}
	if err := requireReplicationVMStorageEligibility(resources, "node-b", 42); !errors.Is(err, errReplicationVMNotListed) {
		t.Fatalf("missing owner capability evidence = %v, want the unlisted error", err)
	}
}

func TestUpsertReplicationLeaseStandalone(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationLease{})
	s := withFSM(&Service{DB: db})
	if err := db.Create(&clusterModels.ReplicationPolicy{
		ID: 10, Name: "lease-policy", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: 1000, ActiveNodeID: "node-1", OwnerEpoch: 1, Enabled: true,
	}).Error; err != nil {
		t.Fatalf("seed policy: %v", err)
	}

	now := time.Now()
	t.Run("insert", func(t *testing.T) {
		err := s.UpsertReplicationLease(clusterModels.ReplicationLease{
			PolicyID: 10, GuestType: clusterModels.ReplicationGuestTypeVM,
			GuestID: 1000, OwnerNodeID: "node-1", OwnerEpoch: 1,
			ExpiresAt: now.Add(time.Hour),
		})
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}
		var count int64
		db.Model(&clusterModels.ReplicationLease{}).Where("policy_id = ?", 10).Count(&count)
		if count != 1 {
			t.Fatalf("expected 1 row, got %d", count)
		}
	})

	t.Run("upsert update", func(t *testing.T) {
		if err := db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", 10).Updates(map[string]any{
			"guest_type":     clusterModels.ReplicationGuestTypeJail,
			"guest_id":       2000,
			"active_node_id": "node-2",
			"owner_epoch":    3,
		}).Error; err != nil {
			t.Fatalf("advance policy: %v", err)
		}
		err := s.UpsertReplicationLease(clusterModels.ReplicationLease{
			PolicyID: 10, GuestType: clusterModels.ReplicationGuestTypeJail,
			GuestID: 2000, OwnerNodeID: "node-2", OwnerEpoch: 3,
			ExpiresAt: now.Add(2 * time.Hour),
		})
		if err != nil {
			t.Fatalf("upsert update: %v", err)
		}
		var count int64
		db.Model(&clusterModels.ReplicationLease{}).Where("policy_id = ?", 10).Count(&count)
		if count != 1 {
			t.Fatalf("expected 1 row after upsert, got %d", count)
		}
		var lease clusterModels.ReplicationLease
		db.Where("policy_id = ?", 10).First(&lease)
		if lease.OwnerNodeID != "node-2" || lease.OwnerEpoch != 3 {
			t.Fatalf("not updated: owner=%q epoch=%d", lease.OwnerNodeID, lease.OwnerEpoch)
		}
	})
}

func TestListReplicationEvents(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ReplicationEvent{})
	s := withFSM(&Service{DB: db})

	now := time.Now()
	events := []clusterModels.ReplicationEvent{
		{ID: 1, PolicyID: uintPtr(10), EventType: "run", Status: "success", StartedAt: now},
		{ID: 2, PolicyID: uintPtr(10), EventType: "run", Status: "failed", StartedAt: now.Add(time.Minute)},
		{ID: 3, PolicyID: uintPtr(20), EventType: "failover", Status: "running", StartedAt: now.Add(-time.Hour)},
	}
	for i := range events {
		db.Create(&events[i])
	}
	if err := db.Create(&clusterModels.ReplicationTransitionEvent{
		ID: 2, PolicyID: uintPtr(10), TransitionRunID: "transition-2",
		EventType: "failover", Status: "success", StartedAt: now.Add(2 * time.Minute),
	}).Error; err != nil {
		t.Fatalf("seed transition event: %v", err)
	}

	t.Run("all events no filter", func(t *testing.T) {
		got, err := s.ListReplicationEvents(200, 0)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(got) != 4 {
			t.Fatalf("expected 4 events, got %d", len(got))
		}
		if got[0].Scope != clusterModels.ReplicationEventScopeTransition ||
			got[0].TransitionRunID != "transition-2" {
			t.Fatalf("transition event was not merged correctly: %+v", got[0])
		}
	})

	t.Run("filter by policyID", func(t *testing.T) {
		got, err := s.ListReplicationEvents(200, 10)
		if err != nil {
			t.Fatalf("list by policy: %v", err)
		}
		if len(got) != 3 {
			t.Fatalf("expected 3 events for policy 10, got %d", len(got))
		}
	})

	t.Run("limit", func(t *testing.T) {
		got, err := s.ListReplicationEvents(1, 0)
		if err != nil {
			t.Fatalf("list limit: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("expected 1 event with limit, got %d", len(got))
		}
	})
}

func TestGetReplicationEventByID(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ReplicationEvent{})
	s := withFSM(&Service{DB: db})

	db.Create(&clusterModels.ReplicationEvent{
		ID: 1, EventType: "run", Status: "success",
	})
	db.Create(&clusterModels.ReplicationTransitionEvent{
		ID: 1, TransitionRunID: "transition-1", EventType: "failover", Status: "active",
	})

	event, err := s.GetReplicationEventByID(1, clusterModels.ReplicationEventScopeLocal)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if event.EventType != "run" || event.Scope != clusterModels.ReplicationEventScopeLocal {
		t.Fatalf("local mismatch: %+v", event)
	}
	transition, err := s.GetReplicationEventByID(1, clusterModels.ReplicationEventScopeTransition)
	if err != nil {
		t.Fatalf("get transition: %v", err)
	}
	if transition.EventType != "failover" || transition.Scope != clusterModels.ReplicationEventScopeTransition {
		t.Fatalf("transition mismatch: %+v", transition)
	}

	_, err = s.GetReplicationEventByID(0, clusterModels.ReplicationEventScopeLocal)
	if err == nil {
		t.Fatal("expected error for id=0")
	}
}

func TestCreateOrUpdateReplicationEventStandalone(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ReplicationEvent{})
	s := withFSM(&Service{DB: db})

	var created uint
	t.Run("create assigns an ID", func(t *testing.T) {
		id, err := s.CreateOrUpdateReplicationEvent(clusterModels.ReplicationEvent{
			TransitionRunID: "transition-100", EventType: "run", Status: "running",
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		var event clusterModels.ReplicationTransitionEvent
		if id == 0 || db.First(&event, id).Error != nil || event.Status != "running" {
			t.Fatalf("created event %d not stored: %+v", id, event)
		}
		created = id
	})

	t.Run("update keeps the ID", func(t *testing.T) {
		id, err := s.CreateOrUpdateReplicationEvent(clusterModels.ReplicationEvent{
			ID: created, TransitionRunID: "transition-100", EventType: "run", Status: "success", Message: "done",
		})
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		if id != created {
			t.Fatalf("expected id=%d, got %d", created, id)
		}
		var event clusterModels.ReplicationTransitionEvent
		db.First(&event, created)
		if event.Status != "success" || event.Message != "done" || event.TransitionRunID != "transition-100" {
			t.Fatalf("not updated: status=%q msg=%q", event.Status, event.Message)
		}
	})
}

func TestListClusterSSHIdentities(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ClusterSSHIdentity{})
	s := withFSM(&Service{DB: db})

	db.Create(&clusterModels.ClusterSSHIdentity{
		NodeUUID: "uuid-a", SSHHost: "10.0.0.1", PublicKey: "key-a",
	})
	db.Create(&clusterModels.ClusterSSHIdentity{
		NodeUUID: "uuid-b", SSHHost: "10.0.0.2", PublicKey: "key-b",
	})

	got, err := s.ListClusterSSHIdentities()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2, got %d", len(got))
	}
}

func TestUpsertClusterSSHIdentityStandalone(t *testing.T) {
	s := newStandaloneTestService(t, &clusterModels.ClusterSSHIdentity{})
	db := s.DB

	if err := s.UpsertClusterSSHIdentity(t.Context(), clusterModels.ClusterSSHIdentity{
		NodeUUID: "uuid-test", SSHHost: "10.0.0.1", SSHPort: 22,
		SSHUser: "root", PublicKey: "ssh-ed25519 AAA...",
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	var count int64
	db.Model(&clusterModels.ClusterSSHIdentity{}).Count(&count)
	if count != 1 {
		t.Fatalf("expected 1 identity, got %d", count)
	}
}

func TestListReplicationEventsSummarizesOutput(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ReplicationEvent{})
	s := withFSM(&Service{DB: db})
	output := "zfs send ...\n[target=node-b] replication_target_attempt_failed: ssh_connection_failed\n" +
		"[target=node-c] replication_target_attempt_failed: first\n" +
		"[target=node-c] replication_target_attempt_succeeded: generation_id=g completed_datasets=1 required_datasets=1"
	if err := db.Create(&clusterModels.ReplicationEvent{
		ID: 7, PolicyID: uintPtr(10), EventType: "replication", Status: "degraded", StartedAt: time.Now(), Output: output,
	}).Error; err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListReplicationEvents(200, 0)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list: %v %d", err, len(listed))
	}
	if listed[0].Output != "" {
		t.Fatalf("the list must not carry output: %q", listed[0].Output)
	}
	want := []clusterModels.ReplicationEventTargetResult{
		{NodeID: "node-b", Succeeded: false, Detail: "ssh_connection_failed"},
		{NodeID: "node-c", Succeeded: true, Detail: "generation_id=g completed_datasets=1 required_datasets=1"},
	}
	if len(listed[0].TargetResults) != len(want) {
		t.Fatalf("target results: %+v", listed[0].TargetResults)
	}
	for i := range want {
		if listed[0].TargetResults[i] != want[i] {
			t.Fatalf("target result %d = %+v, want %+v (the last attempt per node wins, in first-seen order)", i, listed[0].TargetResults[i], want[i])
		}
	}
	single, err := s.GetReplicationEventByID(7, clusterModels.ReplicationEventScopeLocal)
	if err != nil || single.Output != output {
		t.Fatalf("the single event keeps its full output: %v %q", err, single.Output)
	}
	if len(single.TargetResults) != len(want) || single.TargetResults[1] != want[1] {
		t.Fatalf("the single event also carries its target results: %+v", single.TargetResults)
	}
}

func TestPinnedSourceMustBeTheActiveNodeOrATarget(t *testing.T) {
	targets := []clusterModels.ReplicationPolicyTarget{{NodeID: "node-b"}, {NodeID: "node-c"}}
	pinned := clusterModels.ReplicationSourceModePinned
	for _, tc := range []struct {
		name, mode, source string
		wantErr            bool
	}{
		{name: "pinned to the active node", mode: pinned, source: "node-a"},
		{name: "pinned to a target", mode: pinned, source: "node-c"},
		{name: "pinned to an unreplicated node", mode: pinned, source: "node-d", wantErr: true},
		{name: "following the active node", mode: clusterModels.ReplicationSourceModeFollowActive, source: "node-d"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := requirePinnedSourceReplicated(tc.mode, tc.source, "node-a", targets)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %t", err, tc.wantErr)
			}
		})
	}
}

func TestReplicationPolicyLimitsCheckOnlyChangedValues(t *testing.T) {
	legacy := &clusterModels.ReplicationPolicy{Name: "x", CrashRestartMax: 0, PoolCapacityPct: 100}
	for _, tc := range []struct {
		name     string
		existing *clusterModels.ReplicationPolicy
		policy   string
		restarts int
		capacity int
		wantErr  string
	}{
		{name: "valid new policy", policy: "web", restarts: 3, capacity: 90},
		{name: "one character name", policy: "w", restarts: 3, capacity: 90, wantErr: "invalid_policy_name_length"},
		{name: "two multibyte characters", policy: "日本", restarts: 3, capacity: 90},
		{name: "long name", policy: strings.Repeat("a", 129), restarts: 3, capacity: 90, wantErr: "invalid_policy_name_length"},
		{name: "no restarts", policy: "web", restarts: 0, capacity: 90, wantErr: "invalid_crash_restart_max"},
		{name: "too many restarts", policy: "web", restarts: 101, capacity: 90, wantErr: "invalid_crash_restart_max"},
		{name: "capacity at the margin", policy: "web", restarts: 3, capacity: 10, wantErr: "invalid_pool_capacity_pct"},
		{name: "capacity that never triggers", policy: "web", restarts: 3, capacity: 100, wantErr: "invalid_pool_capacity_pct"},
		{name: "unchanged legacy values", existing: legacy, policy: "x", restarts: 0, capacity: 100},
		{name: "changed legacy capacity", existing: legacy, policy: "x", restarts: 0, capacity: 5, wantErr: "invalid_pool_capacity_pct"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateReplicationPolicyLimits(tc.existing, tc.policy, tc.restarts, tc.capacity)
			if got := ""; err != nil {
				got = err.Error()
				if got != tc.wantErr {
					t.Fatalf("err = %q, want %q", got, tc.wantErr)
				}
			} else if tc.wantErr != "" {
				t.Fatalf("err = nil, want %q", tc.wantErr)
			}
		})
	}
}
