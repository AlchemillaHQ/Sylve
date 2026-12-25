// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zfs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	zfsModels "github.com/alchemillahq/sylve/internal/db/models/zfs"
	"github.com/alchemillahq/sylve/internal/db/replicationguard"
	zfsServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/zfs"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type retentionType string

const MaxPeriodicSnapshotJobDeleteItems = 1024

const (
	retentionNone   retentionType = "none"
	retentionSimple retentionType = "simple"
	retentionGFS    retentionType = "gfs"
)

var (
	ErrReservedSnapshotNamespace = errors.New("snapshot_namespace_reserved")
	ErrSnapshotCreationBlocked   = errors.New("snapshot_creation_blocked")
)

var reservedUserSnapshotPrefixes = []string{"ha_", "bk_", "sylve-migrate-", "sylve_create_"}

func validateUserSnapshotNamespace(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range reservedUserSnapshotPrefixes {
		if strings.HasPrefix(name, prefix) {
			return fmt.Errorf("%w:%s", ErrReservedSnapshotNamespace, prefix)
		}
	}
	return nil
}

func validatePeriodicSnapshotPrefix(prefix string) error {
	if err := validateUserSnapshotNamespace(prefix); err != nil {
		return err
	}
	// Periodic names append a dash. This also reserves the exact
	// "sylve-migrate" prefix, whose generated names enter that namespace.
	return validateUserSnapshotNamespace(prefix + "-")
}

func validatePeriodicSnapshotSchedule(interval int, cronExpr string) error {
	if (interval == 0 && cronExpr == "") || (interval != 0 && cronExpr != "") {
		return classifyError(ErrInvalidRequest, "invalid_schedule: specify either interval or cronExpr")
	}
	if interval < 0 {
		return classifyError(ErrInvalidRequest, "invalid_schedule: interval must be greater than zero")
	}
	if cronExpr != "" {
		if _, err := cron.ParseStandard(cronExpr); err != nil {
			return classifyError(ErrInvalidRequest, "invalid_schedule: %v", err)
		}
	}
	return nil
}

type periodicSnapshotScheduleState struct {
	shouldRun   bool
	runAtLocal  time.Time
	nextAtLocal time.Time
}

func periodicSnapshotScheduleAt(
	job zfsModels.PeriodicSnapshot,
	now time.Time,
) (periodicSnapshotScheduleState, error) {
	var state periodicSnapshotScheduleState
	nowLocal := now.In(time.Local)

	if job.CronExpr != "" {
		sched, err := cron.ParseStandard(job.CronExpr)
		if err != nil {
			return state, err
		}

		start := nowLocal.Add(-48 * time.Hour)
		if !job.LastRunAt.IsZero() {
			lastRunLocal := job.LastRunAt.In(time.Local)
			if lastRunLocal.After(start) && !lastRunLocal.After(nowLocal) {
				start = lastRunLocal
			}
		}

		occurrence := sched.Next(start)
		var last time.Time
		for !occurrence.IsZero() && !occurrence.After(nowLocal) {
			last = occurrence
			occurrence = sched.Next(occurrence)
		}

		state.nextAtLocal = occurrence
		if !last.IsZero() && (job.LastRunAt.IsZero() || last.After(job.LastRunAt)) {
			state.shouldRun = true
			state.runAtLocal = last
		}
		return state, nil
	}

	if job.Interval <= 0 {
		return state, fmt.Errorf("no valid interval or cronExpr")
	}

	interval := time.Duration(job.Interval) * time.Second
	if job.LastRunAt.IsZero() {
		state.shouldRun = true
		state.runAtLocal = nowLocal.Truncate(interval)
		state.nextAtLocal = state.runAtLocal.Add(interval)
		return state, nil
	}

	lastLocal := job.LastRunAt.In(time.Local)
	elapsed := nowLocal.Sub(lastLocal)
	if elapsed >= interval {
		missedIntervals := elapsed / interval
		state.shouldRun = true
		state.runAtLocal = lastLocal.Add(missedIntervals * interval)
		state.nextAtLocal = state.runAtLocal.Add(interval)
		return state, nil
	}

	state.nextAtLocal = lastLocal.Add(interval)
	return state, nil
}

func snapshotScopeContains(dataset, protectedRoot string, recursive bool) bool {
	dataset = normalizedMutationDataset(dataset)
	protectedRoot = normalizedMutationDataset(protectedRoot)
	if dataset == "" || protectedRoot == "" {
		return false
	}
	if dataset == protectedRoot || strings.HasPrefix(dataset, protectedRoot+"/") {
		return true
	}
	return recursive && strings.HasPrefix(protectedRoot, dataset+"/")
}

