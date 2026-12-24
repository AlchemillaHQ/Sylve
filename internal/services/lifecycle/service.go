// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/container"
	"github.com/alchemillahq/sylve/internal/services/jail"
	"github.com/alchemillahq/sylve/internal/services/libvirt"
	"gorm.io/gorm"
)

const (
	guestLifecycleExecQueueName = "guest-lifecycle-exec"
	guestPackageExecQueueName   = "guest-packages-exec"
	guestAutostartQueueName     = "guest-autostart-sequence"

	lifecycleTaskInterruptedByRestartMessage = "interrupted_by_server_restart"
	lifecycleTaskInterruptedByRestartError   = "lifecycle task interrupted by server restart; retry the action"
)

const (
	RequestOutcomeQueued            = "queued"
	RequestOutcomeForceStopOverride = "force_stop_requested"
)

var (
	ErrTaskInProgress  = errors.New("lifecycle_task_in_progress")
	ErrInvalidGuest    = errors.New("invalid_guest_type")
	ErrInvalidAction   = errors.New("invalid_action")
	ErrMigrationActive = errors.New("migration_in_progress")
)

var errGuestAlreadyRunning = errors.New("guest_already_running")

type taskNotStartedError struct{ cause error }

func (e *taskNotStartedError) Error() string { return e.cause.Error() }
func (e *taskNotStartedError) Unwrap() error { return e.cause }

type lifecycleRetryPending interface {
	LifecycleRetryPending() bool
}

type lifecycleResultAlreadyPersisted interface {
	LifecycleResultAlreadyPersisted() bool
}

type guestLifecycleExecPayload struct {
	TaskID uint `json:"taskId"`
}

type MigrationExecutor func(ctx context.Context, taskID uint) error

type mutationAdmission interface {
	EnterMutation(context.Context) (context.Context, func(), error)
}

type Service struct {
	DB          *gorm.DB
	TelemetryDB *gorm.DB
	Libvirt     *libvirt.Service
	Jail        *jail.Service
	Container   *container.Service

	createMu sync.Mutex

	vmActionFn          func(rid uint, action string) error
	vmActionContextFn   func(context.Context, uint, string) error
	vmStateFn           func(rid uint) (int, error)
	jailActionFn        func(ctid int, action string) error
	jailActionContextFn func(context.Context, int, string) error
	jailActiveFn        func(ctid uint) (bool, error)
	startupGuestReadyFn func(guestType string, guestID uint) (bool, error)

	jailTemplateConvertFn func(ctx context.Context, ctid uint, req jail.ConvertToTemplateRequest) error
	jailTemplateCreateFn  func(ctx context.Context, templateID uint, req jail.CreateFromTemplateRequest) error
	jailCreatePrepareFn   func(context.Context, uint, jailServiceInterfaces.CreateJailRequest) error
	jailCreateFn          func(context.Context, uint) error
	jailCreateCancelFn    func(context.Context, uint, error) error
	packageExecuteFn      func(context.Context, uint) error
	packagePrepareFn      func(context.Context, uint, uint, string, string) error
	packageCancelFn       func(context.Context, uint, error) error

	vmTemplateConvertFn func(ctx context.Context, rid uint, req libvirtServiceInterfaces.ConvertToTemplateRequest) error
	vmTemplateCreateFn  func(ctx context.Context, templateID uint, req libvirtServiceInterfaces.CreateFromTemplateRequest) error

	migrateFn    MigrationExecutor
	mutationGate mutationAdmission
	powerAdmitFn func(action, source string) error

	autostartDeferred atomic.Bool
}

func (s *Service) SetMigrationExecutor(fn MigrationExecutor) {
	s.migrateFn = fn
}

func (s *Service) SetPowerAdmission(fn func(action, source string) error) {
	s.powerAdmitFn = fn
}

func (s *Service) admitPower(action, source string) error {
	if s.powerAdmitFn == nil {
		return nil
	}
	return s.powerAdmitFn(action, source)
}

func (s *Service) WithTaskCreationLocked(fn func() error) error {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	return fn()
}

func (s *Service) BeginExternalTask(ctx context.Context, guestType string, guestID uint, action, source, requestedBy string) (uint, error) {
	guestType = normalizeGuestType(guestType)
	action = normalizeAction(action)
	if guestID == 0 {
		return 0, fmt.Errorf("invalid_guest_id")
	}
	if err := validateAction(guestType, action); err != nil {
		return 0, err
	}
	s.createMu.Lock()
	defer s.createMu.Unlock()
	active, err := s.getConflictingActiveTask(ctx, guestType, guestID, action)
	if err != nil || active != nil {
		return 0, err
	}
	now := time.Now().UTC()
	task := taskModels.GuestLifecycleTask{
		GuestType:   guestType,
		GuestID:     guestID,
		Action:      action,
		Source:      normalizeSource(source),
		Status:      taskModels.LifecycleTaskStatusRunning,
		RequestedBy: strings.TrimSpace(requestedBy),
		Message:     "running",
		StartedAt:   &now,
	}
	if err := s.DB.WithContext(ctx).Create(&task).Error; err != nil {
		return 0, err
	}
	return task.ID, nil
}

func (s *Service) FinishExternalTask(taskID uint, message string, taskErr error) error {
	if taskID == 0 {
		return nil
	}
	updates := map[string]any{
		"status":      taskModels.LifecycleTaskStatusSuccess,
		"message":     message,
		"error":       "",
		"finished_at": time.Now().UTC(),
	}
	if taskErr != nil {
		updates["status"] = taskModels.LifecycleTaskStatusFailed
		updates["error"] = taskErr.Error()
		if message == "" {
			updates["message"] = "failed"
		}
	}
	return s.DB.Model(&taskModels.GuestLifecycleTask{}).
		Where("id = ? AND status = ?", taskID, taskModels.LifecycleTaskStatusRunning).
		Updates(updates).Error
}

