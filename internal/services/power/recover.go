// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"fmt"
	"strings"

	"github.com/alchemillahq/sylve/internal/db/models"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	"gorm.io/gorm"
)

func (s *Service) Recover() error {
	var operations []models.PowerOperation
	if err := s.DB.Where("active IS NOT NULL").Find(&operations).Error; err != nil {
		return err
	}
	if len(operations) == 0 {
		return nil
	}
	current, err := s.bootID()
	if err != nil {
		logger.L.Warn().Err(err).Msg("host_power_boot_id_unavailable")
	}
	for i := range operations {
		if err := s.recoverOperation(&operations[i], current); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) recoverOperation(op *models.PowerOperation, currentBootID string) error {
	rebooted := op.BootID != "" && currentBootID != "" && op.BootID != currentBootID
	reachedHost := op.Phase == models.PowerPhaseHostCommand || op.Phase == models.PowerPhaseWaitingForHost

	status, severity, event := models.PowerStatusInterrupted, "warning", "interrupted"
	title := fmt.Sprintf("%s interrupted on %s", actionTitle(op.Action), s.hostLabel())
	message := "Sylve restarted before the operation finished; the host wasn't restarted."
	switch {
	case rebooted && reachedHost:
		status, severity, event = models.PowerStatusSuccess, "info", "completed"
		title, message = completionText(op.Action, s.hostLabel())
	case rebooted:
		message = "The host went down before every guest was stopped."
	}
	if op.Maintenance && status != models.PowerStatusSuccess {
		message += " The node stays in maintenance; start maintenance again to move or stop the remaining guests."
	}

	var guests []models.PowerOperationGuest
	if err := s.DB.Where("operation_id = ?", op.ID).Find(&guests).Error; err != nil {
		return err
	}
	forced := 0
	for _, guest := range guests {
		if guest.Result == powerServiceInterfaces.StopOutcomeForced {
			forced++
		}
	}
	if summary := strings.TrimSpace(op.Message); summary != "" && status == models.PowerStatusSuccess {
		message = message + " " + summary
	} else if forced > 0 {
		message = fmt.Sprintf("%s %d %s had to be forced off.", message, forced, plural(forced, "guest", "guests"))
	}

	now := s.now()
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.PowerOperationGuest{}).
			Where("operation_id = ? AND status = ?", op.ID, models.PowerGuestStatusRunning).
			Updates(map[string]any{"status": models.PowerGuestStatusFailed, "error": "interrupted", "finished_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.PowerOperationGuest{}).
			Where("operation_id = ? AND status = ?", op.ID, models.PowerGuestStatusPending).
			Update("status", models.PowerGuestStatusSkipped).Error; err != nil {
			return err
		}
		updates := map[string]any{"active": nil, "status": status, "message": message, "finished_at": now}
		if status == models.PowerStatusSuccess {
			updates["phase"] = models.PowerPhaseCompleted
		}
		return tx.Model(&models.PowerOperation{}).Where("id = ?", op.ID).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	op.Status, op.Message = status, message
	s.finalizeAudit(*op, status, "")
	s.notifyOperation(op, event, severity, title, message)
	return nil
}

func completionText(action, host string) (string, string) {
	switch action {
	case models.PowerActionReboot:
		return fmt.Sprintf("%s rebooted", host), "The host rebooted."
	case models.PowerActionPoweroff:
		return fmt.Sprintf("%s is back after a shutdown", host), "The host was powered off and has started again."
	default:
		return fmt.Sprintf("%s is back after a host shutdown", host), "The host shut down and has started again."
	}
}
