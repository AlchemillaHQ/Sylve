// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func newMaintenanceTestFSM(t *testing.T) (*gorm.DB, *FSMDispatcher, func(action string, payload any, decidedAt time.Time) error) {
	t.Helper()
	db := newClusterModelTestDB(t)
	fsm := NewFSMDispatcher(db)
	RegisterDefaultHandlers(fsm)
	return db, fsm, func(action string, payload any, decidedAt time.Time) error {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		cmd := Command{Type: "node_maintenance", Action: action, Data: raw}
		if err := PrepareCommand(&cmd, decidedAt); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(cmd)
		if err != nil {
			t.Fatal(err)
		}
		return applyFSMRaftLog(t, fsm, encoded)
	}
}

func TestNodeMaintenanceLifecycle(t *testing.T) {
	db, fsm, apply := newMaintenanceTestFSM(t)
	for _, action := range []string{"enter", "set_state", "exit"} {
		if fsm.Protocol("node_maintenance", action) != 4 {
			t.Fatalf("%s needs protocol %d, want 4", action, fsm.Protocol("node_maintenance", action))
		}
	}

	entered := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	if err := apply("enter", NodeMaintenance{
		NodeID: " node-a ", State: NodeMaintenanceEntering, Reason: " disk swap ", RequestedBy: "admin",
		OperationUUID: "op-1", ExitAfterBoot: true, BootID: "boot-1",
	}, entered); err != nil {
		t.Fatal(err)
	}
	entry, err := NodeMaintenanceFor(db, "node-a")
	if err != nil || entry == nil {
		t.Fatalf("entry = %+v, %v", entry, err)
	}
	if entry.State != NodeMaintenanceEntering || entry.Reason != "disk swap" || !entry.ExitAfterBoot || entry.BootID != "boot-1" ||
		!entry.RequestedAt.Equal(entered) || !entry.UpdatedAt.Equal(entered) {
		t.Fatalf("entered row = %+v", entry)
	}

	if err := apply("enter", NodeMaintenance{NodeID: "node-a", State: NodeMaintenanceActive}, entered); !errors.Is(err, ErrNodeAlreadyInMaintenance) {
		t.Fatalf("second enter = %v, want ErrNodeAlreadyInMaintenance", err)
	}

	activated := entered.Add(time.Minute)
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: NodeMaintenanceActive}, activated); err != nil {
		t.Fatal(err)
	}
	entry, _ = NodeMaintenanceFor(db, "node-a")
	if entry.State != NodeMaintenanceActive || !entry.RequestedAt.Equal(entered) || !entry.UpdatedAt.Equal(activated) {
		t.Fatalf("after set_state = %+v", entry)
	}

	all, err := NodesInMaintenance(db)
	if err != nil || len(all) != 1 || all["node-a"].State != NodeMaintenanceActive {
		t.Fatalf("NodesInMaintenance = %+v, %v", all, err)
	}

	if err := apply("exit", NodeMaintenanceExit{NodeID: "node-a"}, activated); err != nil {
		t.Fatal(err)
	}
	if entry, _ := NodeMaintenanceFor(db, "node-a"); entry != nil {
		t.Fatalf("still in maintenance after exit: %+v", entry)
	}
	if err := apply("exit", NodeMaintenanceExit{NodeID: "node-a"}, activated); !errors.Is(err, ErrNodeNotInMaintenance) {
		t.Fatalf("exit twice = %v, want ErrNodeNotInMaintenance", err)
	}
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: NodeMaintenanceActive}, activated); !errors.Is(err, ErrNodeNotInMaintenance) {
		t.Fatalf("set_state without an entry = %v, want ErrNodeNotInMaintenance", err)
	}
}