func (s *Service) SetStartupGuestReadinessChecker(fn func(string, uint) (bool, error)) {
	s.startupGuestReadyFn = fn
}

func (s *Service) SetMutationAdmission(gate mutationAdmission) {
	s.mutationGate = gate
}

func NewService(dbConn *gorm.DB, telemetryDB *gorm.DB, libvirtService *libvirt.Service, jailService *jail.Service, containerService *container.Service) *Service {
	s := &Service{
		DB:          dbConn,
		TelemetryDB: telemetryDB,
		Libvirt:     libvirtService,
		Jail:        jailService,
		Container:   containerService,
	}

	if libvirtService != nil {
		s.vmActionFn = libvirtService.PerformAction
		s.vmActionContextFn = libvirtService.PerformActionContext
		s.vmStateFn = func(rid uint) (int, error) {
			state, err := libvirtService.GetDomainState(int(rid))
			return int(state), err
		}
		s.vmTemplateConvertFn = libvirtService.ConvertVMToTemplate
		s.vmTemplateCreateFn = libvirtService.CreateVMsFromTemplate
	}

	if jailService != nil {
		s.jailActionFn = jailService.JailAction
		s.jailActionContextFn = jailService.JailActionContext
		s.jailActiveFn = jailService.IsJailActive
		s.jailTemplateConvertFn = jailService.ConvertJailToTemplate
		s.jailTemplateCreateFn = jailService.CreateJailsFromTemplate
		s.jailCreatePrepareFn = jailService.PrepareCreateJail
		s.jailCreateFn = jailService.ExecuteCreateJail
		s.jailCreateCancelFn = jailService.CancelCreateJail
		s.packageExecuteFn = jailService.ExecutePackageTask
		s.packagePrepareFn = jailService.PreparePackageTask
		s.packageCancelFn = jailService.CancelUnpublishedPackageTask
	}

	return s
}

func normalizeGuestType(v string) string {
	return strings.TrimSpace(strings.ToLower(v))
}

func normalizeAction(v string) string {
	return strings.TrimSpace(strings.ToLower(v))
}

func normalizeSource(v string) string {
	source := strings.TrimSpace(strings.ToLower(v))
	if source == "" {
		return taskModels.LifecycleTaskSourceUser
	}
	return source
}

func validateAction(guestType, action string) error {
	switch guestType {
	case taskModels.GuestTypeVM:
		switch action {
		case "start", "stop", "shutdown", "reboot", "migrate":
			return nil
		default:
			return fmt.Errorf("%w: %s", ErrInvalidAction, action)
		}
	case taskModels.GuestTypeJail:
		if jail.IsPackageAction(action) {
			return nil
		}
		switch action {
		case "start", "stop", "restart", "migrate", "create":
			return nil
		default:
			return fmt.Errorf("%w: %s", ErrInvalidAction, action)
		}
	case taskModels.GuestTypeContainer:
		if slices.Contains(container.Actions, action) {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrInvalidAction, action)
	case taskModels.GuestTypeJailTemplate:
		switch action {
		case "convert", "create":
			return nil
		default:
			return fmt.Errorf("%w: %s", ErrInvalidAction, action)
		}
	case taskModels.GuestTypeVMTemplate:
		switch action {
		case "convert", "create":
			return nil
		default:
			return fmt.Errorf("%w: %s", ErrInvalidAction, action)
		}
	default:
		return fmt.Errorf("%w: %s", ErrInvalidGuest, guestType)
	}
}

func lifecycleAuditJobType(guestType, action string) string {
	action = normalizeAction(action)
	switch normalizeGuestType(guestType) {
	case taskModels.GuestTypeVM:
		return "vm_" + action
	case taskModels.GuestTypeJail:
		return "jail_" + action
	case taskModels.GuestTypeContainer:
		return "container_" + action
	case taskModels.GuestTypeVMTemplate:
		return "vm_template_" + action
	case taskModels.GuestTypeJailTemplate:
		return "jail_template_" + action
	default:
		return ""
	}
}

func (s *Service) prepareLifecycleAudit(
	ctx context.Context,
	guestType string,
	action string,
	taskID uint,
) (db.AsyncAuditRef, error) {
	jobType := lifecycleAuditJobType(guestType, action)
	if jobType == "" || taskID == 0 {
		return db.AsyncAuditRef{}, fmt.Errorf("lifecycle_audit_identity_invalid")
	}
	return db.PrepareAsyncAuditRecord(
		s.TelemetryDB,
		ctx,
		jobType,
		taskID,
		fmt.Sprintf("guest-lifecycle:%s:%d", jobType, taskID),
	)
}

func (s *Service) finalizePreparedLifecycleAudit(ref db.AsyncAuditRef, err error) {
	if err == nil {
		return
	}
	if finalizeErr := db.FinalizeAsyncAuditOperation(
		s.TelemetryDB,
		ref,
		"failed",
		err.Error(),
		map[string]any{"status": "failed", "error": err.Error()},
	); finalizeErr != nil {
		logger.L.Warn().Err(finalizeErr).Msg("guest_lifecycle_audit_failure_finalize_failed")
	}
}

func (s *Service) markLifecycleTaskPublishFailed(taskID uint, message string, err error) {
	if taskID == 0 || err == nil {
		return
	}
	failedAt := time.Now().UTC()
	updateErr := s.DB.Model(&taskModels.GuestLifecycleTask{}).Where("id = ?", taskID).Updates(map[string]any{
		"status":      taskModels.LifecycleTaskStatusFailed,
		"error":       fmt.Sprintf("%s: %v", message, err),
		"finished_at": failedAt,
		"message":     message,
	}).Error
	if updateErr != nil {
		logger.L.Warn().Err(updateErr).Uint("task_id", taskID).Msg("guest_lifecycle_task_publish_failure_update_failed")
	}
}

