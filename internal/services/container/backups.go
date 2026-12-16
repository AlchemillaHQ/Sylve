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
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

const imageArchives = ".sylve/images"

var archiveDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func archiveName(digest string) string {
	return strings.Replace(digest, ":", "-", 1) + ".tar"
}

func (s *Service) BackupSources(ctx context.Context, ocid uint) (containerServiceInterfaces.BackupSources, error) {
	var result containerServiceInterfaces.BackupSources
	sources, err := s.sources(ctx, ocid)
	if err != nil {
		return result, err
	}
	record, err := s.record(ctx, ocid)
	if err != nil {
		return result, err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return result, err
	}
	result.Stack, result.Members, result.Skipped = record.Stack, sources.Members, sources.Skipped
	for _, source := range sources.Datasets {
		if source.Recursive {
			result.Datasets = append(result.Datasets, source.Name)
			continue
		}
		for _, member := range members {
			for _, mount := range member.Mounts {
				if mount.Type == containerModels.MountDataset && mount.Source == source.Name {
					result.Skipped = append(result.Skipped, containerModels.Skipped{OCID: member.OCID, Source: source.Name, Reason: SkippedOutside})
				}
			}
		}
	}
	return result, nil
}

func (s *Service) PrepareBackup(ctx context.Context, ocid uint, images bool) error {
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return err
	}
	for _, member := range members {
		if member.CreationPending {
			return fmt.Errorf("container_creation_pending: %d", member.OCID)
		}
		if err := s.writeMetadata(ctx, member.OCID); err != nil {
			return fmt.Errorf("container_metadata_not_written: %d: %w", member.OCID, err)
		}
	}
	if !images {
		if images, err = s.imagesWanted(ctx, members); err != nil {
			return err
		}
	}
	return s.syncImageArchives(ctx, members, images)
}

func (s *Service) imagesWanted(ctx context.Context, members []containerModels.Container) (bool, error) {
	db := s.DB.WithContext(ctx)
	if !db.Migrator().HasTable(&clusterModels.BackupJob{}) {
		return false, nil
	}
	roots := make([]string, len(members))
	for i, member := range members {
		roots[i] = containerModels.VolumesDataset(member.Pool, member.OCID)
	}
	var count int64
	err := db.Model(&clusterModels.BackupJob{}).
		Where("mode = ? AND include_images = ? AND source_dataset IN ?", clusterModels.BackupJobModeContainer, true, roots).
		Count(&count).Error
	return count > 0, err
}

func (s *Service) memberRoot(ctx context.Context, member containerModels.Container) (*os.Root, error) {
	dataset, err := s.GZFS.ZFS.Get(ctx, containerModels.VolumesDataset(member.Pool, member.OCID), false)
	if err != nil {
		return nil, err
	}
	mountpoint, err := storagezfs.FilesystemMountpoint(dataset)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(mountpoint)
}

func (s *Service) syncImageArchives(ctx context.Context, members []containerModels.Container, wanted bool) error {
	owners := map[string]uint{}
	if wanted {
		for _, member := range members {
			if _, seen := owners[member.ImageDigest]; archiveDigest.MatchString(member.ImageDigest) && !seen {
				owners[member.ImageDigest] = member.OCID
			}
		}
	}
	for _, member := range members {
		if err := s.syncMemberArchives(ctx, member, members, owners); err != nil {
			return fmt.Errorf("container_image_archive_failed: %d: %w", member.OCID, err)
		}
	}
	return nil
}

func (s *Service) syncMemberArchives(ctx context.Context, member containerModels.Container, members []containerModels.Container, owners map[string]uint) error {
	root, err := s.memberRoot(ctx, member)
	if err != nil {
		return err
	}
	defer root.Close()
	keep := map[string]containerModels.Container{}
	for digest, owner := range owners {
		if owner != member.OCID {
			continue
		}
		for _, candidate := range members {
			if candidate.ImageDigest == digest {
				keep[archiveName(digest)] = candidate
				break
			}
		}
	}
	entries, err := fs.ReadDir(root.FS(), imageArchives)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	present := map[string]bool{}
	for _, entry := range entries {
		if _, ok := keep[entry.Name()]; ok && entry.Type().IsRegular() {
			present[entry.Name()] = true
			continue
		}
		if err := root.RemoveAll(filepath.Join(imageArchives, entry.Name())); err != nil {
			return err
		}
	}
	if len(keep) == 0 {
		return nil
	}
	if err := root.MkdirAll(imageArchives, 0o700); err != nil {
		return err
	}
	for name, record := range keep {
		if present[name] {
			continue
		}
		if err := s.saveImage(ctx, root, filepath.Join(imageArchives, name), record); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) saveImage(ctx context.Context, root *os.Root, name string, record containerModels.Container) error {
	ref := digestRef(record.Image, record.ImageDigest)
	image, err := s.inspectImage(ctx, record.Pool, ref)
	if err != nil {
		if err := s.pullImage(ctx, record.Pool, ref, record.OS); err != nil {
			return fmt.Errorf("container_image_unavailable: %s: %w", ref, err)
		}
		if image, err = s.inspectImage(ctx, record.Pool, ref); err != nil {
			return err
		}
	}
	response, err := s.request(ctx, record.Pool, "save", http.MethodGet, "/images/"+url.PathEscape(image.ID)+"/get?format=oci-archive", nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	temporary := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".tmp")
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, response.Body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = root.Rename(temporary, name)
	}
	if err != nil {
		_ = root.Remove(temporary)
	}
	return err
}

