// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migrationHandlers

import (
	"context"
	"fmt"
	"slices"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	migrationService "github.com/alchemillahq/sylve/internal/services/migration"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"gorm.io/gorm"
)

func requireContainerTargetRootUnused(ctx context.Context, db *gorm.DB, dataset string) error {
	query := db.WithContext(ctx).Model(&containerModels.Container{})
	if ocid := clusterModels.ContainerBackupRootID(dataset); ocid != 0 {
		query = query.Where("oc_id = ?", ocid)
	} else if stack := clusterModels.ContainerStackRootName(dataset); stack != "" {
		query = query.Where("stack = ?", stack)
	} else {
		return nil
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("migration_target_dataset_in_use: %s", dataset)
	}
	return nil
}

func unusedTargetDataset(db *gorm.DB, write func(context.Context, string) error) func(context.Context, string) error {
	return func(ctx context.Context, dataset string) error {
		if err := requireContainerTargetRootUnused(ctx, db, dataset); err != nil {
			return err
		}
		return write(ctx, dataset)
	}
}

func discardContainerTarget(
	zeltaService *zelta.Service,
) func(context.Context, string, migrationService.TargetDiscardRequest) (struct{}, error) {
	return func(ctx context.Context, _ string, req migrationService.TargetDiscardRequest) (struct{}, error) {
		if req.GuestType != taskModels.GuestTypeContainer || len(req.SnapshotGUIDs) == 0 {
			return struct{}{}, fmt.Errorf("migration_target_discard_invalid: %s", req.Dataset)
		}
		if err := authorizeTargetDatasetWrite(ctx, zeltaService, req.TargetDatasetRequest); err != nil {
			return struct{}{}, err
		}
		if err := requireContainerTargetRootUnused(ctx, zeltaService.DB, req.Dataset); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, zeltaService.DiscardMigrationReceive(ctx, req.Dataset, req.SnapshotGUIDs)
	}
}

func checkContainerTarget(
	containerService containerServiceInterfaces.MigrationService,
) func(context.Context, string, containerServiceInterfaces.MigrationTarget) ([]string, error) {
	return func(ctx context.Context, _ string, target containerServiceInterfaces.MigrationTarget) ([]string, error) {
		if containerService == nil {
			return nil, fmt.Errorf("container_service_not_configured")
		}
		reasons, err := containerService.CheckMigrationTarget(ctx, target)
		if reasons == nil {
			reasons = []string{}
		}
		return reasons, err
	}
}

func prepareContainerTarget(
	zeltaService *zelta.Service,
	containerService containerServiceInterfaces.MigrationService,
) func(context.Context, string, migrationService.ContainerTargetRequest) (struct{}, error) {
	return func(ctx context.Context, _ string, req migrationService.ContainerTargetRequest) (struct{}, error) {
		if zeltaService == nil || zeltaService.Cluster == nil || containerService == nil {
			return struct{}{}, fmt.Errorf("container_service_not_configured")
		}
		if !slices.Contains(req.Target.Members, req.GuestID) {
			return struct{}{}, fmt.Errorf("migration_target_guard_input_invalid")
		}
		if err := requireMigrationToThisNode(ctx, zeltaService.DB, zeltaService.Cluster.LocalNodeID(),
			clusterModels.GuestIdentityKindContainer, req.GuestID, req.OperationToken,
			clusterModels.ReplicationGuestOperationPreCutover, clusterModels.ReplicationGuestOperationCutover,
		); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, containerService.PrepareMigrationTarget(ctx, req.Target)
	}
}

