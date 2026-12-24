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
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	infoModels "github.com/alchemillahq/sylve/internal/db/models/info"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

type callLog struct {
	mu      sync.Mutex
	entries []string
}

func (l *callLog) add(entry string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *callLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.entries...)
}

type fakeRuntime struct {
	kind    string
	log     *callLog
	mu      sync.Mutex
	alive   map[uint]bool
	stopFn  func(ctx context.Context, request powerServiceInterfaces.StopRequest, force <-chan struct{}) powerServiceInterfaces.StopResult
	started chan struct{}
}

func newFakeRuntime(kind string, log *callLog) *fakeRuntime {
	return &fakeRuntime{kind: kind, log: log, alive: map[uint]bool{}, started: make(chan struct{}, 16)}
}

func (f *fakeRuntime) setAlive(ids ...uint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		f.alive[id] = true
	}
}

func (f *fakeRuntime) RunningForHost(context.Context) ([]uint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []uint{}
	for id, alive := range f.alive {
		if alive {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (f *fakeRuntime) StopForHost(ctx context.Context, requests []powerServiceInterfaces.StopRequest, force <-chan struct{}) []powerServiceInterfaces.StopResult {
	ids := make([]string, 0, len(requests))
	for _, request := range requests {
		ids = append(ids, fmt.Sprint(request.ID))
	}
	f.log.add(f.kind + ":" + strings.Join(ids, ","))
	select {
	case f.started <- struct{}{}:
	default:
	}
	results := make([]powerServiceInterfaces.StopResult, len(requests))
	for i, request := range requests {
		result := powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
		if f.stopFn != nil {
			result = f.stopFn(ctx, request, force)
		}
		if result.Err == nil {
			f.mu.Lock()
			f.alive[request.ID] = false
			f.mu.Unlock()
		}
		results[i] = result
	}
	return results
}

type fakeTasks struct {
	mu        sync.Mutex
	next      uint
	locks     int
	begun     []string
	finished  map[uint]string
	requested []string
	db        *gorm.DB
	onMigrate func(guestType string, guestID uint, payload string)
}

func (f *fakeTasks) WithTaskCreationLocked(fn func() error) error {
	f.mu.Lock()
	f.locks++
	f.mu.Unlock()
	return fn()
}

func (f *fakeTasks) BeginExternalTask(_ context.Context, guestType string, guestID uint, action, source, _ string) (uint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.begun = append(f.begun, fmt.Sprintf("%s:%d:%s:%s", guestType, guestID, action, source))
	return f.next, nil
}

func (f *fakeTasks) FinishExternalTask(taskID uint, message string, err error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.finished == nil {
		f.finished = map[uint]string{}
	}
	if err != nil {
		message = "failed:" + err.Error()
	}
	f.finished[taskID] = message
	return nil
}

func (f *fakeTasks) RequestAction(_ context.Context, guestType string, guestID uint, action, _, _ string) (*taskModels.GuestLifecycleTask, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.requested = append(f.requested, fmt.Sprintf("%s:%d:%s", guestType, guestID, action))
	return &taskModels.GuestLifecycleTask{ID: f.next}, "queued", nil
}

func (f *fakeTasks) RequestActionWithPayload(_ context.Context, guestType string, guestID uint, action, source, _, payload string) (*taskModels.GuestLifecycleTask, string, error) {
	f.mu.Lock()
	f.requested = append(f.requested, fmt.Sprintf("%s:%d:%s:%s:%s", guestType, guestID, action, source, payload))
	onMigrate := f.onMigrate
	f.mu.Unlock()
	task := taskModels.GuestLifecycleTask{GuestType: guestType, GuestID: guestID, Action: action, Source: source, Status: taskModels.LifecycleTaskStatusSuccess}
	if err := f.db.Create(&task).Error; err != nil {
		return nil, "", err
	}
	if onMigrate != nil {
		onMigrate(guestType, guestID, payload)
	}
	return &task, "queued", nil
}

type harness struct {
	t          *testing.T
	db         *gorm.DB
	service    *Service
	log        *callLog
	vms        *fakeRuntime
	jails      *fakeRuntime
	containers *fakeRuntime
	tasks      *fakeTasks

	mu            sync.Mutex
	commands      [][]string
	commandErr    error
	notifications []notifier.EventInput
	bootID        string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	database := testutil.NewSQLiteTestDB(t,
		&models.PowerOperation{},
		&models.PowerOperationGuest{},
		&models.HostUpdateOperation{},
		&taskModels.GuestLifecycleTask{},
		&vmModels.VM{},
		&jailModels.Jail{},
		&containerModels.Network{},
		&containerModels.Container{},
		&clusterModels.Cluster{},
		&clusterModels.ReplicationGuestOperation{},
		&clusterModels.BackupJobOperation{},
		&clusterModels.BackupTargetRestoreOperation{},
		&clusterModels.NodeMaintenance{},
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
		&clusterModels.GuestIdentityClaim{},
	)
	h := &harness{t: t, db: database, log: &callLog{}, tasks: &fakeTasks{}, bootID: "boot-1"}
	h.vms = newFakeRuntime("vm", h.log)
	h.jails = newFakeRuntime("jail", h.log)
	h.containers = newFakeRuntime("container", h.log)
	h.service = NewService(database, Deps{VMs: h.vms, Jails: h.jails, Containers: h.containers, Tasks: h.tasks, Jailed: func() bool { return false }})
	h.service.bootID = func() (string, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.bootID, nil
	}
	h.service.nodeID = func() (string, error) { return "node-1", nil }
	h.service.pollInterval = 5 * time.Millisecond
	h.service.proposalRetry = time.Millisecond
	h.service.cancelGrace = 50 * time.Millisecond
	h.service.budgetProbe = 5 * time.Second
	h.service.hostname = func() (string, error) { return "testhost", nil }
	h.service.command = func(name string, args ...string) (string, error) {
		if name == "/usr/sbin/sysrc" {
			return "", errors.New("unknown variable")
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		h.commands = append(h.commands, append([]string{name}, args...))
		return "", h.commandErr
	}
	h.service.readFile = func(string) ([]byte, error) { return nil, errors.New("missing") }
	h.service.sysctlInt = func(string) (int64, error) { return 0, errors.New("missing") }
	root := t.TempDir()
	h.service.rcPath = filepath.Join(root, "rc.d", "sylve")
	h.service.backupDir = filepath.Join(root, "backups")
	h.service.pkgOwner = func(context.Context, string) (string, error) { return "", nil }
	h.service.notify = func(_ context.Context, input notifier.EventInput) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.notifications = append(h.notifications, input)
	}
	return h
}

func (h *harness) seed() {
	h.t.Helper()
	for _, vm := range []vmModels.VM{
		{RID: 101, Name: "web", StartOrder: 1, ShutdownWaitTime: 45},
		{RID: 102, Name: "db", StartOrder: 2},
		{RID: 103, Name: "cache", StartOrder: 2, StartAtBoot: true},
	} {
		if err := h.db.Create(&vm).Error; err != nil {
			h.t.Fatal(err)
		}
	}
	onBoot := true
	if err := h.db.Create(&jailModels.Jail{CTID: 5, Name: "dns", ExecTimeout: 60, StartAtBoot: &onBoot}).Error; err != nil {
		h.t.Fatal(err)
	}
	if err := h.db.Create(&containerModels.Container{OCID: 7, Name: "proxy", Pool: "zroot", Image: "nginx", OS: "linux", StopTimeout: 20, RuntimeID: "abc"}).Error; err != nil {
		h.t.Fatal(err)
	}
	h.vms.setAlive(101, 102, 103)
	h.jails.setAlive(5)
	h.containers.setAlive(7)
}

func (h *harness) operation(id uint) Operation {
	h.t.Helper()
	view, err := h.service.Get(context.Background(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return view
}

func (h *harness) waitFor(what string, check func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.t.Fatalf("timed out waiting for %s", what)
}

func (h *harness) waitPhase(id uint, phase string) Operation {
	h.t.Helper()
	var view Operation
	h.waitFor("phase "+phase, func() bool {
		view = h.operation(id)
		return view.Phase == phase
	})
	return view
}

func (h *harness) waitStatus(id uint, status string) Operation {
	h.t.Helper()
	var view Operation
	h.waitFor("status "+status, func() bool {
		view = h.operation(id)
		return view.Status == status
	})
	return view
}

func (h *harness) commandCalls() [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([][]string{}, h.commands...)
}

func (h *harness) notificationEvents() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	events := []string{}
	for _, input := range h.notifications {
		events = append(events, input.Metadata["event"])
	}
	return events
}

func TestInventoryOrdersTiersAndTimeouts(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.vms.setAlive(900)

	planned, err := h.service.inventory(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, guest := range planned {
		got = append(got, fmt.Sprintf("%d:%s:%d:%s:%ds", guest.Step, guest.GuestType, guest.GuestID, guest.Name, guest.TimeoutSec))
	}
	want := []string{
		"1:container:7:proxy:20s",
		"2:vm:103:cache:10s",
		"2:vm:102:db:10s",
		"3:vm:101:web:45s",
		"4:vm:900:#900:30s",
		"5:jail:5:dns:75s",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("plan =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if estimate := estimateSeconds(planned); estimate != 20+10+45+30+75 {
		t.Fatalf("estimate = %d", estimate)
	}
}

func TestPreflightReportsBlockers(t *testing.T) {
	h := newHarness(t)
	one := uint(1)
	mustCreate := func(value any) {
		t.Helper()
		if err := h.db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	mustCreate(&taskModels.GuestLifecycleTask{GuestType: "vm", GuestID: 101, Action: "start", Status: "running"})
	mustCreate(&taskModels.GuestLifecycleTask{GuestType: "jail", GuestID: 5, Action: "migrate", Status: "queued"})
	mustCreate(&models.HostUpdateOperation{UUID: "update", Active: &one, Action: "packages-apply", Status: "running"})
	mustCreate(&clusterModels.Cluster{LeavePhase: "draining"})
	mustCreate(&clusterModels.ReplicationGuestOperation{GuestType: "vm", GuestID: 300, Operation: clusterModels.ReplicationGuestOperationMigration, State: "pre_cutover", Token: "t", OwnerNodeID: "node-2", TargetNodeID: "node-1"})
	mustCreate(&clusterModels.BackupJobOperation{JobID: 9, Token: "b", Operation: "backup", State: "running", HolderNodeID: "node-1", Revision: 1, AcquiredAt: time.Now(), UpdatedAt: time.Now()})
	mustCreate(&clusterModels.BackupJobOperation{JobID: 10, Token: "c", Operation: "backup", State: "running", HolderNodeID: "node-2", Revision: 1, AcquiredAt: time.Now(), UpdatedAt: time.Now()})
	mustCreate(&clusterModels.BackupJobOperation{JobID: 11, Token: "d", Operation: "backup", State: "queued", HolderNodeID: "node-1", Revision: 1, AcquiredAt: time.Now(), UpdatedAt: time.Now()})
	mustCreate(&clusterModels.BackupTargetRestoreOperation{Token: "r1", TargetID: 1, HolderNodeID: "node-1", DestinationDataset: "zroot/sylve/containers/9851", RequestPayload: "{}", State: "completed", Revision: 4, AcquiredAt: time.Now(), UpdatedAt: time.Now()})

	preflight, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: models.PowerActionReboot})
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, blocker := range preflight.Blockers {
		kinds = append(kinds, blocker.Kind)
	}
	sort.Strings(kinds)
	want := []string{BlockerBackupRunning, BlockerClusterMembership, BlockerHostUpdateRunning, BlockerLifecycleTaskActive, BlockerMigrationActive, BlockerMigrationActive}
	sort.Strings(want)
	if !slices.Equal(kinds, want) {
		t.Fatalf("blockers = %v, want %v", kinds, want)
	}
	if !preflight.Supported {
		t.Fatal("preflight reported unsupported")
	}
}

func TestStartRefusedWhileBlocked(t *testing.T) {
	h := newHarness(t)
	h.seed()
	if err := h.db.Create(&taskModels.GuestLifecycleTask{GuestType: "vm", GuestID: 101, Action: "start", Status: "queued"}).Error; err != nil {
		t.Fatal(err)
	}
	_, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	var blocked *BlockedError
	if !errors.As(err, &blocked) || len(blocked.Blockers) != 1 || blocked.Blockers[0].Kind != BlockerLifecycleTaskActive {
		t.Fatalf("start error = %v, want one lifecycle blocker", err)
	}
	var count int64
	h.db.Model(&models.PowerOperation{}).Count(&count)
	if count != 0 || h.service.AdmitStart() != nil {
		t.Fatalf("blocked start left %d operations and admission closed=%v", count, h.service.AdmitStart() != nil)
	}
	if h.tasks.locks != 1 {
		t.Fatalf("task creation lock taken %d times, want 1", h.tasks.locks)
	}
}

func TestRebootDrainsInOrderThenRunsShutdown(t *testing.T) {
	h := newHarness(t)
	h.seed()
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice; rm -rf /")
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(h.service.AdmitStart(), powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatal("starts were admitted while draining")
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)

	if got, want := h.log.all(), []string{"container:7", "vm:103,102", "vm:101", "jail:5"}; !slices.Equal(got, want) {
		t.Fatalf("stop order = %v, want %v", got, want)
	}
	if got := h.commandCalls(); len(got) != 1 || !slices.Equal(got[0], []string{"/sbin/shutdown", "-r", "now", "Reboot requested by alicerm-rf via Sylve"}) {
		t.Fatalf("host command = %v", got)
	}
	if view.Active == nil || view.Status != models.PowerStatusRunning || view.BootID != "boot-1" {
		t.Fatalf("operation after host command = %+v", view.PowerOperation)
	}
	if view.Message != "Stopped 5 guests." {
		t.Fatalf("summary = %q", view.Message)
	}
	for _, guest := range view.Guests {
		if guest.Status != models.PowerGuestStatusDone || guest.Result != powerServiceInterfaces.StopOutcomeStopped || guest.TaskID == nil {
			t.Fatalf("guest = %+v", guest)
		}
	}
	if len(h.tasks.begun) != 5 || !strings.HasPrefix(h.tasks.begun[1], "vm:") || !strings.HasSuffix(h.tasks.begun[1], ":shutdown:power") {
		t.Fatalf("tasks = %v", h.tasks.begun)
	}
	if !errors.Is(h.service.AdmitStart(), powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatal("starts were admitted after the host command")
	}
	if err := h.service.Cancel(op.ID); !errors.Is(err, ErrNotCancellable) {
		t.Fatalf("cancel after host command = %v", err)
	}
}

func TestPoweroffUsesShutdownP(t *testing.T) {
	h := newHarness(t)
	op, err := h.service.Start(context.Background(), models.PowerActionPoweroff, models.PowerSourceUser, "")
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if got := h.commandCalls(); len(got) != 1 || !slices.Equal(got[0], []string{"/sbin/shutdown", "-p", "now", "Power off requested by an administrator via Sylve"}) {
		t.Fatalf("host command = %v", got)
	}
	if view.Message != "No guests were running." {
		t.Fatalf("summary = %q", view.Message)
	}
}

func TestHostCommandFailureReleasesAdmission(t *testing.T) {
	h := newHarness(t)
	h.commandErr = errors.New("exit status 1")
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusFailed)
	if view.Active != nil || !strings.HasPrefix(view.Error, "host_command_failed") {
		t.Fatalf("operation = %+v", view.PowerOperation)
	}
	if h.service.AdmitStart() != nil {
		t.Fatal("admission stayed closed after the host command failed")
	}
	if events := h.notificationEvents(); !slices.Equal(events, []string{"failed"}) {
		t.Fatalf("notifications = %v", events)
	}
}

func TestCancelTakesEffectBetweenSteps(t *testing.T) {
	h := newHarness(t)
	h.seed()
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
	view := h.waitStatus(op.ID, models.PowerStatusCancelled)
	if got := h.log.all(); !slices.Equal(got, []string{"container:7"}) {
		t.Fatalf("stops after cancel = %v", got)
	}
	if len(h.commandCalls()) != 0 || view.Active != nil || h.service.AdmitStart() != nil {
		t.Fatalf("cancelled operation = %+v, commands %v", view.PowerOperation, h.commandCalls())
	}
}

func TestForceStopInterruptsWaits(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.vms.stopFn = func(ctx context.Context, request powerServiceInterfaces.StopRequest, force <-chan struct{}) powerServiceInterfaces.StopResult {
		select {
		case <-force:
			return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeForced}
		case <-time.After(5 * time.Second):
			return powerServiceInterfaces.StopResult{ID: request.ID, Err: errors.New("never forced")}
		}
	}
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	<-h.vms.started
	if err := h.service.ForceStop(op.ID); err != nil {
		t.Fatal(err)
	}
	view := h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	forced := 0
	for _, guest := range view.Guests {
		if guest.Result == powerServiceInterfaces.StopOutcomeForced {
			forced++
		}
	}
	if forced != 3 || view.Message != "Stopped 5 guests (3 forced off)." {
		t.Fatalf("forced = %d, summary %q", forced, view.Message)
	}
}

func failingOnce(id uint) func(context.Context, powerServiceInterfaces.StopRequest, <-chan struct{}) powerServiceInterfaces.StopResult {
	var mu sync.Mutex
	failed := false
	return func(_ context.Context, request powerServiceInterfaces.StopRequest, _ <-chan struct{}) powerServiceInterfaces.StopResult {
		mu.Lock()
		defer mu.Unlock()
		if request.ID == id && !failed {
			failed = true
			return powerServiceInterfaces.StopResult{ID: request.ID, Err: errors.New("vm_force_stop_failed")}
		}
		return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	}
}

func TestNeedsAttentionDecisions(t *testing.T) {
	for _, tc := range []struct {
		decision   string
		status     string
		phase      string
		resultOf   string
		commandRun bool
	}{
		{DecisionRetry, models.PowerStatusRunning, models.PowerPhaseWaitingForHost, models.PowerGuestStatusDone, true},
		{DecisionSkip, models.PowerStatusRunning, models.PowerPhaseWaitingForHost, models.PowerGuestStatusSkipped, true},
		{DecisionAbort, models.PowerStatusFailed, models.PowerPhaseDrainVMs, models.PowerGuestStatusFailed, false},
	} {
		t.Run(tc.decision, func(t *testing.T) {
			h := newHarness(t)
			h.seed()
			h.vms.stopFn = failingOnce(101)
			op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
			if err != nil {
				t.Fatal(err)
			}
			h.waitStatus(op.ID, models.PowerStatusNeedsAttention)
			if err := h.service.Resume(op.ID, "explode"); !errors.Is(err, ErrInvalidDecision) {
				t.Fatalf("invalid decision = %v", err)
			}
			h.waitFor("decision accepted", func() bool { return h.service.Resume(op.ID, tc.decision) == nil })
			h.waitFor("operation settles", func() bool {
				view := h.operation(op.ID)
				return view.Status == tc.status && view.Phase == tc.phase
			})
			view := h.operation(op.ID)
			var web models.PowerOperationGuest
			for _, guest := range view.Guests {
				if guest.GuestID == 101 {
					web = guest
				}
			}
			if web.Status != tc.resultOf {
				t.Fatalf("vm 101 = %+v, want %s", web, tc.resultOf)
			}
			if ran := len(h.commandCalls()) == 1; ran != tc.commandRun {
				t.Fatalf("host command ran = %v, want %v", ran, tc.commandRun)
			}
			if !slices.Contains(h.notificationEvents(), "needs_attention") {
				t.Fatalf("notifications = %v", h.notificationEvents())
			}
		})
	}
}

func TestHostShutdownForcesAtDeadline(t *testing.T) {
	h := newHarness(t)
	h.seed()
	var sawDeadline bool
	h.vms.stopFn = func(ctx context.Context, request powerServiceInterfaces.StopRequest, _ <-chan struct{}) powerServiceInterfaces.StopResult {
		_, sawDeadline = ctx.Deadline()
		<-ctx.Done()
		return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeForced}
	}
	started := time.Now()
	view, err := h.service.HostShutdown(context.Background(), 300*time.Millisecond, "rc.shutdown")
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("host shutdown took %s with a 300ms budget", elapsed)
	}
	if !sawDeadline {
		t.Fatal("the runtime didn't see the budget deadline")
	}
	if view.Action != models.PowerActionHostShutdown || view.Source != models.PowerSourceRCShutdown || view.Phase != models.PowerPhaseWaitingForHost || view.Active == nil {
		t.Fatalf("operation = %+v", view.PowerOperation)
	}
	if len(h.commandCalls()) != 0 {
		t.Fatal("console shutdown ran the host command")
	}
	for _, guest := range view.Guests {
		if guest.Status != models.PowerGuestStatusDone {
			t.Fatalf("guest = %+v", guest)
		}
	}
	if !errors.Is(h.service.AdmitStart(), powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatal("starts were admitted during host shutdown")
	}
}

func TestHostShutdownSkipsNeedsAttention(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.vms.stopFn = func(_ context.Context, request powerServiceInterfaces.StopRequest, _ <-chan struct{}) powerServiceInterfaces.StopResult {
		if request.ID == 101 {
			return powerServiceInterfaces.StopResult{ID: request.ID, Err: errors.New("vm_force_stop_failed")}
		}
		return powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	}
	view, err := h.service.HostShutdown(context.Background(), 5*time.Second, "rc.shutdown")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(h.notificationEvents(), "needs_attention") || view.Status != models.PowerStatusRunning {
		t.Fatalf("budget mode paused: status %s, notifications %v", view.Status, h.notificationEvents())
	}
}

func TestHostShutdownJoinsRebootAndSweeps(t *testing.T) {
	h := newHarness(t)
	h.seed()
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	h.vms.setAlive(104)

	view, err := h.service.HostShutdown(context.Background(), 2*time.Second, "rc.shutdown")
	if err != nil {
		t.Fatal(err)
	}
	if view.ID != op.ID {
		t.Fatalf("joined operation %d, want %d", view.ID, op.ID)
	}
	if running, _ := h.vms.RunningForHost(context.Background()); len(running) != 0 {
		t.Fatalf("still running after the sweep: %v", running)
	}
	last := view.Guests[len(view.Guests)-1]
	if last.GuestID != 104 || last.Status != models.PowerGuestStatusDone {
		t.Fatalf("sweep row = %+v", last)
	}
}

func TestRecover(t *testing.T) {
	for _, tc := range []struct {
		name    string
		phase   string
		bootNow string
		status  string
		event   string
	}{
		{"rebooted", models.PowerPhaseWaitingForHost, "boot-2", models.PowerStatusSuccess, "completed"},
		{"same boot", models.PowerPhaseWaitingForHost, "boot-1", models.PowerStatusInterrupted, "interrupted"},
		{"went down mid-drain", models.PowerPhaseDrainVMs, "boot-2", models.PowerStatusInterrupted, "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			one := uint(1)
			op := models.PowerOperation{UUID: "op", Active: &one, Action: models.PowerActionReboot, Source: models.PowerSourceUser, Status: models.PowerStatusRunning, Phase: tc.phase, BootID: "boot-1", Message: "Stopped 2 guests."}
			if err := h.db.Create(&op).Error; err != nil {
				t.Fatal(err)
			}
			for _, guest := range []models.PowerOperationGuest{
				{OperationID: op.ID, GuestType: "vm", GuestID: 1, Plan: "stop", Status: models.PowerGuestStatusRunning},
				{OperationID: op.ID, GuestType: "vm", GuestID: 2, Plan: "stop", Status: models.PowerGuestStatusPending},
			} {
				if err := h.db.Create(&guest).Error; err != nil {
					t.Fatal(err)
				}
			}
			h.bootID = tc.bootNow
			if err := h.service.Recover(); err != nil {
				t.Fatal(err)
			}
			view := h.operation(op.ID)
			if view.Active != nil || view.Status != tc.status || view.FinishedAt == nil {
				t.Fatalf("recovered = %+v", view.PowerOperation)
			}
			if view.Guests[0].Status != models.PowerGuestStatusFailed || view.Guests[1].Status != models.PowerGuestStatusSkipped {
				t.Fatalf("guests = %+v", view.Guests)
			}
			if events := h.notificationEvents(); !slices.Equal(events, []string{tc.event}) {
				t.Fatalf("notifications = %v", events)
			}
		})
	}
}

