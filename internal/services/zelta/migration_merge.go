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
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/alchemillahq/gzfs"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/logger"
)

type MigrationStaging struct {
	Source  string
	Root    string
	Staging string
}

type migrationMergeChild struct {
	name   string
	volume bool
}

type migrationMergeSource struct {
	MigrationStaging
	children []migrationMergeChild
}

type migrationMergeMove struct {
	from, to string
	// The dataset's name as vm.json has it, on the source pool, and its new
	// name there when it's renamed.
	sourceName, renamedSource string
}

// Disks named by different nodes can share a name, so a staged zvol whose
// name is taken gets a free number. vm.json is updated before anything moves,
// and the plan depends only on what's on this node, so a retry resumes it;
// stagings must come in the same order on every attempt. Raw disks can't be
// renamed: the image file inside is named after the dataset, and snapshots
// keep the old name.
func (s *Service) MergeMigratedVMRoots(
	ctx context.Context,
	rid uint,
	roots []string,
	stagings []MigrationStaging,
) ([]string, error) {
	if len(stagings) == 0 {
		return nil, nil
	}
	roots, err := s.ValidateMigratedVMRoots(ctx, rid, roots)
	if err != nil {
		return nil, err
	}

	taken := make(map[string]map[string]bool, len(roots))
	for _, root := range roots {
		children, err := s.migrationMergeChildren(ctx, root)
		if err != nil {
			return nil, err
		}
		names := make(map[string]bool, len(children))
		for _, child := range children {
			names[child.name] = true
		}
		taken[root] = names
	}

	var sources []migrationMergeSource
	for _, staging := range stagings {
		if taken[staging.Root] == nil ||
			!strings.HasPrefix(staging.Staging, staging.Root+".merge-") ||
			!migratedGuestRootNameValid("virtual-machines", rid, staging.Source) {
			return nil, fmt.Errorf("migration_merge_staging_invalid: %s", staging.Staging)
		}
		ds, err := s.getLocalDataset(ctx, staging.Staging)
		if err != nil {
			return nil, err
		}
		if ds == nil {
			continue
		}
		children, err := s.migrationMergeChildren(ctx, staging.Staging)
		if err != nil {
			return nil, err
		}
		sources = append(sources, migrationMergeSource{MigrationStaging: staging, children: children})
	}

	moves, err := planMigrationMerge(taken, sources)
	if err != nil {
		return nil, err
	}
	renamed := make(map[string]string)
	for _, move := range moves {
		if move.renamedSource != "" {
			renamed[move.sourceName] = move.renamedSource
		}
	}
	if len(renamed) > 0 {
		if err := s.renameMigratedVMMetadataDisks(ctx, rid, roots, renamed); err != nil {
			return nil, fmt.Errorf("migration_merge_metadata_update_failed: %w", err)
		}
	}

	var warnings []string
	for _, move := range moves {
		if err := s.renameLocalDataset(ctx, move.from, move.to); err != nil {
			return nil, fmt.Errorf("migration_merge_move_%s_failed: %w", move.from, err)
		}
		if move.renamedSource != "" {
			logger.L.Warn().Uint("rid", rid).Str("source", move.sourceName).Str("dataset", move.to).
				Msg("migrated_disk_renamed")
			warnings = append(warnings, fmt.Sprintf("warning_migrated_disk_renamed: %s -> %s", move.sourceName, move.to))
		}
	}
	for _, source := range sources {
		if err := s.destroyLocalDataset(ctx, source.Staging, true); err != nil {
			return nil, fmt.Errorf("migration_merge_cleanup_%s_failed: %w", source.Staging, err)
		}
	}
	return warnings, nil
}

// taken holds the children of every VM root on this node, not only the ones
// being merged into, so a new number is above all of the VM's disks here.
func planMigrationMerge(taken map[string]map[string]bool, sources []migrationMergeSource) ([]migrationMergeMove, error) {
	var highest uint64
	note := func(name string) {
		if number, ok := diskDatasetNumber(name); ok && number > highest {
			highest = number
		}
	}
	occupied := make(map[string]map[string]bool, len(taken))
	for root, names := range taken {
		occupied[root] = maps.Clone(names)
		for name := range names {
			note(name)
		}
	}
	for _, source := range sources {
		for _, child := range source.children {
			note(child.name)
		}
	}

	var moves []migrationMergeMove
	for _, source := range sources {
		names := occupied[source.Root]
		if names == nil {
			names = make(map[string]bool)
			occupied[source.Root] = names
		}
		for _, child := range source.children {
			name := child.name
			move := migrationMergeMove{
				from:       source.Staging + "/" + child.name,
				sourceName: source.Source + "/" + child.name,
			}
			if names[name] {
				if _, ok := diskDatasetNumber(name); !ok || !child.volume || !strings.HasPrefix(name, "zvol-") {
					return nil, fmt.Errorf("migration_merge_dataset_name_conflict: %s", move.from)
				}
				highest++
				name = "zvol-" + strconv.FormatUint(highest, 10)
				move.renamedSource = source.Source + "/" + name
			}
			names[name] = true
			move.to = source.Root + "/" + name
			moves = append(moves, move)
		}
	}
	return moves, nil
}

func diskDatasetNumber(name string) (uint64, bool) {
	for _, prefix := range []string{"zvol-", "raw-"} {
		if digits, ok := strings.CutPrefix(name, prefix); ok {
			number, err := strconv.ParseUint(digits, 10, 64)
			return number, err == nil && number > 0 && strconv.FormatUint(number, 10) == digits
		}
	}
	return 0, false
}

func (s *Service) migrationMergeChildren(ctx context.Context, dataset string) ([]migrationMergeChild, error) {
	datasets, err := s.GZFS.ZFS.List(ctx, true, dataset)
	if err != nil {
		return nil, fmt.Errorf("migration_merge_list_%s_failed: %w", dataset, err)
	}
	var children []migrationMergeChild
	for _, ds := range datasets {
		if ds == nil || ds.Type == gzfs.DatasetTypeSnapshot {
			continue
		}
		name, found := strings.CutPrefix(ds.Name, dataset+"/")
		if !found || strings.Contains(name, "/") {
			continue
		}
		children = append(children, migrationMergeChild{name: name, volume: ds.Type == gzfs.DatasetTypeVolume})
	}
	slices.SortFunc(children, func(a, b migrationMergeChild) int { return strings.Compare(a.name, b.name) })
	return children, nil
}

// The new names keep the source pool, so the import maps pools as it would
// without the rename.
func (s *Service) renameMigratedVMMetadataDisks(
	ctx context.Context,
	rid uint,
	roots []string,
	renamed map[string]string,
) error {
	dataset, meta, err := s.readMigratedVMMetadata(ctx, rid, roots)
	if err != nil {
		return err
	}
	changed := false
	for i := range meta.VM.Storages {
		storage := &meta.VM.Storages[i]
		if storage.Type != vmModels.VMStorageTypeZVol {
			continue
		}
		name := strings.TrimSpace(storage.Dataset.Name)
		if name == "" {
			// Older vm.json has no name; the import derives it from the ID.
			name = fmt.Sprintf("%s/sylve/virtual-machines/%d/zvol-%d", strings.TrimSpace(storage.Pool), rid, storage.ID)
		}
		to, ok := renamed[name]
		if !ok {
			continue
		}
		pool, _, _ := strings.Cut(to, "/")
		storage.Dataset.Name = to
		storage.Pool, storage.Dataset.Pool = pool, pool
		changed = true
	}
	if !changed {
		return nil
	}
	return s.writeVMMetadataToDataset(ctx, dataset, meta)
}