func (s *Service) finalizeLifecycleTaskAudit(
	task taskModels.GuestLifecycleTask,
	auditStatus string,
	errMsg string,
) {
	if s.TelemetryDB == nil || task.ID == 0 {
		return
	}

	response := map[string]any{
		"guestType": task.GuestType,
		"guestId":   task.GuestID,
		"action":    task.Action,
		"status":    auditStatus,
		"error":     errMsg,
	}
	jobType := lifecycleAuditJobType(task.GuestType, task.Action)
	if jobType != "" {
		db.FinalizeAsyncAuditRecord(s.TelemetryDB, jobType, task.ID, auditStatus, errMsg, response)
	}

	// A stop request can override an already-running shutdown task. It binds a
	// second vm_stop audit row to the same task and must complete with it.
	if task.GuestType == taskModels.GuestTypeVM && task.Action == "shutdown" {
		db.FinalizeAsyncAuditRecord(s.TelemetryDB, "vm_stop", task.ID, auditStatus, errMsg, response)
	}
}

func (s *Service) finalizeTerminalLifecycleTaskAudit(task taskModels.GuestLifecycleTask) {
	switch task.Status {
	case taskModels.LifecycleTaskStatusSuccess:
		s.finalizeLifecycleTaskAudit(task, "success", "")
	case taskModels.LifecycleTaskStatusFailed:
		s.finalizeLifecycleTaskAudit(task, "failed", task.Error)
	}
}

func (s *Service) RegisterJobs() {
	for _, name := range []string{guestLifecycleExecQueueName, guestPackageExecQueueName} {
		db.QueueRegisterJSON[guestLifecycleExecPayload](name, func(ctx context.Context, payload guestLifecycleExecPayload) error {
			return s.executeQueuedTask(ctx, payload.TaskID)
		})
	}

	db.QueueRegisterNoPayload(guestAutostartQueueName, func(ctx context.Context) error {
		if err := s.runStartupAutostart(ctx); err != nil {
			logger.L.Warn().Err(err).Msg("guest_autostart_sequence_failed")
		}
		return nil
	})
}

func (s *Service) executeQueuedTask(ctx context.Context, taskID uint) error {
	if taskID == 0 {
		logger.L.Warn().Msg("guest_lifecycle_exec_invalid_task_id")
		return nil
	}
	if err := s.ExecuteTask(ctx, taskID); err != nil {
		logger.L.Warn().Err(err).Uint("task_id", taskID).Msg("guest_lifecycle_exec_failed")
		var notStarted *taskNotStartedError
		if errors.As(err, &notStarted) {
			return err
		}
		var pending lifecycleRetryPending
		if errors.As(err, &pending) && pending.LifecycleRetryPending() {
			return err
		}
	}

	return nil
}

func (s *Service) EnqueueStartupAutostart(ctx context.Context) error {
	return db.EnqueueNoPayload(ctx, guestAutostartQueueName)
}

func (s *Service) PrepareStartup(ctx context.Context) error {
	var jailErr error
	if s.Jail != nil {
		jailErr = errors.Join(s.Jail.RecoverPackageTasks(ctx), s.Jail.RecoverCreations(ctx), s.Jail.ReconcileLifecycleConfigs())
	}
	return errors.Join(jailErr, s.RecoverInterruptedTasks(ctx))
}

func (s *Service) reconcileCreationTasks(ctx context.Context) error {
	if !s.DB.Migrator().HasTable(&jailModels.JailCreation{}) {
		return nil
	}
	var operations []jailModels.JailCreation
	if err := s.DB.WithContext(ctx).Where("task_id IS NOT NULL AND phase IN ?", []string{"committed", "failed"}).Find(&operations).Error; err != nil {
		return err
	}
	for _, operation := range operations {
		var task taskModels.GuestLifecycleTask
		if err := s.DB.WithContext(ctx).First(&task, *operation.TaskID).Error; err != nil {
			return err
		}
		status, message, failure := taskModels.LifecycleTaskStatusFailed, "failed", operation.Error
		if operation.Phase == "committed" {
			status, message, failure = taskModels.LifecycleTaskStatusSuccess, "completed", ""
		}
		if task.Status != status || task.Message != message || task.Error != failure {
			now := time.Now().UTC()
			if err := s.DB.WithContext(ctx).Model(&task).Updates(map[string]any{"status": status, "message": message, "error": failure, "finished_at": now}).Error; err != nil {
				return err
			}
			task.Status, task.Message, task.Error, task.FinishedAt = status, message, failure, &now
		}
		s.finalizeTerminalLifecycleTaskAudit(task)
	}
	return nil
}

func (s *Service) RecoverInterruptedTasks(ctx context.Context) error {
	if err := s.reconcileCreationTasks(ctx); err != nil {
		return err
	}
	var interruptedTasks []taskModels.GuestLifecycleTask
	if err := s.DB.WithContext(ctx).
		Where("status IN ?", []string{taskModels.LifecycleTaskStatusQueued, taskModels.LifecycleTaskStatusRunning}).
		Find(&interruptedTasks).Error; err != nil {
		return err
	}

	finishedAt := time.Now().UTC()
	var recoveredCount int64
	for i := range interruptedTasks {
		task := interruptedTasks[i]
		if task.GuestType == taskModels.GuestTypeJail && task.Action == "create" && s.DB.Migrator().HasTable(&jailModels.JailCreation{}) {
			var count int64
			if err := s.DB.WithContext(ctx).Model(&jailModels.JailCreation{}).Where("task_id = ? AND phase = ?", task.ID, "ready").Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				continue
			}
		}
		if task.Action == "migrate" {
			if task.Status == taskModels.LifecycleTaskStatusRunning {
				continue
			}
			var operationCount int64
			if err := s.DB.WithContext(ctx).Model(&clusterModels.ReplicationGuestOperation{}).
				Where("task_id = ? AND guest_type = ? AND guest_id = ? AND operation = ?",
					task.ID, task.GuestType, task.GuestID, clusterModels.ReplicationGuestOperationMigration).
				Count(&operationCount).Error; err != nil {
				return fmt.Errorf("check queued migration operation for task %d: %w", task.ID, err)
			}
			if operationCount > 0 {
				continue
			}
		}

		result := s.DB.WithContext(ctx).Model(&taskModels.GuestLifecycleTask{}).
			Where("id = ? AND status = ?", task.ID, task.Status).
			Updates(map[string]any{
				"status":      taskModels.LifecycleTaskStatusFailed,
				"message":     lifecycleTaskInterruptedByRestartMessage,
				"error":       lifecycleTaskInterruptedByRestartError,
				"finished_at": finishedAt,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			recoveredCount++
			task.Status = taskModels.LifecycleTaskStatusFailed
			task.Message = lifecycleTaskInterruptedByRestartMessage
			task.Error = lifecycleTaskInterruptedByRestartError
			task.FinishedAt = &finishedAt
			s.finalizeTerminalLifecycleTaskAudit(task)
		}
	}
	if recoveredCount > 0 {
		logger.L.Warn().Int64("count", recoveredCount).Msg("recovered_interrupted_lifecycle_tasks")
	}
	return nil
}