func (s *Service) requireUserSnapshotCreationAllowed(
	ctx context.Context,
	dataset string,
	recursive bool,
) error {
	if s == nil || s.DB == nil {
		return fmt.Errorf("snapshot_creation_guard_unavailable")
	}
	dataset = normalizedMutationDataset(dataset)
	if dataset == "" {
		return fmt.Errorf("snapshot_creation_dataset_required")
	}
	if err := s.requireCreationDatasetMutationAllowed(ctx, dataset); err != nil {
		return err
	}

	if replicationguard.GuestOperationSchemaReady(s.DB) {
		var operations []clusterModels.ReplicationGuestOperation
		if err := s.DB.Find(&operations).Error; err != nil {
			return fmt.Errorf("snapshot_guest_operation_lookup_failed: %w", err)
		}
		guests := make([]clusterModels.ReplicationPolicy, 0, len(operations))
		for _, operation := range operations {
			guests = append(guests, clusterModels.ReplicationPolicy{
				GuestType: operation.GuestType,
				GuestID:   operation.GuestID,
			})
		}
		roots, err := s.protectedReplicationDatasetRoots(guests)
		if err != nil {
			return err
		}
		for _, root := range roots {
			if snapshotScopeContains(dataset, root, recursive) {
				return fmt.Errorf("%w:guest_operation:%s", ErrSnapshotCreationBlocked, root)
			}
		}
	}

	var restore clusterModels.BackupEvent
	result := s.DB.Select("id").
		Where("mode = ? AND status = ?", "restore", "running").
		Limit(1).Find(&restore)
	if result.Error != nil {
		return fmt.Errorf("snapshot_restore_lookup_failed: %w", result.Error)
	}
	if result.RowsAffected != 0 {
		return fmt.Errorf("%w:restore:%d", ErrSnapshotCreationBlocked, restore.ID)
	}

	args := []string{"get", "-H", "-o", "name,property,value"}
	if recursive {
		args = append(args, "-r")
	}
	args = append(args, "-t", "filesystem,volume", "sylve:replication-role,readonly", dataset)
	output, err := utils.RunCommandWithContext(ctx, "zfs", args...)
	if err != nil {
		return fmt.Errorf("snapshot_replication_provenance_lookup_failed: %w", err)
	}
	type provenanceState struct{ role, readonly string }
	states := make(map[string]provenanceState)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			continue
		}
		state := states[fields[0]]
		switch fields[1] {
		case "sylve:replication-role":
			state.role = fields[2]
		case "readonly":
			state.readonly = fields[2]
		}
		states[fields[0]] = state
	}
	for _, state := range states {
		if strings.EqualFold(state.role, "standby") && state.readonly == "on" {
			return fmt.Errorf("%w:ha_standby:%s", ErrSnapshotCreationBlocked, dataset)
		}
	}

	return nil
}

type retentionValues struct {
	KeepLast, MaxAgeDays              int
	KeepHourly, KeepDaily, KeepWeekly int
	KeepMonthly, KeepYearly           int
}

func (s *Service) CreateSnapshot(ctx context.Context, guid string, name string, recursive bool) error {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()
	guid = strings.TrimSpace(guid)
	name = strings.TrimSpace(name)
	if guid == "" || name == "" {
		return classifyError(ErrInvalidRequest, "snapshot_guid_and_name_required")
	}
	if err := validateUserSnapshotNamespace(name); err != nil {
		return err
	}

	dataset, err := s.DatasetByGUID(ctx, guid)
	if err != nil || dataset == nil {
		return datasetLookupError(err, "dataset_with_guid_%s_not_found", guid)
	}
	if err := s.requireUserSnapshotCreationAllowed(ctx, dataset.Name, recursive); err != nil {
		return err
	}

	shot, err := dataset.Snapshot(ctx, name, recursive)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return classifyError(ErrConflict, "%v", err)
		}
		return err
	}

	if shot == nil || shot.Name != dataset.Name+"@"+name {
		return fmt.Errorf("snapshot_creation_failed")
	}

	s.SignalDSChange(shot.Pool, shot.Name, "snapshot", "create")

	return nil
}

