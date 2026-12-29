// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package db

import (
	"context"
	"fmt"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"gorm.io/gorm"
)

const (
	BackupEventRetentionDays      = 90
	BackupEventMaxRows            = 10000
	ReplicationEventRetentionDays = 90
	ReplicationEventMaxRows       = 10000
)

func EnforceBackupEventRetention(db *gorm.DB, now time.Time) error {
	if !db.Migrator().HasTable(&clusterModels.BackupEvent{}) {
		return nil
	}

	cutoff := now.Add(-BackupEventRetentionDays * 24 * time.Hour)

	if err := db.
		Where("completed_at IS NOT NULL AND completed_at < ?", cutoff).
		Delete(&clusterModels.BackupEvent{}).
		Error; err != nil {
		return fmt.Errorf("failed_to_prune_expired_backup_events: %w", err)
	}

	var count int64
	if err := db.Model(&clusterModels.BackupEvent{}).Count(&count).Error; err != nil {
		return fmt.Errorf("failed_to_count_backup_events: %w", err)
	}

	if count <= BackupEventMaxRows {
		return nil
	}

	activeStatuses := []string{"queued", "running"}
	var activeCount int64
	if err := db.Model(&clusterModels.BackupEvent{}).
		Where("status IN ?", activeStatuses).
		Count(&activeCount).Error; err != nil {
		return fmt.Errorf("failed_to_count_active_backup_events: %w", err)
	}
	if activeCount >= int64(BackupEventMaxRows) {
		// Active work is observability state, not retention data. Never delete it
		// merely to satisfy a telemetry row cap.
		return nil
	}
	terminalBudget := BackupEventMaxRows - int(activeCount)
	if terminalBudget <= 0 {
		return nil
	}

	keepNewestTerminal := db.
		Model(&clusterModels.BackupEvent{}).
		Select("id").
		Where("status NOT IN ?", activeStatuses).
		Order("started_at DESC, id DESC").
		Limit(terminalBudget)

	if err := db.
		Where("status NOT IN ? AND id NOT IN (?)", activeStatuses, keepNewestTerminal).
		Delete(&clusterModels.BackupEvent{}).
		Error; err != nil {
		return fmt.Errorf("failed_to_enforce_backup_event_hard_cap: %w", err)
	}

	return nil
}

func EnforceReplicationEventRetention(db *gorm.DB, now time.Time) error {
	if !db.Migrator().HasTable(&clusterModels.ReplicationEvent{}) {
		return nil
	}

	cutoff := now.Add(-ReplicationEventRetentionDays * 24 * time.Hour)

	if err := db.
		Where("completed_at IS NOT NULL AND completed_at < ?", cutoff).
		Delete(&clusterModels.ReplicationEvent{}).
		Error; err != nil {
		return fmt.Errorf("failed_to_prune_expired_replication_events: %w", err)
	}

	var count int64
	if err := db.Model(&clusterModels.ReplicationEvent{}).Count(&count).Error; err != nil {
		return fmt.Errorf("failed_to_count_replication_events: %w", err)
	}

	if count <= ReplicationEventMaxRows {
		return nil
	}

	terminalReplicationStatuses := []string{"success", "failed", "degraded", "interrupted"}
	var replicationActive int64
	if err := db.Model(&clusterModels.ReplicationEvent{}).
		Where("status NOT IN ?", terminalReplicationStatuses).
		Count(&replicationActive).Error; err != nil {
		return fmt.Errorf("failed_to_count_active_replication_events: %w", err)
	}
	replicationBudget := ReplicationEventMaxRows - int(replicationActive)
	if replicationBudget <= 0 {
		return nil
	}

	keepNewest := db.
		Model(&clusterModels.ReplicationEvent{}).
		Select("id").
		Where("status IN ?", terminalReplicationStatuses).
		Order("started_at DESC, id DESC").
		Limit(replicationBudget)

	if err := db.
		Where("status IN ? AND id NOT IN (?)", terminalReplicationStatuses, keepNewest).
		Delete(&clusterModels.ReplicationEvent{}).
		Error; err != nil {
		return fmt.Errorf("failed_to_enforce_replication_event_hard_cap: %w", err)
	}

	return nil
}

func CleanupOrphanBackupEvents(db *gorm.DB) error {
	deleteResult := db.Where(
		"job_id IS NOT NULL AND status NOT IN ? AND job_id NOT IN (?)",
		[]string{"queued", "running"},
		db.Model(&clusterModels.BackupJob{}).Select("id"),
	).Delete(&clusterModels.BackupEvent{})
	if deleteResult.Error != nil {
		return deleteResult.Error
	}

	if deleteResult.RowsAffected > 0 {
		logger.L.Info().Int64("count", deleteResult.RowsAffected).Msg("Removed orphan backup events")
	}

	return nil
}

func CleanupOrphanReplicationEvents(db *gorm.DB) error {
	if !db.Migrator().HasTable(&clusterModels.ReplicationEvent{}) ||
		!db.Migrator().HasTable(&clusterModels.ReplicationPolicy{}) {
		return nil
	}

	deleteResult := db.Where(
		"policy_id IS NOT NULL AND policy_id NOT IN (?)",
		db.Model(&clusterModels.ReplicationPolicy{}).Select("id"),
	).Delete(&clusterModels.ReplicationEvent{})
	if deleteResult.Error != nil {
		return fmt.Errorf("failed_to_prune_orphan_replication_events: %w", deleteResult.Error)
	}

	if deleteResult.RowsAffected > 0 {
		logger.L.Info().Int64("count", deleteResult.RowsAffected).Msg("Removed orphan replication events")
	}

	return nil
}

func PruneJobs(db *gorm.DB) error {
	if err := CleanupOrphanBackupEvents(db); err != nil {
		return err
	}

	if err := EnforceBackupEventRetention(db, time.Now()); err != nil {
		return err
	}

	if err := CleanupOrphanReplicationEvents(db); err != nil {
		return err
	}

	if err := EnforceReplicationEventRetention(db, time.Now()); err != nil {
		return err
	}

	if err := EnforceAuditRecordRetention(db, time.Now()); err != nil {
		return err
	}

	if err := EnforceNotificationRetention(db, time.Now()); err != nil {
		return err
	}

	return nil
}

func StartPruneWorker(ctx context.Context, db *gorm.DB) {
	cleanup := func() {
		if err := PruneJobs(db); err != nil {
			logger.L.Error().Err(err).Msg("periodic_prune_jobs_failed")
		}
	}

	go func() {
		cleanup()

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				logger.L.Debug().Msg("Stopped prune worker")
				return
			case <-ticker.C:
				cleanup()
			}
		}
	}()
}
