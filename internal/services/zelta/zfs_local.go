// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/alchemillahq/gzfs"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/alchemillahq/sylve/pkg/utils"
)

func (s *Service) getLocalDataset(ctx context.Context, name string) (*gzfs.Dataset, error) {
	if s == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return nil, fmt.Errorf("gzfs_not_initialized")
	}

	name = normalizeDatasetPath(name)
	if name == "" {
		return nil, nil
	}

	ds, err := s.GZFS.ZFS.Get(ctx, name, false)
	if err != nil {
		if isGZFSDatasetNotFoundError(err) {
			return nil, nil
		}
		return nil, err
	}

	return ds, nil
}

func (s *Service) localDatasetExists(ctx context.Context, name string) (bool, error) {
	ds, err := s.getLocalDataset(ctx, name)
	if err != nil {
		return false, err
	}
	return ds != nil, nil
}

func (s *Service) destroyLocalDataset(ctx context.Context, name string, recursive bool) error {
	ds, err := s.getLocalDataset(ctx, name)
	if err != nil {
		return err
	}
	if ds == nil {
		return nil
	}
	return ds.Destroy(ctx, recursive, false)
}

func (s *Service) destroyLocalDatasetWithRetry(
	ctx context.Context,
	name string,
	recursive bool,
	attempts int,
	delay time.Duration,
) error {
	if attempts < 1 {
		attempts = 1
	}
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}

	var lastErr error
	for i := 0; i < attempts; i++ {
		if err := s.destroyLocalDataset(ctx, name, recursive); err != nil {
			lastErr = err
			if !isLocalDatasetBusyError(err) {
				return err
			}

			if i == attempts-1 {
				break
			}

			select {
			case <-ctx.Done():
				return fmt.Errorf("destroy_dataset_retry_canceled: %w", ctx.Err())
			case <-time.After(delay):
			}

			continue
		}

		return nil
	}

	return lastErr
}

func (s *Service) destroyLocalDatasetIncludingDependentsWithRetry(
	ctx context.Context,
	name string,
	attempts int,
	delay time.Duration,
	protectedRoots []string,
) error {
	name = normalizeDatasetPath(name)
	if name == "" {
		return nil
	}
	if attempts < 1 {
		attempts = 1
	}
	if delay <= 0 {
		delay = 500 * time.Millisecond
	}

	err := s.destroyLocalDatasetWithRetry(ctx, name, true, attempts, delay)
	if err == nil || isGZFSDatasetNotFoundError(err) {
		return nil
	}
	if !isLocalDatasetHasDependentClonesError(err) {
		return err
	}
	output, planErr := utils.RunCommandWithContext(ctx, "zfs", "destroy", "-n", "-p", "-v", "-R", "-f", name)
	if planErr != nil {
		return fmt.Errorf("dataset_destroy_with_dependents_plan_failed: %s: %w", strings.TrimSpace(output), planErr)
	}
	if protected := destroyPlanTouchesProtectedRoot(output, protectedRoots); protected != "" {
		return fmt.Errorf("dataset_destroy_with_dependents_refused: %s would destroy protected %s", name, protected)
	}
	if outside := destroyPlanLeavesTree(output, name); outside != "" {
		return fmt.Errorf("dataset_destroy_with_dependents_refused: %s would destroy %s outside its tree", name, outside)
	}

	var lastErr error
	for i := 0; i < attempts; i++ {
		output, destroyErr := utils.RunCommandWithContext(ctx, "zfs", "destroy", "-R", "-f", name)
		if destroyErr == nil {
			return nil
		}

		combined := strings.TrimSpace(output + " " + destroyErr.Error())
		if isGZFSDatasetNotFoundError(fmt.Errorf("%s", combined)) {
			return nil
		}

		lastErr = fmt.Errorf(
			"dataset_destroy_with_dependents_failed: zfs destroy -R -f %s failed: %w (stderr: %s)",
			name,
			destroyErr,
			strings.TrimSpace(output),
		)

		if i == attempts-1 {
			break
		}
		if !isLocalDatasetBusyError(fmt.Errorf("%s", combined)) {
			break
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("destroy_dataset_with_dependents_retry_canceled: %w", ctx.Err())
		case <-time.After(delay):
		}
	}

	return lastErr
}

