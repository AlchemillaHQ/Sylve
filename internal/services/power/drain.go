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
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"gorm.io/gorm"
)

const (
	maxSweepPasses     = 3
	notificationKind   = "system.power"
	notificationSource = "system.power"
)

var requesterUnsafe = regexp.MustCompile(`[^A-Za-z0-9@._-]+`)

func (s *Service) execute(a *activeOperation, op models.PowerOperation) {
	defer close(a.done)
	if err := s.run(a, &op); err != nil {
		s.finish(a, &op, err)
	}
}

func (s *Service) run(a *activeOperation, op *models.PowerOperation) error {
	if op.Maintenance {
		if err := s.prepareMaintenance(a, op); err != nil {
			return err
		}
		s.draining.Store(true)
	}
	if err := s.freezeReplication(a, op); err != nil {
		return err
	}
	if err := s.drain(a, op); err != nil {
		return err
	}
	if a.isCancelled() {
		return errCancelled
	}
	s.confirmReplicationFreeze(a, op)
	if op.Maintenance {
		if err := s.activateMaintenance(op); err != nil {
			return err
		}
	}
	switch op.Action {
	case models.PowerActionDrain:
		s.finish(a, op, nil)
		return nil
	case models.PowerActionMaintenance:
		s.setPhase(a, op, models.PowerPhaseMaintenanceActive)
		s.finish(a, op, nil)
		s.notifyOperation(op, "completed", "info", fmt.Sprintf("%s is ready for maintenance", s.hostLabel()), op.Message)
		return nil
	}
	if s.shuttingDown.Load() {
		s.setPhase(a, op, models.PowerPhaseWaitingForHost)
		return nil
	}
	if err := s.moveLeadership(a, op); err != nil {
		return err
	}
	return s.runHostCommand(a, op)
}

func (s *Service) drain(a *activeOperation, op *models.PowerOperation) error {
	planned, err := s.plan(a.budget())
	if err != nil {
		return err
	}
	if after := s.lastRecordedStep(op.ID); after > 0 {
		assignSteps(planned, after+1)
	}
	guests, err := s.addGuests(op.ID, planned)
	if err != nil {
		return err
	}
	all := append([]*models.PowerOperationGuest{}, guests...)
	for pass := 1; ; pass++ {
		if err := s.runSteps(a, op, guests); err != nil {
			return err
		}
		running, _ := s.plan(true)
		running = withoutSkipped(running, all)
		if len(running) == 0 {
			break
		}
		if pass >= maxSweepPasses {
			if a.budget() {
				break
			}
			names := make([]string, 0, len(running))
			for _, guest := range running {
				names = append(names, fmt.Sprintf("%s %s", guestLabel(guest.GuestType), guest.Name))
			}
			return fmt.Errorf("guests_still_running: %s", strings.Join(names, ", "))
		}
		assignSteps(running, lastStep(all)+1)
		if guests, err = s.addGuests(op.ID, running); err != nil {
			return err
		}
		all = append(all, guests...)
	}
	if op.Maintenance {
		var recorded []*models.PowerOperationGuest
		if err := s.DB.Where("operation_id = ?", op.ID).Find(&recorded).Error; err == nil {
			all = recorded
		}
	}
	s.updateOperation(op, map[string]any{"message": summarize(all)})
	return nil
}

func (s *Service) plan(tolerant bool) ([]PlannedGuest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), inventoryTimeout)
	defer cancel()
	return s.inventory(ctx, tolerant)
}

