// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migration

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"gorm.io/gorm"
)

// normalizeTargetPools drops blank and same-name entries, so an empty map
// means every dataset keeps its pool.
func normalizeTargetPools(pools map[string]string) map[string]string {
	var out map[string]string
	for source, target := range pools {
		source, target = strings.TrimSpace(source), strings.TrimSpace(target)
		if source == "" || target == "" || source == target {
			continue
		}
		if out == nil {
			out = make(map[string]string)
		}
		out[source] = target
	}
	return out
}

func migrationTargetRoot(root string, pools map[string]string) string {
	pool, rest, ok := strings.Cut(root, "/")
	if target, mapped := pools[pool]; ok && mapped {
		return target + "/" + rest
	}
	return root
}

// TargetRoot is where one source root goes on the target node. Root is the
// guest root that ends up holding its datasets. When several source pools map
// to one target pool, all but the first are received into a staging dataset
// beside Root (a stream received into Root itself with -F would destroy them),
// and the target moves their datasets into Root at import.
type TargetRoot struct {
	Source  string
	Root    string
	Receive string
}

func TargetDatasetRoots(roots []string, pools map[string]string) []TargetRoot {
	targets := make([]TargetRoot, 0, len(roots))
	merged := make(map[string]int)
	for _, root := range normalizedMigrationDatasetRootManifest(roots) {
		target := TargetRoot{Source: root, Root: migrationTargetRoot(root, pools)}
		target.Receive = target.Root
		if n := merged[target.Root]; n > 0 {
			target.Receive = fmt.Sprintf("%s.merge-%d", target.Root, n)
		}
		merged[target.Root]++
		targets = append(targets, target)
	}
	return targets
}

func (s *Service) remoteTargetPools(ctx context.Context, targetNodeID string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return cluster.CallNode[struct{}, []string](ctx, s.Cluster, targetNodeID, "migration-target-pools", struct{}{})
}

// targetPoolPreflight checks that each pool holding the guest's datasets maps
// to a usable pool on the target node. It also returns both pool lists, so
// the UI can offer the target's pools for a missing one.
func (s *Service) targetPoolPreflight(
	ctx context.Context,
	guestType string,
	guestID uint,
	targetNode clusterModels.ClusterNode,
	pools map[string]string,
) (reasons, guestPools, nodePools []string) {
	roots, err := s.resolveGuestDatasets(ctx, guestType, guestID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return []string{fmt.Sprintf("guest_dataset_resolution_failed: %v", err)}, nil, nil
	}
	roots = filterParentDatasets(normalizedMigrationDatasetRootManifest(roots))
	rootByPool := make(map[string]string)
	for _, root := range roots {
		pool, _, _ := strings.Cut(root, "/")
		rootByPool[pool] = root
	}
	guestPools = slices.Sorted(maps.Keys(rootByPool))

	nodePools, err = s.remoteTargetPools(ctx, targetNode.NodeUUID)
	if err != nil {
		return []string{fmt.Sprintf("target_pool_check_failed: %v", err)}, guestPools, nil
	}
	if len(nodePools) == 0 && len(guestPools) > 0 {
		return []string{"target_has_no_usable_pools"}, guestPools, nil
	}

	for _, source := range slices.Sorted(maps.Keys(pools)) {
		if _, ok := rootByPool[source]; !ok {
			reasons = append(reasons, fmt.Sprintf("target_pool_mapping_unknown: %s", source))
		}
	}
	if len(pools) > 0 {
		hasJobs, err := s.guestHasBackupJobs(ctx, guestType, guestID)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("backup_job_lookup_failed: %v", err))
		} else if hasJobs {
			reasons = append(reasons, "target_pool_change_with_backup_jobs")
		}
	}

	targets := TargetDatasetRoots(roots, pools)
	for _, root := range targets {
		pool, _, _ := strings.Cut(root.Root, "/")
		if !slices.Contains(nodePools, pool) {
			if reason := fmt.Sprintf("target_missing_pool: %s", pool); !slices.Contains(reasons, reason) {
				reasons = append(reasons, reason)
			}
			continue
		}
		if root.Receive != root.Root && guestType == taskModels.GuestTypeContainer {
			reasons = append(reasons, "target_pool_merge_not_supported: "+root.Source)
			continue
		}
		info, err := s.targetDataset(ctx, targetNode.NodeUUID,
			migrationTargetRequest(taskModels.GuestLifecycleTask{GuestType: guestType, GuestID: guestID}, "", root.Receive))
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("target_guest_check_failed_%s: %v", pool, err))
		} else if info.Exists {
			reasons = append(reasons, fmt.Sprintf("warning_stale_dataset_on_target: %s", root.Receive))
		}
	}
	reasons = append(reasons, s.sourceMergeNameReasons(ctx, targets)...)

	return reasons, guestPools, nodePools
}