func TestNodeMaintenanceSetStateTakesOverTheEntry(t *testing.T) {
	db, _, apply := newMaintenanceTestFSM(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	if err := apply("enter", NodeMaintenance{NodeID: "node-a", State: NodeMaintenanceActive, Reason: "disk swap", RequestedBy: "admin",
		OperationUUID: "op-1", BootID: "boot-1"}, now); err != nil {
		t.Fatal(err)
	}
	exitAfterBoot := true
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: NodeMaintenanceEntering, RequestedBy: "bob",
		OperationUUID: "op-2", ExitAfterBoot: &exitAfterBoot, BootID: "boot-2"}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	entry, _ := NodeMaintenanceFor(db, "node-a")
	if entry.State != NodeMaintenanceEntering || entry.Reason != "disk swap" || entry.RequestedBy != "bob" ||
		entry.OperationUUID != "op-2" || !entry.ExitAfterBoot || entry.BootID != "boot-2" || !entry.RequestedAt.Equal(now) {
		t.Fatalf("taken-over entry = %+v", entry)
	}
	exitAfterBoot = false
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: NodeMaintenanceActive, ExitAfterBoot: &exitAfterBoot}, now); err != nil {
		t.Fatal(err)
	}
	if entry, _ = NodeMaintenanceFor(db, "node-a"); entry.ExitAfterBoot || entry.OperationUUID != "op-2" {
		t.Fatalf("after clearing exit after boot = %+v", entry)
	}
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: NodeMaintenanceActive, BootID: strings.Repeat("x", 513)}, now); err == nil {
		t.Fatal("set_state accepted an oversize boot id")
	}
}

func TestNodeMaintenanceRejectsBadInput(t *testing.T) {
	db, _, apply := newMaintenanceTestFSM(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	for name, entry := range map[string]NodeMaintenance{
		"empty node":      {State: NodeMaintenanceActive},
		"unknown state":   {NodeID: "node-a", State: "paused"},
		"exiting":         {NodeID: "node-a", State: "exiting"},
		"oversize reason": {NodeID: "node-a", State: NodeMaintenanceActive, Reason: strings.Repeat("x", 513)},
	} {
		if err := apply("enter", entry, now); err == nil {
			t.Errorf("%s: enter accepted", name)
		}
	}
	if err := apply("enter", NodeMaintenance{NodeID: "node-a", State: NodeMaintenanceActive}, now); err != nil {
		t.Fatal(err)
	}
	if err := apply("set_state", NodeMaintenanceStateUpdate{NodeID: "node-a", State: "paused"}, now); err == nil {
		t.Fatal("set_state accepted an unknown state")
	}
	if entry, _ := NodeMaintenanceFor(db, "node-a"); entry == nil || entry.State != NodeMaintenanceActive {
		t.Fatalf("a rejected update changed the entry: %+v", entry)
	}
}

func TestMemberRemovalClearsMaintenance(t *testing.T) {
	db, fsm, apply := newMaintenanceTestFSM(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	for _, node := range []string{"node-a", "node-b"} {
		if err := apply("enter", NodeMaintenance{NodeID: node, State: NodeMaintenanceActive}, now); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := json.Marshal(ClusterMemberRemoval{NodeID: "node-a"})
	if err := applyFSMCommand(t, fsm, Command{Type: "cluster_member", Action: "remove", Data: raw}); err != nil {
		t.Fatal(err)
	}
	all, err := NodesInMaintenance(db)
	if err != nil || len(all) != 1 || all["node-b"].NodeID != "node-b" {
		t.Fatalf("after removing node-a = %+v, %v", all, err)
	}
}

func TestLeavingTheClusterClearsMaintenance(t *testing.T) {
	db, _, apply := newMaintenanceTestFSM(t)
	if err := apply("enter", NodeMaintenance{NodeID: "node-a", State: NodeMaintenanceActive}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(ClearDeclusteredStateTx); err != nil {
		t.Fatal(err)
	}
	if all, _ := NodesInMaintenance(db); len(all) != 0 {
		t.Fatalf("maintenance survived leaving the cluster: %+v", all)
	}
}
