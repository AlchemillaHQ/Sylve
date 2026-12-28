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
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/alchemillahq/sylve/pkg/utils/sysctl"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrInvalidAction     = errors.New("invalid_power_action")
	ErrInvalidDecision   = errors.New("invalid_power_decision")
	ErrUnsupported       = errors.New("power_unsupported_jailed")
	ErrInProgress        = errors.New("power_operation_in_progress")
	ErrNotActive         = errors.New("power_operation_not_active")
	ErrNotCancellable    = errors.New("power_operation_not_cancellable")
	ErrNoDecisionPending = errors.New("power_operation_no_decision_pending")
	ErrStillRunning      = errors.New("power_operation_still_running")
	ErrNotDraining       = errors.New("power_operation_not_draining")

	errCancelled = errors.New("power_operation_cancelled")
	errAborted   = errors.New("power_operation_aborted")
)

type BlockedError struct {
	Blockers []Blocker
}

func (e *BlockedError) Error() string { return "power_operation_blocked" }

const (
	DecisionRetry = "retry"
	DecisionSkip  = "skip"
	DecisionAbort = "abort"

	inventoryTimeout = time.Minute
	joinGrace        = 5 * time.Second
)

type TaskRecorder interface {
	WithTaskCreationLocked(fn func() error) error
	BeginExternalTask(ctx context.Context, guestType string, guestID uint, action, source, requestedBy string) (uint, error)
	FinishExternalTask(taskID uint, message string, err error) error
	RequestAction(ctx context.Context, guestType string, guestID uint, action, source, requestedBy string) (*taskModels.GuestLifecycleTask, string, error)
	RequestActionWithPayload(ctx context.Context, guestType string, guestID uint, action, source, requestedBy, payload string) (*taskModels.GuestLifecycleTask, string, error)
}

type MaintenanceCluster interface {
	EnterMaintenance(ctx context.Context, entry clusterModels.NodeMaintenance) error
	UpdateMaintenance(ctx context.Context, update clusterModels.NodeMaintenanceStateUpdate) error
	ExitMaintenance(ctx context.Context, nodeID string) error
	NodeAnswers(ctx context.Context, nodeID string) bool
	Clustered() bool
	LocalNodeIsLeader() bool
	LeaderKnown() bool
	TransferLeadershipAway(ctx context.Context) error
	Nodes() ([]clusterModels.ClusterNode, error)
}

type Deps struct {
	VMs             powerServiceInterfaces.GuestRuntime
	Jails           powerServiceInterfaces.GuestRuntime
	Containers      powerServiceInterfaces.GuestRuntime
	Tasks           TaskRecorder
	Jailed          func() bool
	Telemetry       *gorm.DB
	Cluster         MaintenanceCluster
	Replication     MaintenanceReplication
	Freezer         ReplicationFreezer
	Migration       MaintenanceMigration
	ResumeAutostart func(context.Context) error
}

type Operation struct {
	models.PowerOperation
	Guests   []models.PowerOperationGuest `json:"guests"`
	MoveBack []MoveBackGuest              `json:"moveBack,omitempty"`
}

type Status struct {
	Supported   bool                           `json:"supported"`
	Clustered   bool                           `json:"clustered"`
	Reason      string                         `json:"reason,omitempty"`
	Active      *Operation                     `json:"activeOperation"`
	Console     ConsoleInfo                    `json:"console"`
	Maintenance *clusterModels.NodeMaintenance `json:"maintenance"`
}

type StartedGuest struct {
	GuestType string `json:"guestType"`
	GuestID   uint   `json:"guestId"`
	Name      string `json:"name"`
	TaskID    uint   `json:"taskId,omitempty"`
	Error     string `json:"error,omitempty"`
}

type Service struct {
	DB        *gorm.DB
	Telemetry *gorm.DB

	runtimes        map[string]powerServiceInterfaces.GuestRuntime
	tasks           TaskRecorder
	cluster         MaintenanceCluster
	replication     MaintenanceReplication
	freeze          ReplicationFreezer
	migration       MaintenanceMigration
	pollInterval    time.Duration
	proposalRetry   time.Duration
	cancelGrace     time.Duration
	budgetProbe     time.Duration
	autoExit        autoExitState
	resumeAutostart func(context.Context) error
	jailed          func() bool
	bootID          func() (string, error)
	nodeID          func() (string, error)
	hostname        func() (string, error)
	command         func(string, ...string) (string, error)
	notify          func(context.Context, notifier.EventInput)
	now             func() time.Time
	readFile        func(string) ([]byte, error)
	sysctlInt       func(string) (int64, error)
	setSysctlInt    func(string, int) error
	pkgOwner        func(context.Context, string) (string, error)
	rcPath          string
	backupDir       string

	rcMu         sync.Mutex
	consoleMu    sync.Mutex
	consoleCache ConsoleInfo
	consoleAt    time.Time

	maintenanceMu sync.Mutex
	mu            sync.Mutex
	active        *activeOperation
	draining      atomic.Bool
	shuttingDown  atomic.Bool
}

