// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/power"
)

type hostPowerStub struct {
	mu         sync.Mutex
	blockers   []power.Blocker
	gets       int
	started    []string
	budget     time.Duration
	installs   int
	installErr error
	startErr   error
	in         bool
	request    power.StartRequest
	exitNode   string
}

func (*hostPowerStub) Status(context.Context) (power.Status, error) {
	return power.Status{Supported: true, Console: power.ConsoleInfo{Script: power.RCScriptModified}}, nil
}

func (*hostPowerStub) RCScript(context.Context) power.RCScript {
	return power.RCScript{Path: power.RCScriptPath, State: power.RCScriptModified, Diff: []power.DiffLine{
		{Op: power.DiffSame, Text: "# PROVIDE: sylve"},
		{Op: power.DiffRemove, Text: "# REQUIRE: DAEMON NETWORKING"},
		{Op: power.DiffAdd, Text: "# REQUIRE: DAEMON NETWORKING LOGIN jail libvirtd"},
		{Op: power.DiffGap, Count: 12},
	}}
}

func (s *hostPowerStub) InstallRCScript(context.Context) (power.RCScriptUpdate, error) {
	s.installs++
	if s.installErr != nil {
		return power.RCScriptUpdate{Path: power.RCScriptPath, State: power.RCScriptPackage}, s.installErr
	}
	return power.RCScriptUpdate{Path: power.RCScriptPath, State: power.RCScriptCurrent, BackupPath: "/var/backups/rc.d.sylve.20261222-120000"}, nil
}

func (s *hostPowerStub) ExitMaintenanceFor(_ context.Context, node, _ string, _ func(string) bool) error {
	s.exitNode = node
	if !s.in {
		return clusterModels.ErrNodeNotInMaintenance
	}
	s.in = false
	return nil
}

func (*hostPowerStub) PreflightWith(_ context.Context, req power.PreflightRequest) (power.Preflight, error) {
	if req.Action == models.PowerActionMaintenance {
		policyID := uint(3)
		return power.Preflight{Action: req.Action, Maintenance: true, Supported: true, Guests: []power.PlannedGuest{
			{GuestType: "vm", GuestID: 101, Name: "web", Step: 1, Plan: models.PowerGuestPlanHandoff, Running: true, PolicyID: &policyID, TargetNodeID: "node-b"},
			{GuestType: "jail", GuestID: 5, Name: "db", Step: 0, Plan: models.PowerGuestPlanStop},
			{GuestType: "vm", GuestID: 102, Name: "cache", Step: 2, Plan: models.PowerGuestPlanStop, Running: true},
		}}, nil
	}
	return power.Preflight{Action: req.Action, Supported: true, EstimatedSeconds: 30, Guests: []power.PlannedGuest{{GuestType: "vm", GuestID: 101, Name: "web", Step: 1, TimeoutSec: 30}}}, nil
}

func (s *hostPowerStub) StartWith(_ context.Context, req power.StartRequest) (power.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.blockers) > 0 {
		return power.Operation{}, &power.BlockedError{Blockers: s.blockers}
	}
	if s.startErr != nil {
		return power.Operation{}, s.startErr
	}
	s.started = append(s.started, req.Action+":"+req.Source+":"+req.RequestedBy)
	s.request = req
	one := uint(1)
	return power.Operation{PowerOperation: models.PowerOperation{ID: 9, Action: req.Action, Active: &one}}, nil
}

func (s *hostPowerStub) Drain(ctx context.Context, requestedBy string) (power.Operation, error) {
	return s.StartWith(ctx, power.StartRequest{Action: models.PowerActionDrain, Source: models.PowerSourceConsole, RequestedBy: requestedBy})
}

