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
	"fmt"
	"slices"
	"sort"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

func (s *Service) ValidateMigratedContainerRoots(ctx context.Context, members []uint, roots []string) ([]string, error) {
	if len(members) == 0 {
		return nil, fmt.Errorf("migration_dataset_manifest_identity_invalid")
	}
	if s == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return nil, fmt.Errorf("zfs_service_not_available")
	}
	var normalized []string
	var found []uint
	stack := ""
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if ocid := clusterModels.ContainerBackupRootID(root); ocid != 0 && root == strings.Trim(root, "/") {
			if !slices.Contains(members, ocid) || slices.Contains(found, ocid) {
				return nil, fmt.Errorf("migration_dataset_manifest_root_invalid: %s", root)
			}
			found = append(found, ocid)
		} else if name := clusterModels.ContainerStackRootName(root); name != "" && (stack == "" || stack == name) {
			stack = name
		} else {
			return nil, fmt.Errorf("migration_dataset_manifest_root_invalid: %s", root)
		}
		if slices.Contains(normalized, root) {
			return nil, fmt.Errorf("migration_dataset_manifest_root_duplicate: %s", root)
		}
		dataset, err := s.GZFS.ZFS.Get(ctx, root, false)
		if err != nil {
			return nil, fmt.Errorf("migration_dataset_manifest_root_unavailable_%s: %w", root, err)
		}
		if dataset == nil {
			return nil, fmt.Errorf("migration_dataset_manifest_root_unavailable_%s", root)
		}
		normalized = append(normalized, root)
	}
	if len(found) != len(members) {
		return nil, fmt.Errorf("migration_dataset_manifest_members_missing")
	}
	sort.Strings(normalized)
	return normalized, nil
}

func (s *Service) ImportMigratedContainersWithRoots(
	ctx context.Context,
	members []uint,
	roots []string,
	networks []containerServiceInterfaces.MigrationNetwork,
) ([]string, error) {
	if s.ContainerMigration == nil {
		return nil, fmt.Errorf("container_service_not_configured")
	}
	for _, ocid := range members {
		if err := s.requireLocalGuestIdentityPlacement(ctx, clusterModels.GuestIdentityKindContainer, ocid); err != nil {
			return nil, err
		}
	}
	roots, err := s.ValidateMigratedContainerRoots(ctx, members, roots)
	if err != nil {
		return nil, err
	}
	if err := activateMigratedDatasetRoots(ctx, roots, s.prepareReplicatedDatasetForActivation); err != nil {
		return nil, fmt.Errorf("failed_to_prepare_migrated_container_datasets_for_activation: %w", err)
	}
	var restore []containerServiceInterfaces.RestoreMember
	for _, root := range roots {
		ocid := clusterModels.ContainerBackupRootID(root)
		if ocid == 0 {
			continue
		}
		dataset, err := s.getLocalDataset(ctx, root)
		if err != nil {
			return nil, err
		}
		mountpoint, err := storagezfs.FilesystemMountpoint(dataset)
		if err != nil {
			return nil, err
		}
		pool, _, _ := strings.Cut(root, "/")
		restore = append(restore, containerServiceInterfaces.RestoreMember{OCID: ocid, Source: ocid, Pool: pool, Root: mountpoint})
	}
	return s.ContainerMigration.ImportMigrated(ctx, containerServiceInterfaces.MigrationImport{Members: restore, Networks: networks})
}
