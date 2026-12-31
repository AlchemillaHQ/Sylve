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
	"sort"
	"strconv"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const (
	ReplicationQuarantineKindDiverged = "diverged"
	ReplicationQuarantineKindOrphaned = "orphaned"

	replicationQuarantinePropKind   = "sylve:quarantine-kind"
	replicationQuarantinePropPolicy = "sylve:quarantine-policy"
	replicationQuarantinePropGuest  = "sylve:quarantine-guest"
	replicationQuarantinePropEpoch  = "sylve:quarantine-epoch"
	replicationQuarantinePropAt     = "sylve:quarantine-at"

	replicationQuarantineReminderEvery = 24 * time.Hour
	replicationQuarantineCheckEvery    = time.Hour
	replicationUnlistedReplicaGrace    = 24 * time.Hour
)

var replicationProvenancePropertyNames = []string{
	replicationPropertyPolicyID,
	replicationPropertyRunID,
	replicationPropertyOwnerEpoch,
	replicationPropertySource,
	replicationPropertyTarget,
	replicationPropertyRole,
	replicationPropertyState,
	replicationPropertySnapshot,
	replicationPropertySnapshotGUID,
	replicationPropertyRetainedAt,
}

type ReplicationQuarantineEntry struct {
	NodeID        string `json:"nodeId"`
	Dataset       string `json:"dataset"`
	Kind          string `json:"kind"`
	PolicyID      uint   `json:"policyId"`
	GuestType     string `json:"guestType"`
	GuestID       uint   `json:"guestId"`
	Epoch         uint64 `json:"epoch"`
	QuarantinedAt string `json:"quarantinedAt"`
	UsedBytes     uint64 `json:"usedBytes"`
}

func (s *Service) divergedReplicationRoots(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	roots []string,
) ([]string, string, error) {
	candidates := make([]string, 0, len(roots))
	currentEpoch := strconv.FormatUint(replicationPolicyOwnerEpoch(policy), 10)
	for _, root := range roots {
		epoch, err := readLocalReplicationProperty(ctx, root, replicationPropertyOwnerEpoch)
		if err != nil && !errors.Is(err, errReplicationPropertyNotLocal) {
			return nil, "", fmt.Errorf("replication_divergence_epoch_read_failed_%s: %w", root, err)
		}
		if err == nil && epoch == currentEpoch {
			continue
		}
		candidates = append(candidates, root)
	}
	if len(candidates) == 0 {
		return nil, "", nil
	}
	snapshot, err := replicationGenerationSnapshotName(policy.ID, strings.TrimSpace(policy.TransitionGenerationID))
	if err != nil {
		return candidates, "promoted_generation_unknown", nil
	}
	for _, root := range candidates {
		output, err := utils.RunCommandWithContext(
			ctx, "zfs", "get", "-H", "-p", "-o", "name,value", "-r", "-t", "filesystem,volume", "written@"+snapshot, root,
		)
		if err != nil {
			return nil, "", fmt.Errorf("replication_divergence_check_failed_%s: %w", root, err)
		}
		if reason := replicationWrittenSinceShared(output); reason != "" {
			return candidates, reason, nil
		}
	}
	return nil, "", nil
}

func replicationWrittenSinceShared(output string) string {
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		if fields[1] == "-" {
			return "shared_snapshot_missing:" + fields[0]
		}
		written, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil || written > 0 {
			return "written_since_shared_snapshot:" + fields[0]
		}
	}
	return ""
}

func (s *Service) quarantineLocalReplicationRoots(
	ctx context.Context,
	roots []string,
	kind string,
	policy *clusterModels.ReplicationPolicy,
	epoch uint64,
) ([]string, error) {
	suffix := epoch
	if kind == ReplicationQuarantineKindOrphaned {
		suffix = uint64(policy.ID)
	}
	at := s.now().UTC().Format(time.RFC3339)
	moved := make([]string, 0, len(roots))
	for _, root := range roots {
		root = normalizeDatasetPath(root)
		name := root
		if marker := fmt.Sprintf("_%s-%d", kind, suffix); !strings.HasSuffix(root, marker) {
			free, err := freeReplicationQuarantineName(ctx, root+marker)
			if err != nil {
				return moved, err
			}
			if output, err := utils.RunCommandWithContext(ctx, "zfs", "rename", root, free); err != nil {
				return moved, fmt.Errorf("replication_quarantine_rename_failed_%s: %s: %w", root, strings.TrimSpace(output), err)
			}
			forgetReplicationDatasetListing(ctx)
			name = free
		}
		moved = append(moved, name)
		if err := sealReplicationQuarantine(ctx, name, kind, policy, epoch, at); err != nil {
			return moved, err
		}
	}
	return moved, nil
}

