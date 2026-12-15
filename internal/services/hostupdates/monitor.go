// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package hostupdates

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func nextMonitoringRun(state models.HostUpdateState, after time.Time) (time.Time, error) {
	if state.CronExpr == "" {
		if !slices.Contains([]int{6, 12, 24}, state.IntervalHours) {
			return time.Time{}, fmt.Errorf("invalid_update_interval")
		}
		return after.Add(time.Duration(state.IntervalHours) * time.Hour).UTC(), nil
	}
	next, err := utils.NextCronTime(state.CronExpr, after)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid_update_cron")
	}
	return next, nil
}

func monitoringResultFresh(state models.HostUpdateState, checkedAt *time.Time, now time.Time) bool {
	if checkedAt == nil || checkedAt.After(now) {
		return false
	}
	next, err := nextMonitoringRun(state, *checkedAt)
	return err == nil && now.Before(next.Add(time.Hour))
}

func (s *Service) event(tx *gorm.DB, category, title, body, severity string, operationID uint, page string) error {
	hostname, _ := os.Hostname()
	metadata := map[string]string{
		"node":        hostname,
		"operationId": strconv.FormatUint(uint64(operationID), 10),
		"path":        "/" + hostname + "/system/updates/" + page,
	}
	return tx.Create(&models.HostUpdateEvent{
		ID:            uuid.NewString(),
		Kind:          "system.updates." + category + ".host",
		Title:         title,
		Body:          body,
		Severity:      severity,
		Metadata:      metadata,
		NextAttemptAt: time.Now().UTC(),
	}).Error
}

func (s *Service) storeAudit(inventory []pkgmanager.Package, report pkgmanager.Audit, operationID uint) error {
	now := time.Now().UTC()
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var state models.HostUpdateState
		if err := tx.First(&state, 1).Error; err != nil {
			return err
		}
		previous := map[[2]string]bool{}
		for _, pkg := range state.Audit.Packages {
			for _, advisory := range pkg.Advisories {
				previous[[2]string{pkg.Name, advisory.ID}] = true
			}
		}
		added := 0
		for _, pkg := range report.Packages {
			for _, advisory := range pkg.Advisories {
				key := [2]string{pkg.Name, advisory.ID}
				if !previous[key] {
					added++
				}
				delete(previous, key)
			}
		}
		resolved := len(previous)
		if err := tx.Model(&state).Select("Inventory", "InventoryAt", "Audit", "AuditAt", "AuditInventoryHash", "AuditError").Updates(&models.HostUpdateState{Inventory: inventory, InventoryAt: &now, Audit: report, AuditAt: &now, AuditInventoryHash: pkgmanager.AuditInventoryDigest(inventory)}).Error; err != nil {
			return err
		}
		if added > 0 || resolved > 0 {
			severity := "warning"
			if len(report.Packages) == 0 {
				severity = "info"
			}
			body := fmt.Sprintf("%d affected registered packages; %d newly observed advisories, %d no longer reported. This is not a complete base/kernel security assessment and does not audit an unregistered Sylve binary.", len(report.Packages), added, resolved)
			return s.event(tx, "vulnerabilities", "Host package vulnerabilities changed", body, severity, operationID, "audit")
		}
		return nil
	})
}

const reminderInterval = 7 * 24 * time.Hour

func remind(notified *time.Time, now time.Time) bool {
	return notified == nil || now.Sub(*notified) >= reminderInterval
}

func changes(count int) string {
	if count == 1 {
		return "1 package change is"
	}
	return fmt.Sprintf("%d package changes are", count)
}

func blockedSummary(reason string) string {
	value, detail, _ := strings.Cut(reason, ":")
	text := map[string]string{
		"host_base_transaction_unsupported":        "they remove or downgrade a base package",
		"host_base_branch_changed":                 "they move base to another release branch",
		"host_protected_package_change":            "they remove or downgrade pkg, Sylve or a base package",
		"host_base_package_locked":                 "a base package is locked",
		"protected_or_locked_package_change":       "they change a locked package",
		"host_package_manager_upgrade_unsupported": "they install a pkg version this Sylve doesn't support",
	}[value]
	if text == "" {
		return reason
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		text += " (" + detail + ")"
	}
	return text
}

