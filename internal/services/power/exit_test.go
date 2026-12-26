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
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
)

func (h *harness) maintenanceFor(nodeID, bootID string, exitAfterBoot bool) {
	h.t.Helper()
	if err := h.db.Create(&clusterModels.NodeMaintenance{
		NodeID: nodeID, State: clusterModels.NodeMaintenanceActive, BootID: bootID, ExitAfterBoot: exitAfterBoot,
	}).Error; err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) clock(start time.Time) func(time.Duration) {
	now := start
	h.service.now = func() time.Time { return now }
	return func(step time.Duration) { now = now.Add(step) }
}

func TestExitMaintenanceForAnOfflineNode(t *testing.T) {
	h := newHarness(t)
	cluster, _ := h.clustered(false)
	resumed := 0
	h.service.resumeAutostart = func(context.Context) error {
		resumed++
		return nil
	}
	h.maintenanceFor("node-2", "", false)

	if err := h.service.ExitMaintenanceFor(context.Background(), "hera", "alice", nil); !errors.Is(err, ErrMaintenanceNodeOnline) {
		t.Fatalf("exit for an online node = %v", err)
	}
	cluster.nodes[1].Status = "offline"
	if err := h.service.ExitMaintenanceFor(context.Background(), "node-2", "alice", func(string) bool { return false }); !errors.Is(err, ErrMaintenanceExitNotPermitted) {
		t.Fatalf("exit without permission on the node = %v", err)
	}
	var checked string
	if err := h.service.ExitMaintenanceFor(context.Background(), "HERA", "alice", func(nodeID string) bool {
		checked = nodeID
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if checked != "node-2" || !slices.Equal(cluster.exits, []string{"node-2"}) {
		t.Fatalf("permission checked for %q, exits %v", checked, cluster.exits)
	}
	if entry, _ := clusterModels.NodeMaintenanceFor(h.db, "node-2"); entry != nil || resumed != 0 {
		t.Fatalf("after the exit: entry %+v, local autostart resumed %d times", entry, resumed)
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"maintenance_exited"}) {
		t.Fatalf("notifications = %v", events)
	}

	if err := h.service.ExitMaintenanceFor(context.Background(), "node-2", "alice", nil); !errors.Is(err, clusterModels.ErrNodeNotInMaintenance) {
		t.Fatalf("exit twice = %v", err)
	}
	if err := h.service.ExitMaintenanceFor(context.Background(), "apollo", "alice", nil); !errors.Is(err, ErrMaintenanceNodeUnknown) {
		t.Fatalf("unknown node = %v", err)
	}
	h.maintenanceFor("node-1", "", false)
	if err := h.service.ExitMaintenanceFor(context.Background(), "zeus", "alice", func(string) bool { return false }); err != nil || resumed != 1 {
		t.Fatalf("exit for this node by hostname = %v, resumed %d", err, resumed)
	}
}

func TestRemoteExitIsRefusedWhileTheNodeStillAnswers(t *testing.T) {
	h := newHarness(t)
	cluster, _ := h.clustered(false)
	h.maintenanceFor("node-2", "", false)
	cluster.nodes[1].Status = "offline"
	cluster.answering = map[string]bool{"node-2": true}

	if err := h.service.ExitMaintenanceFor(context.Background(), "node-2", "alice", nil); !errors.Is(err, ErrMaintenanceNodeOnline) {
		t.Fatalf("exit for a node that still answers = %v", err)
	}
	if len(cluster.exits) != 0 {
		t.Fatalf("exits = %v", cluster.exits)
	}
}

func TestWatcherSettlesALeftoverEnteringEntry(t *testing.T) {
	h := newHarness(t)
	h.clustered(false)
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-1", State: clusterModels.NodeMaintenanceEntering, OperationUUID: "gone"}).Error; err != nil {
		t.Fatal(err)
	}
	h.service.checkMaintenance(context.Background())
	if entry := h.maintenanceRow(); entry == nil || entry.State != clusterModels.NodeMaintenanceActive {
		t.Fatalf("maintenance entry = %+v", entry)
	}
}

func TestMaintenanceEndsByItselfAfterTheReboot(t *testing.T) {
	h := newHarness(t)
	cluster, _ := h.clustered(false)
	resumed := 0
	h.service.resumeAutostart = func(context.Context) error {
		resumed++
		return nil
	}
	advance := h.clock(time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()

	h.maintenanceFor("node-1", "boot-1", true)
	h.service.checkMaintenance(ctx)
	advance(time.Minute)
	h.service.checkMaintenance(ctx)
	if h.maintenanceRow() == nil {
		t.Fatal("left maintenance on the boot that entered it")
	}

	h.mu.Lock()
	h.bootID = "boot-2"
	h.mu.Unlock()
	cluster.noLeader = true
	h.service.checkMaintenance(ctx)
	advance(time.Minute)
	h.service.checkMaintenance(ctx)
	if h.maintenanceRow() == nil {
		t.Fatal("left maintenance without a cluster leader")
	}
	cluster.noLeader = false
	h.service.checkMaintenance(ctx)
	advance(20 * time.Second)
	h.service.checkMaintenance(ctx)
	if h.maintenanceRow() == nil {
		t.Fatal("left maintenance before the node was online for 30 seconds")
	}
	advance(15 * time.Second)
	h.service.checkMaintenance(ctx)
	if h.maintenanceRow() != nil || resumed != 1 {
		t.Fatalf("still in maintenance after the reboot, resumed %d", resumed)
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"maintenance_exited"}) {
		t.Fatalf("notifications = %v", events)
	}

	h.maintenanceFor("node-1", "boot-1", false)
	advance(time.Hour)
	h.service.checkMaintenance(ctx)
	h.service.checkMaintenance(ctx)
	if h.maintenanceRow() == nil {
		t.Fatal("a maintenance without exit-after-boot ended by itself")
	}
}

