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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	migrationIface "github.com/alchemillahq/sylve/internal/interfaces/services/migration"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
)

type fakeReplication struct {
	h        *harness
	during   func()
	mu       sync.Mutex
	targets  map[uint][]string
	fail     map[uint]string
	hang     map[uint]bool
	requests []string
	admitted []error
}

func (r *fakeReplication) MaintenanceHandoffTargets(policyID uint) (string, []string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	targets := r.targets[policyID]
	if len(targets) == 0 {
		return "", []string{}, nil
	}
	return targets[0], append([]string{}, targets...), nil
}

func (r *fakeReplication) RequestMaintenanceHandoff(policyID uint, targetNodeID string) error {
	r.mu.Lock()
	r.requests = append(r.requests, fmt.Sprintf("%d:%s", policyID, targetNodeID))
	r.admitted = append(r.admitted, r.h.service.AdmitStart())
	failure, hang := r.fail[policyID], r.hang[policyID]
	run := fmt.Sprintf("run-%d-%d", policyID, len(r.requests))
	r.mu.Unlock()
	if r.during != nil {
		r.during()
	}
	r.h.log.add("handoff:" + targetNodeID)

	var policy clusterModels.ReplicationPolicy
	if err := r.h.db.First(&policy, policyID).Error; err != nil {
		return err
	}
	updates := map[string]any{"transition_run_id": run}
	if hang {
		updates["transition_state"] = "demoting"
	} else if failure != "" {
		updates["transition_state"], updates["transition_error"] = clusterModels.ReplicationTransitionStateFailed, failure
	} else {
		updates["transition_state"], updates["active_node_id"] = clusterModels.ReplicationTransitionStateCompleted, targetNodeID
		runtime := r.h.vms
		if policy.GuestType == taskModels.GuestTypeJail {
			runtime = r.h.jails
		}
		runtime.mu.Lock()
		runtime.alive[policy.GuestID] = false
		runtime.mu.Unlock()
	}
	return r.h.db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", policyID).Updates(updates).Error
}

var ErrNoLeadershipCandidateForTest = errors.New("no_leadership_candidate")

type fakeMigration struct {
	denied map[uint]string
	mu     sync.Mutex
	pools  []map[string]string
}

func (m *fakeMigration) ValidateMigration(_ context.Context, req migrationIface.MigrateRequest) (*migrationIface.ValidateResult, error) {
	m.mu.Lock()
	m.pools = append(m.pools, req.TargetPools)
	m.mu.Unlock()
	if reason := m.denied[req.GuestID]; reason != "" {
		return &migrationIface.ValidateResult{Allowed: false, Reasons: []string{reason}}, nil
	}
	return &migrationIface.ValidateResult{Allowed: true}, nil
}

func (h *harness) clustered(leader bool) (*fakeMaintenanceCluster, *fakeReplication) {
	h.t.Helper()
	cluster := &fakeMaintenanceCluster{db: h.db, leader: leader, log: h.log, nodes: []clusterModels.ClusterNode{
		{NodeUUID: "node-1", Hostname: "zeus", Status: "online", Protocol: clusterModels.MaintenanceProtocol},
		{NodeUUID: "node-2", Hostname: "hera", Status: "online", Protocol: clusterModels.MaintenanceProtocol},
		{NodeUUID: "node-3", Hostname: "ares", Status: "online", Protocol: clusterModels.MaintenanceProtocol},
	}}
	replication := &fakeReplication{h: h, targets: map[uint][]string{}, fail: map[uint]string{}, hang: map[uint]bool{}}
	h.service.cluster = cluster
	h.service.replication = replication
	h.service.migration = &fakeMigration{}
	h.tasks.db = h.db
	h.tasks.onMigrate = func(guestType string, guestID uint, payload string) {
		var target struct {
			Node string `json:"targetNodeUuid"`
		}
		_ = json.Unmarshal([]byte(payload), &target)
		h.log.add(fmt.Sprintf("migrate:%s:%d:%s", guestType, guestID, target.Node))
		runtime := h.vms
		if guestType == taskModels.GuestTypeJail {
			runtime = h.jails
		}
		runtime.mu.Lock()
		runtime.alive[guestID] = false
		runtime.mu.Unlock()
	}
	return cluster, replication
}