func (s *Service) storeAvailable(inventory []pkgmanager.Package, plan pkgmanager.Plan, blocked string, operationID uint) error {
	now := time.Now().UTC()
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var state models.HostUpdateState
		if err := tx.First(&state, 1).Error; err != nil {
			return err
		}
		notified := state.AvailableNotifiedAt
		notify := len(plan.Changes) > 0 && remind(notified, now)
		if len(plan.Changes) == 0 {
			notified = nil
		} else if notify {
			notified = &now
		}
		if err := tx.Model(&state).Select("Inventory", "InventoryAt", "Available", "AvailableBlocked", "AvailableNotifiedAt", "CheckedAt", "CheckInventoryHash", "CheckError").Updates(&models.HostUpdateState{Inventory: inventory, InventoryAt: &now, Available: plan, AvailableBlocked: blocked, AvailableNotifiedAt: notified, CheckedAt: &now, CheckInventoryHash: pkgmanager.InventoryDigest(inventory)}).Error; err != nil {
			return err
		}
		if !notify {
			return nil
		}
		body := changes(len(plan.Changes)) + " available. Review them before installing; base and kernel updates can need a reboot."
		if blocked != "" {
			body = changes(len(plan.Changes)) + " available, but Sylve can't install them because " + blockedSummary(blocked) + ". Upgrade them with pkg on the command line."
		}
		return s.event(tx, "available", "Host package updates available", body, "info", operationID, "packages")
	})
}

func cancelled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, errCancelled)
}

func (s *Service) storeError(column string, err error) {
	if err != nil && !cancelled(err) {
		_ = s.DB.Model(&models.HostUpdateState{ID: 1}).Update(column, pkgmanager.Redact(err.Error())).Error
	}
}

type healthPart struct {
	count, failed          string
	down, up               string
	downBody, upBody, page string
}

var healthParts = map[string]healthPart{
	"check": {
		count: "failure_count", failed: "health_failed",
		down: "Host update monitoring unavailable", up: "Host update monitoring recovered",
		downBody: "Three or more update checks in a row failed. The last successful results are kept, but they may be out of date. ",
		upBody:   "Update checks are working again. Review the latest results.",
		page:     "history",
	},
	"audit": {
		count: "audit_failure_count", failed: "audit_health_failed",
		down: "Vulnerability audit unavailable", up: "Vulnerability audit recovered",
		downBody: "Three or more vulnerability audits in a row failed. The last successful findings are kept, but they may be out of date. ",
		upBody:   "Vulnerability audits are working again. Review the latest findings.",
		page:     "audit",
	},
}

func (s *Service) recordHealth(part string, failure error) error {
	if cancelled(failure) {
		return nil
	}
	health, ok := healthParts[part]
	if !ok {
		return fmt.Errorf("invalid_host_update_request")
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var state models.HostUpdateState
		if err := tx.First(&state, 1).Error; err != nil {
			return err
		}
		count, failed := state.FailureCount, state.HealthFailed
		if part == "audit" {
			count, failed = state.AuditFailureCount, state.AuditHealthFailed
		}
		if failure == nil {
			if failed {
				if err := s.event(tx, "health", health.up, health.upBody, "info", 0, health.page); err != nil {
					return err
				}
			}
			if count == 0 && !failed {
				return nil
			}
			return tx.Model(&state).Updates(map[string]any{health.count: 0, health.failed: false}).Error
		}
		count++
		if count >= 3 && !failed {
			if err := s.event(tx, "health", health.down, health.downBody+errorText(failure), "warning", 0, health.page); err != nil {
				return err
			}
			failed = true
		}
		return tx.Model(&state).Updates(map[string]any{health.count: count, health.failed: failed}).Error
	})
}

func (s *Service) StartMonitor() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.context.Done():
			return
		case <-ticker.C:
		}
		if err := s.reconcileAudits(); err != nil {
			logger.L.Warn().Err(err).Msg("host_update_audit_reconciliation_failed")
		}
		if err := s.schedule(); err != nil && !errors.Is(err, context.Canceled) {
			logger.L.Warn().Err(err).Msg("host_update_schedule_failed")
		}
		if err := s.dispatchEvents(s.context); err != nil && !errors.Is(err, context.Canceled) {
			logger.L.Warn().Err(err).Msg("host_update_notification_failed")
		}
		s.prune()
	}
}

func nextIntervalRun(anchor time.Time, interval time.Duration, now time.Time) time.Time {
	if anchor.After(now) {
		return anchor
	}
	return anchor.Add((now.Sub(anchor)/interval + 1) * interval)
}

