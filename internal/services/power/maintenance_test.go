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
	"sync"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"gorm.io/gorm"
)

type fakeMaintenanceCluster struct {
	db             *gorm.DB
	log            *callLog
	mu             sync.Mutex
	entered        []clusterModels.NodeMaintenance
	err            error
	leader         bool
	transferErr    error
	nodes          []clusterModels.ClusterNode
	noLeader       bool
	exitErr        error
	exits          []string
	answering      map[string]bool
	beforeTransfer func()
}

func (c *fakeMaintenanceCluster) EnterMaintenance(_ context.Context, entry clusterModels.NodeMaintenance) error {
	if c.err != nil {
		return c.err
	}
	c.entered = append(c.entered, entry)
	entry.RequestedAt = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	return c.db.Create(&entry).Error
}

func (c *fakeMaintenanceCluster) UpdateMaintenance(_ context.Context, update clusterModels.NodeMaintenanceStateUpdate) error {
	if c.log != nil {
		c.log.add("state:" + update.State)
	}
	changes := map[string]any{"state": update.State}
	if update.OperationUUID != "" {
		changes["operation_uuid"] = update.OperationUUID
	}
	if update.BootID != "" {
		changes["boot_id"] = update.BootID
	}
	if update.ExitAfterBoot != nil {
		changes["exit_after_boot"] = *update.ExitAfterBoot
	}
	result := c.db.Model(&clusterModels.NodeMaintenance{}).Where("node_id = ?", update.NodeID).Updates(changes)
	if result.Error == nil && result.RowsAffected == 0 {
		return clusterModels.ErrNodeNotInMaintenance
	}
	return result.Error
}

func (c *fakeMaintenanceCluster) NodeAnswers(_ context.Context, nodeID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.answering[nodeID]
}

func (c *fakeMaintenanceCluster) ExitMaintenance(_ context.Context, nodeID string) error {
	c.exits = append(c.exits, nodeID)
	if c.exitErr != nil {
		return c.exitErr
	}
	return c.db.Where("node_id = ?", nodeID).Delete(&clusterModels.NodeMaintenance{}).Error
}

func (c *fakeMaintenanceCluster) LeaderKnown() bool { return !c.noLeader }

func (c *fakeMaintenanceCluster) Clustered() bool { return true }

func (c *fakeMaintenanceCluster) LocalNodeIsLeader() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leader
}

func (c *fakeMaintenanceCluster) setLeader(leader bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leader = leader
}

func (c *fakeMaintenanceCluster) TransferLeadershipAway(context.Context) error {
	if c.log != nil {
		c.log.add("transfer")
	}
	if c.beforeTransfer != nil {
		c.beforeTransfer()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.transferErr != nil {
		return c.transferErr
	}
	c.leader = false
	return nil
}

func (c *fakeMaintenanceCluster) Nodes() ([]clusterModels.ClusterNode, error) {
	return append([]clusterModels.ClusterNode{}, c.nodes...), nil
}

func TestMaintenanceAdmission(t *testing.T) {
	h := newHarness(t)
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-1", State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "restart", "reboot", "create", "create-stack"} {
		for _, source := range []string{taskModels.LifecycleTaskSourceUser, taskModels.LifecycleTaskSourceStartup} {
			if err := h.service.AdmitLifecycle(action, source); !errors.Is(err, powerServiceInterfaces.ErrNodeInMaintenance) {
				t.Errorf("%s from %s = %v, want ErrNodeInMaintenance", action, source, err)
			}
		}
	}
	for _, action := range []string{"stop", "shutdown", "kill", "migrate", "snapshot", "rollback", "delete", "convert"} {
		if err := h.service.AdmitLifecycle(action, taskModels.LifecycleTaskSourceUser); err != nil {
			t.Errorf("%s refused in maintenance: %v", action, err)
		}
	}
	if err := h.service.AdmitLifecycle("start", taskModels.LifecycleTaskSourcePower); err != nil {
		t.Errorf("a power-sourced start was refused: %v", err)
	}
	if err := h.service.AdmitStart(); err != nil {
		t.Errorf("the hypervisor-level guard refused a start in maintenance: %v", err)
	}

	if err := h.db.Where("node_id = ?", "node-1").Delete(&clusterModels.NodeMaintenance{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-2", State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.service.AdmitLifecycle("start", taskModels.LifecycleTaskSourceUser); err != nil {
		t.Errorf("another node's maintenance blocked a start here: %v", err)
	}
}

func TestExitMaintenance(t *testing.T) {
	h := newHarness(t)
	if err := h.service.ExitMaintenanceFor(context.Background(), "", "alice", nil); !errors.Is(err, clusterModels.ErrMaintenanceNeedsCluster) {
		t.Fatalf("exit without a cluster = %v", err)
	}
	h.service.cluster = &fakeMaintenanceCluster{db: h.db}
	resumed := 0
	h.service.resumeAutostart = func(context.Context) error {
		resumed++
		return nil
	}
	if err := h.service.ExitMaintenanceFor(context.Background(), "", "alice", nil); !errors.Is(err, clusterModels.ErrNodeNotInMaintenance) {
		t.Fatalf("exit when not in maintenance = %v", err)
	}
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-1", State: clusterModels.NodeMaintenanceActive, Reason: "disk swap"}).Error; err != nil {
		t.Fatal(err)
	}
	status, err := h.service.Status(context.Background())
	if err != nil || status.Maintenance == nil || status.Maintenance.Reason != "disk swap" || !status.Clustered {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if err := h.service.ExitMaintenanceFor(context.Background(), "", "alice", nil); err != nil {
		t.Fatal(err)
	}
	if resumed != 1 {
		t.Fatalf("autostart resumed %d times, want 1", resumed)
	}
	if status, _ := h.service.Status(context.Background()); status.Maintenance != nil {
		t.Fatalf("still in maintenance after exit: %+v", status.Maintenance)
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"maintenance_exited"}) {
		t.Fatalf("notifications = %v", events)
	}
}