func (h *harness) policy(guestType string, guestID uint, running bool, targets ...string) uint {
	h.t.Helper()
	policy := clusterModels.ReplicationPolicy{
		Name: fmt.Sprintf("%s-%d", guestType, guestID), GuestType: guestType, GuestID: guestID,
		SourceNodeID: "node-1", ActiveNodeID: "node-1", CronExpr: "* * * * *", Enabled: true, TransitionState: "completed", TransitionRunID: "old",
	}
	if err := h.db.Create(&policy).Error; err != nil {
		h.t.Fatal(err)
	}
	if replication, ok := h.service.replication.(*fakeReplication); ok {
		replication.targets[policy.ID] = targets
	}
	if !running {
		h.vms.mu.Lock()
		h.vms.alive[guestID] = false
		h.vms.mu.Unlock()
	}
	return policy.ID
}

func (h *harness) maintenanceRow() *clusterModels.NodeMaintenance {
	h.t.Helper()
	entry, err := h.service.Maintenance()
	if err != nil {
		h.t.Fatal(err)
	}
	return entry
}

func guestLines(guests []models.PowerOperationGuest) []string {
	lines := []string{}
	for _, guest := range guests {
		lines = append(lines, fmt.Sprintf("%d:%s:%d:%s:%s:%s:%s", guest.Step, guest.GuestType, guest.GuestID, guest.Plan, guest.TargetNodeID, guest.Status, guest.Result))
	}
	return lines
}