func destroyPlanTouchesProtectedRoot(plan string, protectedRoots []string) string {
	for _, line := range strings.Split(plan, "\n") {
		action, dataset, found := strings.Cut(strings.TrimSpace(line), "\t")
		if !found || action != "destroy" {
			continue
		}
		dataset, _, _ = strings.Cut(strings.TrimSpace(dataset), "@")
		if datasetWithinAnyRoot(dataset, protectedRoots) {
			return dataset
		}
	}
	return ""
}

func (s *Service) renameLocalDataset(ctx context.Context, from, to string) error {
	ds, err := s.getLocalDataset(ctx, from)
	if err != nil {
		return err
	}
	if ds == nil {
		return fmt.Errorf("source_dataset_not_found: %s", from)
	}

	_, err = ds.Rename(ctx, to, false)
	return err
}

func restoreBackupDatasetCandidate(destination, token string, attempt int) string {
	destination = normalizeRestoreDestinationDataset(destination)
	token = strings.TrimSpace(token)
	if destination == "" {
		return ""
	}
	if token == "" {
		token = compactNowToken()
	}

	candidate := normalizeDatasetPath(destination + "_restore-backup-" + token)
	if attempt > 0 {
		candidate = normalizeDatasetPath(fmt.Sprintf("%s-%d", candidate, attempt))
	}
	return candidate
}

func (s *Service) promoteRestoredDataset(ctx context.Context, restorePath, destination string) (string, error) {
	restorePath = normalizeRestoreDestinationDataset(restorePath)
	destination = normalizeRestoreDestinationDataset(destination)
	if restorePath == "" || destination == "" {
		return "", fmt.Errorf("destination_dataset_required")
	}

	backupDataset := ""
	destinationExists, err := s.localDatasetExists(ctx, destination)
	if err != nil {
		return "", err
	}

	if destinationExists {
		token := compactNowToken()
		for attempt := 0; attempt < 32; attempt++ {
			candidate := restoreBackupDatasetCandidate(destination, token, attempt)
			if candidate == "" {
				return "", fmt.Errorf("failed_to_resolve_restore_backup_dataset")
			}
			candidateExists, existsErr := s.localDatasetExists(ctx, candidate)
			if existsErr != nil {
				return "", existsErr
			}
			if candidateExists {
				continue
			}
			backupDataset = candidate
			break
		}
		if backupDataset == "" {
			return "", fmt.Errorf("failed_to_allocate_restore_backup_dataset_name")
		}

		if err := s.renameLocalDataset(ctx, destination, backupDataset); err != nil {
			return "", fmt.Errorf("failed_to_archive_destination_dataset_before_restore: %w", err)
		}
	}

	if err := s.renameLocalDataset(ctx, restorePath, destination); err != nil {
		if backupDataset != "" {
			if rollbackErr := s.renameLocalDataset(ctx, backupDataset, destination); rollbackErr != nil {
				return "", fmt.Errorf("failed_to_promote_restored_dataset: %v; rollback_failed: %v", err, rollbackErr)
			}
		}
		return "", fmt.Errorf("failed_to_promote_restored_dataset: %w", err)
	}

	return backupDataset, nil
}

// promoteRestoredDatasetAsNew performs a create-only cutover. The ZFS rename
// remains the final atomic guard: an existing or concurrently created
// destination is never archived, replaced, or destroyed.
func (s *Service) promoteRestoredDatasetAsNew(ctx context.Context, restorePath, destination string) error {
	restorePath = normalizeRestoreDestinationDataset(restorePath)
	destination = normalizeRestoreDestinationDataset(destination)
	if restorePath == "" || destination == "" {
		return fmt.Errorf("destination_dataset_required")
	}

	destinationExists, err := s.localDatasetExists(ctx, destination)
	if err != nil {
		return fmt.Errorf("restore_destination_dataset_check_failed: %w", err)
	}
	if destinationExists {
		return fmt.Errorf("restore_destination_guest_dataset_exists: dataset=%s", destination)
	}

	if err := s.renameLocalDataset(ctx, restorePath, destination); err != nil {
		if exists, existsErr := s.localDatasetExists(ctx, destination); existsErr == nil && exists {
			return fmt.Errorf("restore_destination_guest_dataset_exists: dataset=%s", destination)
		}
		return fmt.Errorf("failed_to_promote_restored_guest_dataset: %w", err)
	}

	return nil
}