func (s *Service) RequestAction(
	ctx context.Context,
	guestType string,
	guestID uint,
	action string,
	source string,
	requestedBy string,
) (*taskModels.GuestLifecycleTask, string, error) {
	return s.createTask(ctx, guestType, guestID, action, source, requestedBy, "", true)
}

func (s *Service) RequestActionWithPayload(
	ctx context.Context,
	guestType string,
	guestID uint,
	action string,
	source string,
	requestedBy string,
	payload string,
) (*taskModels.GuestLifecycleTask, string, error) {
	return s.createTask(ctx, guestType, guestID, action, source, requestedBy, payload, true)
}

func (s *Service) RequestContainerStack(
	ctx context.Context,
	req containerServiceInterfaces.StackRequest,
	source string,
	requestedBy string,
) (containerServiceInterfaces.StackRequest, *taskModels.GuestLifecycleTask, string, error) {
	if s.Container == nil {
		return req, nil, "", fmt.Errorf("container_service_not_configured")
	}
	prepared, err := s.Container.PrepareStack(ctx, req)
	if err != nil {
		return prepared, nil, "", err
	}
	payload, _ := json.Marshal(prepared)
	task, outcome, err := s.RequestActionWithPayload(ctx, taskModels.GuestTypeContainer, prepared.Containers[0].OCID,
		"create-stack", source, requestedBy, string(payload))
	if err != nil {
		_ = s.Container.RemoveEmptyStack(context.WithoutCancel(ctx), prepared.Stack)
		return prepared, nil, "", err
	}
	return prepared, task, outcome, nil
}

func (s *Service) cancelUnpublishedCreation(ctx context.Context, task *taskModels.GuestLifecycleTask, cause error) error {
	if task.GuestType == taskModels.GuestTypeJail && jail.IsPackageAction(task.Action) && s.packageCancelFn != nil {
		return s.packageCancelFn(context.WithoutCancel(ctx), task.ID, cause)
	}
	if task.GuestType == taskModels.GuestTypeJail && task.Action == "create" && s.jailCreateCancelFn != nil {
		return errors.Join(cause, s.jailCreateCancelFn(context.WithoutCancel(ctx), task.ID, cause))
	}
	return cause
}