func NewService(database *gorm.DB, deps Deps) *Service {
	s := &Service{
		DB:              database,
		Telemetry:       deps.Telemetry,
		runtimes:        map[string]powerServiceInterfaces.GuestRuntime{},
		tasks:           deps.Tasks,
		cluster:         deps.Cluster,
		replication:     deps.Replication,
		freeze:          deps.Freezer,
		migration:       deps.Migration,
		pollInterval:    2 * time.Second,
		proposalRetry:   2 * time.Second,
		cancelGrace:     2 * time.Minute,
		budgetProbe:     10 * time.Second,
		resumeAutostart: deps.ResumeAutostart,
		jailed:          deps.Jailed,
		bootID:          utils.HostBootID,
		nodeID:          utils.GetSystemUUID,
		hostname:        os.Hostname,
		command:         utils.RunCommand,
		notify:          emitNotification,
		now:             func() time.Time { return time.Now().UTC() },
		readFile:        os.ReadFile,
		sysctlInt:       sysctl.GetInt64,
		setSysctlInt:    func(name string, value int) error { return sysctl.SetInt32(name, int32(value)) },
		pkgOwner:        packageOwner,
		rcPath:          RCScriptPath,
		backupDir:       RCBackupDir,
	}
	for guestType, runtime := range map[string]powerServiceInterfaces.GuestRuntime{
		taskModels.GuestTypeVM:        deps.VMs,
		taskModels.GuestTypeJail:      deps.Jails,
		taskModels.GuestTypeContainer: deps.Containers,
	} {
		if runtime != nil {
			s.runtimes[guestType] = runtime
		}
	}
	return s
}

func emitNotification(ctx context.Context, input notifier.EventInput) {
	if _, err := notifier.Emit(ctx, input); err != nil {
		logger.L.Warn().Err(err).Str("kind", input.Kind).Msg("host_power_notification_failed")
	}
}

func auditOperationID(op models.PowerOperation) string {
	return "host-power:" + op.UUID
}

func (s *Service) isJailed() bool {
	return s.jailed != nil && s.jailed()
}

func (s *Service) AdmitStart() error {
	if s.draining.Load() || s.shuttingDown.Load() {
		return powerServiceInterfaces.ErrHostPowerOperationActive
	}
	return nil
}

func (s *Service) AdmitLifecycle(action, source string) error {
	if source == taskModels.LifecycleTaskSourcePower {
		return nil
	}
	switch action {
	case "stop", "shutdown", "kill":
		return nil
	}
	if err := s.AdmitStart(); err != nil {
		return err
	}
	switch action {
	case "start", "restart", "reboot", "create", "create-stack":
		entry, err := s.Maintenance()
		if err != nil {
			return err
		}
		if entry != nil {
			return powerServiceInterfaces.ErrNodeInMaintenance
		}
	}
	return nil
}

func (s *Service) Maintenance() (*clusterModels.NodeMaintenance, error) {
	if s.nodeID == nil {
		return nil, nil
	}
	nodeID, err := s.nodeID()
	if err != nil || nodeID == "" {
		return nil, nil
	}
	return clusterModels.NodeMaintenanceFor(s.DB, nodeID)
}

func (s *Service) exclusive(fn func() error) error {
	if s.tasks == nil {
		return fn()
	}
	return s.tasks.WithTaskCreationLocked(fn)
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	status := Status{Supported: !s.isJailed()}
	if !status.Supported {
		status.Reason = "sylve_jailed"
	}
	s.mu.Lock()
	s.recoverStaleLocked()
	s.mu.Unlock()
	var op models.PowerOperation
	result := s.DB.WithContext(ctx).Where("active IS NOT NULL").Limit(1).Find(&op)
	if result.Error != nil {
		return status, result.Error
	}
	if result.RowsAffected > 0 {
		view, err := s.Get(ctx, op.ID)
		if err != nil {
			return status, err
		}
		status.Active = &view
	}
	status.Clustered = s.clustered()
	status.Console = s.consoleInfo(ctx)
	maintenance, err := s.Maintenance()
	if err != nil {
		return status, err
	}
	status.Maintenance = maintenance
	return status, nil
}