func (s *Service) rollbackPromotedDataset(ctx context.Context, destination, backupDataset string) error {
	destination = normalizeRestoreDestinationDataset(destination)
	backupDataset = normalizeRestoreDestinationDataset(backupDataset)
	if backupDataset == "" {
		return nil
	}

	// Prove the rollback archive still exists before removing the promoted
	// destination. If the archive was externally moved or deleted, retain the
	// only known-good dataset and fail closed for manual recovery.
	backupExists, err := s.localDatasetExists(ctx, backupDataset)
	if err != nil {
		return err
	}
	if !backupExists {
		return fmt.Errorf("restore_backup_dataset_missing: %s", backupDataset)
	}

	destinationExists, err := s.localDatasetExists(ctx, destination)
	if err != nil {
		return err
	}
	if destinationExists {
		_ = s.unmountLocalDataset(ctx, destination)
		if err := s.destroyLocalDatasetWithRetry(ctx, destination, true, 20, 500*time.Millisecond); err != nil {
			return fmt.Errorf("failed_to_remove_failed_restored_dataset: %w", err)
		}
	}

	if err := s.renameLocalDataset(ctx, backupDataset, destination); err != nil {
		return fmt.Errorf("failed_to_restore_backup_dataset: %w", err)
	}

	return nil
}

func (s *Service) cleanupRestoreBackupDataset(ctx context.Context, backupDataset string) error {
	backupDataset = normalizeRestoreDestinationDataset(backupDataset)
	if backupDataset == "" {
		return nil
	}

	return s.destroyLocalDatasetWithRetry(ctx, backupDataset, true, 20, 500*time.Millisecond)
}

func (s *Service) unmountLocalDataset(ctx context.Context, name string) error {
	return s.unmountLocalDatasetWithForce(ctx, name, true)
}

func (s *Service) unmountLocalDatasetNormally(ctx context.Context, name string) error {
	return s.unmountLocalDatasetWithForce(ctx, name, false)
}

// resolveLocalDatasetNormalUnmount looks name up once, so retrying a busy
// unmount reruns only zfs unmount rather than a full zfs list each time. The
// mountpoint is empty when it isn't a usable path.
func (s *Service) resolveLocalDatasetNormalUnmount(
	ctx context.Context,
	name string,
) (unmount func(context.Context) error, mountpoint string, err error) {
	if s != nil && s.localDatasetUnmounter != nil {
		return func(ctx context.Context) error {
			return s.localDatasetUnmounter(ctx, name, false)
		}, "", nil
	}

	ds, err := s.getLocalDataset(ctx, name)
	if err != nil {
		return nil, "", err
	}
	if ds == nil {
		return func(context.Context) error { return nil }, "", nil
	}
	mountpoint, _ = storagezfs.FilesystemMountpoint(ds)
	return func(ctx context.Context) error { return ds.Unmount(ctx, false) }, mountpoint, nil
}

func (s *Service) unmountLocalDatasetWithForce(ctx context.Context, name string, force bool) error {
	if s != nil && s.localDatasetUnmounter != nil {
		return s.localDatasetUnmounter(ctx, name, force)
	}

	ds, err := s.getLocalDataset(ctx, name)
	if err != nil {
		return err
	}
	if ds == nil {
		return nil
	}

	return ds.Unmount(ctx, force)
}

func (s *Service) mountLocalDataset(ctx context.Context, name string) error {
	if s != nil && s.localDatasetMounter != nil {
		return s.localDatasetMounter(ctx, name)
	}

	ds, err := s.getLocalDataset(ctx, name)
	if err != nil {
		return err
	}
	if ds == nil {
		return fmt.Errorf("dataset_not_found: %s", name)
	}

	return ds.Mount(ctx, false)
}

