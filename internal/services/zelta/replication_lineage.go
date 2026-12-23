// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const replicationLineageReleaseAttempts = 256

func replicationLineageShellFunctions(targetDataset string, policyID uint) string {
	return fmt.Sprintf(`lineage_target=%q
lineage_policy=%q
lineage_tab=$(printf '\t')
lineage_sibling_root() {
  case "$1" in
    "$lineage_target"_gen-*|"$lineage_target"_previous-*) ;;
    *) return 1 ;;
  esac
  lineage_rest=${1#"$lineage_target"}
  printf '%%s\n' "$lineage_target${lineage_rest%%%%/*}"
}
lineage_proven() {
  [ "$(zfs get -H -o source %q "$1" 2>/dev/null)" = "local" ] || return 1
  [ "$(zfs get -H -o value %q "$1" 2>/dev/null)" = "$lineage_policy" ] || return 1
  [ "$(zfs get -H -o source %q "$1" 2>/dev/null)" = "local" ] || return 1
  [ "$(zfs get -H -o value %q "$1" 2>/dev/null)" = "$lineage_target" ] || return 1
  [ "$(zfs get -H -o source %q "$1" 2>/dev/null)" = "local" ] || return 1
  [ "$(zfs get -H -o value %q "$1" 2>/dev/null)" = %q ] || return 1
}
lineage_member() {
  lineage_root=$(lineage_sibling_root "$1") || return 1
  lineage_proven "$lineage_root"
}
lineage_in_target() {
  case "$1" in "$lineage_target"|"$lineage_target"/*) return 0 ;; esac
  return 1
}
lineage_reclaim() {
  lineage_list=$(zfs list -H -o name,origin -r -t filesystem,volume "$lineage_target" 2>/dev/null) || return 0
  printf '%%s\n' "$lineage_list" | while IFS="$lineage_tab" read -r lineage_ds lineage_origin; do
    [ -n "$lineage_ds" ] && [ -n "$lineage_origin" ] && [ "$lineage_origin" != "-" ] || continue
    lineage_origin_ds=${lineage_origin%%@*}
    lineage_root=$(lineage_sibling_root "$lineage_origin_ds") || continue
    [ "$lineage_origin_ds" = "$lineage_root${lineage_ds#"$lineage_target"}" ] || continue
    lineage_proven "$lineage_root" || continue
    zfs promote "$lineage_ds" || { echo "replication_lineage_reclaim_failed:$lineage_ds" >&2; exit 1; }
    echo "replication_lineage_reclaimed:$lineage_ds"
  done
}
lineage_release() {
  lineage_attempt=0
  while :; do
    lineage_snapshots=$(zfs list -H -p -t snapshot -o name,clones -s createtxg -r "$1") || return 1
    lineage_dependent=$(printf '%%s\n' "$lineage_snapshots" | awk -F "$lineage_tab" -v root="$1" '
      { n = split($2, c, ","); for (i = 1; i <= n; i++) if (c[i] != "" && c[i] != "-" && c[i] != root && index(c[i], root "/") != 1) last = c[i] }
      END { print last }') || return 1
    [ -n "$lineage_dependent" ] || return 0
    if ! lineage_in_target "$lineage_dependent" && ! lineage_member "$lineage_dependent"; then
      echo "replication_lineage_foreign_clone:$lineage_dependent" >&2
      return 1
    fi
    lineage_attempt=$((lineage_attempt + 1))
    [ "$lineage_attempt" -le %d ] || { echo "replication_lineage_release_exhausted:$1" >&2; return 1; }
    zfs promote "$lineage_dependent" || { echo "replication_lineage_release_failed:$lineage_dependent" >&2; return 1; }
  done
}
`,
		targetDataset,
		strconv.FormatUint(uint64(policyID), 10),
		replicationPropertyPolicyID,
		replicationPropertyPolicyID,
		replicationPropertyTarget,
		replicationPropertyTarget,
		replicationPropertyRole,
		replicationPropertyRole,
		replicationRoleStandby,
		replicationLineageReleaseAttempts,
	)
}

func replicationLineageShellFunctionsFor(targetDataset, policyID string) (string, bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(policyID), 10, 64)
	if err != nil || id == 0 {
		return "", false
	}
	targetDataset, err = validateExactReplicationDatasetPath(targetDataset)
	if err != nil {
		return "", false
	}
	return replicationLineageShellFunctions(targetDataset, uint(id)), true
}