func (s *Service) snapshotForMutation(ctx context.Context, guid, name string) (*gzfs.Dataset, error) {
	guid = strings.TrimSpace(guid)
	if guid == "" {
		return nil, classifyError(ErrInvalidRequest, "snapshot_guid_required")
	}
	if name == "" {
		snapshots, err := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeSnapshot, true)
		if err != nil {
			return nil, err
		}
		for _, snapshot := range snapshots {
			if snapshot.Name == "" || snapshot.GUID == "" || snapshot.Type != gzfs.DatasetTypeSnapshot {
				return nil, fmt.Errorf("incomplete_snapshot_identity_in_zfs_list")
			}
			if snapshot.GUID != guid {
				continue
			}
			if name != "" {
				return nil, classifyError(ErrConflict, "snapshot_guid_%s_is_ambiguous: full_snapshot_name_required", guid)
			}
			name = snapshot.Name
		}
		if name == "" {
			return nil, datasetLookupError(nil, "snapshot_with_guid_%s_not_found", guid)
		}
	}
	datasetName, snapshotName, hasSnapshot := strings.Cut(name, "@")
	if !hasSnapshot || datasetName == "" || snapshotName == "" || strings.Contains(snapshotName, "@") ||
		strings.HasPrefix(name, "-") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, classifyError(ErrInvalidRequest, "invalid_snapshot_name")
	}
	dataset, err := s.GZFS.ZFS.Get(ctx, name, false)
	if err != nil || dataset == nil || dataset.Type != gzfs.DatasetTypeSnapshot {
		return nil, datasetLookupError(err, "snapshot_%s_not_found", name)
	}
	if dataset.Name != name || dataset.GUID != guid {
		return nil, classifyError(ErrConflict, "dataset_identity_changed_for_%s", name)
	}
	return dataset, nil
}

func (s *Service) DeleteSnapshot(ctx context.Context, guid, name string, recursive bool) error {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	dataset, err := s.snapshotForMutation(ctx, guid, name)
	if err != nil {
		return err
	}
	if err := s.RequireReplicationDatasetMutationAllowed(ctx, dataset.Name); err != nil {
		return err
	}

	err = dataset.Destroy(ctx, recursive, false)

	if err != nil {
		return err
	}

	s.SignalDSChange(dataset.Pool, dataset.Name, "snapshot", "delete")

	return nil
}

func (s *Service) GetPeriodicSnapshots() ([]zfsModels.PeriodicSnapshot, error) {
	var snapshots []zfsModels.PeriodicSnapshot

	if err := s.DB.Find(&snapshots).Error; err != nil {
		return nil, err
	}

	now := time.Now()
	for i := range snapshots {
		schedule, err := periodicSnapshotScheduleAt(snapshots[i], now)
		if err != nil {
			continue
		}
		nextAtLocal := schedule.nextAtLocal
		if schedule.shouldRun {
			nextAtLocal = schedule.runAtLocal
		}
		if nextAtLocal.IsZero() {
			continue
		}
		nextRunAt := nextAtLocal.UTC()
		snapshots[i].NextRunAt = &nextRunAt
	}

	return snapshots, nil
}

func validateAndNormalizeRetention(req any, t string) (retentionType, retentionValues, error) {
	var keepLast, maxAgeDays, keepHourly, keepDaily, keepWeekly, keepMonthly, keepYearly *int
	var requestedType *string

	switch t {
	case "create":
		r := req.(zfsServiceInterfaces.CreatePeriodicSnapshotJobRequest)
		requestedType = r.RetentionType
		keepLast = r.KeepLast
		maxAgeDays = r.MaxAgeDays
		keepHourly = r.KeepHourly
		keepDaily = r.KeepDaily
		keepWeekly = r.KeepWeekly
		keepMonthly = r.KeepMonthly
		keepYearly = r.KeepYearly
	case "modify":
		r := req.(zfsServiceInterfaces.ModifyPeriodicSnapshotRetentionRequest)
		requestedType = r.RetentionType
		keepLast = r.KeepLast
		maxAgeDays = r.MaxAgeDays
		keepHourly = r.KeepHourly
		keepDaily = r.KeepDaily
		keepWeekly = r.KeepWeekly
		keepMonthly = r.KeepMonthly
		keepYearly = r.KeepYearly
	default:
		return "", retentionValues{}, classifyError(ErrInvalidRequest, "invalid_request_type")
	}

	gfsPresent := keepHourly != nil || keepDaily != nil ||
		keepWeekly != nil || keepMonthly != nil || keepYearly != nil

	val := retentionValues{
		KeepLast:    utils.IntOrZero(keepLast),
		MaxAgeDays:  utils.IntOrZero(maxAgeDays),
		KeepHourly:  utils.IntOrZero(keepHourly),
		KeepDaily:   utils.IntOrZero(keepDaily),
		KeepWeekly:  utils.IntOrZero(keepWeekly),
		KeepMonthly: utils.IntOrZero(keepMonthly),
		KeepYearly:  utils.IntOrZero(keepYearly),
	}

	for _, v := range []int{
		val.KeepLast, val.MaxAgeDays,
		val.KeepHourly, val.KeepDaily, val.KeepWeekly, val.KeepMonthly, val.KeepYearly,
	} {
		if v < 0 {
			return "", retentionValues{}, classifyError(ErrInvalidRequest, "invalid_retention: values must be >= 0")
		}
	}

	gfsPositive := val.KeepHourly > 0 || val.KeepDaily > 0 || val.KeepWeekly > 0 ||
		val.KeepMonthly > 0 || val.KeepYearly > 0

	if requestedType != nil {
		mode := retentionType(strings.ToLower(strings.TrimSpace(*requestedType)))
		switch mode {
		case retentionNone:
			if val.KeepLast > 0 || val.MaxAgeDays > 0 || gfsPositive {
				return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_none_cannot_include_values")
			}
			return retentionNone, val, nil
		case retentionSimple:
			if gfsPositive {
				return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_conflict: simple retention cannot include GFS values")
			}
			if val.KeepLast == 0 && val.MaxAgeDays == 0 {
				return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_requires_positive_value")
			}
			return retentionSimple, val, nil
		case retentionGFS:
			if val.MaxAgeDays > 0 {
				return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_conflict: GFS retention cannot include maxAgeDays")
			}
			if val.KeepLast == 0 && !gfsPositive {
				return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_requires_positive_value")
			}
			return retentionGFS, val, nil
		default:
			return "", retentionValues{}, classifyError(ErrInvalidRequest, "invalid_retention_type")
		}
	}

	// Backward-compatible inference for clients that do not send retentionType.
	if gfsPositive || (gfsPresent && val.KeepLast > 0 && val.MaxAgeDays == 0) {
		if val.MaxAgeDays > 0 {
			return "", retentionValues{}, classifyError(ErrInvalidRequest, "retention_conflict: GFS retention cannot include maxAgeDays")
		}
		return retentionGFS, val, nil
	}
	if val.KeepLast > 0 || val.MaxAgeDays > 0 {
		return retentionSimple, val, nil
	}

	return retentionNone, val, nil
}