func (s *hostPowerStub) Get(_ context.Context, id uint) (power.Operation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	op := power.Operation{PowerOperation: models.PowerOperation{ID: id, Action: models.PowerActionDrain, Status: models.PowerStatusRunning, Phase: models.PowerPhaseDrainVMs}}
	if s.gets >= 3 {
		op.Status, op.Phase, op.Message = models.PowerStatusSuccess, models.PowerPhaseCompleted, "Stopped 1 guest."
	} else {
		one := uint(1)
		op.Active = &one
	}
	return op, nil
}

func (*hostPowerStub) ForceStop(uint) error      { return nil }
func (*hostPowerStub) Cancel(uint) error         { return power.ErrNotCancellable }
func (*hostPowerStub) Resume(uint, string) error { return nil }

func (*hostPowerStub) StartGuests(context.Context, uint, string, func(string, uint) bool) ([]power.StartedGuest, error) {
	return []power.StartedGuest{{GuestType: "vm", GuestID: 101, Name: "web", TaskID: 4}}, nil
}

func (s *hostPowerStub) HostShutdown(_ context.Context, budget time.Duration, _ string) (power.Operation, error) {
	s.mu.Lock()
	s.budget = budget
	s.mu.Unlock()
	return power.Operation{PowerOperation: models.PowerOperation{ID: 2, Action: models.PowerActionHostShutdown, Phase: models.PowerPhaseWaitingForHost}}, nil
}

func hostRequest(t *testing.T, ctx *Context, operation string, payload any) socketResponse {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return processSocketRequest(ctx, socketRequest{Operation: operation, Payload: raw})
}

func TestHostOperationsSkipTheMutationGate(t *testing.T) {
	for _, operation := range []string{
		consoleprotocol.OperationHostStatus, consoleprotocol.OperationHostStart, consoleprotocol.OperationHostForceStop,
		consoleprotocol.OperationHostShutdownGuests, consoleprotocol.OperationHostStartGuests,
		consoleprotocol.OperationHostInstallHook,
		consoleprotocol.OperationHostMaintenance,
	} {
		if typedSocketOperationRequiresMutation(operation) {
			t.Fatalf("%s goes through the mutation gate", operation)
		}
	}
}

func TestHostStatusAndPreflightOutput(t *testing.T) {
	ctx := &Context{Power: &hostPowerStub{}}
	response := hostRequest(t, ctx, consoleprotocol.OperationHostStatus, consoleprotocol.HostStatusPayload{})
	if response.Error != "" || !strings.Contains(response.Output, "edited locally: run `sylve host install-hook`") {
		t.Fatalf("status = %+v", response)
	}
	response = hostRequest(t, ctx, consoleprotocol.OperationHostPreflight, consoleprotocol.HostPreflightPayload{Action: "reboot"})
	if response.Error != "" || !strings.Contains(response.Output, "web") {
		t.Fatalf("preflight = %+v", response)
	}
}

func TestHostInstallHook(t *testing.T) {
	stub := &hostPowerStub{}
	ctx := &Context{Power: stub}
	response := hostRequest(t, ctx, consoleprotocol.OperationHostInstallHook, consoleprotocol.HostInstallHookPayload{DryRun: true})
	if response.Error != "" || stub.installs != 0 ||
		!strings.Contains(response.Output, "- # REQUIRE: DAEMON NETWORKING\n+ # REQUIRE: DAEMON NETWORKING LOGIN jail libvirtd") ||
		!strings.Contains(response.Output, "… 12 unchanged lines") {
		t.Fatalf("dry run = %+v", response)
	}
	response = hostRequest(t, ctx, consoleprotocol.OperationHostInstallHook, consoleprotocol.HostInstallHookPayload{})
	if response.Error != "" || stub.installs != 1 || !strings.Contains(response.Output, "saved at /var/backups/rc.d.sylve.20261222-120000") {
		t.Fatalf("install = %+v", response)
	}
	stub.installErr = power.ErrRCScriptPackage
	response = hostRequest(t, ctx, consoleprotocol.OperationHostInstallHook, consoleprotocol.HostInstallHookPayload{})
	if !strings.HasPrefix(response.Error, "rc_script_package_managed") || !strings.Contains(response.Error, "upgrade the package") {
		t.Fatalf("package-managed = %+v", response)
	}
}