type mergeChild struct {
	name   string
	volume bool
}

func (s *Service) sourceMergeNameReasons(ctx context.Context, targets []TargetRoot) []string {
	if s.GZFS == nil || s.GZFS.ZFS == nil {
		return nil
	}
	sources := make(map[string]int)
	for _, target := range targets {
		sources[target.Root]++
	}
	children := make(map[string][]mergeChild)
	for _, target := range targets {
		if sources[target.Root] < 2 {
			continue
		}
		datasets, err := s.GZFS.ZFS.List(ctx, true, target.Source)
		if err != nil {
			return []string{fmt.Sprintf("target_pool_merge_check_failed: %v", err)}
		}
		for _, ds := range datasets {
			if ds == nil || ds.Type == gzfs.DatasetTypeSnapshot {
				continue
			}
			name, found := strings.CutPrefix(ds.Name, target.Source+"/")
			if found && !strings.Contains(name, "/") {
				children[target.Source] = append(children[target.Source],
					mergeChild{name: name, volume: ds.Type == gzfs.DatasetTypeVolume})
			}
		}
	}
	return mergeNameReasons(targets, children)
}

// The target renames a clashing zvol but nothing else (see
// zelta.MergeMigratedVMRoots), so any other clash has to stop the migration
// before the guest does.
func mergeNameReasons(targets []TargetRoot, children map[string][]mergeChild) []string {
	taken := make(map[string]map[string]bool)
	var reasons []string
	for _, target := range targets {
		names := taken[target.Root]
		if names == nil {
			names = make(map[string]bool)
			taken[target.Root] = names
		}
		for _, child := range children[target.Source] {
			if !names[child.name] {
				names[child.name] = true
				continue
			}
			dataset := target.Source + "/" + child.name
			if child.volume && isZvolDiskName(child.name) {
				reasons = append(reasons, "warning_target_disk_renamed: "+dataset)
			} else {
				reasons = append(reasons, "target_pool_merge_name_conflict: "+dataset)
			}
		}
	}
	return reasons
}

func isZvolDiskName(name string) bool {
	digits, ok := strings.CutPrefix(name, "zvol-")
	number, err := strconv.ParseUint(digits, 10, 64)
	return ok && err == nil && number > 0 && strconv.FormatUint(number, 10) == digits
}

// A backup job names the guest's datasets with their pool, so moving the
// guest to another pool would leave the job pointing at the old one.
func (s *Service) guestHasBackupJobs(ctx context.Context, guestType string, guestID uint) (bool, error) {
	ids, err := s.migrationGuestIDs(ctx, guestType, guestID)
	if err != nil {
		return false, err
	}
	var jobs []clusterModels.BackupJob
	if err := s.DB.WithContext(ctx).Find(&jobs).Error; err != nil {
		return false, err
	}
	for i := range jobs {
		jobGuestType, jobGuestID := clusterModels.BackupJobGuestIdentity(&jobs[i])
		if jobGuestType == guestType && slices.Contains(ids, jobGuestID) {
			return true, nil
		}
	}
	return false, nil
}