func freeReplicationQuarantineName(ctx context.Context, base string) (string, error) {
	for attempt := 1; attempt <= 100; attempt++ {
		name := base
		if attempt > 1 {
			name = fmt.Sprintf("%s-%d", base, attempt)
		}
		if _, err := utils.RunCommandWithContext(ctx, "zfs", "list", "-H", "-o", "name", name); err != nil {
			return name, nil
		}
	}
	return "", fmt.Errorf("replication_quarantine_name_exhausted: %s", base)
}

func sealReplicationQuarantine(
	ctx context.Context,
	name string,
	kind string,
	policy *clusterModels.ReplicationPolicy,
	epoch uint64,
	at string,
) error {
	args := []string{
		"set",
		replicationQuarantinePropKind + "=" + kind,
		replicationQuarantinePropPolicy + "=" + strconv.FormatUint(uint64(policy.ID), 10),
		replicationQuarantinePropGuest + "=" + strings.TrimSpace(policy.GuestType) + ":" + strconv.FormatUint(uint64(policy.GuestID), 10),
		replicationQuarantinePropEpoch + "=" + strconv.FormatUint(epoch, 10),
		replicationQuarantinePropAt + "=" + at,
		name,
	}
	if output, err := utils.RunCommandWithContext(ctx, "zfs", args...); err != nil {
		return fmt.Errorf("replication_quarantine_mark_failed: %s: %w", strings.TrimSpace(output), err)
	}
	for _, property := range replicationProvenancePropertyNames {
		if output, err := utils.RunCommandWithContext(ctx, "zfs", "inherit", "-r", property, name); err != nil {
			return fmt.Errorf("replication_quarantine_provenance_strip_failed_%s: %s: %w", property, strings.TrimSpace(output), err)
		}
	}
	if output, err := utils.RunCommandWithContext(ctx, "zfs", "set", "readonly=on", name); err != nil {
		return fmt.Errorf("replication_quarantine_readonly_failed: %s: %w", strings.TrimSpace(output), err)
	}
	listing, err := utils.RunCommandWithContext(ctx, "zfs", "list", "-H", "-r", "-t", "filesystem", "-o", "name", name)
	if err != nil {
		return fmt.Errorf("replication_quarantine_list_failed: %w", err)
	}
	filesystems := strings.Fields(listing)
	sort.SliceStable(filesystems, func(i, j int) bool {
		return strings.Count(filesystems[i], "/") > strings.Count(filesystems[j], "/")
	})
	for _, filesystem := range filesystems {
		_, _ = utils.RunCommandWithContext(ctx, "zfs", "umount", filesystem)
		if output, err := utils.RunCommandWithContext(ctx, "zfs", "set", "canmount=noauto", filesystem); err != nil {
			return fmt.Errorf("replication_quarantine_canmount_failed_%s: %s: %w", filesystem, strings.TrimSpace(output), err)
		}
	}
	return nil
}