func (s *Service) Get(ctx context.Context, id uint) (Operation, error) {
	view := Operation{Guests: []models.PowerOperationGuest{}}
	if err := s.DB.WithContext(ctx).First(&view.PowerOperation, id).Error; err != nil {
		return view, err
	}
	err := s.DB.WithContext(ctx).Where("operation_id = ?", id).Order("step ASC, id ASC").Find(&view.Guests).Error
	if err == nil && view.Maintenance && view.Active == nil {
		view.MoveBack = s.moveBack(ctx, view.Guests)
	}
	return view, err
}

type HistoryPage struct {
	LastPage int                     `json:"last_page"`
	Data     []models.PowerOperation `json:"data"`
}

var historyColumns = map[string]string{
	"id":          "id",
	"action":      "action",
	"status":      "status",
	"requestedBy": "requested_by",
	"createdAt":   "created_at",
	"startedAt":   "started_at",
	"finishedAt":  "finished_at",
}

func (s *Service) History(ctx context.Context, page, size int, sortField, sortDir string) (HistoryPage, error) {
	page, size = max(page, 1), min(max(size, 1), 500)
	column, ok := historyColumns[sortField]
	if !ok {
		column = "id"
	}
	direction := "DESC"
	if sortDir == "asc" {
		direction = "ASC"
	}
	var total int64
	if err := s.DB.WithContext(ctx).Model(&models.PowerOperation{}).Count(&total).Error; err != nil {
		return HistoryPage{}, err
	}
	history := HistoryPage{LastPage: max(1, int((total+int64(size)-1)/int64(size))), Data: []models.PowerOperation{}}
	err := s.DB.WithContext(ctx).Order(column + " " + direction).Order("id " + direction).
		Offset((page - 1) * size).Limit(size).Find(&history.Data).Error
	return history, err
}

func (s *Service) Start(ctx context.Context, action, source, requestedBy string) (Operation, error) {
	return s.StartWith(ctx, StartRequest{Action: action, Source: source, RequestedBy: requestedBy})
}

func (s *Service) StartWith(ctx context.Context, req StartRequest) (Operation, error) {
	if s.isJailed() {
		return Operation{}, ErrUnsupported
	}
	placements, err := s.validateStart(&req)
	if err != nil {
		return Operation{}, err
	}
	if len(placements) > 0 {
		if _, err := s.buildMaintenancePlan(ctx, placements, false); err != nil {
			return Operation{}, err
		}
	}
	return s.start(ctx, models.PowerOperation{
		Action:        req.Action,
		Source:        req.Source,
		RequestedBy:   req.RequestedBy,
		Maintenance:   req.Maintenance,
		ExitAfterBoot: req.Maintenance && req.ExitAfterBoot,
		Reason:        req.Reason,
	}, placements)
}

func (s *Service) Drain(ctx context.Context, requestedBy string) (Operation, error) {
	if s.isJailed() {
		return Operation{}, ErrUnsupported
	}
	return s.start(ctx, models.PowerOperation{Action: models.PowerActionDrain, Source: models.PowerSourceConsole, RequestedBy: requestedBy}, nil)
}

func (s *Service) start(ctx context.Context, template models.PowerOperation, placements map[string]GuestPlacement) (Operation, error) {
	if template.Maintenance {
		s.maintenanceMu.Lock()
		defer s.maintenanceMu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recoverStaleLocked()

	var op models.PowerOperation
	err := s.exclusive(func() error {
		blockers, err := s.blockers(ctx)
		if err != nil {
			return err
		}
		if template.Maintenance {
			blockers = append(blockers, s.maintenanceBlockers(template.Action)...)
		}
		if len(blockers) > 0 {
			return &BlockedError{Blockers: blockers}
		}
		op, err = s.createOperation(ctx, template)
		if err != nil {
			return err
		}
		if !op.Maintenance {
			s.draining.Store(true)
		}
		return nil
	})
	if err != nil {
		return Operation{}, err
	}
	if _, err := db.PrepareAsyncAuditRecord(s.Telemetry, ctx, "host_power", op.ID, auditOperationID(op)); err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_audit_prepare_failed")
	}
	a := s.activate(op)
	a.placements = placements
	go s.execute(a, op)
	return Operation{PowerOperation: op, Guests: []models.PowerOperationGuest{}}, nil
}

func (s *Service) finalizeAudit(op models.PowerOperation, status, failure string) {
	if err := db.FinalizeAsyncAuditOperation(s.Telemetry, db.AsyncAuditRef{OperationID: auditOperationID(op)}, status, failure, nil); err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_audit_finalize_failed")
	}
}