func (s *Service) schedule() error {
	state, err := s.state()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if !state.Monitoring || (state.NextCheckAt != nil && state.NextCheckAt.After(now)) {
		return nil
	}
	due := s.DB.Model(&state).Where("monitoring = ? AND (next_check_at IS NULL OR next_check_at <= ?)", true, now)
	var open models.HostUpdatePlan
	if err = s.DB.Where("kind = ? AND applied_operation_id IS NULL AND expires_at > ?", "packages", now).Order("expires_at DESC").Limit(1).Find(&open).Error; err != nil {
		return err
	}
	if open.ID != "" {
		return due.Update("next_check_at", open.ExpiresAt.UTC().Add(time.Minute)).Error
	}
	updates := map[string]any{"last_attempt_at": now}
	var next time.Time
	if state.CronExpr == "" {
		if !slices.Contains([]int{6, 12, 24}, state.IntervalHours) {
			return fmt.Errorf("invalid_update_interval")
		}
		anchor := now
		if state.ScheduleAnchor != nil {
			anchor = state.ScheduleAnchor.UTC()
		} else if state.NextCheckAt != nil {
			anchor = state.NextCheckAt.UTC()
		}
		next = nextIntervalRun(anchor, time.Duration(state.IntervalHours)*time.Hour, now)
		updates["schedule_anchor"] = anchor
	} else if next, err = utils.NextCronTime(state.CronExpr, now); err != nil {
		return fmt.Errorf("invalid_update_cron")
	}
	updates["next_check_at"] = next
	claim := due.Where("interval_hours = ? AND COALESCE(cron_expr, '') = ?", state.IntervalHours, state.CronExpr).Updates(updates)
	if claim.Error != nil {
		return claim.Error
	}
	if claim.RowsAffected != 1 {
		return nil
	}
	_, err = s.Start(s.context, "check", Request{}, "host-update-monitor")
	if err != nil && code(err) == "host_update_in_progress" {
		if retry := now.Add(15 * time.Minute); retry.Before(next) {
			return s.DB.Model(&state).Where("monitoring = ? AND next_check_at = ?", true, next).Update("next_check_at", retry).Error
		}
		return nil
	}
	return err
}

func (s *Service) dispatchEvents(ctx context.Context) error {
	var events []models.HostUpdateEvent
	if err := s.DB.WithContext(ctx).Where("finished_at IS NULL AND next_attempt_at <= ?", time.Now().UTC()).Order("created_at ASC").Limit(20).Find(&events).Error; err != nil {
		return err
	}
	for _, event := range events {
		input := notifier.EventInput{Kind: event.Kind, Title: event.Title, Body: event.Body, Severity: event.Severity, Source: "system.updates", Fingerprint: event.ID, Metadata: event.Metadata}
		if !event.TargetsLoaded {
			targets, err := notifier.DeliveryTargets(ctx, input)
			if err != nil {
				return err
			}
			event.Targets, event.TargetsLoaded = targets, true
			if err = s.DB.Model(&event).Select("Targets", "TargetsLoaded").Updates(&event).Error; err != nil {
				return err
			}
		}
		completed := map[string]bool{}
		for _, target := range event.Delivered {
			completed[target] = true
		}
		for _, target := range event.Targets {
			if completed[target] {
				continue
			}
			_, err := notifier.EmitTarget(ctx, input, target)
			if err == nil || notifier.IsPermanentDeliveryError(err) {
				event.Delivered = append(event.Delivered, target)
				if err = s.DB.Model(&event).Select("Delivered").Updates(&event).Error; err != nil {
					return err
				}
			}
		}
		event.Attempts++
		event.NextAttemptAt = time.Now().UTC().Add(time.Duration(min(event.Attempts*event.Attempts, 360)) * time.Minute)
		if len(event.Targets) == len(event.Delivered) || event.Attempts >= 10 {
			now := time.Now().UTC()
			event.FinishedAt = &now
		}
		if err := s.DB.Model(&event).Select("Attempts", "NextAttemptAt", "FinishedAt").Updates(&event).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) prune() {
	cutoff := time.Now().UTC().Add(-30 * 24 * time.Hour)
	var operations []models.HostUpdateOperation
	if s.DB.Where("active IS NULL AND finished_at < ?", cutoff).Limit(20).Find(&operations).Error != nil {
		return
	}
	for _, op := range operations {
		if _, err := uuid.Parse(op.UUID); err != nil {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.directory, op.UUID)); err != nil {
			continue
		}
		_ = s.DB.Delete(&op).Error
	}
	_ = s.DB.Where("expires_at < ? AND NOT EXISTS (SELECT 1 FROM host_update_operations WHERE host_update_operations.plan_id = host_update_plans.id)", cutoff).Delete(&models.HostUpdatePlan{}).Error
	_ = s.DB.Where("finished_at < ?", cutoff).Delete(&models.HostUpdateEvent{}).Error
}