func (s *Service) addGuests(operationID uint, planned []PlannedGuest) ([]*models.PowerOperationGuest, error) {
	guests := make([]*models.PowerOperationGuest, 0, len(planned))
	for _, guest := range planned {
		plan := guest.Plan
		if plan == "" {
			plan = models.PowerGuestPlanStop
		}
		guests = append(guests, &models.PowerOperationGuest{
			OperationID:  operationID,
			GuestType:    guest.GuestType,
			GuestID:      guest.GuestID,
			Name:         guest.Name,
			Step:         guest.Step,
			StartOrder:   guest.StartOrder,
			Plan:         plan,
			PolicyID:     guest.PolicyID,
			TargetNodeID: guest.TargetNodeID,
			TargetPools:  guest.TargetPools,
			WasRunning:   guest.Running || guest.Plan == "",
			StartAtBoot:  guest.StartAtBoot,
			TimeoutSec:   guest.TimeoutSec,
			Status:       models.PowerGuestStatusPending,
		})
	}
	if len(guests) == 0 {
		return guests, nil
	}
	return guests, s.DB.Transaction(func(tx *gorm.DB) error {
		for _, guest := range guests {
			if err := tx.Create(guest).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) runSteps(a *activeOperation, op *models.PowerOperation, guests []*models.PowerOperationGuest) error {
	steps := []int{}
	byStep := map[int][]*models.PowerOperationGuest{}
	for _, guest := range guests {
		if guest.Status != models.PowerGuestStatusPending {
			continue
		}
		if _, ok := byStep[guest.Step]; !ok {
			steps = append(steps, guest.Step)
		}
		byStep[guest.Step] = append(byStep[guest.Step], guest)
	}
	sort.Ints(steps)

	for i, step := range steps {
		if a.isCancelled() {
			return errCancelled
		}
		group := byStep[step]
		if a.ctx.Err() != nil {
			for _, later := range steps[i+1:] {
				group = append(group, byStep[later]...)
			}
			s.setPhase(a, op, phaseForGuestType(group[0].GuestType))
			s.stopGuests(a, group)
			return nil
		}
		s.setPhase(a, op, phaseForGuestType(group[0].GuestType))
		failed := s.stopGuests(a, group)
		for len(failed) > 0 && !a.budget() {
			decision, err := s.awaitDecision(a, op, failed)
			if err != nil {
				return err
			}
			switch decision {
			case DecisionRetry:
				failed = s.stopGuests(a, failed)
			case DecisionSkip:
				for _, guest := range failed {
					guest.Status = models.PowerGuestStatusSkipped
					s.saveGuest(guest)
				}
				failed = nil
			default:
				return errAborted
			}
		}
	}
	return nil
}

func (s *Service) stopGuests(a *activeOperation, guests []*models.PowerOperationGuest) []*models.PowerOperationGuest {
	byType := map[string][]*models.PowerOperationGuest{}
	for _, guest := range guests {
		byType[guest.GuestType] = append(byType[guest.GuestType], guest)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	failed := []*models.PowerOperationGuest{}
	for guestType, list := range byType {
		wg.Add(1)
		go func(guestType string, list []*models.PowerOperationGuest) {
			defer wg.Done()
			result := s.stopType(a, guestType, list)
			mu.Lock()
			failed = append(failed, result...)
			mu.Unlock()
		}(guestType, list)
	}
	wg.Wait()
	sort.SliceStable(failed, func(i, j int) bool { return failed[i].ID < failed[j].ID })
	return failed
}

func (s *Service) stopType(a *activeOperation, guestType string, guests []*models.PowerOperationGuest) []*models.PowerOperationGuest {
	byID := map[uint]*models.PowerOperationGuest{}
	requests := make([]powerServiceInterfaces.StopRequest, 0, len(guests))
	for _, guest := range guests {
		now := s.now()
		guest.Status, guest.Result, guest.Error, guest.StartedAt, guest.FinishedAt = models.PowerGuestStatusRunning, "", "", &now, nil
		guest.TaskID = s.beginTask(guest, a.requestedBy)
		s.saveGuest(guest)
		byID[guest.GuestID] = guest
		requests = append(requests, powerServiceInterfaces.StopRequest{ID: guest.GuestID, Timeout: time.Duration(guest.TimeoutSec) * time.Second})
	}

	var results []powerServiceInterfaces.StopResult
	if runtime := s.runtimes[guestType]; runtime != nil {
		ctx, cancel := a.stepContext()
		results = runtime.StopForHost(ctx, requests, a.force)
		cancel()
	}

	reported := map[uint]bool{}
	failed := []*models.PowerOperationGuest{}
	for _, result := range results {
		guest := byID[result.ID]
		if guest == nil || reported[result.ID] {
			continue
		}
		reported[result.ID] = true
		if !s.recordResult(guest, result) {
			failed = append(failed, guest)
		}
	}
	for _, guest := range guests {
		if !reported[guest.GuestID] {
			s.recordResult(guest, powerServiceInterfaces.StopResult{ID: guest.GuestID, Err: errors.New("no_stop_result")})
			failed = append(failed, guest)
		}
	}
	return failed
}

func (s *Service) recordResult(guest *models.PowerOperationGuest, result powerServiceInterfaces.StopResult) bool {
	now := s.now()
	guest.FinishedAt = &now
	ok := result.Err == nil
	if ok {
		guest.Status, guest.Result, guest.Error = models.PowerGuestStatusDone, result.Outcome, ""
	} else {
		guest.Status, guest.Result, guest.Error = models.PowerGuestStatusFailed, "", result.Err.Error()
	}
	s.saveGuest(guest)
	if s.tasks != nil && guest.TaskID != nil {
		if err := s.tasks.FinishExternalTask(*guest.TaskID, taskMessage(result.Outcome), result.Err); err != nil {
			logger.L.Warn().Err(err).Uint("task_id", *guest.TaskID).Msg("host_power_task_finish_failed")
		}
	}
	return ok
}

func (s *Service) beginTask(guest *models.PowerOperationGuest, requestedBy string) *uint {
	if s.tasks == nil {
		return nil
	}
	action := "stop"
	if guest.GuestType == taskModels.GuestTypeVM {
		action = "shutdown"
	}
	if requestedBy == "" {
		requestedBy = "power"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := s.tasks.BeginExternalTask(ctx, guest.GuestType, guest.GuestID, action, taskModels.LifecycleTaskSourcePower, requestedBy)
	if err != nil {
		logger.L.Warn().Err(err).Str("guest_type", guest.GuestType).Uint("guest_id", guest.GuestID).Msg("host_power_task_begin_failed")
		return nil
	}
	if id == 0 {
		return nil
	}
	return &id
}

func (s *Service) awaitDecision(a *activeOperation, op *models.PowerOperation, failed []*models.PowerOperationGuest) (string, error) {
	names := make([]string, 0, len(failed))
	for _, guest := range failed {
		names = append(names, fmt.Sprintf("%s %s", guestLabel(guest.GuestType), guest.Name))
	}
	return s.awaitChoice(a, op, fmt.Sprintf("Couldn't stop %s", strings.Join(names, ", ")))
}

func (s *Service) lastRecordedStep(operationID uint) int {
	var step int
	if err := s.DB.Model(&models.PowerOperationGuest{}).Where("operation_id = ?", operationID).
		Select("COALESCE(MAX(step), 0)").Scan(&step).Error; err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", operationID).Msg("host_power_last_step_failed")
	}
	return step
}

func (s *Service) runHostCommand(a *activeOperation, op *models.PowerOperation) error {
	s.setPhase(a, op, models.PowerPhaseHostCommand)
	if a.isCancelled() {
		return errCancelled
	}
	flag := "-r"
	if op.Action == models.PowerActionPoweroff {
		flag = "-p"
	}
	output, err := s.command("/sbin/shutdown", flag, "now", shutdownMessage(op))
	if err != nil {
		return fmt.Errorf("host_command_failed: %w: %s", err, strings.TrimSpace(output))
	}
	s.setPhase(a, op, models.PowerPhaseWaitingForHost)
	return nil
}

func (s *Service) sweep(a *activeOperation, deadline time.Time) {
	running, _ := s.plan(true)
	if len(running) == 0 {
		return
	}
	var existing []models.PowerOperationGuest
	if err := s.DB.Where("operation_id = ?", a.id).Find(&existing).Error; err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", a.id).Msg("host_power_sweep_load_failed")
	}
	next := 1
	for _, guest := range existing {
		next = max(next, guest.Step+1)
	}
	assignSteps(running, next)
	guests, err := s.addGuests(a.id, running)
	if err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", a.id).Msg("host_power_sweep_record_failed")
		return
	}
	worker := newActiveOperation(models.PowerOperation{ID: a.id, UUID: a.uuid, Action: a.action, RequestedBy: a.requestedBy, Deadline: &deadline})
	worker.force = a.force
	defer worker.release()
	s.stopGuests(worker, guests)
}

func (s *Service) finish(a *activeOperation, op *models.PowerOperation, cause error) {
	status, message, failure := models.PowerStatusFailed, op.Message, ""
	switch {
	case cause == nil:
		status = models.PowerStatusSuccess
		if op.Action != models.PowerActionMaintenance {
			s.setPhase(a, op, models.PowerPhaseCompleted)
		}
	case errors.Is(cause, errCancelled):
		status, message = models.PowerStatusCancelled, "Cancelled. Guests that were already stopped stay stopped."
		if op.Maintenance {
			message = "Cancelled. Guests already moved or stopped stay that way, and the node stays in maintenance."
		}
	case errors.Is(cause, errAborted):
		failure = "aborted_after_stop_failure"
	case cause != nil:
		failure = cause.Error()
	}
	now := s.now()
	if status != models.PowerStatusSuccess {
		s.releaseReplicationFreeze(a, op)
		if err := s.DB.Model(&models.PowerOperationGuest{}).
			Where("operation_id = ? AND status = ?", op.ID, models.PowerGuestStatusPending).
			Update("status", models.PowerGuestStatusSkipped).Error; err != nil {
			logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_pending_guests_update_failed")
		}
	}
	updates := map[string]any{"active": nil, "status": status, "message": message, "error": failure, "finished_at": now}
	err := s.DB.Model(&models.PowerOperation{}).Where("id = ?", op.ID).Updates(updates).Error
	for attempt := 1; err != nil && attempt < 3; attempt++ {
		time.Sleep(time.Duration(attempt) * time.Second)
		err = s.DB.Model(&models.PowerOperation{}).Where("id = ?", op.ID).Updates(updates).Error
	}
	if err != nil {
		logger.L.Error().Err(err).Uint("operation_id", op.ID).Msg("host_power_completion_failed")
	}
	op.Active, op.Status, op.Message, op.Error, op.FinishedAt = nil, status, message, failure, &now

	s.mu.Lock()
	if s.active == a {
		s.active = nil
		s.draining.Store(false)
	}
	s.mu.Unlock()
	a.release()
	s.finalizeAudit(*op, status, failure)

	if status == models.PowerStatusFailed {
		s.notifyOperation(op, "failed", "error", fmt.Sprintf("%s failed on %s", actionTitle(op.Action), s.hostLabel()), failure)
	}
}

func (s *Service) setPhase(a *activeOperation, op *models.PowerOperation, phase string) {
	a.setPhase(phase)
	s.updateOperation(op, map[string]any{"phase": phase})
}

func (s *Service) updateOperation(op *models.PowerOperation, updates map[string]any) {
	if err := s.DB.Model(&models.PowerOperation{}).Where("id = ?", op.ID).Updates(updates).Error; err != nil {
		logger.L.Warn().Err(err).Uint("operation_id", op.ID).Msg("host_power_operation_update_failed")
	}
	if phase, ok := updates["phase"].(string); ok {
		op.Phase = phase
	}
	if status, ok := updates["status"].(string); ok {
		op.Status = status
	}
	if message, ok := updates["message"].(string); ok {
		op.Message = message
	}
}

func (s *Service) saveGuest(guest *models.PowerOperationGuest) {
	if err := s.DB.Save(guest).Error; err != nil {
		logger.L.Warn().Err(err).Uint("guest_row", guest.ID).Msg("host_power_guest_update_failed")
	}
}

func (s *Service) notifyOperation(op *models.PowerOperation, event, severity, title, body string) {
	if s.notify == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.notify(ctx, notifier.EventInput{
		Kind:        notificationKind,
		Title:       title,
		Body:        body,
		Severity:    severity,
		Source:      notificationSource,
		Fingerprint: fmt.Sprintf("power-%s-%s", op.UUID, event),
		Metadata:    map[string]string{"operation_id": fmt.Sprint(op.ID), "action": op.Action, "event": event},
	})
}

func (s *Service) hostLabel() string {
	if s.hostname == nil {
		return "this node"
	}
	name, err := s.hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "this node"
	}
	return name
}

func phaseForGuestType(guestType string) string {
	switch guestType {
	case taskModels.GuestTypeVM:
		return models.PowerPhaseDrainVMs
	case taskModels.GuestTypeJail:
		return models.PowerPhaseDrainJails
	default:
		return models.PowerPhaseDrainContainers
	}
}

func withoutSkipped(planned []PlannedGuest, guests []*models.PowerOperationGuest) []PlannedGuest {
	skipped := map[string]bool{}
	for _, guest := range guests {
		if guest.Status == models.PowerGuestStatusSkipped {
			skipped[guestKey(guest.GuestType, guest.GuestID)] = true
		}
	}
	kept := planned[:0]
	for _, guest := range planned {
		if !skipped[guestKey(guest.GuestType, guest.GuestID)] {
			kept = append(kept, guest)
		}
	}
	return kept
}

func guestKey(guestType string, guestID uint) string {
	return fmt.Sprintf("%s:%d", guestType, guestID)
}

func lastStep(guests []*models.PowerOperationGuest) int {
	last := 0
	for _, guest := range guests {
		last = max(last, guest.Step)
	}
	return last
}

func taskMessage(outcome string) string {
	switch outcome {
	case powerServiceInterfaces.StopOutcomeForced:
		return "forced_after_timeout"
	case powerServiceInterfaces.StopOutcomeAlreadyStopped:
		return "already_stopped"
	case powerServiceInterfaces.StopOutcomeStopped:
		return "completed"
	}
	return ""
}

func summarize(guests []*models.PowerOperationGuest) string {
	stopped, forced, skipped, handedOff, migrated := 0, 0, 0, 0, 0
	for _, guest := range guests {
		switch {
		case guest.Status == models.PowerGuestStatusSkipped:
			skipped++
		case guest.Status != models.PowerGuestStatusDone:
		case guest.Result == ResultHandedOff:
			handedOff++
		case guest.Result == ResultMigrated:
			migrated++
		case guest.Result == powerServiceInterfaces.StopOutcomeForced:
			stopped++
			forced++
		default:
			stopped++
		}
	}
	if stopped == 0 && skipped == 0 && handedOff == 0 && migrated == 0 {
		return "No guests were running."
	}
	var parts []string
	add := func(verb string, count int) {
		if len(parts) == 0 {
			parts = append(parts, fmt.Sprintf("%s %d %s", verb, count, plural(count, "guest", "guests")))
			return
		}
		parts = append(parts, fmt.Sprintf("%s %d", strings.ToLower(verb), count))
	}
	if handedOff > 0 {
		add("Handed off", handedOff)
	}
	if migrated > 0 {
		add("Migrated", migrated)
	}
	if stopped > 0 || len(parts) == 0 {
		add("Stopped", stopped)
		if forced > 0 {
			parts[len(parts)-1] += fmt.Sprintf(" (%d forced off)", forced)
		}
	}
	message := strings.Join(parts, ", ")
	if skipped > 0 {
		message += fmt.Sprintf("; skipped %d", skipped)
	}
	return message + "."
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func actionTitle(action string) string {
	switch action {
	case models.PowerActionReboot:
		return "Reboot"
	case models.PowerActionPoweroff:
		return "Shutdown"
	case models.PowerActionDrain:
		return "Guest drain"
	case models.PowerActionMaintenance:
		return "Maintenance"
	default:
		return "Host shutdown"
	}
}

func shutdownMessage(op *models.PowerOperation) string {
	requester := requesterUnsafe.ReplaceAllString(op.RequestedBy, "")
	if len(requester) > 64 {
		requester = requester[:64]
	}
	if requester == "" {
		requester = "an administrator"
	}
	verb := "Reboot"
	if op.Action == models.PowerActionPoweroff {
		verb = "Power off"
	}
	return fmt.Sprintf("%s requested by %s via Sylve", verb, requester)
}
