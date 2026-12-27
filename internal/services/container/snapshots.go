// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/gzfs"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

const autoSnapshotsKept = 3

var snapshotToken = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (s *Service) guestLock(ocid uint) *sync.Mutex {
	s.guestMu.Lock()
	defer s.guestMu.Unlock()
	if s.guestLocks == nil {
		s.guestLocks = map[uint]*sync.Mutex{}
	}
	lock := s.guestLocks[ocid]
	if lock == nil {
		lock = &sync.Mutex{}
		s.guestLocks[ocid] = lock
	}
	return lock
}

func (s *Service) lockOthers(holder uint, members []uint) (func(), error) {
	var held []*sync.Mutex
	release := func() {
		for _, lock := range held {
			lock.Unlock()
		}
	}
	for _, ocid := range members {
		if ocid == holder {
			continue
		}
		lock := s.guestLock(ocid)
		if !lock.TryLock() {
			release()
			return nil, fmt.Errorf("container_stack_busy: %d", ocid)
		}
		held = append(held, lock)
	}
	return release, nil
}

func (s *Service) members(ctx context.Context, record containerModels.Container) ([]containerModels.Container, error) {
	if record.Stack == "" {
		return []containerModels.Container{record}, nil
	}
	var members []containerModels.Container
	err := s.DB.WithContext(ctx).Preload("Network").Where("stack = ?", record.Stack).Order("oc_id").Find(&members).Error
	return members, err
}

func withMember(db *gorm.DB, ocid uint) *gorm.DB {
	return db.Where("EXISTS (SELECT 1 FROM json_each(container_snapshots.members) m WHERE m.value = ?)", ocid)
}

func (s *Service) ListSnapshots(ctx context.Context, ocid uint) ([]containerModels.Snapshot, error) {
	if _, err := s.record(ctx, ocid); err != nil {
		return nil, err
	}
	snapshots := []containerModels.Snapshot{}
	err := withMember(s.DB.WithContext(ctx), ocid).Order("created_at, id").Find(&snapshots).Error
	return snapshots, err
}

func (s *Service) snapshotOf(ctx context.Context, ocid, id uint) (containerModels.Snapshot, error) {
	var snapshot containerModels.Snapshot
	err := withMember(s.DB.WithContext(ctx), ocid).Where("id = ?", id).First(&snapshot).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return snapshot, fmt.Errorf("snapshot_not_found")
	}
	return snapshot, err
}

func validateSnapshotRequest(req *containerServiceInterfaces.SnapshotRequest) error {
	req.Name, req.Description = strings.TrimSpace(req.Name), strings.TrimSpace(req.Description)
	switch {
	case req.Name == "":
		return fmt.Errorf("snapshot_name_required")
	case len(req.Name) > 128:
		return fmt.Errorf("snapshot_name_too_long")
	case len(req.Description) > 4096:
		return fmt.Errorf("snapshot_description_too_long")
	}
	return nil
}