func replicationLineageReleaseStep(targetDataset, policyID, dataset string, exitCode int) (string, string) {
	functions, ok := replicationLineageShellFunctionsFor(targetDataset, policyID)
	if !ok {
		return "", ""
	}
	return functions, fmt.Sprintf("lineage_release %s || exit %d\n", dataset, exitCode)
}

func buildReclaimReplicationLineageScript(targetDataset string, policyID uint) string {
	return "set -eu\n" + replicationLineageShellFunctions(targetDataset, policyID) + "lineage_reclaim\n"
}

func buildDestroyRetiredReplicationLineageScript(sibling, targetDataset string, policyID uint) string {
	return fmt.Sprintf(
		`set -eu
%sds=%q
zfs list -H "$ds" >/dev/null 2>&1 || exit 0
[ "$(lineage_sibling_root "$ds")" = "$ds" ] || { echo "replication_lineage_not_sibling_root:$ds" >&2; exit 81; }
lineage_proven "$ds" || { echo "replication_lineage_sibling_unproven:$ds" >&2; exit 82; }
zfs receive -A "$ds" >/dev/null 2>&1 || true
lineage_release "$ds" || exit 83
zfs destroy -r "$ds"
`,
		replicationLineageShellFunctions(targetDataset, policyID),
		sibling,
	)
}

func replicationLineageSibling(dataset string) (targetDataset string, siblingRoot string, ok bool) {
	parts := strings.Split(normalizeDatasetPath(dataset), "/")
	for i := 0; i+1 < len(parts); i++ {
		container := strings.ToLower(strings.TrimSpace(parts[i]))
		if container != "virtual-machines" && container != "jails" {
			continue
		}
		leaf := parts[i+1]
		for _, marker := range []string{"_gen-", "_previous-"} {
			idx := strings.Index(leaf, marker)
			if idx <= 0 {
				continue
			}
			if guestID, err := strconv.ParseUint(leaf[:idx], 10, 64); err != nil || guestID == 0 {
				continue
			}
			target := append(append([]string{}, parts[:i+1]...), leaf[:idx])
			target = append(target, parts[i+2:]...)
			return strings.Join(target, "/"), strings.Join(parts[:i+2], "/"), true
		}
	}
	return "", "", false
}

func (s *Service) runLocalReplicationScript(ctx context.Context, script string) (string, error) {
	output, err := utils.RunCommandWithContext(ctx, "/bin/sh", "-c", script)
	if err != nil {
		return strings.TrimSpace(output), fmt.Errorf("%s: %w", strings.TrimSpace(output), err)
	}
	return strings.TrimSpace(output), nil
}

func (s *Service) reclaimTargetReplicationLineage(
	ctx context.Context,
	target *clusterModels.BackupTarget,
	targetDataset string,
	policyID uint,
) error {
	targetDataset, err := validateExactReplicationDatasetPath(targetDataset)
	if err != nil {
		return fmt.Errorf("invalid_replication_target_dataset: %w", err)
	}
	output, err := s.runTargetDatasetScript(ctx, target, targetDataset, buildReclaimReplicationLineageScript(targetDataset, policyID))
	if err != nil {
		return fmt.Errorf("reclaim_replication_lineage_failed: %s: %w", strings.TrimSpace(output), err)
	}
	logReclaimedReplicationLineage(policyID, output)
	return nil
}

func (s *Service) reclaimLocalReplicationLineage(ctx context.Context, datasets []string, policyID uint) error {
	for _, dataset := range datasets {
		dataset, err := validateExactReplicationDatasetPath(dataset)
		if err != nil {
			return fmt.Errorf("invalid_replication_dataset: %w", err)
		}
		output, err := s.runLocalReplicationScript(ctx, buildReclaimReplicationLineageScript(dataset, policyID))
		if err != nil {
			return fmt.Errorf("reclaim_local_replication_lineage_%s_failed: %w", dataset, err)
		}
		logReclaimedReplicationLineage(policyID, output)
	}
	return nil
}