func TestHostStartReportsBlockers(t *testing.T) {
	stub := &hostPowerStub{blockers: []power.Blocker{{Kind: power.BlockerBackupRunning, Message: "A backup of zroot/vm is running"}}}
	response := hostRequest(t, &Context{Power: stub}, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{Action: "reboot"})
	if response.Error != "power_operation_blocked" || !strings.Contains(response.Output, "A backup of zroot/vm is running") {
		t.Fatalf("blocked start = %+v", response)
	}
}

func TestHostDrainWaitsForTheOperation(t *testing.T) {
	stub := &hostPowerStub{}
	response := hostRequest(t, &Context{Power: stub}, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{Action: "drain", Wait: true})
	if response.Error != "" || !strings.Contains(response.Output, "Stopped 1 guest.") {
		t.Fatalf("drain = %+v", response)
	}
	if len(stub.started) != 1 || stub.started[0] != "drain:console:console" {
		t.Fatalf("started = %v", stub.started)
	}
}

func TestHostShutdownGuestsUsesTheBudget(t *testing.T) {
	stub := &hostPowerStub{}
	ctx := &Context{Power: stub}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostShutdownGuests, consoleprotocol.HostShutdownGuestsPayload{BudgetSeconds: 45}); response.Error != "" || stub.budget != 45*time.Second {
		t.Fatalf("shutdown-guests = %+v, budget %s", response, stub.budget)
	}
	if hostRequest(t, ctx, consoleprotocol.OperationHostShutdownGuests, consoleprotocol.HostShutdownGuestsPayload{}); stub.budget != 0 {
		t.Fatalf("no budget = %s, want 0 so the service picks one", stub.budget)
	}
}

func TestHostOperationErrors(t *testing.T) {
	if response := hostRequest(t, &Context{}, consoleprotocol.OperationHostStatus, consoleprotocol.HostStatusPayload{}); response.Error != "power_service_unavailable" {
		t.Fatalf("no service = %+v", response)
	}
	ctx := &Context{Power: &hostPowerStub{}}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostCancel, consoleprotocol.HostOperationPayload{ID: 9}); response.Error != power.ErrNotCancellable.Error() {
		t.Fatalf("cancel = %+v", response)
	}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostGet, consoleprotocol.HostOperationPayload{}); response.Error != "invalid_power_operation_id" {
		t.Fatalf("get without id = %+v", response)
	}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostStartGuests, consoleprotocol.HostOperationPayload{ID: 9}); response.Error != "" || !strings.Contains(response.Output, "task 4") {
		t.Fatalf("start-guests = %+v", response)
	}
}

func TestHostMaintenance(t *testing.T) {
	stub := &hostPowerStub{in: true}
	ctx := &Context{Power: stub}
	response := hostRequest(t, ctx, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{Action: "maintenance", Reason: "disk swap"})
	if response.Error != "" || stub.request.Action != models.PowerActionMaintenance || stub.request.Reason != "disk swap" || stub.request.Source != models.PowerSourceConsole {
		t.Fatalf("enter = %+v, request %+v", response, stub.request)
	}
	response = hostRequest(t, ctx, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{Action: "reboot", Maintenance: true, ExitAfterBoot: true})
	if response.Error != "" || !stub.request.Maintenance || !stub.request.ExitAfterBoot {
		t.Fatalf("reboot with maintenance = %+v, request %+v", response, stub.request)
	}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostMaintenance, consoleprotocol.HostMaintenancePayload{Action: "exit"}); response.Error != "" || stub.in {
		t.Fatalf("exit = %+v", response)
	}
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostMaintenance, consoleprotocol.HostMaintenancePayload{Action: "exit"}); response.Error != "node_not_in_maintenance" {
		t.Fatalf("exit twice = %+v", response)
	}
	stub.startErr = clusterModels.ErrMaintenanceNeedsCluster
	if response := hostRequest(t, ctx, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{Action: "maintenance"}); !strings.Contains(response.Error, "for cluster members") {
		t.Fatalf("standalone enter = %+v", response)
	}
	for _, action := range []string{"enter", "pause"} {
		if response := hostRequest(t, ctx, consoleprotocol.OperationHostMaintenance, consoleprotocol.HostMaintenancePayload{Action: action}); response.Error != "invalid_host_maintenance_action" {
			t.Fatalf("%s = %+v", action, response)
		}
	}
	output := formatHostStatus(power.Status{Supported: true, Maintenance: &clusterModels.NodeMaintenance{
		State: clusterModels.NodeMaintenanceActive, RequestedBy: "alice", Reason: "disk swap",
	}}, nil)
	if !strings.Contains(output, "active since") || !strings.Contains(output, "by alice: disk swap") {
		t.Fatalf("status output:\n%s", output)
	}
}

