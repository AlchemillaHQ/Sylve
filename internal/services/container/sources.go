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
	"errors"
	"fmt"
	"slices"
	"strings"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	nfsModels "github.com/alchemillahq/sylve/internal/db/models/nfs"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/downloadstorage"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

type Sources struct {
	Members  []uint    `json:"members"`
	Datasets []Source  `json:"datasets"`
	Skipped  []Skipped `json:"skipped"`
}

type Source struct {
	Name      string `json:"name"`
	Recursive bool   `json:"recursive"`
}

type Skipped struct {
	OCID   uint   `json:"ocId"`
	Source string `json:"source"`
	Reason string `json:"reason"`
	By     string `json:"by,omitempty"`
}

const (
	SkippedPath   = "path"
	SkippedShared = "shared"
)

func (s *Service) sources(ctx context.Context, ocid uint) (Sources, error) {
	var result Sources
	record, err := s.record(ctx, ocid)
	if err != nil {
		return result, err
	}
	members := []containerModels.Container{record}
	if record.Stack != "" {
		if err := s.DB.WithContext(ctx).Where("stack = ?", record.Stack).Order("oc_id").Find(&members).Error; err != nil {
			return result, err
		}
	}
	for _, member := range members {
		result.Members = append(result.Members, member.OCID)
		result.Datasets = append(result.Datasets, Source{Name: containerModels.VolumesDataset(member.Pool, member.OCID), Recursive: true})
	}
	covered := func(name string) bool {
		return slices.ContainsFunc(result.Datasets, func(source Source) bool {
			return name == source.Name || source.Recursive && strings.HasPrefix(name, source.Name+"/")
		})
	}

	for _, member := range members {
		for _, mount := range member.Mounts {
			switch mount.Type {
			case containerModels.MountPath:
				result.Skipped = append(result.Skipped, Skipped{OCID: member.OCID, Source: mount.Source, Reason: SkippedPath})
				continue
			case containerModels.MountDataset:
			default:
				continue
			}
			if covered(mount.Source) {
				continue
			}
			if folders := stackDataset(record.Pool, record.Stack); record.Stack != "" &&
				(mount.Source == folders || strings.HasPrefix(mount.Source, folders+"/")) {
				result.Datasets = append(result.Datasets, Source{Name: folders, Recursive: true})
				continue
			}
			by, err := s.datasetUser(ctx, mount, result.Members)
			if err != nil {
				return result, err
			}
			if by != "" {
				result.Skipped = append(result.Skipped, Skipped{OCID: member.OCID, Source: mount.Source, Reason: SkippedShared, By: by})
				continue
			}
			result.Datasets = append(result.Datasets, Source{Name: mount.Source})
		}
	}
	return result, nil
}

func (s *Service) datasetUser(ctx context.Context, mount containerModels.Mount, members []uint) (string, error) {
	_, rest, _ := strings.Cut(mount.Source, "/")
	if managed, ok := strings.CutPrefix(rest, "sylve"); ok && managed == "" {
		return "sylve", nil
	} else if ok && managed[0] == '/' {
		parts := strings.SplitN(managed[1:], "/", 3)
		return "sylve:" + strings.Join(parts[:min(len(parts), 2)], "/"), nil
	}

	guid := mount.GUID
	if guid == "" {
		dataset, err := s.GZFS.ZFS.Get(ctx, mount.Source, false)
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			return "", err
		}
		if dataset == nil {
			return "", fmt.Errorf("dataset_not_found: %s", mount.Source)
		}
		guid = dataset.GUID
	}

	db := s.DB.WithContext(ctx)
	var ids []uint
	if err := db.Raw(`SELECT DISTINCT oc_id FROM containers, json_each(containers.mounts) m
		WHERE json_extract(m.value, '$.guid') = ? AND oc_id NOT IN ? ORDER BY oc_id`, guid, members).Scan(&ids).Error; err != nil {
		return "", err
	}
	if len(ids) > 0 {
		return fmt.Sprintf("container:%d", ids[0]), nil
	}
	if db.Migrator().HasTable(&jailModels.Jail{}) && db.Migrator().HasTable(&jailModels.Storage{}) {
		if err := db.Model(&jailModels.Jail{}).Joins("JOIN jail_storages ON jail_storages.jid = jails.id").
			Where("jail_storages.guid = ?", guid).Order("jails.ct_id").Pluck("jails.ct_id", &ids).Error; err != nil {
			return "", err
		}
		if len(ids) > 0 {
			return fmt.Sprintf("jail:%d", ids[0]), nil
		}
	}
	if db.Migrator().HasTable(&vmModels.VM{}) && db.Migrator().HasTable(&vmModels.Storage{}) && db.Migrator().HasTable(&vmModels.VMStorageDataset{}) {
		if err := db.Model(&vmModels.VM{}).Joins("JOIN vm_storages ON vm_storages.vm_id = vms.id").
			Joins("JOIN vm_storage_datasets ON vm_storage_datasets.id = vm_storages.dataset_id").
			Where("vm_storage_datasets.guid = ?", guid).Order("vms.rid").Pluck("vms.rid", &ids).Error; err != nil {
			return "", err
		}
		if len(ids) > 0 {
			return fmt.Sprintf("vm:%d", ids[0]), nil
		}
	}
	if db.Migrator().HasTable(&sambaModels.SambaShare{}) {
		var names []string
		if err := db.Model(&sambaModels.SambaShare{}).Where("dataset = ?", guid).Order("name").Pluck("name", &names).Error; err != nil {
			return "", err
		}
		if len(names) > 0 {
			return "samba:" + names[0], nil
		}
	}
	if db.Migrator().HasTable(&nfsModels.NFSShare{}) {
		var count int64
		if err := db.Model(&nfsModels.NFSShare{}).Where("dataset = ?", guid).Count(&count).Error; err != nil {
			return "", err
		}
		if count > 0 {
			return "nfs", nil
		}
	}
	if db.Migrator().HasTable(&utilitiesModels.Downloads{}) {
		if err := downloadstorage.RequireDatasetGUIDUnused(ctx, s.DB, guid); errors.Is(err, downloadstorage.ErrInUse) {
			return "downloads", nil
		} else if err != nil {
			return "", err
		}
	}
	return "", nil
}