func (s *Service) AddPeriodicSnapshot(ctx context.Context, req zfsServiceInterfaces.CreatePeriodicSnapshotJobRequest) error {
	req.GUID = strings.TrimSpace(req.GUID)
	req.Prefix = strings.TrimSpace(req.Prefix)
	if req.GUID == "" || req.Prefix == "" {
		return classifyError(ErrInvalidRequest, "periodic_snapshot_guid_and_prefix_required")
	}
	if err := validatePeriodicSnapshotPrefix(req.Prefix); err != nil {
		return err
	}

	var interval int
	if req.Interval != nil {
		interval = *req.Interval
	}
	cronExpr := strings.TrimSpace(req.CronExpr)

	var recursive bool
	if req.Recursive != nil {
		recursive = *req.Recursive
	}

	if err := validatePeriodicSnapshotSchedule(interval, cronExpr); err != nil {
		return err
	}

	_, rvals, err := validateAndNormalizeRetention(req, "create")
	if err != nil {
		return err
	}

	var samePrefix int64
	if err := s.DB.Model(&zfsModels.PeriodicSnapshot{}).
		Where("guid = ? AND prefix = ?", req.GUID, req.Prefix).
		Count(&samePrefix).Error; err != nil {
		return err
	}
	if samePrefix > 0 {
		return classifyError(ErrConflict, "periodic_snapshot_prefix_in_use")
	}

	ds, err := s.DatasetByGUID(ctx, req.GUID)
	if err != nil || ds == nil {
		return datasetLookupError(err, "dataset_with_guid_not_found")
	}

	snapshot := zfsModels.PeriodicSnapshot{
		GUID:      req.GUID,
		Prefix:    req.Prefix,
		Recursive: recursive,
		Interval:  interval,
		CronExpr:  cronExpr,
		Pool:      ds.Pool,

		KeepLast:   rvals.KeepLast,
		MaxAgeDays: rvals.MaxAgeDays,

		KeepHourly:  rvals.KeepHourly,
		KeepDaily:   rvals.KeepDaily,
		KeepWeekly:  rvals.KeepWeekly,
		KeepMonthly: rvals.KeepMonthly,
		KeepYearly:  rvals.KeepYearly,
	}

	if err := s.DB.Create(&snapshot).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique") {
			return classifyError(ErrConflict, "%v", err)
		}
		return err
	}

	if interval > 0 && cronExpr == "" {
		seedLocal := utils.ComputeLocalBoundary(interval, time.Now())
		name := req.Prefix + "-" + seedLocal.Format("2006-01-02-15-04")

		if err := s.requireUserSnapshotCreationAllowed(ctx, ds.Name, recursive); err != nil {
			logger.L.Debug().Err(err).Msgf("Skipping initial snapshot for job %s", snapshot.GUID)
			return nil
		}

		full := ds.Name + "@" + name
		exists, _ := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeSnapshot, false, full)

		if exists == nil || len(exists) == 0 {
			isnap, err := ds.Snapshot(ctx, name, recursive)
			if err != nil || isnap == nil || isnap.Name != full {
				logger.L.Warn().Err(err).Msgf("Failed to create initial snapshot %s", full)
				return nil
			}

			logger.L.Debug().Msgf("Initial boundary snapshot created: %s", full)
			s.SignalDSChange(isnap.Pool, isnap.Name, "snapshot", "create")
		}

		executedAt := time.Now().UTC()
		if err := s.DB.Model(&snapshot).Updates(map[string]interface{}{
			"LastRunAt":      seedLocal.UTC(),
			"LastExecutedAt": executedAt,
		}).Error; err != nil {
			logger.L.Warn().Err(err).Msgf("Failed to seed LastRunAt for snapshot job %s", snapshot.GUID)
		}
	}

	return nil
}