func (s *Service) HostShutdown(ctx context.Context, budget time.Duration, requestedBy string) (Operation, error) {
	if budget <= 0 {
		budget = s.automaticShutdownBudget(ctx)
	}
	s.shuttingDown.Store(true)
	deadline := s.now().Add(budget)

	s.mu.Lock()
	a := s.active
	if a == nil {
		s.recoverStaleLocked()
		op, err := s.createOperation(ctx, models.PowerOperation{
			Action: models.PowerActionHostShutdown, Source: models.PowerSourceRCShutdown, RequestedBy: requestedBy, Deadline: &deadline,
		})
		if err != nil {
			s.mu.Unlock()
			return Operation{}, err
		}
		s.draining.Store(true)
		a = s.activate(op)
		go s.execute(a, op)
	} else {
		a.setDeadline(deadline)
		if err := s.DB.Model(&models.PowerOperation{}).Where("id = ?", a.id).Update("deadline", deadline).Error; err != nil {
			logger.L.Warn().Err(err).Uint("operation_id", a.id).Msg("host_power_deadline_record_failed")
		}
	}
	s.mu.Unlock()

	timer := time.NewTimer(time.Until(deadline) + joinGrace)
	defer timer.Stop()
	finished := false
	select {
	case <-a.done:
		finished = true
	case <-timer.C:
	case <-ctx.Done():
	}
	switch {
	case s.now().Before(deadline):
		s.sweep(a, deadline)
	case !finished && ctx.Err() == nil:
		a.forceStop()
		s.sweep(a, s.now().Add(joinGrace))
	}
	return s.Get(context.Background(), a.id)
}

func (s *Service) recoverStaleLocked() {
	if s.active != nil {
		return
	}
	if err := s.Recover(); err != nil {
		logger.L.Warn().Err(err).Msg("host_power_stale_operation_recovery_failed")
	}
}

func (s *Service) Cancel(id uint) error {
	a := s.current(id)
	if a == nil {
		return ErrNotActive
	}
	if !a.cancelBeforeHostCommand() {
		return ErrNotCancellable
	}
	return nil
}

func (s *Service) ForceStop(id uint) error {
	a := s.current(id)
	if a == nil {
		return ErrNotActive
	}
	switch a.getPhase() {
	case models.PowerPhaseDrainContainers, models.PowerPhaseDrainVMs, models.PowerPhaseDrainJails:
	default:
		return ErrNotDraining
	}
	a.forceStop()
	return nil
}

func (s *Service) Resume(id uint, decision string) error {
	switch decision {
	case DecisionRetry, DecisionSkip, DecisionAbort:
	default:
		return ErrInvalidDecision
	}
	a := s.current(id)
	if a == nil {
		return ErrNotActive
	}
	if !a.decide(decision) {
		return ErrNoDecisionPending
	}
	return nil
}

func (s *Service) StartGuests(ctx context.Context, id uint, requestedBy string, allowed func(guestType string, guestID uint) bool) ([]StartedGuest, error) {
	view, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if view.Active != nil {
		return nil, ErrStillRunning
	}
	if s.tasks == nil {
		return nil, errors.New("lifecycle_service_unavailable")
	}
	guests := view.Guests
	sort.SliceStable(guests, func(i, j int) bool {
		if guests[i].Step != guests[j].Step {
			return guests[i].Step > guests[j].Step
		}
		return guests[i].GuestID < guests[j].GuestID
	})
	started := []StartedGuest{}
	seen := map[string]bool{}
	for _, guest := range guests {
		key := guestKey(guest.GuestType, guest.GuestID)
		if !guest.WasRunning || guest.Plan != models.PowerGuestPlanStop || seen[key] || !stoppedByOperation(guest) {
			continue
		}
		seen[key] = true
		entry := StartedGuest{GuestType: guest.GuestType, GuestID: guest.GuestID, Name: guest.Name}
		if allowed != nil && !allowed(guest.GuestType, guest.GuestID) {
			entry.Error = "permission_denied"
			started = append(started, entry)
			continue
		}
		task, _, err := s.tasks.RequestAction(ctx, guest.GuestType, guest.GuestID, "start", taskModels.LifecycleTaskSourceUser, requestedBy)
		if err != nil {
			entry.Error = err.Error()
		} else if task != nil {
			entry.TaskID = task.ID
		}
		started = append(started, entry)
	}
	return started, nil
}

func (s *Service) current(id uint) *activeOperation {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.id != id {
		return nil
	}
	return s.active
}