func TestMaintenanceHandsOffMigratesThenStops(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cluster, replication := h.clustered(true)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2", "node-3")

	op, err := h.service.StartWith(context.Background(), StartRequest{
		Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice", Reason: " disk swap ",
		Placements: []GuestPlacement{{GuestType: taskModels.GuestTypeVM, GuestID: 102, Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-3", TargetPools: map[string]string{"tank": "fast"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if h.service.AdmitStart() != nil {
		t.Fatal("hypervisor-level starts were refused before the drain, so a hand-off rollback couldn't restart a guest")
	}
	view := h.waitStatus(op.ID, models.PowerStatusSuccess)

	if view.Phase != models.PowerPhaseMaintenanceActive || view.Message != "Handed off 1 guest, migrated 1, stopped 3." {
		t.Fatalf("operation = %s %q", view.Phase, view.Message)
	}
	if !view.Maintenance || view.Reason != "disk swap" || view.ExitAfterBoot {
		t.Fatalf("operation flags = %+v", view.PowerOperation)
	}
	if len(cluster.entered) != 1 || cluster.entered[0].State != clusterModels.NodeMaintenanceEntering ||
		cluster.entered[0].OperationUUID != view.UUID || cluster.entered[0].Reason != "disk swap" {
		t.Fatalf("entered = %+v", cluster.entered)
	}
	if entry := h.maintenanceRow(); entry == nil || entry.State != clusterModels.NodeMaintenanceActive {
		t.Fatalf("maintenance row = %+v", entry)
	}
	want := []string{"transfer", "handoff:node-2", "migrate:vm:102:node-3", "container:7", "vm:103", "jail:5", "state:active"}
	if got := h.log.all(); !slices.Equal(got, want) {
		t.Fatalf("sequence = %v, want %v", got, want)
	}
	if !slices.Equal(replication.requests, []string{fmt.Sprintf("%d:node-2", policyID)}) || replication.admitted[0] != nil {
		t.Fatalf("hand-offs = %v, admission during hand-off %v", replication.requests, replication.admitted)
	}
	if got := guestLines(view.Guests); !slices.Equal(got[:2], []string{
		"1:vm:101:handoff:node-2:done:handed_off",
		"2:vm:102:migrate:node-3:done:migrated",
	}) || len(got) != 5 {
		t.Fatalf("guests = %v", got)
	}
	if !slices.Equal(h.tasks.requested, []string{`vm:102:migrate:power:{"targetNodeUuid":"node-3","targetPools":{"tank":"fast"}}`}) {
		t.Fatalf("migration tasks = %v", h.tasks.requested)
	}
	validated := h.service.migration.(*fakeMigration)
	validated.mu.Lock()
	seen := slices.Clone(validated.pools)
	validated.mu.Unlock()
	if len(seen) != 1 || !maps.Equal(seen[0], map[string]string{"tank": "fast"}) {
		t.Fatalf("migration checks saw pools %v", seen)
	}
	if !maps.Equal(view.Guests[1].TargetPools, map[string]string{"tank": "fast"}) {
		t.Fatalf("the migrated guest's row kept pools %v", view.Guests[1].TargetPools)
	}
	if len(h.commandCalls()) != 0 {
		t.Fatalf("maintenance ran a host command: %v", h.commandCalls())
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"maintenance_entered", "completed"}) {
		t.Fatalf("notifications = %v", events)
	}
	if err := h.service.ExitMaintenanceFor(context.Background(), "", "alice", nil); err != nil || h.maintenanceRow() != nil {
		t.Fatalf("exit after maintenance = %v", err)
	}
	started, err := h.service.StartGuests(context.Background(), op.ID, "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, guest := range started {
		names = append(names, fmt.Sprintf("%s:%d", guest.GuestType, guest.GuestID))
	}
	if slices.Contains(names, "vm:101") || slices.Contains(names, "vm:102") || len(names) != 3 {
		t.Fatalf("start guests = %v, want only the stopped ones", names)
	}
}

func TestMaintenanceHandoffFailureAsksWhatToDo(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	replication.fail[policyID] = "target_pool_unhealthy"

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if !strings.Contains(view.Message, "Couldn't hand off VM web: target_pool_unhealthy") {
		t.Fatalf("message = %q", view.Message)
	}
	if err := h.service.Resume(op.ID, DecisionRetry); err != nil {
		t.Fatal(err)
	}
	h.waitFor("a second hand-off attempt", func() bool {
		replication.mu.Lock()
		defer replication.mu.Unlock()
		return len(replication.requests) == 2
	})
	h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if err := h.service.Resume(op.ID, DecisionSkip); err != nil {
		t.Fatal(err)
	}
	view = h.waitStatus(op.ID, models.PowerStatusSuccess)
	if got := guestLines(view.Guests); got[0] != "1:vm:101:handoff:node-2:skipped:" || !slices.Contains(h.log.all(), "vm:103,102,101") && !slices.Contains(h.log.all(), "vm:101") {
		t.Fatalf("guests = %v, sequence %v", got, h.log.all())
	}
	if view.Message != "Stopped 5 guests; skipped 1." {
		t.Fatalf("summary = %q", view.Message)
	}
}

func TestMaintenanceAbortLeavesTheNodeInMaintenance(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	replication.fail[policyID] = "replication_lag"

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionReboot, Maintenance: true, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if err := h.service.ExitMaintenanceFor(context.Background(), "", "bob", nil); !errors.Is(err, ErrInProgress) {
		t.Fatalf("exit during the operation = %v", err)
	}
	if err := h.service.Resume(op.ID, DecisionAbort); err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusFailed)
	if view.Error != "aborted_after_stop_failure" {
		t.Fatalf("error = %q", view.Error)
	}
	if entry := h.maintenanceRow(); entry == nil || entry.State != clusterModels.NodeMaintenanceEntering {
		t.Fatalf("maintenance after abort = %+v", entry)
	}
	if got := h.log.all(); !slices.Equal(got, []string{"handoff:node-2"}) || len(h.commandCalls()) != 0 {
		t.Fatalf("abort still stopped guests or ran the host command: %v %v", got, h.commandCalls())
	}

	op, err = h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatalf("maintenance again after an abort = %v", err)
	}
	h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if err := h.service.Cancel(op.ID); err != nil {
		t.Fatal(err)
	}
	view = h.waitStatus(op.ID, models.PowerStatusCancelled)
	if !strings.Contains(view.Message, "stays in maintenance") || h.maintenanceRow() == nil {
		t.Fatalf("cancel = %q, maintenance %+v", view.Message, h.maintenanceRow())
	}
}