func (s *Service) ModifyPeriodicSnapshotRetention(
	ctx context.Context,
	id uint,
	req zfsServiceInterfaces.ModifyPeriodicSnapshotRetentionRequest,
) error {
	retentionPresent := req.RetentionType != nil || req.KeepLast != nil || req.MaxAgeDays != nil ||
		req.KeepHourly != nil || req.KeepDaily != nil || req.KeepWeekly != nil ||
		req.KeepMonthly != nil || req.KeepYearly != nil
	schedulePresent := req.Interval != nil || req.CronExpr != nil
	if !retentionPresent && !schedulePresent {
		return classifyError(ErrInvalidRequest, "no_periodic_snapshot_changes_provided")
	}

	var (
		rtype retentionType
		rvals retentionValues
		err   error
	)
	if retentionPresent {
		rtype, rvals, err = validateAndNormalizeRetention(req, "modify")
		if err != nil {
			return err
		}
	}

	var job zfsModels.PeriodicSnapshot
	if err := s.DB.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", id).
		First(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return classifyError(ErrSnapshotJobNotFound, "periodic_snapshot_job_%d_not_found", id)
		}
		return err
	}

	updates := map[string]interface{}{}
	if schedulePresent {
		interval := job.Interval
		cronExpr := job.CronExpr
		if req.Interval != nil {
			interval = *req.Interval
		}
		if req.CronExpr != nil {
			cronExpr = strings.TrimSpace(*req.CronExpr)
		}
		if err := validatePeriodicSnapshotSchedule(interval, cronExpr); err != nil {
			return err
		}
		if interval != job.Interval || cronExpr != job.CronExpr {
			updates["Interval"] = interval
			updates["CronExpr"] = cronExpr
		}
	}

	if retentionPresent && req.KeepLast != nil {
		updates["KeepLast"] = rvals.KeepLast
	}
	if retentionPresent && req.MaxAgeDays != nil {
		updates["MaxAgeDays"] = rvals.MaxAgeDays
	}
	if retentionPresent && req.KeepHourly != nil {
		updates["KeepHourly"] = rvals.KeepHourly
	}
	if retentionPresent && req.KeepDaily != nil {
		updates["KeepDaily"] = rvals.KeepDaily
	}
	if retentionPresent && req.KeepWeekly != nil {
		updates["KeepWeekly"] = rvals.KeepWeekly
	}
	if retentionPresent && req.KeepMonthly != nil {
		updates["KeepMonthly"] = rvals.KeepMonthly
	}
	if retentionPresent && req.KeepYearly != nil {
		updates["KeepYearly"] = rvals.KeepYearly
	}

	if retentionPresent {
		if req.RetentionType != nil {
			switch rtype {
			case retentionNone:
				updates["KeepLast"] = 0
				updates["MaxAgeDays"] = 0
				updates["KeepHourly"] = 0
				updates["KeepDaily"] = 0
				updates["KeepWeekly"] = 0
				updates["KeepMonthly"] = 0
				updates["KeepYearly"] = 0
			case retentionSimple:
				updates["KeepLast"] = rvals.KeepLast
				updates["MaxAgeDays"] = rvals.MaxAgeDays
				updates["KeepHourly"] = 0
				updates["KeepDaily"] = 0
				updates["KeepWeekly"] = 0
				updates["KeepMonthly"] = 0
				updates["KeepYearly"] = 0
			case retentionGFS:
				updates["KeepLast"] = rvals.KeepLast
				updates["MaxAgeDays"] = 0
				updates["KeepHourly"] = rvals.KeepHourly
				updates["KeepDaily"] = rvals.KeepDaily
				updates["KeepWeekly"] = rvals.KeepWeekly
				updates["KeepMonthly"] = rvals.KeepMonthly
				updates["KeepYearly"] = rvals.KeepYearly
			}
		} else {
			switch rtype {
			case retentionSimple:
				updates["KeepHourly"] = 0
				updates["KeepDaily"] = 0
				updates["KeepWeekly"] = 0
				updates["KeepMonthly"] = 0
				updates["KeepYearly"] = 0
			case retentionGFS:
				updates["MaxAgeDays"] = 0
			}
		}
	}

	if len(updates) == 0 {
		return nil
	}

	if err := s.DB.WithContext(ctx).Model(&job).Updates(updates).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique") {
			return classifyError(ErrConflict, "%v", err)
		}
		return err
	}
	return nil
}