func (s *Service) activate(op models.PowerOperation) *activeOperation {
	a := newActiveOperation(op)
	s.active = a
	return a
}

func (s *Service) createOperation(ctx context.Context, op models.PowerOperation) (models.PowerOperation, error) {
	one := uint(1)
	now := s.now()
	bootID, err := s.bootID()
	if err != nil {
		logger.L.Warn().Err(err).Msg("host_power_boot_id_unavailable")
	}
	op.UUID, op.Active, op.BootID = uuid.NewString(), &one, bootID
	op.Status, op.Phase = models.PowerStatusRunning, models.PowerPhasePlanning
	op.StartedAt, op.CreatedAt, op.UpdatedAt = &now, now, now
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&models.PowerOperation{}).Where("active IS NOT NULL").Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrInProgress
		}
		return tx.Create(&op).Error
	})
	return op, err
}

type activeOperation struct {
	id          uint
	action      string
	uuid        string
	requestedBy string
	ctx         context.Context
	stop        context.CancelFunc
	force       chan struct{}
	cancelled   chan struct{}
	decisions   chan string
	done        chan struct{}
	forceOnce   sync.Once
	cancelOnce  sync.Once

	mu       sync.Mutex
	deadline *time.Time
	timer    *time.Timer
	phase    string
	awaiting bool
	frozen   bool

	placements  map[string]GuestPlacement
	maintenance bool
}

func newActiveOperation(op models.PowerOperation) *activeOperation {
	ctx, stop := context.WithCancel(context.Background())
	a := &activeOperation{
		id:          op.ID,
		action:      op.Action,
		uuid:        op.UUID,
		requestedBy: op.RequestedBy,
		ctx:         ctx,
		stop:        stop,
		force:       make(chan struct{}),
		cancelled:   make(chan struct{}),
		decisions:   make(chan string, 1),
		done:        make(chan struct{}),
		phase:       op.Phase,
		maintenance: op.Maintenance,
	}
	if op.Deadline != nil {
		a.setDeadline(*op.Deadline)
	}
	return a
}

func (a *activeOperation) requester() string {
	if a.requestedBy == "" {
		return "power"
	}
	return a.requestedBy
}

func (a *activeOperation) forceStop() {
	a.forceOnce.Do(func() { close(a.force) })
}

func (a *activeOperation) cancel() {
	a.cancelOnce.Do(func() { close(a.cancelled) })
}

func (a *activeOperation) cancelBeforeHostCommand() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.deadline != nil {
		return false
	}
	switch a.phase {
	case models.PowerPhaseHostCommand, models.PowerPhaseWaitingForHost:
		return false
	}
	a.cancel()
	return true
}

func (a *activeOperation) isCancelled() bool {
	select {
	case <-a.cancelled:
		return true
	default:
		return false
	}
}

func (a *activeOperation) setDeadline(deadline time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.deadline != nil && !deadline.Before(*a.deadline) {
		return
	}
	a.deadline = &deadline
	if a.timer != nil {
		a.timer.Stop()
	}
	a.timer = time.AfterFunc(time.Until(deadline), a.stop)
	if a.awaiting {
		select {
		case a.decisions <- DecisionSkip:
		default:
		}
	}
}

func (a *activeOperation) budget() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.deadline != nil
}

func (a *activeOperation) stepContext() (context.Context, context.CancelFunc) {
	a.mu.Lock()
	deadline := a.deadline
	a.mu.Unlock()
	if deadline == nil {
		return context.WithCancel(a.ctx)
	}
	return context.WithDeadline(a.ctx, *deadline)
}

func (a *activeOperation) setPhase(phase string) {
	a.mu.Lock()
	a.phase = phase
	a.mu.Unlock()
}

func (a *activeOperation) getPhase() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.phase
}

func (a *activeOperation) setFrozen(frozen bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.frozen = frozen
}

func (a *activeOperation) isFrozen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.frozen
}

func (a *activeOperation) setAwaiting(awaiting bool) {
	a.mu.Lock()
	a.awaiting = awaiting
	if awaiting {
		select {
		case <-a.decisions:
		default:
		}
		if a.deadline != nil {
			select {
			case a.decisions <- DecisionSkip:
			default:
			}
		}
	}
	a.mu.Unlock()
}

func (a *activeOperation) decide(decision string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.awaiting {
		return false
	}
	select {
	case a.decisions <- decision:
		return true
	default:
		return false
	}
}

func (a *activeOperation) release() {
	a.mu.Lock()
	if a.timer != nil {
		a.timer.Stop()
	}
	a.mu.Unlock()
	a.stop()
}