func TestHostMaintenancePreflightShowsPlans(t *testing.T) {
	ctx := &Context{Power: &hostPowerStub{}}
	response := hostRequest(t, ctx, consoleprotocol.OperationHostPreflight, consoleprotocol.HostPreflightPayload{Action: "maintenance"})
	if response.Error != "" {
		t.Fatalf("preflight = %+v", response)
	}
	for _, want := range []string{"PLAN", "hand off to node-b", "stays here (stopped)", "stop"} {
		if !strings.Contains(response.Output, want) {
			t.Fatalf("preflight output lacks %q:\n%s", want, response.Output)
		}
	}
	output := formatHostOperation(power.Operation{PowerOperation: models.PowerOperation{ID: 4, Action: models.PowerActionReboot, Maintenance: true, Reason: "kernel"},
		Guests: []models.PowerOperationGuest{{Step: 1, GuestType: "vm", GuestID: 101, Name: "web", Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-b",
			WasRunning: true, Status: models.PowerGuestStatusDone, Result: power.ResultMigrated}}}, map[string]string{"node-b": "hera"})
	for _, want := range []string{"reboot (maintenance)", "Reason:", "kernel", "migrate to hera", "migrated"} {
		if !strings.Contains(output, want) {
			t.Fatalf("operation output lacks %q:\n%s", want, output)
		}
	}
}

func TestHostMaintenanceExitForAnotherNode(t *testing.T) {
	stub := &hostPowerStub{in: true}
	response := hostRequest(t, &Context{Power: stub}, consoleprotocol.OperationHostMaintenance, consoleprotocol.HostMaintenancePayload{Action: "exit", Node: "hera"})
	if response.Error != "" || stub.exitNode != "hera" || !strings.Contains(response.Output, "hera is out of maintenance") {
		t.Fatalf("exit --node = %+v, node %q", response, stub.exitNode)
	}
	output := formatHostOperation(power.Operation{
		PowerOperation: models.PowerOperation{ID: 4, Action: models.PowerActionMaintenance, Maintenance: true},
		Guests:         []models.PowerOperationGuest{{Step: 1, GuestType: "vm", GuestID: 101, Name: "web", Plan: models.PowerGuestPlanHandoff, Status: models.PowerGuestStatusDone, Result: power.ResultHandedOff}},
		MoveBack: []power.MoveBackGuest{
			{GuestType: "vm", GuestID: 101, Name: "web", Kind: power.MoveBackFailover, CurrentNodeID: "node-b", Automatic: true},
			{GuestType: "vm", GuestID: 102, Name: "api", Kind: power.MoveBackMigrate, CurrentNodeID: "node-c"},
		},
	}, map[string]string{"node-b": "hera", "node-c": "ares"})
	for _, want := range []string{"Still on other nodes", "comes back by itself", "migrate it back", "ares"} {
		if !strings.Contains(output, want) {
			t.Fatalf("output lacks %q:\n%s", want, output)
		}
	}
}