func normalizePeriodicSnapshotJobIDs(ids []uint) ([]uint, error) {
	if len(ids) == 0 || len(ids) > MaxPeriodicSnapshotJobDeleteItems {
		return nil, classifyError(
			ErrInvalidRequest,
			"periodic_snapshot_job_delete_size_must_be_between_1_and_%d",
			MaxPeriodicSnapshotJobDeleteItems,
		)
	}

	normalized := append([]uint(nil), ids...)
	seen := make(map[uint]struct{}, len(normalized))
	for _, id := range normalized {
		if id == 0 {
			return nil, classifyError(ErrInvalidRequest, "periodic_snapshot_job_id_must_be_positive")
		}
		if _, exists := seen[id]; exists {
			return nil, classifyError(ErrInvalidRequest, "duplicate_periodic_snapshot_job_id_%d", id)
		}
		seen[id] = struct{}{}
	}

	return normalized, nil
}

func (s *Service) DeletePeriodicSnapshot(ctx context.Context, id uint) error {
	return s.BulkDeletePeriodicSnapshots(ctx, []uint{id})
}

func (s *Service) BulkDeletePeriodicSnapshots(ctx context.Context, ids []uint) error {
	ids, err := normalizePeriodicSnapshotJobIDs(ids)
	if err != nil {
		return err
	}

	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var snapshots []zfsModels.PeriodicSnapshot
		if err := tx.Select("id").Where("id IN ?", ids).Find(&snapshots).Error; err != nil {
			return err
		}

		found := make(map[uint]struct{}, len(snapshots))
		for _, snapshot := range snapshots {
			found[snapshot.ID] = struct{}{}
		}
		for _, id := range ids {
			if _, exists := found[id]; !exists {
				return classifyError(ErrSnapshotJobNotFound, "periodic_snapshot_job_%d_not_found", id)
			}
		}

		result := tx.Where("id IN ?", ids).Delete(&zfsModels.PeriodicSnapshot{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return fmt.Errorf(
				"periodic snapshot job delete count mismatch: got %d want %d",
				result.RowsAffected,
				len(ids),
			)
		}

		return nil
	})
}

func parseSnapshotTime(dsName, prefix, snapName string) (time.Time, bool) {
	const snapTimeLayout = "2006-01-02-15-04"

	p := dsName + "@"
	if !strings.HasPrefix(snapName, p) {
		return time.Time{}, false
	}

	short := strings.TrimPrefix(snapName, p)
	if !strings.HasPrefix(short, prefix+"-") {
		return time.Time{}, false
	}

	ts := strings.TrimPrefix(short, prefix+"-")
	t, err := time.ParseInLocation(snapTimeLayout, ts, time.Local)
	if err != nil {
		return time.Time{}, false
	}

	return t, true
}