func TestStartGuestsUsesStartupOrder(t *testing.T) {
	h := newHarness(t)
	h.seed()
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	if _, err := h.service.StartGuests(context.Background(), op.ID, "alice", nil); !errors.Is(err, ErrStillRunning) {
		t.Fatalf("start guests during the operation = %v", err)
	}

	h.bootID = "boot-2"
	h.service.mu.Lock()
	h.service.active = nil
	h.service.draining.Store(false)
	h.service.mu.Unlock()
	if err := h.service.Recover(); err != nil {
		t.Fatal(err)
	}
	notVM102 := func(guestType string, guestID uint) bool { return guestType != "vm" || guestID != 102 }
	started, err := h.service.StartGuests(context.Background(), op.ID, "alice", notVM102)
	if err != nil {
		t.Fatal(err)
	}
	if len(started) != 5 {
		t.Fatalf("started = %+v", started)
	}
	want := []string{"jail:5:start", "vm:101:start", "vm:103:start", "container:7:start"}
	if !slices.Equal(h.tasks.requested, want) {
		t.Fatalf("start requests = %v, want %v", h.tasks.requested, want)
	}
	for _, guest := range started {
		if guest.GuestID == 102 && guest.Error != "permission_denied" {
			t.Fatalf("vm 102 = %+v, want permission_denied", guest)
		}
	}
}

