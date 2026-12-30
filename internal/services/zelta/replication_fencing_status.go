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
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/fencing"
)

var (
	ErrFencingUnavailable       = errors.New("fencing_unavailable")
	ErrFencingTestNeedsMaintain = errors.New("fencing_test_requires_maintenance")
	ErrFencingTestNodeArmed     = errors.New("fencing_test_node_armed")
)

type ReplicationFencingStatus struct {
	Enabled          bool                `json:"enabled"`
	Available        bool                `json:"available"`
	Mode             string              `json:"mode"`
	Drivers          []string            `json:"drivers"`
	EffectiveMs      int64               `json:"effectiveMs"`
	Reason           string              `json:"reason,omitempty"`
	Kernel           string              `json:"kernel"`
	Tested           bool                `json:"tested"`
	Unproven         bool                `json:"unproven"`
	Armed            bool                `json:"armed"`
	State            string              `json:"state"`
	ArmedGuests      int                 `json:"armedGuests"`
	DebuggerOnPanic  int                 `json:"debuggerOnPanic"`
	PanicRebootWait  int                 `json:"panicRebootWait"`
	Memlocked        bool                `json:"memlocked"`
	HelperPID        int                 `json:"helperPid"`
	WatchdogdRunning bool                `json:"watchdogdRunning"`
	LastError        string              `json:"lastError,omitempty"`
	LastTest         *fencing.TestRecord `json:"lastTest,omitempty"`
	TestPending      bool                `json:"testPending"`
	InMaintenance    bool                `json:"inMaintenance"`
}

func (s *Service) ReplicationFencingStatus(ctx context.Context) ReplicationFencingStatus {
	status := ReplicationFencingStatus{State: clusterModels.NodeFenceStateUnavailable, Mode: fencing.ModeNone}
	if s == nil || s.Fencer == nil || s.Cluster == nil || !s.ensureReplicationFencerStarted(ctx) {
		return status
	}
	status.Enabled = true
	availability := s.Fencer.Availability()
	status.Available = availability.Available
	status.Mode = availability.Mode
	status.Drivers = availability.Drivers
	status.EffectiveMs = availability.Effective.Milliseconds()
	status.Reason = availability.Reason
	status.Kernel = availability.Kernel
	status.Tested = availability.Tested
	status.Unproven = availability.Unproven
	status.WatchdogdRunning = fencing.WatchdogdRunning()
	status.LastTest = s.Fencer.LastTest()
	status.TestPending = s.Fencer.TestPending()
	if helper, err := s.Fencer.Status(); err == nil {
		status.DebuggerOnPanic = helper.DebuggerOnPanic
		status.PanicRebootWait = helper.PanicRebootWait
		status.Memlocked = helper.Memlocked
		status.HelperPID = helper.PID
		status.LastError = helper.LastError
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if record := s.replicationNodeFence(localNodeID); record != nil {
		status.State = record.State
	}
	s.fencing.mu.Lock()
	status.Armed = s.fencing.armed
	for _, running := range s.fencing.running {
		if running {
			status.ArmedGuests++
		}
	}
	s.fencing.mu.Unlock()
	if maintenance, err := clusterModels.NodeMaintenanceFor(s.DB, localNodeID); err == nil && maintenance != nil {
		status.InMaintenance = maintenance.State == clusterModels.NodeMaintenanceActive
	}
	return status
}

func (s *Service) TakeOverWatchdogd(ctx context.Context) error {
	if s == nil || s.Fencer == nil || !s.ensureReplicationFencerStarted(ctx) {
		return ErrFencingUnavailable
	}
	if err := s.Fencer.TakeOverWatchdogd(ctx); err != nil {
		return err
	}
	s.kickReplicationFencing()
	return nil
}

func (s *Service) StartFencingTest(ctx context.Context) error {
	if s == nil || s.Fencer == nil || !s.ensureReplicationFencerStarted(ctx) {
		return ErrFencingUnavailable
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	maintenance, err := clusterModels.NodeMaintenanceFor(s.DB, localNodeID)
	if err != nil {
		return err
	}
	if maintenance == nil || maintenance.State != clusterModels.NodeMaintenanceActive {
		return ErrFencingTestNeedsMaintain
	}
	s.fencing.mu.Lock()
	armed := s.fencing.armed
	s.fencing.mu.Unlock()
	if armed {
		return ErrFencingTestNodeArmed
	}
	return s.Fencer.StartTest(ctx)
}