func importMigratedContainers(
	zeltaService *zelta.Service,
	containerService containerServiceInterfaces.MigrationService,
) func(context.Context, string, targetMigrationImportRequest) (targetMigrationImportReceipt, error) {
	var guestLocks targetMigrationGuestLockSet

	return func(ctx context.Context, _ string, req targetMigrationImportRequest) (targetMigrationImportReceipt, error) {
		var none targetMigrationImportReceipt
		req.OperationToken = strings.TrimSpace(req.OperationToken)
		if req.GuestID == 0 || req.OperationToken == "" || req.StartGuest == nil || len(req.SourceDatasetRoots) == 0 ||
			!slices.Contains(req.Members, req.GuestID) || *req.StartGuest != (len(req.Running) > 0) ||
			slices.ContainsFunc(req.Running, func(ocid uint) bool { return !slices.Contains(req.Members, ocid) }) {
			return none, fmt.Errorf("guest_id_operation_token_start_state_and_dataset_roots_required")
		}
		if zeltaService == nil || zeltaService.Cluster == nil || containerService == nil {
			return none, fmt.Errorf("container_service_not_configured")
		}

		releaseGuestLock := guestLocks.acquire(req.GuestID)
		defer releaseGuestLock()

		authorize := func() error {
			for _, ocid := range req.Members {
				if err := requireExactMigrationTargetCutover(ctx, zeltaService.DB, zeltaService.Cluster.LocalNodeID(),
					clusterModels.GuestIdentityKindContainer, ocid, migrationService.ContainerMemberToken(req.OperationToken, req.GuestID, ocid),
				); err != nil {
					return fmt.Errorf("migration_target_cutover_guard_rejected: %w", err)
				}
			}
			return nil
		}
		if err := authorize(); err != nil {
			return none, err
		}
		var roots []string
		for _, target := range migrationService.TargetDatasetRoots(req.SourceDatasetRoots, req.TargetPools) {
			if target.Receive != target.Root {
				return none, fmt.Errorf("migration_target_merge_not_supported")
			}
			roots = append(roots, target.Root)
		}
		roots, err := zeltaService.ValidateMigratedContainerRoots(ctx, req.Members, roots)
		if err != nil {
			return none, fmt.Errorf("migration_target_dataset_manifest_rejected: %w", err)
		}

		warnings, err := zeltaService.ImportMigratedContainersWithRoots(ctx, req.Members, roots, req.Networks)
		if err != nil {
			logger.L.Warn().Err(err).Uint("guest_id", req.GuestID).Msg("intra_cluster_container_import_failed")
			return none, withWarnings(err, warnings)
		}
		if err := authorize(); err != nil {
			return none, withWarnings(err, warnings)
		}
		running, err := containerService.RunningMembers(ctx, req.Members)
		if err != nil {
			return none, withWarnings(err, warnings)
		}
		var start []uint
		for _, ocid := range req.Running {
			if !slices.Contains(running, ocid) {
				start = append(start, ocid)
			}
		}
		if len(start) > 0 {
			if err := containerService.StartMigrated(ctx, start); err != nil {
				return none, withWarnings(fmt.Errorf("migration_target_start_failed: %w", err), warnings)
			}
			if running, err = containerService.RunningMembers(ctx, req.Members); err != nil {
				return none, withWarnings(err, warnings)
			}
			if slices.ContainsFunc(req.Running, func(ocid uint) bool { return !slices.Contains(running, ocid) }) {
				return none, withWarnings(fmt.Errorf("migration_target_start_unverified"), warnings)
			}
		}

		if err := zeltaService.CleanupMigratedSnapshots(ctx, roots); err != nil {
			logger.L.Warn().Err(err).Uint("guest_id", req.GuestID).Msg("migration_target_snapshot_cleanup_failed")
			warnings = append(warnings, "warning_migration_snapshot_cleanup_failed: "+err.Error())
		}
		message := "containers_imported_and_left_stopped"
		if len(req.Running) > 0 {
			message = "containers_imported_and_started"
		}
		if warnings == nil {
			warnings = []string{}
		}
		return targetMigrationImportReceipt{
			Message: message, Warnings: warnings, GuestID: req.GuestID, OperationToken: req.OperationToken,
			StartGuest: req.StartGuest, SourceDatasetRoots: append([]string(nil), req.SourceDatasetRoots...),
			TargetPools: req.TargetPools, Members: req.Members, Running: req.Running,
		}, nil
	}
}