func TestAutoExitRetriesThenNotifies(t *testing.T) {
	h := newHarness(t)
	cluster, _ := h.clustered(false)
	cluster.exitErr = errors.New("raft_apply_timeout")
	advance := h.clock(time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()
	h.maintenanceFor("node-1", "boot-0", true)

	for range 70 {
		h.service.checkMaintenance(ctx)
		advance(maintenanceWatchInterval)
	}
	attempts := len(cluster.exits)
	if attempts < 5 || attempts > 12 {
		t.Fatalf("%d exit attempts in about 11 minutes, want a backoff", attempts)
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"maintenance_auto_exit_stalled"}) {
		t.Fatalf("notifications = %v", events)
	}

	cluster.exitErr = nil
	for range 13 {
		h.service.checkMaintenance(ctx)
		advance(maintenanceWatchInterval)
	}
	if h.maintenanceRow() != nil {
		t.Fatal("didn't leave maintenance once the cluster accepted the exit")
	}
}

func TestWatcherResumesDeferredAutostart(t *testing.T) {
	h := newHarness(t)
	resumed := 0
	h.service.resumeAutostart = func(context.Context) error {
		resumed++
		return nil
	}
	h.maintenanceFor("node-1", "", false)
	h.service.checkMaintenance(context.Background())
	if resumed != 0 {
		t.Fatal("resumed autostart while in maintenance")
	}
	if err := h.db.Where("node_id = ?", "node-1").Delete(&clusterModels.NodeMaintenance{}).Error; err != nil {
		t.Fatal(err)
	}
	h.service.checkMaintenance(context.Background())
	if resumed != 1 {
		t.Fatalf("resumed %d times after maintenance ended elsewhere, want 1", resumed)
	}
}

func TestMoveBackListsGuestsStillAway(t *testing.T) {
	h := newHarness(t)
	h.clustered(false)
	auto := h.policy(taskModels.GuestTypeVM, 101, true)
	manual := h.policy(taskModels.GuestTypeVM, 102, true)
	home := h.policy(taskModels.GuestTypeVM, 103, true)
	for id, updates := range map[uint]map[string]any{
		auto:   {"active_node_id": "node-2", "failback_mode": clusterModels.ReplicationFailbackAuto},
		manual: {"active_node_id": "node-3", "source_node_id": "node-3"},
	} {
		if err := h.db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, claim := range []clusterModels.GuestIdentityClaim{
		{GuestID: 104, GuestKind: "vm", OwnerNodeID: "node-3"},
		{GuestID: 5, GuestKind: "jail", OwnerNodeID: "node-1"},
	} {
		if err := h.db.Create(&claim).Error; err != nil {
			t.Fatal(err)
		}
	}
	op := models.PowerOperation{UUID: "m", Action: models.PowerActionMaintenance, Maintenance: true, Status: models.PowerStatusSuccess}
	if err := h.db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	for _, guest := range []models.PowerOperationGuest{
		{GuestType: "vm", GuestID: 101, Name: "web", Plan: models.PowerGuestPlanHandoff, PolicyID: &auto, Status: models.PowerGuestStatusDone, Result: ResultHandedOff},
		{GuestType: "vm", GuestID: 102, Name: "db", Plan: models.PowerGuestPlanHandoff, PolicyID: &manual, Status: models.PowerGuestStatusDone, Result: ResultHandedOff},
		{GuestType: "vm", GuestID: 103, Name: "cache", Plan: models.PowerGuestPlanHandoff, PolicyID: &home, Status: models.PowerGuestStatusDone, Result: ResultHandedOff},
		{GuestType: "vm", GuestID: 104, Name: "api", Plan: models.PowerGuestPlanMigrate, TargetPools: map[string]string{"tank": "fast", "ssd": "fast", "zroot": "data"}, Status: models.PowerGuestStatusDone, Result: ResultMigrated},
		{GuestType: "jail", GuestID: 5, Name: "dns", Plan: models.PowerGuestPlanMigrate, Status: models.PowerGuestStatusDone, Result: ResultMigrated},
		{GuestType: "vm", GuestID: 106, Name: "skipped", Plan: models.PowerGuestPlanHandoff, PolicyID: &manual, Status: models.PowerGuestStatusSkipped},
	} {
		guest.OperationID = op.ID
		if err := h.db.Create(&guest).Error; err != nil {
			t.Fatal(err)
		}
	}

	view := h.operation(op.ID)
	got := []string{}
	for _, guest := range view.MoveBack {
		got = append(got, guest.Name+":"+guest.Kind+":"+guest.CurrentNodeID+":"+map[bool]string{true: "auto", false: "manual"}[guest.Automatic])
	}
	want := []string{"web:failover:node-2:auto", "db:failover:node-3:manual", "api:migrate:node-3:manual"}
	if !slices.Equal(got, want) {
		t.Fatalf("move back = %v, want %v", got, want)
	}
	if pools := view.MoveBack[2].TargetPools; !maps.Equal(pools, map[string]string{"fast": "ssd", "data": "zroot"}) {
		t.Fatalf("move back pools = %v, want each target pool mapped home", pools)
	}
	if view.MoveBack[0].TargetPools != nil {
		t.Fatalf("a hand-off listed pools: %v", view.MoveBack[0].TargetPools)
	}

	one := uint(1)
	if err := h.db.Model(&models.PowerOperation{}).Where("id = ?", op.ID).Update("active", &one).Error; err != nil {
		t.Fatal(err)
	}
	if view := h.operation(op.ID); view.MoveBack != nil {
		t.Fatalf("a running operation listed move-backs: %v", view.MoveBack)
	}
}
