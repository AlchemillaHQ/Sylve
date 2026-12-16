// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/alchemillahq/sylve/pkg/utils"
)

func containerRestoreRoots(metadata backupCommitMetadata, anchor string) ([]string, error) {
	pool, _, _ := strings.Cut(anchor, "/")
	containers, stacks := 0, 0
	for _, root := range metadata.Roots {
		parts := strings.Split(root, "/")
		switch {
		case len(parts) != 4 || parts[0] != pool || parts[1] != "sylve":
		case parts[2] == "containers" && clusterModels.ContainerBackupRootID(root) != 0:
			containers++
			continue
		case parts[2] == "stacks" && parts[3] != "":
			stacks++
			continue
		}
		return nil, fmt.Errorf("restore_container_root_invalid: %s", root)
	}
	if containers == 0 || stacks > 1 || !slices.Contains(metadata.Roots, anchor) {
		return nil, fmt.Errorf("restore_container_roots_invalid")
	}
	return metadata.Roots, nil
}

func (s *Service) containerRestoreDestinations(
	ctx context.Context,
	roots []string,
	source, anchor string,
	restoreCopy *containerServiceInterfaces.RestoreCopy,
) (map[string]string, error) {
	pool, _, _ := strings.Cut(anchor, "/")
	sourceID, anchorID := clusterModels.ContainerBackupRootID(source), clusterModels.ContainerBackupRootID(anchor)
	var members []uint
	stack := ""
	for _, root := range roots {
		if id := clusterModels.ContainerBackupRootID(root); id != 0 {
			members = append(members, id)
		} else {
			stack = path.Base(root)
		}
	}
	slices.Sort(members)
	ids := map[uint]uint{}
	if restoreCopy == nil {
		if sourceID != anchorID {
			return nil, fmt.Errorf("restore_container_copy_required: %s", anchor)
		}
		for _, id := range members {
			ids[id] = id
		}
	} else {
		free, err := s.Container.FreeOCIDs(ctx, anchorID, len(members))
		if err != nil {
			return nil, err
		}
		if len(free) != len(members) || free[0] != anchorID {
			return nil, fmt.Errorf("container_restore_id_in_use: %d", anchorID)
		}
		ids[sourceID], free = anchorID, free[1:]
		for _, id := range members {
			if id != sourceID {
				ids[id], free = free[0], free[1:]
			}
		}
		if stack != "" {
			if stack = strings.TrimSpace(restoreCopy.Stack); !containerModels.NamePattern.MatchString(stack) {
				return nil, fmt.Errorf("invalid_stack: %q", stack)
			}
		}
	}
	mapped := map[string]string{}
	for _, root := range roots {
		if id := clusterModels.ContainerBackupRootID(root); id != 0 {
			mapped[root] = containerModels.VolumesDataset(pool, ids[id])
		} else {
			mapped[root] = pool + "/sylve/stacks/" + stack
		}
	}
	return mapped, nil
}