func (s *Service) ListLocalReplicationQuarantine(ctx context.Context) ([]ReplicationQuarantineEntry, error) {
	output, err := utils.RunCommandWithContext(
		ctx, "zfs", "get", "-H", "-p", "-o", "name,property,value", "-s", "local", "-t", "filesystem,volume",
		strings.Join([]string{
			replicationQuarantinePropKind, replicationQuarantinePropPolicy, replicationQuarantinePropGuest,
			replicationQuarantinePropEpoch, replicationQuarantinePropAt,
		}, ","),
	)
	if err != nil {
		return nil, err
	}
	nodeID := ""
	if s.Cluster != nil {
		nodeID = strings.TrimSpace(s.Cluster.LocalNodeID())
	}
	entries := make([]ReplicationQuarantineEntry, 0)
	for name, values := range parseLocalReplicationProperties(output) {
		kind := values[replicationQuarantinePropKind]
		if kind != ReplicationQuarantineKindDiverged && kind != ReplicationQuarantineKindOrphaned {
			continue
		}
		entry := ReplicationQuarantineEntry{NodeID: nodeID, Dataset: name, Kind: kind, QuarantinedAt: values[replicationQuarantinePropAt]}
		if id, err := strconv.ParseUint(values[replicationQuarantinePropPolicy], 10, 64); err == nil {
			entry.PolicyID = uint(id)
		}
		if guestType, guestID, ok := strings.Cut(values[replicationQuarantinePropGuest], ":"); ok {
			entry.GuestType = guestType
			if id, err := strconv.ParseUint(guestID, 10, 64); err == nil {
				entry.GuestID = uint(id)
			}
		}
		if epoch, err := strconv.ParseUint(values[replicationQuarantinePropEpoch], 10, 64); err == nil {
			entry.Epoch = epoch
		}
		if used, err := utils.RunCommandWithContext(ctx, "zfs", "get", "-H", "-p", "-o", "value", "used", name); err == nil {
			if bytes, parseErr := strconv.ParseUint(strings.TrimSpace(used), 10, 64); parseErr == nil {
				entry.UsedBytes = bytes
			}
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Dataset < entries[j].Dataset })
	return entries, nil
}