func (s *Service) pruneSnapshots(
	ctx context.Context,
	job zfsModels.PeriodicSnapshot,
) {
	if job.KeepLast == 0 &&
		job.MaxAgeDays == 0 &&
		job.KeepHourly == 0 &&
		job.KeepDaily == 0 &&
		job.KeepWeekly == 0 &&
		job.KeepMonthly == 0 &&
		job.KeepYearly == 0 {
		return
	}
	dataset, err := s.DatasetByGUID(ctx, job.GUID)
	if err != nil || dataset == nil {
		logger.L.Debug().Err(err).Msgf("Dataset unavailable for pruning %s", job.GUID)
		return
	}

	now := time.Now()

	var snaps []zfsServiceInterfaces.RetentionSnapInfo

	prefixShots, err := s.GZFS.ZFS.ListWithPrefix(ctx, gzfs.DatasetTypeSnapshot, dataset.Name, false)
	if err != nil {
		logger.L.Debug().Err(err).Msgf("Failed to list snapshots for pruning %s", job.GUID)
		return
	}

	if len(prefixShots) == 0 {
		return
	}

	for _, ds := range prefixShots {
		if t, ok := parseSnapshotTime(dataset.Name, job.Prefix, ds.Name); ok {
			snaps = append(snaps, zfsServiceInterfaces.RetentionSnapInfo{
				Name:    ds.Name,
				Dataset: ds,
				Time:    t,
			})
		}
	}

	sort.Slice(snaps, func(i, j int) bool { return snaps[i].Time.After(snaps[j].Time) })

	type key = *gzfs.Dataset
	keepers := make(map[key]struct{})
	add := func(snap zfsServiceInterfaces.RetentionSnapInfo) {
		if snap.Dataset != nil {
			keepers[snap.Dataset] = struct{}{}
		}
	}

	if job.KeepLast > 0 {
		for i := 0; i < len(snaps) && i < job.KeepLast; i++ {
			add(snaps[i])
		}
	}

	fillBucket := func(n int, makeKey func(time.Time) string) {
		if n <= 0 {
			return
		}
		seen := make(map[string]struct{})
		for _, sn := range snaps {
			k := makeKey(sn.Time.UTC())
			if _, ok := seen[k]; ok {
				continue
			}
			add(sn)
			seen[k] = struct{}{}
			if len(seen) >= n {
				break
			}
		}
	}

	fillBucket(job.KeepHourly, func(t time.Time) string {
		return t.Truncate(time.Hour).Format("2006-01-02-15")
	})

	fillBucket(job.KeepDaily, func(t time.Time) string {
		y, m, d := t.Date()
		return fmt.Sprintf("%04d-%02d-%02d", y, m, d)
	})

	fillBucket(job.KeepWeekly, func(t time.Time) string {
		year, week := t.ISOWeek()
		return fmt.Sprintf("W%04d-%02d", year, week)
	})

	fillBucket(job.KeepMonthly, func(t time.Time) string {
		y, m, _ := t.Date()
		return fmt.Sprintf("%04d-%02d", y, m)
	})

	fillBucket(job.KeepYearly, func(t time.Time) string {
		return fmt.Sprintf("%04d", t.Year())
	})

	useAge := job.MaxAgeDays > 0
	var cutoff time.Time
	if useAge {
		cutoff = now.AddDate(0, 0, -job.MaxAgeDays)
	}

	for i := len(snaps) - 1; i >= 0; i-- {
		sn := snaps[i]

		if sn.Dataset != nil {
			if _, ok := keepers[sn.Dataset]; ok {
				continue
			}
		}

		if useAge && sn.Time.After(cutoff) {
			logger.L.Debug().Msgf("Keep (younger than MaxAgeDays): %s", sn.Name)
			continue
		}

		if sn.Dataset == nil {
			logger.L.Debug().Msgf("Skip prune (nil dataset) %s", sn.Name)
			continue
		}

		snapshot, err := s.snapshotForMutation(ctx, sn.Dataset.GUID, sn.Name)
		if err != nil {
			logger.L.Debug().Err(err).Msgf("Failed to recheck snapshot %s", sn.Name)
			continue
		}
		err = snapshot.Destroy(ctx, job.Recursive, false)
		if err != nil {
			logger.L.Debug().Err(err).Msgf("Failed to prune snapshot %s", sn.Name)
			continue
		}

		logger.L.Debug().Msgf("Pruned snapshot %s", sn.Name)
	}

	if len(snaps) > 0 {
		s.SignalDSChange(dataset.Pool, "", "snapshot", "prune")
	}
}

func (s *Service) runPeriodicSnapshot(ctx context.Context, job zfsModels.PeriodicSnapshot, nowLocal time.Time) bool {
	schedule, err := periodicSnapshotScheduleAt(job, nowLocal)
	if err != nil {
		logger.L.Debug().Err(err).Msgf("Skipping job %s with invalid schedule", job.GUID)
		return false
	}
	if !schedule.shouldRun {
		return false
	}
	runAtLocal := schedule.runAtLocal
	if err := validatePeriodicSnapshotPrefix(job.Prefix); err != nil {
		logger.L.Debug().Err(err).Msgf("Skipping snapshot job %s with reserved prefix", job.GUID)
		return false
	}

	persistTime := runAtLocal.UTC()
	if job.CronExpr != "" {
		persistTime = runAtLocal
	}

	name := job.Prefix + "-" + runAtLocal.Format("2006-01-02-15-04")
	dataset, err := s.DatasetByGUID(ctx, job.GUID)
	if err != nil || dataset == nil {
		logger.L.Debug().Err(err).Msgf("Dataset unavailable for snapshot job %s", job.GUID)
		return false
	}
	if err := s.requireUserSnapshotCreationAllowed(ctx, dataset.Name, job.Recursive); err != nil {
		logger.L.Debug().Err(err).Msgf("Skipping snapshot job %s", job.GUID)
		return false
	}

	full := dataset.Name + "@" + name
	exists, err := s.GZFS.ZFS.Get(ctx, full, false)
	if err != nil && !gzfsCommandReportsMissingResource(err) {
		logger.L.Debug().Err(err).Msgf("Failed to inspect snapshot %s", full)
		return false
	}
	if exists == nil {
		snap, err := dataset.Snapshot(ctx, name, job.Recursive)
		if err != nil || snap == nil || snap.Name != full {
			logger.L.Debug().Err(err).Msgf("Failed to create snapshot for %s", job.GUID)
			return false
		}
		s.SignalDSChange(snap.Pool, snap.Name, "snapshot", "create")
		logger.L.Debug().Msgf("Snapshot %s created", full)
	} else {
		logger.L.Debug().Msgf("Snapshot %s already exists", name)
	}

	executedAt := time.Now().UTC()
	if err := s.DB.WithContext(ctx).Model(&job).Updates(map[string]interface{}{
		"LastRunAt":      persistTime,
		"LastExecutedAt": executedAt,
	}).Error; err != nil {
		logger.L.Debug().Err(err).Msgf("Failed to update LastRunAt for %d", job.ID)
	}
	return exists == nil
}