func (s *Service) runRestoreContainer(ctx context.Context, request restoreRequest) (retErr error) {
	if s.Container == nil {
		return fmt.Errorf("container_service_unavailable")
	}
	target, snapshot, jobID := request.target, request.snapshot, request.jobID()
	if _, committed, err := backupCommitJobIDFromSnapshot(snapshot); err != nil || !committed {
		return errors.Join(fmt.Errorf("restore_container_committed_snapshot_required"), err)
	}
	anchor := normalizeRestoreDestinationDataset(request.destination)
	if clusterModels.ContainerBackupRootID(anchor) == 0 {
		return fmt.Errorf("restore_container_destination_invalid: %s", anchor)
	}
	anchorBase := datasetLineageBaseSuffixForDataset(target.BackupRoot, request.remoteDataset)
	tail := jobLineageTail(anchorBase)
	source := strings.TrimSuffix(anchorBase, "/"+tail)
	if tail == "" || clusterModels.ContainerBackupRootID(source) == 0 {
		return fmt.Errorf("restore_container_remote_dataset_invalid: %s", request.remoteDataset)
	}
	if request.newGuest == nil && anchor != source {
		return fmt.Errorf("restore_container_destination_mismatch: %s", anchor)
	}
	anchorPlan, err := s.prepareTargetRestoreDatasetPlan(ctx, target, request.remoteDataset, snapshot)
	if err != nil {
		return fmt.Errorf("restore_container_root_preflight_failed: dataset=%s: %w", request.remoteDataset, err)
	}
	roots, err := containerRestoreRoots(anchorPlan.commitMetadata, source)
	if err != nil {
		return err
	}
	mapped, err := s.containerRestoreDestinations(ctx, roots, source, anchor, request.containerCopy)
	if err != nil {
		return err
	}
	rootPlans := make([]vmRestoreRootPlan, len(roots))
	canonical := map[string]string{}
	destinations := make([]string, len(roots))
	for i, root := range roots {
		remote := remoteActiveDatasetForSuffix(target.BackupRoot, root+"/"+tail)
		rootPlans[i] = vmRestoreRootPlan{remote: remote, destination: mapped[root]}
		canonical[remote] = root
		destinations[i] = mapped[root]
	}
	if request.newGuest != nil {
		for _, destination := range destinations {
			if exists, err := s.localDatasetExists(ctx, destination); err != nil || exists {
				return errors.Join(fmt.Errorf("restore_destination_guest_dataset_exists: dataset=%s", destination), err)
			}
		}
	}
	if err := s.validateDestinationPoolsExist(ctx, destinations); err != nil {
		return fmt.Errorf("restore_preflight_pool_check_failed: %w", err)
	}
	locked, holder, held := s.acquireDatasetOperationsWhileHolding(anchor, destinations)
	if !locked {
		return fmt.Errorf("restore_destination_already_running: dataset=%s holder=%s", strings.Join(destinations, ","), holder)
	}
	defer s.releaseDatasetOperations(held)
	if s.DownloadStorage != nil {
		for _, destination := range destinations {
			release, err := s.DownloadStorage.TryMutation(destination)
			if err != nil {
				return err
			}
			defer release()
		}
	}

	prepared, generations, _, err := s.prepareMultiRootRestorePlans(
		ctx, target, jobID, snapshot, clusterModels.BackupJobModeContainer, rootPlans,
		func(remote string) string { return canonical[remote] },
	)
	if err != nil {
		return err
	}
	for _, plan := range rootPlans {
		identity := newRestoreStagingIdentity(jobID, target.ID, plan.destination)
		if err := s.prepareRestoreStagingDataset(ctx, plan.destination+".restoring", identity); err != nil {
			return fmt.Errorf("restore_preflight_staging_check_failed: %w", err)
		}
	}

	var staged []stagedRestore
	defer func() {
		for _, entry := range staged {
			if err := s.cleanupOwnedRestoreStagingAfterError(entry.path, entry.identity, nil); err != nil {
				retErr = errors.Join(retErr, err)
			}
		}
	}()
	for _, plan := range rootPlans {
		endpoint, err := canonicalZeltaSnapshotEndpoint(target, prepared[plan.remote].resolvedRemoteDataset, snapshot)
		if err != nil {
			return err
		}
		s.appendRestoreOutput(ctx, fmt.Sprintf("dataset_restore_start: %s -> %s", endpoint, plan.destination))
		entry, err := s.stageRestoreDatasetRoot(ctx, request, prepared[plan.remote], plan.destination, endpoint)
		if err != nil {
			return err
		}
		staged = append(staged, entry)
	}

	sources := map[string]uint{}
	for root, destination := range mapped {
		sources[destination] = clusterModels.ContainerBackupRootID(root)
	}
	restore, err := s.prepareStagedContainerRestore(ctx, request, staged, sources)
	if err != nil {
		return err
	}
	aborted := false
	abort := func() {
		if aborted {
			return
		}
		aborted = true
		recovery, cancel := restoreRecoveryContext()
		defer cancel()
		if err := restore.Abort(recovery); err != nil {
			retErr = errors.Join(retErr, fmt.Errorf("restore_container_recovery_failed: %w", err))
		}
	}
	defer func() {
		if retErr != nil {
			abort()
		}
	}()

	execution := restoreExecutionFromContext(ctx)
	for _, ocid := range restore.Members() {
		fence, err := s.acquireRestoreGuestFence(ctx, clusterModels.BackupJobModeContainer, ocid, execution.EventID)
		if err != nil {
			return fmt.Errorf("acquire_container_restore_fence_failed: %w", err)
		}
		if fence != nil {
			defer func() {
				if err := fence.release(); err != nil {
					retErr = errors.Join(retErr, fmt.Errorf("release_container_restore_fence_failed: %w", err))
				}
			}()
		}
	}

	s.appendRestoreOutput(ctx, "container_restore_phase: stopping")
	if err := restore.Stop(ctx); err != nil {
		return fmt.Errorf("restore_container_stop_failed: %w", err)
	}
	var unmounted []string
	remount := func() {
		recovery, cancel := restoreRecoveryContext()
		defer cancel()
		for _, dataset := range unmounted {
			if err := s.mountLocalTree(recovery, dataset); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("restore_container_remount_failed: dataset=%s: %w", dataset, err))
			}
		}
		unmounted = nil
	}
	for _, destination := range destinations {
		exists, err := s.localDatasetExists(ctx, destination)
		if err != nil {
			remount()
			return err
		}
		if !exists {
			continue
		}
		quiesce, cancel := context.WithTimeout(ctx, restoreJailQuiesceTimeout)
		mountpoint, busy, err := s.unmountForRestore(quiesce, destination)
		cancel()
		if err != nil {
			remount()
			return fmt.Errorf("restore_container_dataset_busy: dataset=%s mounts_below=%s: %w",
				destination, describeMountsBelow(mountpoint), errors.Join(err, busy))
		}
		unmounted = append(unmounted, destination)
	}

	s.appendRestoreOutput(ctx, "container_restore_phase: replacing datasets")
	applied := make([]restoredDatasetBackup, 0, len(staged))
	rollback := func(primary error) error {
		err := s.rollbackRestoreAfterError(applied, primary)
		remount()
		return err
	}
	for len(staged) > 0 {
		entry := staged[0]
		staged = staged[1:]
		restored, err := s.promoteStagedRestore(ctx, request, entry)
		if err != nil {
			return rollback(err)
		}
		applied = append(applied, restored)
	}

	var activations []restoreTargetGenerationActivation
	if jobID != nil {
		if activations, err = s.activateTargetGenerationsForRestore(ctx, target, generations); err != nil {
			return rollback(err)
		}
	}

	s.appendRestoreOutput(ctx, "container_restore_phase: recreating containers")
	notes, applyErr := restore.Apply(ctx)
	if applyErr != nil && !errors.Is(applyErr, containerServiceInterfaces.ErrRestoredNotStarted) {
		rollbackErr := errors.Join(
			s.rollbackRestoredDatasetBackups(applied),
			s.rollbackTargetGenerationActivations(target, activations),
		)
		remount()
		if rollbackErr != nil {
			return fmt.Errorf("restore_container_apply_failed: %w; rollback_failed: %v", applyErr, rollbackErr)
		}
		return fmt.Errorf("restore_container_apply_failed: %w", applyErr)
	}
	aborted = true
	for _, note := range notes {
		s.appendRestoreOutput(ctx, "container_restore_note: "+note)
	}
	if request.job != nil {
		activeSuffix := relativeDatasetSuffix(target.BackupRoot, remoteDatasetForJob(request.job))
		if err := s.syncTargetBackupJobMetadata(ctx, request.job, anchor, activeSuffix); err != nil {
			s.appendRestoreOutput(ctx, err.Error())
		}
	}
	s.cleanupRestoreArchives(ctx, applied)
	return applyErr
}