func TestMaintenanceRebootMovesLeadershipBeforeTheHostCommand(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cluster, _ := h.clustered(true)
	h.containers.stopFn = func(_ context.Context, request powerServiceInterfaces.StopRequest, _ <-chan struct{}) powerServiceInterfaces.StopResult {
		cluster.setLeader(true)
		return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	}

	op, err := h.service.StartWith(context.Background(), StartRequest{
		Action: models.PowerActionReboot, Maintenance: true, ExitAfterBoot: true, Source: models.PowerSourceUser, RequestedBy: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	got := h.log.all()
	if len(got) < 3 || got[0] != "transfer" || got[len(got)-2] != "state:active" || got[len(got)-1] != "transfer" {
		t.Fatalf("sequence = %v", got)
	}
	if len(h.commandCalls()) != 1 || !view.ExitAfterBoot || !cluster.entered[0].ExitAfterBoot {
		t.Fatalf("commands = %v, operation %+v", h.commandCalls(), view.PowerOperation)
	}
}

func TestPlainClusteredRebootMovesLeadership(t *testing.T) {
	h := newHarness(t)
	cluster, _ := h.clustered(true)
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if got := h.log.all(); !slices.Equal(got, []string{"transfer"}) || len(cluster.entered) != 0 {
		t.Fatalf("sequence = %v, maintenance proposals %d", got, len(cluster.entered))
	}

	h2 := newHarness(t)
	cluster2, _ := h2.clustered(true)
	cluster2.transferErr = ErrNoLeadershipCandidateForTest
	op, err = h2.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	view := h2.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if !strings.Contains(view.Message, "Couldn't hand cluster leadership to another node") || view.Phase != models.PowerPhaseLeadershipTransfer {
		t.Fatalf("operation = %s %q", view.Phase, view.Message)
	}
	if err := h2.service.Resume(op.ID, DecisionSkip); err != nil {
		t.Fatal(err)
	}
	h2.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if len(h2.commandCalls()) != 1 {
		t.Fatalf("host command after skipping the transfer = %v", h2.commandCalls())
	}
}

func TestMaintenanceStartValidation(t *testing.T) {
	h := newHarness(t)
	h.seed()
	if _, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionMaintenance}); !errors.Is(err, clusterModels.ErrMaintenanceNeedsCluster) {
		t.Fatalf("standalone = %v", err)
	}
	cluster, _ := h.clustered(false)
	h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	start := func(req StartRequest) error {
		req.Source, req.RequestedBy = models.PowerSourceUser, "alice"
		if req.Action == "" {
			req.Action = models.PowerActionMaintenance
		}
		_, err := h.service.StartWith(context.Background(), req)
		return err
	}
	migrate := func(guestType string, id uint, target string) []GuestPlacement {
		return []GuestPlacement{{GuestType: guestType, GuestID: id, Plan: models.PowerGuestPlanMigrate, TargetNodeID: target}}
	}
	for name, test := range map[string]struct {
		req  StartRequest
		want error
	}{
		"container migration":   {StartRequest{Placements: migrate(taskModels.GuestTypeContainer, 7, "node-2")}, ErrInvalidPlacement},
		"no target":             {StartRequest{Placements: migrate(taskModels.GuestTypeVM, 102, "")}, ErrInvalidPlacement},
		"plans without upkeep":  {StartRequest{Action: models.PowerActionReboot, Placements: migrate(taskModels.GuestTypeVM, 102, "node-2")}, ErrInvalidPlacement},
		"protected migration":   {StartRequest{Placements: migrate(taskModels.GuestTypeVM, 101, "node-2")}, ErrInvalidPlacement},
		"unknown guest":         {StartRequest{Placements: migrate(taskModels.GuestTypeVM, 999, "node-2")}, ErrInvalidPlacement},
		"bad hand-off target":   {StartRequest{Placements: []GuestPlacement{{GuestType: "vm", GuestID: 101, Plan: models.PowerGuestPlanHandoff, TargetNodeID: "node-9"}}}, ErrInvalidPlacement},
		"unknown plan":          {StartRequest{Placements: []GuestPlacement{{GuestType: "vm", GuestID: 102, Plan: "teleport"}}}, ErrInvalidPlacement},
		"pools on a stop":       {StartRequest{Placements: []GuestPlacement{{GuestType: "vm", GuestID: 102, Plan: models.PowerGuestPlanStop, TargetPools: map[string]string{"tank": "fast"}}}}, ErrInvalidPlacement},
		"no migrate permission": {StartRequest{Placements: migrate(taskModels.GuestTypeVM, 102, "node-2"), CanMigrate: func(string, uint) bool { return false }}, ErrMigrationNotAllowed},
		"drain":                 {StartRequest{Action: models.PowerActionDrain}, ErrInvalidAction},
		"long reason":           {StartRequest{Reason: strings.Repeat("x", 513)}, ErrMaintenanceReasonTooLong},
	} {
		if err := start(test.req); !errors.Is(err, test.want) {
			t.Errorf("%s = %v, want %v", name, err, test.want)
		}
	}
	var count int64
	h.db.Model(&models.PowerOperation{}).Count(&count)
	if count != 0 || len(cluster.entered) != 0 {
		t.Fatalf("refused starts left %d operations and %d proposals", count, len(cluster.entered))
	}

	cluster.nodes[2].Protocol = 3
	var blocked *BlockedError
	if err := start(StartRequest{}); !errors.As(err, &blocked) || blocked.Blockers[0].Kind != BlockerClusterProtocol || !strings.Contains(blocked.Blockers[0].Message, "ares") {
		t.Fatalf("old member = %v", err)
	}
	cluster.nodes[2].Protocol = clusterModels.MaintenanceProtocol
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-1", State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := start(StartRequest{}); !errors.As(err, &blocked) || blocked.Blockers[0].Kind != BlockerAlreadyInMaintenance {
		t.Fatalf("already in maintenance = %v", err)
	}
	preflight, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: models.PowerActionReboot, Maintenance: true})
	if err != nil || len(preflight.Blockers) != 0 {
		t.Fatalf("a reboot with maintenance while in maintenance = %+v, %v", preflight.Blockers, err)
	}
}