func (s *Service) StartSnapshotScheduler(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				var snapshotJobs []zfsModels.PeriodicSnapshot
				if err := s.DB.WithContext(ctx).Find(&snapshotJobs).Error; err != nil {
					logger.L.Debug().Err(err).Msg("Failed to load snapshotJobs")
					continue
				}
				nowLocal := time.Now()
				for _, job := range snapshotJobs {
					if s.runPeriodicSnapshot(ctx, job, nowLocal) {
						go s.pruneSnapshots(ctx, job)
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *Service) RollbackSnapshot(ctx context.Context, guid, name string, destroyMoreRecent bool, expectedNewer []string) error {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	dataset, err := s.snapshotForMutation(ctx, guid, name)
	if err != nil {
		return err
	}
	release, err := s.guardDownloadStorageMutation(ctx, dataset.Name)
	if err != nil {
		return err
	}
	defer release()

	if err := s.RequireReplicationDatasetMutationAllowed(ctx, dataset.Name); err != nil {
		return err
	}
	parentName, _, _ := strings.Cut(dataset.Name, "@")
	if isSylveManagedDataset(parentName) {
		return classifyError(ErrConflict, "cannot_roll_back_managed_dataset_%s", parentName)
	}

	releaseTopology, err := s.guardStorageTopologyMutation(ctx, dataset)
	if err != nil {
		return err
	}
	defer releaseTopology()

	parent, err := s.GZFS.ZFS.Get(ctx, parentName, false)
	if err != nil || parent == nil {
		return datasetLookupError(err, "dataset_%s_not_found", parentName)
	}
	if parent.Type == gzfs.DatasetTypeFilesystem && isSystemMountpoint(parent.Mountpoint) {
		return classifyError(ErrConflict, "cannot_roll_back_system_filesystem_%s", parentName)
	}
	if s.IsDatasetInUse(parent.GUID, false) {
		return classifyError(ErrConflict, "dataset_%s_in_use", parentName)
	}
	if expectedNewer != nil {
		newer, err := s.snapshotsNewerThan(ctx, dataset)
		if err != nil {
			return err
		}
		if !sameMembers(newer, expectedNewer) {
			return classifyError(ErrConflict, "newer_snapshots_changed_for_%s", parentName)
		}
	}

	err = dataset.Rollback(ctx, destroyMoreRecent)
	if err != nil {
		return fmt.Errorf("failed_to_rollback_snapshot: %v", err)
	}

	s.SignalDSChange(dataset.Pool, dataset.Name, "snapshot", "rollback")

	return nil
}

func (s *Service) snapshotsNewerThan(ctx context.Context, snapshot *gzfs.Dataset) ([]string, error) {
	parentName, _, _ := strings.Cut(snapshot.Name, "@")
	target, err := strconv.ParseUint(snapshot.CreateTXG, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("snapshot_%s_has_no_creation_txg", snapshot.Name)
	}
	siblings, err := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeSnapshot, false, parentName)
	if err != nil {
		return nil, fmt.Errorf("failed_to_list_snapshots_of_%s: %w", parentName, err)
	}
	newer := []string{}
	for _, sibling := range siblings {
		if sibling == nil || !strings.HasPrefix(sibling.Name, parentName+"@") {
			continue
		}
		txg, err := strconv.ParseUint(sibling.CreateTXG, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("snapshot_%s_has_no_creation_txg", sibling.Name)
		}
		if txg > target {
			newer = append(newer, sibling.GUID)
		}
	}
	return newer, nil
}

func sameMembers(a, b []string) bool {
	left, right := slices.Clone(a), slices.Clone(b)
	slices.Sort(left)
	slices.Sort(right)
	return slices.Equal(slices.Compact(left), slices.Compact(right))
}