func (s *Service) prepareStagedContainerRestore(
	ctx context.Context,
	request restoreRequest,
	staged []stagedRestore,
	sources map[string]uint,
) (containerServiceInterfaces.Restore, error) {
	var members []containerServiceInterfaces.RestoreMember
	var mounted []stagedRestore
	defer func() {
		recovery, cancel := restoreRecoveryContext()
		defer cancel()
		for _, entry := range mounted {
			if _, err := utils.RunCommandWithContext(recovery, "zfs", "unmount", entry.path); err != nil {
				logger.L.Warn().Err(err).Str("dataset", entry.path).Msg("restore_container_staging_unmount_failed")
				continue
			}
			if mountpoint, err := s.runLocalZFSGet(recovery, "mountpoint", entry.path); err == nil {
				_ = os.Remove(mountpoint)
			}
		}
	}()
	for _, entry := range staged {
		ocid := clusterModels.ContainerBackupRootID(entry.destination)
		if ocid == 0 {
			continue
		}
		mountpoint, err := s.mountStagedReadOnly(ctx, request, entry)
		if err != nil {
			return nil, err
		}
		mounted = append(mounted, entry)
		pool, _, _ := strings.Cut(entry.destination, "/")
		members = append(members, containerServiceInterfaces.RestoreMember{OCID: ocid, Source: sources[entry.destination], Pool: pool, Root: mountpoint})
	}
	s.appendRestoreOutput(ctx, "container_restore_phase: checking settings and images")
	restore, err := s.Container.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{
		Members: members, New: request.newGuest != nil, Copy: request.containerCopy,
	})
	if err != nil {
		return nil, fmt.Errorf("restore_container_preflight_failed: %w", err)
	}
	return restore, nil
}