func TestMaintenancePreflightPlansEveryGuest(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cluster, _ := h.clustered(true)
	h.policy(taskModels.GuestTypeVM, 101, true, "node-2", "node-3")
	h.policy(taskModels.GuestTypeVM, 102, true)
	h.policy(taskModels.GuestTypeVM, 104, false, "node-3")
	if err := h.db.Create(&vmModels.VM{RID: 104, Name: "idle"}).Error; err != nil {
		t.Fatal(err)
	}
	cluster.nodes[2].Status = "offline"

	preflight, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: models.PowerActionReboot, Maintenance: true})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, guest := range preflight.Guests {
		got = append(got, fmt.Sprintf("%d:%s:%d:%s:%s:%v:%v", guest.Step, guest.GuestType, guest.GuestID, guest.Plan, guest.TargetNodeID, guest.Running, guest.HandoffTargets))
	}
	want := []string{
		"1:vm:101:handoff:node-2:true:[node-2 node-3]",
		"2:vm:104:handoff:node-3:false:[node-3]",
		"3:container:7:stop::true:[]",
		"4:vm:103:stop::true:[]",
		"4:vm:102:stop::true:[]",
		"5:jail:5:stop::true:[]",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("plan =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	kinds := []string{}
	for _, warning := range preflight.Warnings {
		kinds = append(kinds, warning.Kind)
	}
	if !slices.Equal(kinds, []string{WarningNodeIsLeader, WarningQuorumLoss, WarningNoHandoffTarget}) {
		t.Fatalf("warnings = %v", preflight.Warnings)
	}
	if targets := fmt.Sprint(preflight.TargetNodes); targets != "[{node-2 hera}]" {
		t.Fatalf("targets = %s", targets)
	}
	if preflight.EstimatedSeconds != 20+10+75 {
		t.Fatalf("estimate = %d", preflight.EstimatedSeconds)
	}

	plain, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: models.PowerActionReboot})
	if err != nil {
		t.Fatal(err)
	}
	kinds = kinds[:0]
	for _, warning := range plain.Warnings {
		kinds = append(kinds, warning.Kind)
	}
	if !slices.Equal(kinds, []string{WarningNodeIsLeader, WarningQuorumLoss, WarningProtectedGuestsStay}) || plain.Maintenance {
		t.Fatalf("plain reboot warnings = %v", plain.Warnings)
	}
}

