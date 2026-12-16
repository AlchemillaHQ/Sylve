// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const (
	metadataFile    = ".sylve/container.json"
	metadataVersion = 1
)

type Metadata struct {
	Version   int                        `json:"version"`
	Container containerModels.Container  `json:"container"`
	Snapshots []containerModels.Snapshot `json:"snapshots,omitempty"`
}

func marshalMetadata(record containerModels.Container, snapshots ...containerModels.Snapshot) ([]byte, error) {
	record.ID, record.RuntimeID, record.CreationPending = 0, "", false
	record.UpdateDigest, record.UpdatedAt = "", time.Time{}
	return json.MarshalIndent(Metadata{Version: metadataVersion, Container: record, Snapshots: snapshots}, "", "  ")
}

func (s *Service) writeMetadata(ctx context.Context, ocid uint) error {
	s.metadataMu.Lock()
	defer s.metadataMu.Unlock()
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	if record.CreationPending {
		return nil
	}
	if s.GZFS == nil {
		return errors.New("zfs_client_not_configured")
	}
	dataset, err := s.GZFS.ZFS.Get(ctx, containerModels.VolumesDataset(record.Pool, ocid), false)
	if err != nil {
		return err
	}
	root, err := storagezfs.FilesystemMountpoint(dataset)
	if err != nil {
		return err
	}
	var snapshots []containerModels.Snapshot
	if err := withMember(s.DB.WithContext(ctx), ocid).Order("created_at, id").Find(&snapshots).Error; err != nil {
		return err
	}
	data, err := marshalMetadata(record, snapshots...)
	if err != nil {
		return err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.MkdirAll(filepath.Dir(metadataFile), 0o700); err != nil {
		return err
	}
	return utils.WriteIfChanged(filepath.Join(root, metadataFile), data,
		func() (os.FileInfo, error) { return dir.Stat(metadataFile) },
		func() ([]byte, error) { return dir.ReadFile(metadataFile) },
		func() error { return writeRootFile(dir, metadataFile, data) })
}

func writeRootFile(dir *os.Root, name string, data []byte) error {
	temporary := filepath.Join(filepath.Dir(name), "."+filepath.Base(name)+".tmp")
	if err := dir.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	if err := dir.Rename(temporary, name); err != nil {
		_ = dir.Remove(temporary)
		return err
	}
	return nil
}

func (s *Service) refreshMetadata(ctx context.Context, ocid uint) {
	if err := s.writeMetadata(ctx, ocid); err != nil {
		logger.L.Warn().Err(err).Uint("oc_id", ocid).Msg("container_metadata_not_written")
	}
}

func readMetadata(root string) (Metadata, error) {
	var metadata Metadata
	dir, err := os.OpenRoot(root)
	if err != nil {
		return metadata, fmt.Errorf("container_metadata_unreadable: %w", err)
	}
	defer dir.Close()
	data, err := dir.ReadFile(metadataFile)
	if err != nil {
		return metadata, fmt.Errorf("container_metadata_unreadable: %w", err)
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return metadata, fmt.Errorf("container_metadata_invalid: %w", err)
	}
	if metadata.Version != metadataVersion {
		return metadata, fmt.Errorf("container_metadata_version_unsupported: %d", metadata.Version)
	}
	if c := metadata.Container; c.OCID == 0 || c.Name == "" || c.Pool == "" || c.Image == "" {
		return metadata, fmt.Errorf("container_metadata_invalid: missing id, name, pool or image")
	}
	return metadata, nil
}

func (s *Service) adoptMetadata(ctx context.Context, ocids []uint) {
	for _, ocid := range ocids {
		if err := s.adopt(ctx, ocid); err != nil && ctx.Err() == nil {
			logger.L.Warn().Err(err).Uint("oc_id", ocid).Msg("container_metadata_not_adopted")
		}
	}
}

func (s *Service) adopt(ctx context.Context, ocid uint) error {
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	if record.ImageDigest == "" && record.RuntimeID != "" {
		if digest, err := s.runtimeImageDigest(ctx, record); err != nil {
			logger.L.Debug().Err(err).Uint("oc_id", ocid).Msg("container_image_digest_unknown")
		} else if digest != "" {
			if err := s.DB.WithContext(ctx).Model(&record).Update("image_digest", digest).Error; err != nil {
				return err
			}
		}
	}
	s.metadataMu.Lock()
	if _, err = s.record(ctx, ocid); err == nil {
		_, err = s.ensureDataset(ctx, containerModels.VolumesDataset(record.Pool, ocid))
	}
	s.metadataMu.Unlock()
	if err != nil {
		return err
	}
	return s.writeMetadata(ctx, ocid)
}

func (s *Service) runtimeImageDigest(ctx context.Context, record containerModels.Container) (string, error) {
	container, err := s.inspect(ctx, record)
	if err != nil {
		return "", err
	}
	image, err := s.inspectImage(ctx, record.Pool, container.Image)
	return image.Digest, err
}