func logReclaimedReplicationLineage(policyID uint, output string) {
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		if dataset, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "replication_lineage_reclaimed:"); ok {
			logger.L.Info().
				Uint("policy_id", policyID).
				Str("dataset", dataset).
				Msg("replication_lineage_reclaimed")
		}
	}
}

func (s *Service) destroyLocalRetiredReplicationLineage(ctx context.Context, sibling string, policyID uint) error {
	sibling, err := validateExactReplicationDatasetPath(sibling)
	if err != nil {
		return fmt.Errorf("invalid_replication_lineage_dataset: %w", err)
	}
	targetDataset, siblingRoot, ok := replicationLineageSibling(sibling)
	if !ok || siblingRoot != sibling {
		return fmt.Errorf("replication_lineage_target_unknown:%s", sibling)
	}
	if _, err := s.runLocalReplicationScript(ctx, buildDestroyRetiredReplicationLineageScript(sibling, targetDataset, policyID)); err != nil {
		return fmt.Errorf("destroy_retired_replication_lineage_%s_failed: %w", sibling, err)
	}
	return nil
}

func (s *Service) cleanupLocalRetiredReplicationLineage(ctx context.Context, policyID uint, roots []string) {
	if policyID == 0 || len(roots) == 0 {
		return
	}
	filesystems, err := s.listLocalFilesystemDatasets(ctx)
	if err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policyID).Msg("replication_retired_lineage_list_failed")
		return
	}
	volumes, err := s.listLocalVolumeDatasets(ctx)
	if err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policyID).Msg("replication_retired_lineage_list_failed")
		return
	}
	wanted := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		wanted[normalizeDatasetPath(root)] = struct{}{}
	}
	for _, dataset := range append(filesystems, volumes...) {
		dataset = normalizeDatasetPath(dataset)
		targetDataset, siblingRoot, ok := replicationLineageSibling(dataset)
		if !ok || siblingRoot != dataset {
			continue
		}
		if _, ok := wanted[targetDataset]; !ok {
			continue
		}
		if err := s.destroyLocalRetiredReplicationLineage(ctx, dataset, policyID); err != nil {
			logger.L.Warn().Err(err).
				Uint("policy_id", policyID).
				Str("dataset", dataset).
				Msg("replication_retired_lineage_cleanup_failed")
			continue
		}
		logger.L.Info().
			Uint("policy_id", policyID).
			Str("dataset", dataset).
			Msg("replication_retired_lineage_removed")
	}
}

func replicationSnapshotClonesFromListing(listing, snapshotName string) string {
	var clones []string
	for _, line := range strings.Split(listing, "\n") {
		name, value, found := strings.Cut(strings.TrimSpace(line), "\t")
		if !found || !strings.HasSuffix(name, "@"+snapshotName) {
			continue
		}
		clones = append(clones, strings.TrimSpace(value))
	}
	return strings.Join(clones, ",")
}

func (s *Service) localSnapshotPinnedByLineage(ctx context.Context, dataset, snapshotName string) bool {
	output, err := utils.RunCommandWithContext(ctx, "zfs", "list", "-H", "-t", "snapshot", "-o", "name,clones", "-r", dataset)
	if err != nil {
		return false
	}
	return replicationSnapshotClonesAreLineage(dataset, replicationSnapshotClonesFromListing(output, snapshotName))
}

func (s *Service) remoteSnapshotPinnedByLineage(
	ctx context.Context,
	target *clusterModels.BackupTarget,
	dataset string,
	snapshotName string,
) bool {
	output, err := s.runTargetSSH(ctx, target, "zfs", "list", "-H", "-t", "snapshot", "-o", "name,clones", "-r", dataset)
	if err != nil {
		return false
	}
	return replicationSnapshotClonesAreLineage(dataset, replicationSnapshotClonesFromListing(output, snapshotName))
}

func replicationSnapshotClonesAreLineage(dataset, clonesOutput string) bool {
	dataset = normalizeDatasetPath(dataset)
	seen := false
	for _, field := range strings.FieldsFunc(clonesOutput, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\t' || r == ' '
	}) {
		clone := normalizeDatasetPath(field)
		if clone == "" || clone == "-" {
			continue
		}
		seen = true
		targetDataset, _, ok := replicationLineageSibling(clone)
		if !ok || (targetDataset != dataset && !strings.HasPrefix(targetDataset, dataset+"/")) {
			return false
		}
	}
	return seen
}