func (s *Service) StopForBackup(ctx context.Context, ocid uint) (func(context.Context) error, error) {
	record, err := s.record(ctx, ocid)
	if err != nil {
		return nil, err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return nil, err
	}
	ocids := make([]uint, len(members))
	for i, member := range members {
		ocids[i] = member.OCID
	}
	release, err := s.lockOthers(0, ocids)
	if err != nil {
		return nil, err
	}
	var stopped []containerModels.Container
	resume := func(ctx context.Context) error {
		defer release()
		var errs []error
		for _, member := range stopped {
			if err := s.start(ctx, member); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", member.Name, err))
			}
			s.changed(member.OCID)
		}
		return errors.Join(errs...)
	}
	for _, member := range members {
		if state, _ := s.runtimeState(ctx, member); state == nil || state.State != "running" {
			continue
		}
		if err := s.stop(ctx, member, member.StopTimeout); err != nil {
			return nil, errors.Join(fmt.Errorf("%s: %w", member.Name, err), resume(context.WithoutCancel(ctx)))
		}
		stopped = append(stopped, member)
		s.changed(member.OCID)
	}
	return resume, nil
}

func (s *Service) CheckBackupSnapshot(ctx context.Context, members []uint, snapshot string) error {
	for _, ocid := range members {
		record, err := s.record(ctx, ocid)
		if err != nil {
			return err
		}
		root, err := s.memberRoot(ctx, record)
		if err != nil {
			return err
		}
		snapshotRoot := filepath.Join(root.Name(), ".zfs", "snapshot", snapshot)
		root.Close()
		metadata, err := readMetadata(snapshotRoot)
		if err != nil {
			return fmt.Errorf("container_backup_metadata_missing: %d: %w", ocid, err)
		}
		if metadata.Container.OCID != ocid {
			return fmt.Errorf("container_backup_metadata_identity_mismatch: %d", ocid)
		}
	}
	return nil
}

func backupLabel(record containerModels.Container) string {
	return cmp.Or(strings.TrimSpace(record.StackTitle), strings.TrimSpace(record.Stack),
		strings.TrimSpace(record.Title), strings.TrimSpace(record.Name))
}

func (s *Service) syncBackupLabels(previous map[uint]string) {
	if s.BackupLabelChanged == nil {
		return
	}
	ocids := slices.Sorted(maps.Keys(previous))
	var records []containerModels.Container
	if err := s.DB.Select("oc_id", "name", "title", "stack", "stack_title").Where("oc_id IN ?", ocids).Find(&records).Error; err != nil {
		logger.L.Warn().Err(err).Msg("container_backup_label_not_synced")
		return
	}
	for _, record := range records {
		label := backupLabel(record)
		if label == "" || label == previous[record.OCID] {
			continue
		}
		if err := s.BackupLabelChanged(record.OCID, label); err != nil {
			logger.L.Warn().Err(err).Uint("oc_id", record.OCID).Msg("container_backup_label_not_synced")
		}
	}
}

func (s *Service) requireNoBackupJobs(ctx context.Context, ocid uint) error {
	db := s.DB.WithContext(ctx)
	if !db.Migrator().HasTable(&clusterModels.BackupJob{}) {
		return nil
	}
	ocids := []uint{ocid}
	var record containerModels.Container
	if err := db.Select("oc_id", "stack").Where("oc_id = ?", ocid).Limit(1).Find(&record).Error; err != nil {
		return err
	}
	if record.Stack != "" {
		if err := db.Model(&containerModels.Container{}).Where("stack = ?", record.Stack).Pluck("oc_id", &ocids).Error; err != nil {
			return err
		}
	}
	for _, member := range ocids {
		if err := clusterModels.RequireGuestDeletionDetachedTxn(db, clusterModels.GuestIdentityKindContainer, member); err != nil {
			return err
		}
	}
	return nil
}