func (s *Service) expandSources(ctx context.Context, sources []Source) ([]string, error) {
	var names []string
	for _, source := range sources {
		if !source.Recursive {
			names = append(names, source.Name)
			continue
		}
		datasets, err := s.GZFS.ZFS.ListByType(ctx, gzfs.DatasetTypeFilesystem, true, source.Name)
		if err != nil {
			return nil, err
		}
		for _, dataset := range datasets {
			names = append(names, dataset.Name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func (s *Service) snapshotDatasets(ctx context.Context, datasets []string, name string) error {
	byPool := map[string][]string{}
	for _, dataset := range datasets {
		pool, _, _ := strings.Cut(dataset, "/")
		byPool[pool] = append(byPool[pool], dataset+"@"+name)
	}
	for _, pool := range slices.Sorted(maps.Keys(byPool)) {
		if output, err := utils.RunCommandWithContext(ctx, "zfs", append([]string{"snapshot"}, byPool[pool]...)...); err != nil {
			_ = s.destroySnapshots(context.WithoutCancel(ctx), datasets, name)
			return fmt.Errorf("container_snapshot_failed: %s: %w", strings.TrimSpace(output), err)
		}
	}
	return nil
}

func (s *Service) destroySnapshots(ctx context.Context, datasets []string, name string) error {
	var errs []error
	for _, dataset := range datasets {
		snapshot, err := s.GZFS.ZFS.Get(ctx, dataset+"@"+name, false)
		if err == nil && snapshot != nil {
			err = snapshot.Destroy(ctx, false, false)
		}
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) takeSnapshot(ctx context.Context, ocid uint, name, description string, auto bool) (containerModels.Snapshot, error) {
	var snapshot containerModels.Snapshot
	record, err := s.record(ctx, ocid)
	if err != nil {
		return snapshot, err
	}
	sources, err := s.sources(ctx, ocid)
	if err != nil {
		return snapshot, err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return snapshot, err
	}
	for _, member := range members {
		if err := s.writeMetadata(ctx, member.OCID); err != nil {
			return snapshot, fmt.Errorf("container_metadata_not_written: %w", err)
		}
	}
	datasets, err := s.expandSources(ctx, sources.Datasets)
	if err != nil {
		return snapshot, err
	}
	token := "auto"
	if !auto {
		token = cmp.Or(strings.Trim(snapshotToken.ReplaceAllString(name, "_"), "_"), "snapshot")
	}
	snapshot = containerModels.Snapshot{OCID: ocid, Stack: record.Stack, Members: sources.Members, Name: name,
		Description: description, SnapshotName: fmt.Sprintf("scs_%.48s_%d", token, time.Now().UTC().UnixMilli()),
		Datasets: datasets, Skipped: sources.Skipped, Auto: auto}
	for _, member := range members {
		snapshot.Images = append(snapshot.Images, containerModels.SnapshotImage{OCID: member.OCID, Image: member.Image, Digest: member.ImageDigest})
	}
	progress(ctx, "Taking snapshot "+name)
	if err := s.snapshotDatasets(ctx, datasets, snapshot.SnapshotName); err != nil {
		return snapshot, err
	}
	if err := s.DB.WithContext(ctx).Create(&snapshot).Error; err != nil {
		_ = s.destroySnapshots(context.WithoutCancel(ctx), datasets, snapshot.SnapshotName)
		return snapshot, err
	}
	return snapshot, nil
}

func (s *Service) deleteSnapshot(ctx context.Context, snapshot containerModels.Snapshot) error {
	if err := s.destroySnapshots(ctx, snapshot.Datasets, snapshot.SnapshotName); err != nil {
		return fmt.Errorf("container_snapshot_not_destroyed: %w", err)
	}
	return s.DB.WithContext(ctx).Delete(&snapshot).Error
}

func (s *Service) forgetSnapshots(ctx context.Context, ocid uint) {
	var snapshots []containerModels.Snapshot
	if err := withMember(s.DB.WithContext(ctx), ocid).Find(&snapshots).Error; err != nil {
		logger.L.Warn().Err(err).Uint("oc_id", ocid).Msg("container_snapshots_not_forgotten")
		return
	}
	for _, snapshot := range snapshots {
		if err := s.deleteSnapshot(ctx, snapshot); err != nil {
			logger.L.Warn().Err(err).Uint("oc_id", ocid).Str("snapshot", snapshot.SnapshotName).Msg("container_snapshot_not_forgotten")
		}
	}
}

func (s *Service) snapshotBeforeUpdate(ctx context.Context, ocid uint, updating []containerModels.Container) error {
	if !slices.ContainsFunc(updating, func(c containerModels.Container) bool { return c.AutoSnapshot }) {
		return nil
	}
	images := make([]string, len(updating))
	for i, c := range updating {
		images[i] = c.Image
	}
	slices.Sort(images)
	description := "Taken automatically before updating " + strings.Join(slices.Compact(images), ", ")
	if _, err := s.takeSnapshot(ctx, ocid, "Before update", description, true); err != nil {
		return fmt.Errorf("container_snapshot_before_update_failed: %w", err)
	}
	var autos []containerModels.Snapshot
	if err := withMember(s.DB.WithContext(ctx), ocid).Where("auto = ?", true).Order("id DESC").Find(&autos).Error; err != nil {
		return err
	}
	for _, old := range autos[min(len(autos), autoSnapshotsKept):] {
		if err := s.deleteSnapshot(ctx, old); err != nil {
			logger.L.Warn().Err(err).Uint("oc_id", ocid).Str("snapshot", old.SnapshotName).Msg("container_auto_snapshot_not_pruned")
		}
	}
	return nil
}

func (s *Service) snapshotDigests(ctx context.Context) (map[string]bool, error) {
	var snapshots []containerModels.Snapshot
	if err := s.DB.WithContext(ctx).Select("images").Find(&snapshots).Error; err != nil {
		return nil, err
	}
	digests := map[string]bool{}
	for _, snapshot := range snapshots {
		for _, image := range snapshot.Images {
			if image.Digest != "" {
				digests[image.Digest] = true
			}
		}
	}
	return digests, nil
}

func (s *Service) rollbackSnapshot(ctx context.Context, ocid, id uint) error {
	snapshot, err := s.snapshotOf(ctx, ocid, id)
	if err != nil {
		return err
	}
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return err
	}
	current := make([]uint, len(members))
	for i, member := range members {
		current[i] = member.OCID
	}
	if !slices.Equal(current, snapshot.Members) {
		return fmt.Errorf("container_snapshot_members_changed")
	}
	release, err := s.lockOthers(ocid, snapshot.Members)
	if err != nil {
		return err
	}
	defer release()

	for _, dataset := range snapshot.Datasets {
		if found, err := s.GZFS.ZFS.Get(ctx, dataset+"@"+snapshot.SnapshotName, false); err != nil || found == nil {
			return fmt.Errorf("container_snapshot_dataset_missing: %s@%s", dataset, snapshot.SnapshotName)
		}
	}
	restored := make([]containerModels.Container, len(members))
	for i, member := range members {
		if restored[i], err = s.restoredRecord(ctx, member, snapshot.SnapshotName); err != nil {
			return err
		}
		if _, err := s.imageRef(ctx, restored[i]); err != nil {
			return err
		}
	}

	running := map[uint]bool{}
	for _, member := range members {
		state, _ := s.runtimeState(ctx, member)
		running[member.OCID] = state != nil && state.State == "running"
	}
	removed, recreated := map[uint]bool{}, map[uint]bool{}
	defer func() {
		recovery := context.WithoutCancel(ctx)
		for _, member := range members {
			if !removed[member.OCID] || recreated[member.OCID] {
				continue
			}
			if latest, err := s.record(recovery, member.OCID); err == nil {
				if err := s.recreate(recovery, latest, running[member.OCID]); err != nil {
					logger.L.Warn().Err(err).Uint("oc_id", member.OCID).Msg("container_not_recovered_after_failed_rollback")
				}
			}
		}
	}()
	for _, member := range members {
		progress(ctx, "Stopping "+containerName(member))
		if err := s.remove(ctx, member); err != nil {
			return err
		}
		removed[member.OCID] = true
		removeLimits(ctx, member.RuntimeID)
		if err := s.DB.WithContext(ctx).Model(&member).Update("runtime_id", "").Error; err != nil {
			return err
		}
	}

	progress(ctx, "Rolling back to "+snapshot.Name)
	for _, dataset := range snapshot.Datasets {
		if err := s.GZFS.ZFS.Rollback(ctx, dataset+"@"+snapshot.SnapshotName, true); err != nil {
			return fmt.Errorf("container_snapshot_rollback_failed: %w", err)
		}
	}
	if err := withMember(s.DB.WithContext(ctx), ocid).Where("id > ?", snapshot.ID).Delete(&containerModels.Snapshot{}).Error; err != nil {
		return err
	}

	var startErrs []error
	for _, c := range restored {
		if err := s.DB.WithContext(ctx).Omit("Network").Save(&c).Error; err != nil {
			return err
		}
		recreated[c.OCID] = true
		if err := s.recreate(ctx, c, running[c.OCID]); err != nil {
			startErrs = append(startErrs, fmt.Errorf("%s: %w", c.Name, err))
		}
		s.refreshMetadata(ctx, c.OCID)
		s.changed(c.OCID)
	}
	if err := errors.Join(startErrs...); err != nil {
		return fmt.Errorf("container_not_started_after_rollback: %w", err)
	}
	return nil
}

func containerName(c containerModels.Container) string {
	return cmp.Or(c.Title, c.Name)
}

func (s *Service) restoredRecord(ctx context.Context, member containerModels.Container, snapshot string) (containerModels.Container, error) {
	dataset, err := s.GZFS.ZFS.Get(ctx, containerModels.VolumesDataset(member.Pool, member.OCID), false)
	if err != nil {
		return member, err
	}
	root, err := storagezfs.FilesystemMountpoint(dataset)
	if err != nil {
		return member, err
	}
	metadata, err := readMetadata(filepath.Join(root, ".zfs", "snapshot", snapshot))
	if err != nil {
		return member, err
	}
	restored := metadata.Container
	if restored.OCID != member.OCID || restored.Pool != member.Pool {
		return member, fmt.Errorf("container_snapshot_identity_mismatch: %d", member.OCID)
	}
	if restored, err = s.checkRestored(ctx, member, restored); err != nil {
		return member, err
	}
	for _, mount := range restored.Mounts {
		if mount.Type != containerModels.MountDataset {
			continue
		}
		dataset, err := s.GZFS.ZFS.Get(ctx, mount.Source, false)
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			return member, err
		}
		if dataset == nil {
			return member, fmt.Errorf("container_snapshot_mount_missing: %s", mount.Source)
		}
	}
	return restored, nil
}

func (s *Service) checkRestored(ctx context.Context, member, restored containerModels.Container) (containerModels.Container, error) {
	if err := s.validateName(ctx, restored.Name, member.ID); err != nil {
		return member, err
	}
	if err := validateLimits(restored.Cores, restored.Memory); err != nil {
		return member, err
	}
	if restored.Network != nil {
		if _, err := s.networkByName(ctx, restored.Network.Name); err != nil {
			return member, fmt.Errorf("container_snapshot_network_missing: %s", restored.Network.Name)
		}
	}
	spec, network, err := s.normalizeSpec(ctx, containerServiceInterfaces.SpecOf(restored))
	if err != nil {
		return member, err
	}
	applySpec(&restored, spec, network)
	restored.ID, restored.RuntimeID, restored.CreationPending, restored.UpdateDigest = member.ID, "", false, ""
	restored.CreatedAt = member.CreatedAt
	return restored, nil
}

func (s *Service) recreate(ctx context.Context, record containerModels.Container, start bool) error {
	if err := s.syncContainerDevFSRules(record.OCID, record.DevFSRuleset); err != nil {
		return err
	}
	sources, _, err := s.resolveMounts(ctx, &record)
	if err != nil {
		return err
	}
	if record.RuntimeID, err = s.createRuntime(ctx, record, sources); err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Omit("Network").Save(&record).Error; err != nil {
		return err
	}
	if err := applyLimits(ctx, record); err != nil {
		return err
	}
	if start {
		progress(ctx, "Starting "+containerName(record))
		return s.start(ctx, record)
	}
	return nil
}