func TestStartBindsAndFinalizesAudit(t *testing.T) {
	h := newHarness(t)
	telemetry := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	h.service.Telemetry = telemetry
	record := infoModels.AuditRecord{User: "alice", Action: `{"method":"POST","path":"/api/system/power/operations"}`, Status: "started", Started: time.Now(), Version: 2}
	if err := telemetry.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	h.commandErr = errors.New("exit status 1")
	op, err := h.service.Start(db.ContextWithAuditRecordID(context.Background(), record.ID), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitStatus(op.ID, models.PowerStatusFailed)
	h.waitFor("audit finalized", func() bool {
		var current infoModels.AuditRecord
		telemetry.First(&current, record.ID)
		return current.Status == models.PowerStatusFailed && current.AsyncOperationID == "host-power:"+op.UUID
	})
}

func TestDrainStopsGuestsWithoutHostCommand(t *testing.T) {
	h := newHarness(t)
	h.seed()
	op, err := h.service.Drain(context.Background(), "console")
	if err != nil {
		t.Fatal(err)
	}
	view := h.waitStatus(op.ID, models.PowerStatusSuccess)
	if view.Active != nil || view.Phase != models.PowerPhaseCompleted || view.Action != models.PowerActionDrain || view.Source != models.PowerSourceConsole {
		t.Fatalf("drain = %+v", view.PowerOperation)
	}
	if len(h.commandCalls()) != 0 {
		t.Fatalf("drain ran %v", h.commandCalls())
	}
	if running, _ := h.vms.RunningForHost(context.Background()); len(running) != 0 {
		t.Fatalf("still running: %v", running)
	}
	if h.service.AdmitStart() != nil {
		t.Fatal("admission stayed closed after the drain")
	}
}

func TestConsoleInfo(t *testing.T) {
	h := newHarness(t)
	h.service.readFile = func(path string) ([]byte, error) {
		if path != h.service.rcPath {
			t.Fatalf("read %s", path)
		}
		return []byte("stop_precmd=sylve_stopprecmd\n${procname} ${sylve_args} host shutdown-guests --budget 0\n"), nil
	}
	status, err := h.service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Console != (ConsoleInfo{Script: RCScriptCurrent}) {
		t.Fatalf("console = %+v", status.Console)
	}
}

func TestAutomaticShutdownBudget(t *testing.T) {
	h := newHarness(t)
	if got := h.service.automaticShutdownBudget(context.Background()); got != shutdownBudgetGrace*time.Second {
		t.Fatalf("no guests: budget %s", got)
	}
	h.seed()
	h.service.sysctlInt = func(string) (int64, error) { return 300, nil }
	if got := h.service.automaticShutdownBudget(context.Background()); got != (150+shutdownBudgetGrace)*time.Second {
		t.Fatalf("worst case 150 s under a 300 s init timeout: budget %s", got)
	}
	h.service.sysctlInt = func(string) (int64, error) { return 120, nil }
	if got := h.service.automaticShutdownBudget(context.Background()); got != 90*time.Second {
		t.Fatalf("worst case 150 s under a 120 s init timeout: budget %s, want it to end before init gives up", got)
	}
}

func TestEnsureInitShutdownTimeout(t *testing.T) {
	h := newHarness(t)
	h.seed()
	script := []byte("${procname} ${sylve_args} host shutdown-guests --budget 0\n")
	h.service.readFile = func(string) ([]byte, error) { return script, nil }
	current := int64(120)
	h.service.sysctlInt = func(string) (int64, error) { return current, nil }
	var set []int
	h.service.setSysctlInt = func(name string, value int) error {
		if name != "kern.init_shutdown_timeout" {
			t.Fatalf("set %s", name)
		}
		set = append(set, value)
		current = int64(value)
		return nil
	}

	h.service.EnsureInitShutdownTimeout(context.Background())
	if len(set) != 1 || set[0] != 150+initShutdownReserve {
		t.Fatalf("raised to %v, want the 150 s worst case plus %d s", set, initShutdownReserve)
	}
	h.service.EnsureInitShutdownTimeout(context.Background())
	if len(set) != 1 {
		t.Fatalf("raised again although it was high enough: %v", set)
	}

	current = 400
	h.service.EnsureInitShutdownTimeout(context.Background())
	if len(set) != 1 {
		t.Fatalf("lowered an admin's higher value: %v", set)
	}

	current = 120
	h.service.command = func(name string, args ...string) (string, error) {
		if name == "/usr/sbin/sysrc" && args[1] == "sylve_shutdown_timeout" {
			return "300\n", nil
		}
		return "", errors.New("unknown variable")
	}
	h.service.EnsureInitShutdownTimeout(context.Background())
	if len(set) != 2 || set[1] != 300+initShutdownReserve {
		t.Fatalf("with sylve_shutdown_timeout=300: raised to %v", set)
	}

	current = 120
	h.service.readFile = func(string) ([]byte, error) { return []byte("#!/bin/sh\n"), nil }
	h.service.EnsureInitShutdownTimeout(context.Background())
	h.service.readFile = func(string) ([]byte, error) { return script, nil }
	h.service.jailed = func() bool { return true }
	h.service.EnsureInitShutdownTimeout(context.Background())
	if len(set) != 2 {
		t.Fatalf("raised without the rc.d hook or inside a jail: %v", set)
	}
}

func TestHostShutdownWithoutABudgetUsesTheGuestsTimeouts(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.service.sysctlInt = func(string) (int64, error) { return 300, nil }
	started := time.Now()
	view, err := h.service.HostShutdown(context.Background(), 0, "rc.shutdown")
	if err != nil {
		t.Fatal(err)
	}
	if view.Deadline == nil {
		t.Fatal("no deadline recorded")
	}
	if got := view.Deadline.Sub(started); got < 160*time.Second || got > 170*time.Second {
		t.Fatalf("deadline %s after the start, want the 150 s worst case plus %d s", got, shutdownBudgetGrace)
	}
}

func TestHistoryPages(t *testing.T) {
	h := newHarness(t)
	for i := 1; i <= 5; i++ {
		status := models.PowerStatusSuccess
		if i == 2 {
			status = models.PowerStatusFailed
		}
		op := models.PowerOperation{UUID: fmt.Sprint("op-", i), Action: models.PowerActionReboot, Source: models.PowerSourceUser, RequestedBy: fmt.Sprint("user", 6-i), Status: status}
		if err := h.db.Create(&op).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids := func(page HistoryPage) []uint {
		out := []uint{}
		for _, op := range page.Data {
			out = append(out, op.ID)
		}
		return out
	}

	first, err := h.service.History(context.Background(), 1, 2, "", "")
	if err != nil || first.LastPage != 3 || !slices.Equal(ids(first), []uint{5, 4}) {
		t.Fatalf("first page = %+v (%v)", ids(first), err)
	}
	last, _ := h.service.History(context.Background(), 3, 2, "id", "desc")
	if !slices.Equal(ids(last), []uint{1}) {
		t.Fatalf("last page = %v", ids(last))
	}
	byUser, _ := h.service.History(context.Background(), 1, 5, "requestedBy", "asc")
	if !slices.Equal(ids(byUser), []uint{5, 4, 3, 2, 1}) {
		t.Fatalf("by requester = %v", ids(byUser))
	}
	byStatus, _ := h.service.History(context.Background(), 1, 1, "status", "asc")
	if !slices.Equal(ids(byStatus), []uint{2}) {
		t.Fatalf("by status = %v", ids(byStatus))
	}
	injected, err := h.service.History(context.Background(), 0, 0, "id; DROP TABLE power_operations", "sideways")
	if err != nil || injected.LastPage != 5 || !slices.Equal(ids(injected), []uint{5}) {
		t.Fatalf("bad sort input = %v (%v)", ids(injected), err)
	}
	empty := newHarness(t)
	if page, err := empty.service.History(context.Background(), 1, 10, "", ""); err != nil || page.LastPage != 1 || page.Data == nil {
		t.Fatalf("empty history = %+v (%v)", page, err)
	}
}

func TestAdmitLifecycle(t *testing.T) {
	h := newHarness(t)
	if err := h.service.AdmitLifecycle("start", taskModels.LifecycleTaskSourceUser); err != nil {
		t.Fatalf("idle admission = %v", err)
	}
	h.service.draining.Store(true)
	for action, allowed := range map[string]bool{"start": false, "migrate": false, "create": false, "stop": true, "shutdown": true, "kill": true} {
		err := h.service.AdmitLifecycle(action, taskModels.LifecycleTaskSourceUser)
		if allowed != (err == nil) {
			t.Fatalf("%s while draining = %v", action, err)
		}
	}
	if err := h.service.AdmitLifecycle("start", taskModels.LifecycleTaskSourcePower); err != nil {
		t.Fatalf("power-sourced task refused: %v", err)
	}
}

func TestJailedSylveCannotPowerOff(t *testing.T) {
	h := newHarness(t)
	h.service.jailed = func() bool { return true }
	if _, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("start = %v", err)
	}
	preflight, err := h.service.PreflightWith(context.Background(), PreflightRequest{Action: models.PowerActionReboot})
	if err != nil || preflight.Supported || len(preflight.Blockers) != 1 {
		t.Fatalf("preflight = %+v, %v", preflight, err)
	}
	status, err := h.service.Status(context.Background())
	if err != nil || status.Supported || status.Reason != "sylve_jailed" {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

func TestOnlyOneOperationAtATime(t *testing.T) {
	h := newHarness(t)
	op, err := h.service.Start(context.Background(), models.PowerActionReboot, models.PowerSourceUser, "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.waitPhase(op.ID, models.PowerPhaseWaitingForHost)
	_, err = h.service.Start(context.Background(), models.PowerActionPoweroff, models.PowerSourceUser, "bob")
	var blocked *BlockedError
	if !errors.As(err, &blocked) || blocked.Blockers[0].Kind != BlockerPowerOperationActive {
		t.Fatalf("second start = %v", err)
	}
}

func TestStaleActiveRowIsRecovered(t *testing.T) {
	h := newHarness(t)
	h.seed()
	one := uint(1)
	stale := models.PowerOperation{UUID: "stale", Active: &one, Action: models.PowerActionReboot, Status: models.PowerStatusRunning,
		Phase: models.PowerPhaseDrainVMs, BootID: "boot-1"}
	if err := h.db.Create(&stale).Error; err != nil {
		t.Fatal(err)
	}
	status, err := h.service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Active != nil {
		t.Fatalf("a stale operation is still reported active: %+v", status.Active.PowerOperation)
	}
	if h.operation(stale.ID).Status != models.PowerStatusInterrupted {
		t.Fatalf("stale operation = %s", h.operation(stale.ID).Status)
	}

	if err := h.db.Model(&models.PowerOperation{}).Where("id = ?", stale.ID).Updates(map[string]any{"active": 1, "status": models.PowerStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	op, err := h.service.HostShutdown(context.Background(), time.Second, "rc_shutdown")
	if err != nil {
		t.Fatalf("a stale row blocked the shell shutdown: %v", err)
	}
	if op.ID == stale.ID || op.Action != models.PowerActionHostShutdown {
		t.Fatalf("shell shutdown = %+v", op.PowerOperation)
	}
}

func TestCancelIsRefusedForShellShutdownsAndAfterTheHostCommand(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	if newActiveOperation(models.PowerOperation{Deadline: &deadline}).cancelBeforeHostCommand() {
		t.Fatal("a shell shutdown was cancelled")
	}
	a := newActiveOperation(models.PowerOperation{})
	a.setPhase(models.PowerPhaseHostCommand)
	if a.cancelBeforeHostCommand() || a.isCancelled() {
		t.Fatal("cancel was accepted after the host command")
	}
	a.setPhase(models.PowerPhaseDrainVMs)
	if !a.cancelBeforeHostCommand() || !a.isCancelled() {
		t.Fatal("cancel during the drain was refused")
	}
}

func stopRecord(t *testing.T, h *harness, op models.PowerOperation, guest models.PowerOperationGuest) {
	t.Helper()
	if err := h.db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	guest.OperationID = op.ID
	if err := h.db.Create(&guest).Error; err != nil {
		t.Fatal(err)
	}
}

func TestHoldsGuestsStoppedByAnOperationThatDidntReboot(t *testing.T) {
	h := newHarness(t)
	h.seed()
	stoppedAt := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	before := stoppedAt.Add(-time.Hour)
	if err := h.db.Model(&vmModels.VM{}).Where("rid IN ?", []uint{101, 102, 103}).Update("started_at", before).Error; err != nil {
		t.Fatal(err)
	}
	stopped := models.PowerOperationGuest{GuestType: taskModels.GuestTypeVM, Plan: models.PowerGuestPlanStop,
		Status: models.PowerGuestStatusDone, Result: powerServiceInterfaces.StopOutcomeStopped, FinishedAt: &stoppedAt}

	cancelled := stopped
	cancelled.GuestID = 101
	stopRecord(t, h, models.PowerOperation{UUID: "a", Action: models.PowerActionReboot, Status: models.PowerStatusCancelled, BootID: "boot-1"}, cancelled)
	rebooted := stopped
	rebooted.GuestID = 102
	stopRecord(t, h, models.PowerOperation{UUID: "b", Action: models.PowerActionReboot, Status: models.PowerStatusSuccess, BootID: "boot-0"}, rebooted)
	drained := stopped
	drained.GuestID, drained.Result = 103, powerServiceInterfaces.StopOutcomeForced
	stopRecord(t, h, models.PowerOperation{UUID: "c", Action: models.PowerActionDrain, Status: models.PowerStatusSuccess, BootID: "boot-1"}, drained)

	if !h.service.HoldsStopped(taskModels.GuestTypeVM, 101) {
		t.Fatal("a guest stopped by a cancelled reboot was released")
	}
	if h.service.HoldsStopped(taskModels.GuestTypeVM, 102) {
		t.Fatal("a guest stopped before a real reboot was held")
	}
	if !h.service.HoldsStopped(taskModels.GuestTypeVM, 103) {
		t.Fatal("a guest stopped by a drain was released")
	}
	if err := h.db.Model(&vmModels.VM{}).Where("rid = ?", 101).Update("started_at", stoppedAt.Add(time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if h.service.HoldsStopped(taskModels.GuestTypeVM, 101) {
		t.Fatal("a guest started again after the stop is still held")
	}
}

func TestStartGuestsOnlyStartsGuestsTheOperationStopped(t *testing.T) {
	h := newHarness(t)
	h.seed()
	op := models.PowerOperation{UUID: "done", Action: models.PowerActionReboot, Status: models.PowerStatusCancelled, BootID: "boot-1"}
	if err := h.db.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	for _, guest := range []models.PowerOperationGuest{
		{GuestID: 101, Status: models.PowerGuestStatusDone, Result: powerServiceInterfaces.StopOutcomeStopped},
		{GuestID: 102, Status: models.PowerGuestStatusDone, Result: powerServiceInterfaces.StopOutcomeAlreadyStopped},
		{GuestID: 103, Status: models.PowerGuestStatusFailed},
	} {
		guest.OperationID, guest.GuestType, guest.Plan, guest.WasRunning = op.ID, taskModels.GuestTypeVM, models.PowerGuestPlanStop, true
		if err := h.db.Create(&guest).Error; err != nil {
			t.Fatal(err)
		}
	}
	started, err := h.service.StartGuests(context.Background(), op.ID, "alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 || started[0].GuestID != 101 {
		t.Fatalf("started = %+v", started)
	}
}

func TestAutomaticShutdownBudgetDoesntWaitForAStuckInventory(t *testing.T) {
	h := newHarness(t)
	h.service.budgetProbe = 50 * time.Millisecond
	h.service.sysctlInt = func(string) (int64, error) { return 300, nil }
	release := make(chan struct{})
	defer close(release)
	h.service.runtimes[taskModels.GuestTypeVM] = stuckRuntime{release: release}
	started := time.Now()
	budget := h.service.automaticShutdownBudget(context.Background())
	if budget != 270*time.Second {
		t.Fatalf("budget = %s, want the ceiling", budget)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("budget probe took %s", elapsed)
	}
}

func TestEstimateCountsStackMembersOneAfterAnother(t *testing.T) {
	guests := []PlannedGuest{
		{Step: 1, TimeoutSec: 20, stack: "app"},
		{Step: 1, TimeoutSec: 30, stack: "app"},
		{Step: 1, TimeoutSec: 40},
		{Step: 2, TimeoutSec: 60},
		{Step: 2, TimeoutSec: 10, stack: "db"},
	}
	if got := estimateSeconds(guests); got != 110 {
		t.Fatalf("estimate = %d, want 110 (the stack's 50 s, then 60 s)", got)
	}
}

type stuckRuntime struct {
	release chan struct{}
}

func (r stuckRuntime) RunningForHost(ctx context.Context) ([]uint, error) {
	<-r.release
	return nil, nil
}

func (r stuckRuntime) StopForHost(context.Context, []powerServiceInterfaces.StopRequest, <-chan struct{}) []powerServiceInterfaces.StopResult {
	return nil
}