func (s *Service) mountLocalTree(ctx context.Context, root string) error {
	output, err := utils.RunCommandWithContext(ctx, "zfs", "list", "-H", "-r", "-t", "filesystem", "-o", "name,canmount,mounted", root)
	if err != nil {
		return err
	}
	var errs []error
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 3 || fields[1] != "on" || fields[2] == "yes" {
			continue
		}
		if _, err := utils.RunCommandWithContext(ctx, "zfs", "mount", fields[0]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) mountStagedReadOnly(ctx context.Context, request restoreRequest, entry stagedRestore) (string, error) {
	ds, err := s.getLocalDataset(ctx, entry.path)
	if err != nil {
		return "", err
	}
	if ds == nil {
		return "", fmt.Errorf("restore_staging_dataset_missing: %s", entry.path)
	}
	if ds.IsEncrypted() {
		replaced := ""
		if exists, err := s.localDatasetExists(ctx, entry.destination); err == nil && exists {
			replaced = entry.destination
		}
		keys := s.restoredDatasetKeys(ctx, entry.path, entry.path, replaced)
		keys.passphrase = request.passphrase
		if err := s.unlockReceivedDataset(ctx, ds, keys); err != nil {
			return "", fmt.Errorf("restore_encryption_key_load_failed_for_%s: %w", entry.path, err)
		}
	}
	if _, err := utils.RunCommandWithContext(ctx, "zfs", "mount", "-o", "ro", entry.path); err != nil {
		return "", fmt.Errorf("restore_container_staging_mount_failed: %s: %w", entry.path, err)
	}
	if ds, err = s.getLocalDataset(ctx, entry.path); err != nil || ds == nil {
		return "", errors.Join(fmt.Errorf("restore_staging_dataset_missing: %s", entry.path), err)
	}
	return storagezfs.FilesystemMountpoint(ds)
}