func (s *Service) createTask(
	ctx context.Context,
	guestType string,
	guestID uint,
	action string,
	source string,
	requestedBy string,
	payload string,
	enqueue bool,
) (*taskModels.GuestLifecycleTask, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if s.mutationGate != nil {
		admittedCtx, release, err := s.mutationGate.EnterMutation(ctx)
		if err != nil {
			return nil, "", err
		}
		defer release()
		ctx = admittedCtx
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	guestType = normalizeGuestType(guestType)
	action = normalizeAction(action)
	source = normalizeSource(source)
	requestedBy = strings.TrimSpace(requestedBy)

	if guestID == 0 {
		return nil, "", fmt.Errorf("invalid_guest_id")
	}

	if err := validateAction(guestType, action); err != nil {
		return nil, "", err
	}

	s.createMu.Lock()
	defer s.createMu.Unlock()

	if err := s.admitPower(action, source); err != nil {
		return nil, "", err
	}

	active, err := s.getConflictingActiveTask(ctx, guestType, guestID, action)
	if err != nil {
		return nil, "", err
	}

	// Mimic the Proxmox-style override flow: stop can interrupt an in-flight shutdown.
	if active != nil {
		if active.Action == "migrate" {
			return active, "", ErrMigrationActive
		}

		if guestType == taskModels.GuestTypeVM && action == "stop" && active.Action == "shutdown" && !active.OverrideRequested {
			var auditRef db.AsyncAuditRef
			if enqueue {
				auditRef, err = s.prepareLifecycleAudit(ctx, guestType, action, active.ID)
				if err != nil {
					return nil, "", err
				}
			}

			now := time.Now().UTC()
			result := s.DB.WithContext(ctx).Model(&taskModels.GuestLifecycleTask{}).
				Where(
					"id = ? AND action = ? AND status IN ? AND override_requested = ?",
					active.ID,
					"shutdown",
					[]string{taskModels.LifecycleTaskStatusQueued, taskModels.LifecycleTaskStatusRunning},
					false,
				).
				Updates(map[string]any{
					"override_requested": true,
					"updated_at":         now,
					"message":            RequestOutcomeForceStopOverride,
				})
			if result.Error != nil {
				s.finalizePreparedLifecycleAudit(auditRef, result.Error)
				return nil, "", result.Error
			}
			if result.RowsAffected != 1 {
				stateErr := fmt.Errorf("%w: shutdown_task_no_longer_active", ErrTaskInProgress)
				s.finalizePreparedLifecycleAudit(auditRef, stateErr)
				return active, "", stateErr
			}

			refetched := taskModels.GuestLifecycleTask{}
			if err := s.DB.WithContext(ctx).First(&refetched, active.ID).Error; err != nil {
				s.finalizePreparedLifecycleAudit(auditRef, err)
				return nil, "", err
			}
			s.finalizeTerminalLifecycleTaskAudit(refetched)
			return &refetched, RequestOutcomeForceStopOverride, nil
		}

		return active, "", ErrTaskInProgress
	}

	task := &taskModels.GuestLifecycleTask{
		GuestType:   guestType,
		GuestID:     guestID,
		Action:      action,
		Source:      source,
		Status:      taskModels.LifecycleTaskStatusQueued,
		RequestedBy: requestedBy,
		Message:     RequestOutcomeQueued,
		Payload:     strings.TrimSpace(payload),
	}

	if err := s.DB.WithContext(ctx).Create(task).Error; err != nil {
		return nil, "", err
	}
	if guestType == taskModels.GuestTypeJail && jail.IsPackageAction(action) {
		if s.packagePrepareFn == nil {
			err = fmt.Errorf("package_executor_not_configured")
		} else {
			err = s.packagePrepareFn(ctx, task.ID, guestID, action, payload)
		}
		if err != nil {
			s.markLifecycleTaskPublishFailed(task.ID, "validation_failed", err)
			return nil, "", err
		}
	}
	if guestType == taskModels.GuestTypeContainer {
		if s.Container == nil {
			err = fmt.Errorf("container_service_not_configured")
		} else {
			err = s.Container.ValidateTask(ctx, guestID, action, payload)
		}
		if err != nil {
			s.markLifecycleTaskPublishFailed(task.ID, "validation_failed", err)
			return nil, "", err
		}
	}
	if guestType == taskModels.GuestTypeJail && action == "create" {
		var req jailServiceInterfaces.CreateJailRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil || req.CTID == nil || *req.CTID != guestID {
			cause := fmt.Errorf("invalid_jail_create_payload")
			s.markLifecycleTaskPublishFailed(task.ID, "validation_failed", cause)
			return nil, "", cause
		}
		if s.jailCreatePrepareFn == nil {
			cause := fmt.Errorf("jail_create_function_not_configured")
			s.markLifecycleTaskPublishFailed(task.ID, "validation_failed", cause)
			return nil, "", cause
		}
		if err := s.jailCreatePrepareFn(ctx, task.ID, req); err != nil {
			s.markLifecycleTaskPublishFailed(task.ID, "validation_failed", err)
			return nil, "", err
		}
	}

	if enqueue {
		auditRef, err := s.prepareLifecycleAudit(ctx, guestType, action, task.ID)
		if err != nil {
			err = s.cancelUnpublishedCreation(ctx, task, err)
			s.markLifecycleTaskPublishFailed(task.ID, "audit_prepare_failed", err)
			return nil, "", err
		}

		queue := guestLifecycleExecQueueName
		if guestType == taskModels.GuestTypeJail && jail.IsPackageAction(action) {
			queue = guestPackageExecQueueName
		}
		if err := db.EnqueueJSON(ctx, queue, guestLifecycleExecPayload{TaskID: task.ID}); err != nil {
			err = s.cancelUnpublishedCreation(ctx, task, err)
			s.markLifecycleTaskPublishFailed(task.ID, "enqueue_failed", err)
			s.finalizePreparedLifecycleAudit(auditRef, err)
			return nil, "", err
		}
	}

	return task, RequestOutcomeQueued, nil
}

func (s *Service) getConflictingActiveTask(ctx context.Context, guestType string, guestID uint, action string) (*taskModels.GuestLifecycleTask, error) {
	guestType = normalizeGuestType(guestType)
	action = normalizeAction(action)

	query := s.DB.WithContext(ctx).Where("guest_type = ? AND guest_id = ? AND status IN ?", guestType, guestID, []string{
		taskModels.LifecycleTaskStatusQueued,
		taskModels.LifecycleTaskStatusRunning,
	})
	if guestType == taskModels.GuestTypeVMTemplate || guestType == taskModels.GuestTypeJailTemplate {
		query = query.Where("action = ?", action)
	}

	var task taskModels.GuestLifecycleTask
	tx := query.
		Order("created_at DESC").
		Order("id DESC").
		Limit(1).
		Find(&task)
	if tx.Error != nil {
		return nil, tx.Error
	}
	if tx.RowsAffected == 0 {
		return nil, nil
	}

	return &task, nil
}

func (s *Service) ExecuteTask(ctx context.Context, taskID uint) error {
	if s.mutationGate != nil {
		admittedCtx, release, err := s.mutationGate.EnterMutation(ctx)
		if err != nil {
			return &taskNotStartedError{cause: err}
		}
		defer release()
		ctx = admittedCtx
	}
	task := taskModels.GuestLifecycleTask{}
	if err := s.DB.WithContext(ctx).First(&task, taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return &taskNotStartedError{cause: err}
	}

	if task.Status == taskModels.LifecycleTaskStatusSuccess || task.Status == taskModels.LifecycleTaskStatusFailed {
		s.finalizeTerminalLifecycleTaskAudit(task)
		return nil
	}

	if task.Status == taskModels.LifecycleTaskStatusQueued && startsGuest(task.Action) {
		if err := s.admitPower(task.Action, task.Source); err != nil {
			s.refuseQueuedTask(ctx, task, err)
			return nil
		}
	}

	now := time.Now().UTC()
	claimed, err := s.claimTaskForExecution(ctx, task.ID, task.Action, now)
	if err != nil {
		return &taskNotStartedError{cause: err}
	}
	if !claimed {
		if err := s.DB.WithContext(ctx).First(&task, taskID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return &taskNotStartedError{cause: err}
		}
		if task.Status == taskModels.LifecycleTaskStatusSuccess || task.Status == taskModels.LifecycleTaskStatusFailed {
			s.finalizeTerminalLifecycleTaskAudit(task)
			return nil
		}
		return &taskNotStartedError{cause: fmt.Errorf("lifecycle_task_claim_not_confirmed")}
	}

	runErr := s.executeGuestAction(ctx, task)
	finishedAt := time.Now().UTC()
	var resultAlreadyPersisted lifecycleResultAlreadyPersisted
	preserveResult := runErr != nil && errors.As(runErr, &resultAlreadyPersisted) &&
		resultAlreadyPersisted.LifecycleResultAlreadyPersisted()

	updates := map[string]any{
		"finished_at": finishedAt,
	}
	retryPendingResult := false

	if runErr != nil {
		var retryPending lifecycleRetryPending
		if errors.As(runErr, &retryPending) && retryPending.LifecycleRetryPending() {
			retryPendingResult = true
			updates["status"] = taskModels.LifecycleTaskStatusRunning
			updates["finished_at"] = nil
			updates["message"] = "migration_recovery_pending"
			if task.GuestType == taskModels.GuestTypeJail && task.Action == "create" {
				updates["message"] = "creation_completion_pending"
			}
			updates["error"] = runErr.Error()
		} else if errors.Is(runErr, errGuestAlreadyRunning) {
			updates["status"] = taskModels.LifecycleTaskStatusSuccess
			updates["message"] = "already_running"
			updates["error"] = ""
		} else {
			updates["status"] = taskModels.LifecycleTaskStatusFailed
			updates["message"] = "failed"
			updates["error"] = runErr.Error()
		}
	} else {
		updates["status"] = taskModels.LifecycleTaskStatusSuccess
		updates["message"] = "completed"
		updates["error"] = ""
	}

	if !preserveResult {
		query := s.DB.Model(&taskModels.GuestLifecycleTask{}).Where("id = ?", task.ID)
		if retryPendingResult {
			// A duplicate delivery can observe the same migration worker as busy.
			// Do not let its retry-pending result overwrite success/failure that
			// the active execution commits concurrently.
			query = query.Where("status IN ?", []string{
				taskModels.LifecycleTaskStatusQueued,
				taskModels.LifecycleTaskStatusRunning,
			})
		}
		if err := query.Updates(updates).Error; err != nil {
			return err
		}
	}

	if !retryPendingResult {
		var terminalTask taskModels.GuestLifecycleTask
		if err := s.DB.First(&terminalTask, taskID).Error; err != nil {
			logger.L.Warn().Err(err).Uint("task_id", taskID).Msg("guest_lifecycle_task_audit_reload_failed")
		} else {
			s.finalizeTerminalLifecycleTaskAudit(terminalTask)
		}
	}

	return runErr
}

func startsGuest(action string) bool {
	switch normalizeAction(action) {
	case "start", "restart", "reboot":
		return true
	}
	return false
}

func (s *Service) refuseQueuedTask(ctx context.Context, task taskModels.GuestLifecycleTask, cause error) {
	result := s.DB.WithContext(ctx).Model(&taskModels.GuestLifecycleTask{}).
		Where("id = ? AND status = ?", task.ID, taskModels.LifecycleTaskStatusQueued).
		Updates(map[string]any{
			"status":      taskModels.LifecycleTaskStatusFailed,
			"message":     cause.Error(),
			"error":       cause.Error(),
			"finished_at": time.Now().UTC(),
		})
	if result.Error != nil {
		logger.L.Warn().Err(result.Error).Uint("task_id", task.ID).Msg("guest_lifecycle_task_refusal_update_failed")
		return
	}
	var refused taskModels.GuestLifecycleTask
	if err := s.DB.WithContext(ctx).First(&refused, task.ID).Error; err == nil {
		s.finalizeTerminalLifecycleTaskAudit(refused)
	}
}

func (s *Service) claimTaskForExecution(ctx context.Context, taskID uint, action string, startedAt time.Time) (bool, error) {
	condition := "status = 'queued'"
	if action == "create" && s.DB.Migrator().HasTable(&jailModels.JailCreation{}) {
		condition += ` OR (status = 'running' AND guest_type = 'jail' AND EXISTS
			(SELECT 1 FROM jail_creations WHERE task_id = guest_lifecycle_tasks.id AND phase = 'ready'))`
	}
	if action == "migrate" {
		condition += ` OR (status = 'running' AND guest_type IN ('vm','jail','container'))`
	}
	result := s.DB.WithContext(ctx).Model(&taskModels.GuestLifecycleTask{}).
		Where("id = ?", taskID).Where(condition).Updates(map[string]any{
		"status":     taskModels.LifecycleTaskStatusRunning,
		"started_at": startedAt,
		"message":    "running",
	})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (s *Service) executeGuestAction(ctx context.Context, task taskModels.GuestLifecycleTask) error {
	switch task.GuestType {
	case taskModels.GuestTypeContainer:
		if task.Action == "migrate" {
			if s.migrateFn == nil {
				return fmt.Errorf("migration_executor_not_configured")
			}
			return s.migrateFn(ctx, task.ID)
		}
		if s.Container == nil {
			return fmt.Errorf("container_service_not_configured")
		}
		return s.Container.ExecuteTask(ctx, task.GuestID, task.Action, task.Payload, func(message string) {
			err := s.DB.Model(&taskModels.GuestLifecycleTask{}).
				Where("id = ? AND status = ?", task.ID, taskModels.LifecycleTaskStatusRunning).
				Update("message", message).Error
			if err != nil {
				logger.L.Warn().Err(err).Uint("task_id", task.ID).Msg("guest_lifecycle_task_progress_update_failed")
			}
		})
	case taskModels.GuestTypeVM:
		if task.Action == "migrate" {
			if s.migrateFn == nil {
				return fmt.Errorf("migration_executor_not_configured")
			}
			return s.migrateFn(ctx, task.ID)
		}

		if s.vmActionFn == nil {
			return fmt.Errorf("vm_action_function_not_configured")
		}

		if task.Action == "start" {
			if s.vmStateFn != nil {
				state, err := s.vmStateFn(task.GuestID)
				if err == nil && state == 1 {
					return errGuestAlreadyRunning
				}
			}
		}

		if s.vmActionContextFn != nil {
			return s.vmActionContextFn(ctx, task.GuestID, task.Action)
		}
		return s.vmActionFn(task.GuestID, task.Action)

	case taskModels.GuestTypeJail:
		if jail.IsPackageAction(task.Action) {
			if s.packageExecuteFn == nil {
				return fmt.Errorf("package_executor_not_configured")
			}
			return s.packageExecuteFn(ctx, task.ID)
		}
		if task.Action == "create" {
			if s.jailCreateFn == nil {
				return fmt.Errorf("jail_create_function_not_configured")
			}
			return s.jailCreateFn(ctx, task.ID)
		}
		if task.Action == "migrate" {
			if s.migrateFn == nil {
				return fmt.Errorf("migration_executor_not_configured")
			}
			return s.migrateFn(ctx, task.ID)
		}

		if s.jailActionFn == nil {
			return fmt.Errorf("jail_action_function_not_configured")
		}

		if task.Action == "start" {
			if s.jailActiveFn != nil {
				active, err := s.jailActiveFn(task.GuestID)
				if err == nil && active {
					return errGuestAlreadyRunning
				}
			}
		}

		if s.jailActionContextFn != nil {
			return s.jailActionContextFn(ctx, int(task.GuestID), task.Action)
		}
		return s.jailActionFn(int(task.GuestID), task.Action)

	case taskModels.GuestTypeJailTemplate:
		switch task.Action {
		case "convert":
			if s.jailTemplateConvertFn == nil {
				return fmt.Errorf("jail_template_convert_function_not_configured")
			}
			req := jail.ConvertToTemplateRequest{}
			if strings.TrimSpace(task.Payload) != "" {
				if err := json.Unmarshal([]byte(task.Payload), &req); err != nil {
					return fmt.Errorf("invalid_template_convert_payload: %w", err)
				}
			}
			return s.jailTemplateConvertFn(ctx, task.GuestID, req)
		case "create":
			if s.jailTemplateCreateFn == nil {
				return fmt.Errorf("jail_template_create_function_not_configured")
			}
			req := jail.CreateFromTemplateRequest{}
			if strings.TrimSpace(task.Payload) != "" {
				if err := json.Unmarshal([]byte(task.Payload), &req); err != nil {
					return fmt.Errorf("invalid_template_create_payload: %w", err)
				}
			}
			return s.jailTemplateCreateFn(ctx, task.GuestID, req)
		default:
			return fmt.Errorf("invalid_action: %s", task.Action)
		}
	case taskModels.GuestTypeVMTemplate:
		switch task.Action {
		case "convert":
			if s.vmTemplateConvertFn == nil {
				return fmt.Errorf("vm_template_convert_function_not_configured")
			}
			req := libvirtServiceInterfaces.ConvertToTemplateRequest{}
			if strings.TrimSpace(task.Payload) != "" {
				if err := json.Unmarshal([]byte(task.Payload), &req); err != nil {
					return fmt.Errorf("invalid_vm_template_convert_payload: %w", err)
				}
			}
			return s.vmTemplateConvertFn(ctx, task.GuestID, req)
		case "create":
			if s.vmTemplateCreateFn == nil {
				return fmt.Errorf("vm_template_create_function_not_configured")
			}
			req := libvirtServiceInterfaces.CreateFromTemplateRequest{}
			if strings.TrimSpace(task.Payload) != "" {
				if err := json.Unmarshal([]byte(task.Payload), &req); err != nil {
					return fmt.Errorf("invalid_vm_template_create_payload: %w", err)
				}
			}
			return s.vmTemplateCreateFn(ctx, task.GuestID, req)
		default:
			return fmt.Errorf("invalid_action: %s", task.Action)
		}

	default:
		return fmt.Errorf("invalid_guest_type: %s", task.GuestType)
	}
}

func (s *Service) GetActiveTaskForGuest(guestType string, guestID uint) (*taskModels.GuestLifecycleTask, error) {
	guestType = normalizeGuestType(guestType)

	var task taskModels.GuestLifecycleTask
	tx := s.DB.
		Where("guest_type = ? AND guest_id = ? AND status IN ?", guestType, guestID, []string{
			taskModels.LifecycleTaskStatusQueued,
			taskModels.LifecycleTaskStatusRunning,
		}).
		Order("created_at DESC").
		Order("id DESC").
		Limit(1).
		Find(&task)
	if tx.Error != nil {
		return nil, tx.Error
	}

	if tx.RowsAffected == 0 {
		return nil, nil
	}

	return &task, nil
}

func (s *Service) ListActiveTasks(guestType string, guestID uint) ([]taskModels.GuestLifecycleTask, error) {
	query := s.DB.
		Model(&taskModels.GuestLifecycleTask{}).
		Where("status IN ?", []string{
			taskModels.LifecycleTaskStatusQueued,
			taskModels.LifecycleTaskStatusRunning,
		})

	if strings.TrimSpace(guestType) != "" {
		query = query.Where("guest_type = ?", normalizeGuestType(guestType))
	}
	if guestID > 0 {
		query = query.Where("guest_id = ?", guestID)
	}

	var tasks []taskModels.GuestLifecycleTask
	if err := query.
		Order("created_at DESC").
		Order("id DESC").
		Find(&tasks).Error; err != nil {
		return nil, err
	}

	return tasks, nil
}

func (s *Service) CountActiveTasks(ctx context.Context) (int64, error) {
	var count int64
	err := s.DB.WithContext(ctx).
		Model(&taskModels.GuestLifecycleTask{}).
		Where("status IN ?", []string{
			taskModels.LifecycleTaskStatusQueued,
			taskModels.LifecycleTaskStatusRunning,
		}).
		Count(&count).Error
	return count, err
}

func (s *Service) ListRecentTasks(guestType string, guestID uint, limit int) ([]taskModels.GuestLifecycleTask, error) {
	query := s.DB.Model(&taskModels.GuestLifecycleTask{})

	if strings.TrimSpace(guestType) != "" {
		query = query.Where("guest_type = ?", normalizeGuestType(guestType))
	}
	if guestID > 0 {
		query = query.Where("guest_id = ?", guestID)
	}

	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var tasks []taskModels.GuestLifecycleTask
	if err := query.
		Order("created_at DESC").
		Order("id DESC").
		Limit(limit).
		Find(&tasks).Error; err != nil {
		return nil, err
	}

	return tasks, nil
}

func (s *Service) GetTask(taskID uint) (*taskModels.GuestLifecycleTask, error) {
	if taskID == 0 {
		return nil, fmt.Errorf("invalid_task_id")
	}

	var task taskModels.GuestLifecycleTask
	if err := s.DB.First(&task, taskID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return &task, nil
}

func (s *Service) ResumeDeferredAutostart(ctx context.Context) error {
	if !s.autostartDeferred.CompareAndSwap(true, false) {
		return nil
	}
	if err := s.EnqueueStartupAutostart(ctx); err != nil {
		s.autostartDeferred.Store(true)
		return err
	}
	return nil
}

func (s *Service) runStartupAutostart(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.admitPower("start", taskModels.LifecycleTaskSourceStartup); err != nil {
		if errors.Is(err, powerServiceInterfaces.ErrNodeInMaintenance) {
			s.autostartDeferred.Store(true)
		}
		logger.L.Info().Err(err).Msg("guest_autostart_deferred")
		return nil
	}
	jails := []jailModels.Jail{}
	if err := s.DB.WithContext(ctx).
		Model(&jailModels.Jail{}).
		Where("start_at_boot = ? AND creation_pending = ?", true, false).
		Order("start_order ASC").
		Order("ct_id ASC").
		Find(&jails).Error; err != nil {
		return err
	}

	for _, jl := range jails {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.startupGuestReady(taskModels.GuestTypeJail, jl.CTID) {
			continue
		}
		task, _, err := s.createTask(ctx, taskModels.GuestTypeJail, jl.CTID, "start", taskModels.LifecycleTaskSourceStartup, "startup", "", false)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, ErrTaskInProgress) {
				continue
			}
			logger.L.Warn().Err(err).Uint("ct_id", jl.CTID).Msg("failed_to_create_startup_jail_task")
			continue
		}
		if task == nil {
			continue
		}

		if err := s.ExecuteTask(ctx, task.ID); err != nil {
			if !errors.Is(err, errGuestAlreadyRunning) {
				s.failUnstartedStartupTask(task.ID, err)
				logger.L.Warn().Err(err).Uint("task_id", task.ID).Msg("startup_jail_task_failed")
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	vms := []vmModels.VM{}
	if err := s.DB.WithContext(ctx).
		Model(&vmModels.VM{}).
		Where("start_at_boot = ?", true).
		Order("start_order ASC").
		Order("rid ASC").
		Find(&vms).Error; err != nil {
		return err
	}

	for _, vm := range vms {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !s.startupGuestReady(taskModels.GuestTypeVM, vm.RID) {
			continue
		}
		task, _, err := s.createTask(ctx, taskModels.GuestTypeVM, vm.RID, "start", taskModels.LifecycleTaskSourceStartup, "startup", "", false)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, ErrTaskInProgress) {
				continue
			}
			logger.L.Warn().Err(err).Uint("rid", vm.RID).Msg("failed_to_create_startup_vm_task")
			continue
		}
		if task == nil {
			continue
		}

		if err := s.ExecuteTask(ctx, task.ID); err != nil {
			if !errors.Is(err, errGuestAlreadyRunning) {
				s.failUnstartedStartupTask(task.ID, err)
				logger.L.Warn().Err(err).Uint("task_id", task.ID).Msg("startup_vm_task_failed")
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}

	if s.Container == nil {
		return nil
	}
	containers, err := s.Container.StartAtBootOCIDs(ctx)
	if err != nil {
		return err
	}
	for _, ocid := range containers {
		if err := ctx.Err(); err != nil {
			return err
		}
		task, _, err := s.createTask(ctx, taskModels.GuestTypeContainer, ocid, "start", taskModels.LifecycleTaskSourceStartup, "startup", "", false)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !errors.Is(err, ErrTaskInProgress) {
				logger.L.Warn().Err(err).Uint("oc_id", ocid).Msg("failed_to_create_startup_container_task")
			}
			continue
		}
		if err := s.ExecuteTask(ctx, task.ID); err != nil {
			s.failUnstartedStartupTask(task.ID, err)
			logger.L.Warn().Err(err).Uint("task_id", task.ID).Msg("startup_container_task_failed")
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
	}
	return nil
}

func (s *Service) failUnstartedStartupTask(taskID uint, executionErr error) {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := s.DB.WithContext(cleanupCtx).Model(&taskModels.GuestLifecycleTask{}).
		Where("id = ? AND source = ? AND status = ?", taskID, taskModels.LifecycleTaskSourceStartup, taskModels.LifecycleTaskStatusQueued).
		Updates(map[string]any{
			"status":      taskModels.LifecycleTaskStatusFailed,
			"message":     "startup_task_not_started",
			"error":       executionErr.Error(),
			"finished_at": time.Now().UTC(),
		})
	if result.Error != nil {
		logger.L.Warn().Err(result.Error).Uint("task_id", taskID).Msg("startup_task_cleanup_failed")
	}
}

func (s *Service) startupGuestReady(guestType string, guestID uint) bool {
	if s.startupGuestReadyFn == nil {
		return true
	}
	ready, err := s.startupGuestReadyFn(guestType, guestID)
	if err != nil {
		logger.L.Warn().Err(err).
			Str("guest_type", guestType).
			Uint("guest_id", guestID).
			Msg("startup_guest_readiness_check_failed")
		return false
	}
	if !ready {
		logger.L.Warn().
			Str("guest_type", guestType).
			Uint("guest_id", guestID).
			Msg("startup_guest_not_ready")
	}
	return ready
}