func (s *Service) runLocalZFSGet(ctx context.Context, property, dataset string) (string, error) {
	ds, err := s.getLocalDataset(ctx, dataset)
	if err != nil {
		return "", err
	}
	if ds == nil {
		return "", fmt.Errorf("dataset_not_found: %s", dataset)
	}

	prop, err := ds.GetProperty(ctx, strings.TrimSpace(property))
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(prop.Value), nil
}

func (s *Service) ensureLocalPoolExists(ctx context.Context, pool string) error {
	if s == nil || s.GZFS == nil || s.GZFS.Zpool == nil {
		return fmt.Errorf("gzfs_not_initialized")
	}

	pool = strings.TrimSpace(pool)
	if pool == "" {
		return fmt.Errorf("pool_required")
	}

	p, err := s.GZFS.Zpool.Get(ctx, pool)
	if err != nil {
		if isGZFSPoolNotFoundError(err) {
			return fmt.Errorf("destination_dataset_pool_missing: cannot find destination root '%s'", pool)
		}
		return err
	}
	if p == nil {
		return fmt.Errorf("destination_dataset_pool_missing: cannot find destination root '%s'", pool)
	}

	return nil
}

func (s *Service) listLocalVolumeDatasets(ctx context.Context) ([]string, error) {
	if s != nil && s.localVolumeDatasetLister != nil {
		return s.localVolumeDatasetLister(ctx)
	}
	if s == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return nil, fmt.Errorf("gzfs_not_initialized")
	}

	sets, err := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeVolume, false)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(sets))
	for _, ds := range sets {
		if ds == nil {
			continue
		}
		name := normalizeDatasetPath(ds.Name)
		if name == "" {
			continue
		}
		out = append(out, name)
	}

	return out, nil
}

func (s *Service) listLocalFilesystemDatasetsUncached(ctx context.Context) ([]string, error) {
	if s != nil && s.localFilesystemDatasetLister != nil {
		return s.localFilesystemDatasetLister(ctx)
	}
	if s == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return nil, fmt.Errorf("gzfs_not_initialized")
	}

	sets, err := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeFilesystem, false)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(sets))
	for _, ds := range sets {
		if ds == nil {
			continue
		}
		name := normalizeDatasetPath(ds.Name)
		if name == "" {
			continue
		}
		out = append(out, name)
	}

	return out, nil
}

func isGZFSDatasetNotFoundError(err error) bool {
	if err == nil {
		return false
	}

	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "dataset does not exist") ||
		strings.Contains(lower, "cannot open") ||
		strings.Contains(lower, "dataset_not_found")
}

func isGZFSPoolNotFoundError(err error) bool {
	if err == nil {
		return false
	}

	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "no such pool") ||
		strings.Contains(lower, "cannot open") ||
		strings.Contains(lower, "pool does not exist")
}

func isLocalDatasetBusyError(err error) bool {
	if err == nil {
		return false
	}

	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "dataset is busy") ||
		strings.Contains(lower, "resource busy")
}

func isLocalDatasetNotMountedError(err error) bool {
	if err == nil {
		return false
	}

	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not currently mounted") ||
		strings.Contains(lower, "not mounted")
}

func isLocalDatasetHasDependentClonesError(err error) bool {
	if err == nil {
		return false
	}

	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "dependent clones") ||
		strings.Contains(lower, "filesystem has dependent clones")
}

func destroyPlanLeavesTree(plan string, root string) string {
	root = normalizeDatasetPath(root)
	for _, line := range strings.Split(plan, "\n") {
		action, dataset, found := strings.Cut(strings.TrimSpace(line), "\t")
		if !found || action != "destroy" {
			continue
		}
		dataset, _, _ = strings.Cut(strings.TrimSpace(dataset), "@")
		if !datasetWithinAnyRoot(dataset, []string{root}) {
			return dataset
		}
	}
	return ""
}