func TestMaintenanceMigrationFailureNeedsAttention(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.clustered(false)
	h.service.migration = &fakeMigration{denied: map[uint]string{102: "target_switch_missing"}}

	op, err := h.service.StartWith(context.Background(), StartRequest{
		Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice",
		Placements: []GuestPlacement{{GuestType: taskModels.GuestTypeVM, GuestID: 102, Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-2"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	if !strings.Contains(view.Message, "Couldn't migrate VM db: migration_not_allowed: target_switch_missing") {
		t.Fatalf("message = %q", view.Message)
	}
	if err := h.service.Resume(op.ID, DecisionSkip); err != nil {
		t.Fatal(err)
	}
	view = h.waitStatus(op.ID, models.PowerStatusSuccess)
	if got := guestLines(view.Guests); got[0] != "1:vm:102:migrate:node-2:skipped:" {
		t.Fatalf("guests = %v", got)
	}
	if len(h.tasks.requested) != 0 {
		t.Fatalf("a refused migration still queued a task: %v", h.tasks.requested)
	}
}

func TestRecoverInterruptedMaintenance(t *testing.T) {
	h := newHarness(t)
	one := uint(1)
	op := models.PowerOperation{UUID: "m", Active: &one, Action: models.PowerActionMaintenance, Maintenance: true, Status: models.PowerStatusRunning,
		Phase: models.PowerPhaseHandoff, BootID: "boot-1"}
	if err := h.db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	if err := h.service.Recover(); err != nil {
		t.Fatal(err)
	}
	view := h.operation(op.ID)
	if view.Status != models.PowerStatusInterrupted || !strings.Contains(view.Message, "stays in maintenance") {
		t.Fatalf("recovered = %s %q", view.Status, view.Message)
	}
}

func TestCancelDuringHandoffSkipsTheRest(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	replication.during = func() {
		var running models.PowerOperation
		if err := h.db.First(&running).Error; err == nil {
			_ = h.service.Cancel(running.ID)
		}
	}

	op, err := h.service.StartWith(context.Background(), StartRequest{
		Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice",
		Placements: []GuestPlacement{{GuestType: taskModels.GuestTypeVM, GuestID: 102, Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-3"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusCancelled)
	if got := guestLines(view.Guests); !slices.Equal(got, []string{
		"1:vm:101:handoff:node-2:done:handed_off",
		"2:vm:102:migrate:node-3:skipped:",
	}) {
		t.Fatalf("guests = %v", got)
	}
	if got := h.log.all(); !slices.Equal(got, []string{"handoff:node-2"}) {
		t.Fatalf("a cancelled maintenance went on: %v", got)
	}
	if h.maintenanceRow() == nil || h.service.AdmitStart() != nil {
		t.Fatal("cancel should leave the node in maintenance and starts admitted at the hypervisor level")
	}
}

func (h *harness) running() *activeOperation {
	h.service.mu.Lock()
	defer h.service.mu.Unlock()
	return h.service.active
}

func TestCancelDuringAHungHandoffGivesUpAfterTheGrace(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	replication.hang[policyID] = true

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseHandoff)
	if err := h.service.ForceStop(op.ID); !errors.Is(err, ErrNotDraining) {
		t.Fatalf("force stop during a hand-off = %v, want ErrNotDraining", err)
	}
	if err := h.service.Cancel(op.ID); err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusCancelled)
	if got := guestLines(view.Guests); len(got) != 1 || got[0] != "1:vm:101:handoff:node-2:skipped:" || view.Guests[0].Error != "cancelled_while_moving" {
		t.Fatalf("guests = %v (%q)", got, view.Guests[0].Error)
	}
	if h.maintenanceRow() == nil {
		t.Fatal("cancel took the node out of maintenance")
	}
}

func TestRebootWithMaintenanceTakesOverAnExistingEntry(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.clustered(false)
	if err := h.db.Create(&clusterModels.NodeMaintenance{NodeID: "node-1", State: clusterModels.NodeMaintenanceActive,
		OperationUUID: "earlier", BootID: "boot-0"}).Error; err != nil {
		t.Fatal(err)
	}

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionReboot, Maintenance: true, ExitAfterBoot: true,
		Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	entry := h.maintenanceRow()
	if entry == nil || !entry.ExitAfterBoot || entry.OperationUUID != view.UUID || entry.BootID != "boot-1" ||
		entry.State != clusterModels.NodeMaintenanceActive {
		t.Fatalf("maintenance entry = %+v", entry)
	}
}

func TestShellShutdownDuringHandoffsSkipsTheRemainingMoves(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	first := h.policy(taskModels.GuestTypeVM, 101, true, "node-2")
	h.policy(taskModels.GuestTypeVM, 102, true, "node-3")
	replication.during = func() {
		if a := h.running(); a != nil {
			a.setDeadline(time.Now().Add(time.Hour))
			h.service.shuttingDown.Store(true)
		}
	}

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionReboot, Maintenance: true, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if !slices.Equal(replication.requests, []string{fmt.Sprintf("%d:node-2", first)}) {
		t.Fatalf("hand-offs after the shutdown started = %v", replication.requests)
	}
	if got := guestLines(view.Guests); got[0] != "1:vm:101:handoff:node-2:done:handed_off" || got[1] != "2:vm:102:handoff:node-3:skipped:" {
		t.Fatalf("guests = %v", got)
	}
	if len(h.commandCalls()) != 0 {
		t.Fatalf("a joined shutdown still ran the host command: %v", h.commandCalls())
	}
}

func TestRetryPicksAnotherTargetWhenTheFirstIsGone(t *testing.T) {
	h := newHarness(t)
	h.seed()
	_, replication := h.clustered(false)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2", "node-3")
	replication.fail[policyID] = "replication_target_node_offline"

	op, err := h.service.StartWith(context.Background(), StartRequest{Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
	replication.mu.Lock()
	replication.targets[policyID] = []string{"node-3"}
	delete(replication.fail, policyID)
	replication.mu.Unlock()
	if err := h.service.Resume(op.ID, DecisionRetry); err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusSuccess)
	if got := guestLines(view.Guests); got[0] != "1:vm:101:handoff:node-3:done:handed_off" {
		t.Fatalf("guests = %v", got)
	}
}

func TestStaleChoicesFallBackAfterEnteringMaintenance(t *testing.T) {
	h := newHarness(t)
	h.seed()
	cluster, replication := h.clustered(true)
	policyID := h.policy(taskModels.GuestTypeVM, 101, true, "node-2", "node-3")
	cluster.beforeTransfer = func() {
		replication.mu.Lock()
		replication.targets[policyID] = []string{"node-2"}
		replication.mu.Unlock()
		h.vms.mu.Lock()
		h.vms.alive[102] = false
		h.vms.mu.Unlock()
	}

	op, err := h.service.StartWith(context.Background(), StartRequest{
		Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: "alice",
		Placements: []GuestPlacement{
			{GuestType: taskModels.GuestTypeVM, GuestID: 101, Plan: models.PowerGuestPlanHandoff, TargetNodeID: "node-3"},
			{GuestType: taskModels.GuestTypeVM, GuestID: 102, Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-3"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusSuccess)
	if got := guestLines(view.Guests); got[0] != "1:vm:101:handoff:node-2:done:handed_off" || slices.ContainsFunc(got, func(line string) bool {
		return line == "2:vm:102:migrate:node-3:done:migrated"
	}) {
		t.Fatalf("guests = %v", got)
	}
}