func (s *Service) PurgeLocalReplicationQuarantine(ctx context.Context, dataset string) error {
	dataset = normalizeDatasetPath(dataset)
	entries, err := s.ListLocalReplicationQuarantine(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range entries {
		if entry.Dataset == dataset {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("replication_quarantine_not_found")
	}
	if err := s.destroyLocalDatasetIncludingDependentsWithRetry(ctx, dataset, 5, 500*time.Millisecond, nil); err != nil {
		if strings.Contains(err.Error(), "outside its tree") {
			return fmt.Errorf("replication_quarantine_clone_conflict: %w", err)
		}
		return fmt.Errorf("replication_quarantine_purge_failed: %w", err)
	}
	logger.L.Warn().Str("dataset", dataset).Msg("replication_quarantine_purged")
	return nil
}

func (s *Service) notifyReplicationQuarantine(entries []ReplicationQuarantineEntry, reminder bool) {
	if len(entries) == 0 {
		return
	}
	host, _ := os.Hostname()
	var total uint64
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		total += entry.UsedBytes
		names = append(names, entry.Dataset)
	}
	title := fmt.Sprintf("Quarantined replica data on %s", host)
	body := fmt.Sprintf(
		"%s keeps %d quarantined %s (%s): %s. Diverged copies hold writes that never reached the guest's current node; orphaned copies are replicas of a force-deleted policy. Nothing is deleted automatically: review them under Replication and purge them when they're no longer needed.",
		host, len(entries), pluralWord(len(entries), "dataset", "datasets"), humanBytes(total), strings.Join(names, ", "),
	)
	fingerprint := "replication-quarantine-" + strings.Join(names, ",")
	if reminder {
		fingerprint += "-" + s.now().UTC().Format("2006-01-02")
	}
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := notifier.Emit(notifyCtx, notifier.EventInput{
		Kind:        "replication.quarantine",
		Title:       title,
		Body:        body,
		Severity:    "warning",
		Source:      "replication.quarantine",
		Fingerprint: fingerprint,
		Metadata:    map[string]string{"datasets": strings.Join(names, ",")},
	}); err != nil {
		logger.L.Warn().Err(err).Msg("replication_quarantine_notification_failed")
	}
}

func (s *Service) retireUnlistedReplicaCopies(ctx context.Context) {
	now := s.now()
	s.quarantineMu.Lock()
	first := s.unlistedReplicasCheckedAt.IsZero()
	if !first && now.Sub(s.unlistedReplicasCheckedAt) < replicationQuarantineCheckEvery {
		s.quarantineMu.Unlock()
		return
	}
	s.unlistedReplicasCheckedAt = now
	s.quarantineMu.Unlock()
	if first || !s.replicationStartupIsReady() || !s.Cluster.LeaderKnown() {
		return
	}

	moved, err := s.quarantineUnlistedReplicaCopies(ctx, now)
	if err != nil {
		logger.L.Warn().Err(err).Msg("replication_unlisted_replica_check_failed")
	}
	if len(moved) == 0 {
		return
	}
	logger.L.Warn().Strs("quarantined", moved).Msg("replication_unlisted_replicas_quarantined")
	if entries, listErr := s.ListLocalReplicationQuarantine(ctx); listErr == nil {
		s.notifyReplicationQuarantine(entries, false)
	}
}

func (s *Service) quarantineUnlistedReplicaCopies(ctx context.Context, now time.Time) ([]string, error) {
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if localNodeID == "" {
		return nil, nil
	}
	datasets, err := s.listLocalFilesystemDatasets(ctx)
	if err != nil {
		return nil, err
	}
	properties, err := s.readLocalReplicationProperties(ctx, replicationPropertyPolicyID, replicationPropertyRole, replicationPropertySnapshot)
	if err != nil {
		return nil, err
	}
	var moved []string
	var errs error
	for _, dataset := range datasets {
		dataset = normalizeDatasetPath(dataset)
		if isReplicationLineageDatasetPath(dataset) {
			continue
		}
		guestType, guestID, root, canonical := parseCanonicalReplicationGuestDataset(dataset)
		if !canonical || normalizeDatasetPath(root) != dataset {
			continue
		}
		values := properties[dataset]
		if values[replicationPropertyRole] != replicationRoleStandby {
			continue
		}
		policyID, parseErr := strconv.ParseUint(values[replicationPropertyPolicyID], 10, 64)
		if parseErr != nil || policyID == 0 {
			continue
		}
		var policy clusterModels.ReplicationPolicy
		found := s.DB.WithContext(ctx).Preload("Targets").Where("id = ?", policyID).Limit(1).Find(&policy)
		if found.Error != nil {
			errs = errors.Join(errs, found.Error)
			continue
		}
		if found.RowsAffected == 0 || policy.GuestType != guestType || policy.GuestID != guestID ||
			replicationPolicyListsNode(&policy, localNodeID) {
			continue
		}
		registered, lookupErr := s.replicationGuestRegistrationStatus(guestType, guestID)
		if lookupErr != nil || registered {
			continue
		}
		updatedAt, ok := s.replicaLastReceivedAt(ctx, dataset, values[replicationPropertySnapshot])
		if !ok || now.Sub(updatedAt) < replicationUnlistedReplicaGrace {
			continue
		}
		names, quarantineErr := s.quarantineLocalReplicationRoots(
			ctx, []string{dataset}, ReplicationQuarantineKindOrphaned, &policy, policy.OwnerEpoch,
		)
		moved = append(moved, names...)
		errs = errors.Join(errs, quarantineErr)
	}
	return moved, errs
}

func replicationPolicyListsNode(policy *clusterModels.ReplicationPolicy, nodeID string) bool {
	if transitionStateInProgress(policy.TransitionState) {
		return true
	}
	for _, listed := range []string{
		policy.ActiveNodeID, policy.SourceNodeID, policy.TransitionSourceNodeID, policy.TransitionTargetNodeID,
	} {
		if strings.TrimSpace(listed) == nodeID {
			return true
		}
	}
	for _, target := range policy.Targets {
		if strings.TrimSpace(target.NodeID) == nodeID {
			return true
		}
	}
	return false
}

func (s *Service) replicaLastReceivedAt(ctx context.Context, dataset, snapshot string) (time.Time, bool) {
	snapshot = strings.TrimSpace(snapshot)
	if snapshot == "" {
		return time.Time{}, false
	}
	created, err := s.localDatasetCreationTimes(ctx, []string{dataset + "@" + snapshot})
	if err != nil {
		return time.Time{}, false
	}
	at, ok := created[normalizeDatasetPath(dataset+"@"+snapshot)]
	return at, ok
}

func (s *Service) remindReplicationQuarantine(ctx context.Context) {
	now := s.now()
	s.quarantineMu.Lock()
	if now.Sub(s.quarantineCheckedAt) < replicationQuarantineCheckEvery {
		s.quarantineMu.Unlock()
		return
	}
	s.quarantineCheckedAt = now
	remind := now.Sub(s.quarantineRemindedAt) >= replicationQuarantineReminderEvery
	s.quarantineMu.Unlock()
	if !remind {
		return
	}
	entries, err := s.ListLocalReplicationQuarantine(ctx)
	if err != nil || len(entries) == 0 {
		return
	}
	s.notifyReplicationQuarantine(entries, true)
	s.quarantineMu.Lock()
	s.quarantineRemindedAt = now
	s.quarantineMu.Unlock()
}

func pluralWord(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func humanBytes(value uint64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := uint64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(value)/float64(div), "KMGTPE"[exp])
}

type ReplicationQuarantineListing struct {
	Entries     []ReplicationQuarantineEntry `json:"entries"`
	Unreachable []string                     `json:"unreachable"`
}

type replicationQuarantinePurgeRequest struct {
	Dataset string `json:"dataset"`
}

func (s *Service) ListReplicationQuarantine(ctx context.Context) (ReplicationQuarantineListing, error) {
	listing := ReplicationQuarantineListing{Entries: []ReplicationQuarantineEntry{}, Unreachable: []string{}}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	nodeIDs := []string{localNodeID}
	online := map[string]bool{localNodeID: true}
	if !s.Cluster.Standalone() {
		nodes, err := s.Cluster.Nodes()
		if err != nil {
			return listing, err
		}
		for _, node := range nodes {
			nodeID := strings.TrimSpace(node.NodeUUID)
			if nodeID == "" || nodeID == localNodeID {
				continue
			}
			nodeIDs = append(nodeIDs, nodeID)
			online[nodeID] = strings.EqualFold(strings.TrimSpace(node.Status), "online")
		}
	}
	type result struct {
		nodeID  string
		entries []ReplicationQuarantineEntry
		err     error
	}
	results := make(chan result, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		if !online[nodeID] {
			results <- result{nodeID: nodeID, err: fmt.Errorf("node_offline")}
			continue
		}
		go func(nodeID string) {
			callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if nodeID == localNodeID {
				entries, err := s.ListLocalReplicationQuarantine(callCtx)
				results <- result{nodeID: nodeID, entries: entries, err: err}
				return
			}
			entries, err := cluster.CallNode[struct{}, []ReplicationQuarantineEntry](
				callCtx, s.Cluster, nodeID, "replication-quarantine-list", struct{}{},
			)
			results <- result{nodeID: nodeID, entries: entries, err: err}
		}(nodeID)
	}
	for range nodeIDs {
		got := <-results
		if got.err != nil {
			listing.Unreachable = append(listing.Unreachable, got.nodeID)
			continue
		}
		listing.Entries = append(listing.Entries, got.entries...)
	}
	sort.Slice(listing.Entries, func(i, j int) bool {
		if listing.Entries[i].NodeID != listing.Entries[j].NodeID {
			return listing.Entries[i].NodeID < listing.Entries[j].NodeID
		}
		return listing.Entries[i].Dataset < listing.Entries[j].Dataset
	})
	sort.Strings(listing.Unreachable)
	return listing, nil
}

func (s *Service) PurgeReplicationQuarantine(ctx context.Context, nodeID, dataset string) error {
	dataset = strings.TrimSpace(dataset)
	if dataset == "" {
		return fmt.Errorf("replication_quarantine_dataset_required")
	}
	nodeID = strings.TrimSpace(nodeID)
	if nodeID == "" || nodeID == strings.TrimSpace(s.Cluster.LocalNodeID()) {
		return s.PurgeLocalReplicationQuarantine(ctx, dataset)
	}
	_, err := cluster.CallNode[replicationQuarantinePurgeRequest, struct{}](
		ctx, s.Cluster, nodeID, "replication-quarantine-purge", replicationQuarantinePurgeRequest{Dataset: dataset},
	)
	return err
}
