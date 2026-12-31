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
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const replicationTombstoneReconcileTimeout = 2 * time.Minute

func (s *Service) requireReplicationRecoveryLeader() error {
	if !s.replicationLocalIsLeader() {
		return fmt.Errorf("not_leader")
	}
	if !s.replicationClustered() {
		return fmt.Errorf("cluster_protocol_outdated")
	}
	return nil
}

func (s *Service) CancelReplicationPolicyDelete(ctx context.Context, policyID uint) error {
	if policyID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	if err := s.requireReplicationRecoveryLeader(); err != nil {
		return err
	}
	if !s.acquirePolicyTransition(policyID) {
		return fmt.Errorf("replication_policy_delete_in_progress")
	}
	defer s.releasePolicyTransition(policyID)
	policy, err := s.Cluster.GetReplicationPolicyByID(policyID)
	if err != nil {
		return err
	}
	if policy == nil {
		return fmt.Errorf("replication_policy_not_found")
	}
	if policy.ProtectionState != clusterModels.ReplicationProtectionStateDeleting {
		return fmt.Errorf("replication_policy_not_deleting")
	}
	if err := s.Cluster.CancelReplicationPolicyDelete(clusterModels.ReplicationPolicyCancelDelete{
		PolicyID:           policy.ID,
		ExpectedOwnerEpoch: policy.OwnerEpoch,
	}); err != nil {
		return err
	}
	logger.L.Info().Uint("policy_id", policy.ID).Uint64("owner_epoch", policy.OwnerEpoch).Msg("replication_policy_delete_cancelled")
	s.emitLeftPanelRefresh("replication_policy_delete_cancelled")
	return nil
}

type ReplicationForceDeleteRequest struct {
	PolicyID         uint
	RequestedBy      string
	Reason           string
	ConfirmOwnerLost bool
}

func (s *Service) ForceDeleteReplicationPolicy(ctx context.Context, request ReplicationForceDeleteRequest) error {
	if request.PolicyID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	if !request.ConfirmOwnerLost {
		return fmt.Errorf("confirm_owner_lost_required")
	}
	if err := s.requireReplicationRecoveryLeader(); err != nil {
		return err
	}
	if !s.acquirePolicyTransition(request.PolicyID) {
		return fmt.Errorf("replication_policy_busy")
	}
	defer s.releasePolicyTransition(request.PolicyID)
	policy, err := s.Cluster.GetReplicationPolicyByID(request.PolicyID)
	if err != nil {
		return err
	}
	if policy == nil {
		return fmt.Errorf("replication_policy_not_found")
	}
	owner := strings.TrimSpace(replicationPolicyOwnerNode(policy))
	epoch := replicationPolicyOwnerEpoch(policy)
	if owner == "" || epoch == 0 {
		return fmt.Errorf("replication_policy_owner_missing")
	}
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return err
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	if nodeOnlineByID(nodeByID, owner) {
		return fmt.Errorf("replication_force_delete_owner_online_use_delete")
	}
	quorumOK, quorumErr := s.hasFailoverQuorum(nodeByID)
	if quorumErr != nil {
		return fmt.Errorf("force_delete_quorum_check_failed: %w", quorumErr)
	}
	if !quorumOK {
		return fmt.Errorf("force_delete_requires_quorum")
	}
	if err := s.Cluster.ForceDeleteReplicationPolicy(clusterModels.ReplicationPolicyForceDelete{
		PolicyID:           policy.ID,
		ExpectedOwnerEpoch: epoch,
		RequestedBy:        strings.TrimSpace(request.RequestedBy),
		Reason:             strings.TrimSpace(request.Reason),
	}); err != nil {
		return err
	}
	s.replicationCountersDelete(policy.ID)
	logger.L.Warn().Uint("policy_id", policy.ID).Str("owner", owner).Uint64("owner_epoch", epoch).
		Str("requested_by", strings.TrimSpace(request.RequestedBy)).Msg("replication_policy_force_deleted")
	s.emitLeftPanelRefresh("replication_policy_force_deleted")
	go s.reconcileReplicationTombstonesClusterWide(owner, nodeByID)
	return nil
}

func (s *Service) reconcileReplicationTombstonesClusterWide(skip string, nodeByID map[string]clusterModels.ClusterNode) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	for nodeID := range nodeByID {
		if nodeID == skip || !nodeOnlineByID(nodeByID, nodeID) {
			continue
		}
		var err error
		if nodeID == localNodeID {
			err = s.reconcileReplicationTombstones(ctx)
		} else {
			err = s.callNodeWithRetry(ctx, nodeID, "replication-tombstone-reconcile", struct{}{}, 2*time.Minute)
		}
		if err != nil {
			logger.L.Warn().Err(err).Str("node_id", nodeID).Msg("replication_tombstone_reconcile_deferred")
		}
	}
}

func (s *Service) reconcileReplicationTombstones(ctx context.Context) error {
	tombstones, err := s.Cluster.ReplicationPolicyTombstones()
	if err != nil || len(tombstones) == 0 {
		return err
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if localNodeID == "" {
		return fmt.Errorf("replication_tombstone_local_node_unknown")
	}
	s.tombstoneMu.Lock()
	defer s.tombstoneMu.Unlock()
	if s.tombstonesHandled == nil {
		handled, err := loadHandledReplicationTombstones()
		if err != nil {
			logger.L.Warn().Err(err).Msg("replication_handled_tombstones_load_failed")
			handled = make(map[uint]struct{})
		}
		s.tombstonesHandled = handled
	}
	var errs error
	for i := range tombstones {
		if _, handled := s.tombstonesHandled[tombstones[i].PolicyID]; handled {
			continue
		}
		if err := s.reconcileReplicationTombstone(ctx, &tombstones[i], localNodeID); err != nil {
			errs = errors.Join(errs, fmt.Errorf("policy %d: %w", tombstones[i].PolicyID, err))
			continue
		}
		s.tombstonesHandled[tombstones[i].PolicyID] = struct{}{}
		if err := persistHandledReplicationTombstones(s.tombstonesHandled); err != nil {
			logger.L.Warn().Err(err).Uint("policy_id", tombstones[i].PolicyID).Msg("replication_handled_tombstones_persist_failed")
		}
	}
	return errs
}

func replicationTombstonesHandledPath() (string, error) {
	observationPath, err := replicationFenceObservationPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(observationPath), replicationTombstonesHandledFile), nil
}

func loadHandledReplicationTombstones() (map[uint]struct{}, error) {
	path, err := replicationTombstonesHandledPath()
	if err != nil {
		return nil, err
	}
	handled := make(map[uint]struct{})
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return handled, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []uint
	if err := json.Unmarshal(data, &ids); err != nil {
		return nil, fmt.Errorf("decode_replication_handled_tombstones_failed: %w", err)
	}
	for _, id := range ids {
		handled[id] = struct{}{}
	}
	return handled, nil
}

func persistHandledReplicationTombstones(handled map[uint]struct{}) error {
	path, err := replicationTombstonesHandledPath()
	if err != nil {
		return err
	}
	ids := slices.Sorted(maps.Keys(handled))
	return writeReplicationStateFile(path, ids)
}

func (s *Service) reconcileReplicationTombstone(
	ctx context.Context,
	tombstone *clusterModels.ReplicationPolicyTombstone,
	localNodeID string,
) error {
	var protecting int64
	if err := s.DB.WithContext(ctx).Model(&clusterModels.ReplicationPolicy{}).
		Where("guest_type = ? AND guest_id = ?", tombstone.GuestType, tombstone.GuestID).
		Count(&protecting).Error; err != nil {
		return err
	}
	if protecting > 0 {
		return nil
	}
	policy := &clusterModels.ReplicationPolicy{
		ID: tombstone.PolicyID, GuestType: tombstone.GuestType, GuestID: tombstone.GuestID,
		SourceNodeID: tombstone.OwnerNodeID, ActiveNodeID: tombstone.OwnerNodeID, OwnerEpoch: tombstone.OwnerEpoch,
	}
	roots, err := s.findLocalGuestDatasets(ctx, tombstone.GuestType, tombstone.GuestID)
	if err != nil {
		return fmt.Errorf("replication_tombstone_dataset_discovery_failed: %w", err)
	}
	if localNodeID == strings.TrimSpace(tombstone.OwnerNodeID) {
		claimedAway, err := s.replicationGuestClaimedAway(tombstone, localNodeID)
		if err != nil {
			return err
		}
		if !claimedAway {
			if err := s.reclaimLocalReplicationLineage(ctx, roots, tombstone.PolicyID); err != nil {
				logger.L.Warn().Err(err).Uint("policy_id", tombstone.PolicyID).Msg("replication_force_deleted_lineage_reclaim_failed")
			}
			if err := s.quarantineReplicationPolicySiblings(ctx, policy, roots, tombstone.OwnerEpoch); err != nil {
				return err
			}
			if err := s.cleanupLocalReplicationPolicySnapshots(ctx, tombstone.PolicyID, max(tombstone.OwnerEpoch, 1), localNodeID, roots); err != nil {
				logger.L.Warn().Err(err).Uint("policy_id", tombstone.PolicyID).Msg("replication_force_deleted_snapshot_cleanup_incomplete")
			}
			return s.releaseForceDeletedReplicationGuest(ctx, policy, roots)
		}
	}
	hasRecord, err := s.localReplicationGuestRecordExists(tombstone.GuestType, tombstone.GuestID)
	if err != nil {
		return err
	}
	properties, err := s.readLocalReplicationProperties(ctx, replicationPropertyPolicyID)
	if err != nil {
		return err
	}
	var createdAt map[string]time.Time
	if hasRecord && !tombstone.ForcedAt.IsZero() {
		if createdAt, err = s.localDatasetCreationTimes(ctx, roots); err != nil {
			return err
		}
	}
	want := strconv.FormatUint(uint64(tombstone.PolicyID), 10)
	quarantine := make([]string, 0, len(roots))
	for _, root := range roots {
		root = normalizeDatasetPath(root)
		if properties[root][replicationPropertyPolicyID] == want {
			quarantine = append(quarantine, root)
			continue
		}
		if !hasRecord {
			continue
		}
		if created, ok := createdAt[root]; tombstone.ForcedAt.IsZero() || (ok && !created.After(tombstone.ForcedAt)) {
			quarantine = append(quarantine, root)
		}
	}
	if len(quarantine) == 0 {
		return s.quarantineReplicationPolicySiblings(ctx, policy, roots, tombstone.OwnerEpoch)
	}
	if hasRecord {
		running, err := s.isReplicationGuestRunning(tombstone.GuestType, tombstone.GuestID)
		if err != nil {
			return err
		}
		if running {
			if err := s.stopReplicationGuestVerified(ctx, tombstone.GuestType, tombstone.GuestID); err != nil {
				return fmt.Errorf("replication_tombstone_guest_stop_failed: %w", err)
			}
		}
	}
	moved, quarantineErr := s.quarantineLocalReplicationRoots(
		ctx, quarantine, ReplicationQuarantineKindOrphaned, policy, tombstone.OwnerEpoch,
	)
	logger.L.Warn().Err(quarantineErr).Uint("policy_id", tombstone.PolicyID).Bool("stale_owner", hasRecord).
		Strs("quarantined", moved).Msg("replication_force_deleted_replicas_quarantined")
	if entries, listErr := s.ListLocalReplicationQuarantine(ctx); listErr == nil {
		s.notifyReplicationQuarantine(entries, false)
	}
	if quarantineErr != nil {
		return quarantineErr
	}
	if err := s.quarantineReplicationPolicySiblings(ctx, policy, roots, tombstone.OwnerEpoch); err != nil {
		return err
	}
	if !hasRecord {
		return nil
	}
	switch tombstone.GuestType {
	case clusterModels.ReplicationGuestTypeVM:
		_, err = s.retireStaleNonOwnerVMMetadata(ctx, tombstone.GuestID, localNodeID, tombstone.OwnerNodeID)
	default:
		_, err = s.retireStaleNonOwnerJailMetadata(ctx, tombstone.GuestID, localNodeID, tombstone.OwnerNodeID)
	}
	return err
}

func (s *Service) replicationGuestClaimedAway(tombstone *clusterModels.ReplicationPolicyTombstone, localNodeID string) (bool, error) {
	claims, err := s.Cluster.ReplicationClaimsForGuest(tombstone.GuestType, tombstone.GuestID)
	if err != nil {
		return false, err
	}
	for _, claim := range claims {
		if claim.OwnerEpoch >= tombstone.OwnerEpoch && strings.TrimSpace(claim.ClaimedBy) != localNodeID {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) localDatasetCreationTimes(ctx context.Context, datasets []string) (map[string]time.Time, error) {
	created := make(map[string]time.Time, len(datasets))
	if len(datasets) == 0 {
		return created, nil
	}
	args := append([]string{"get", "-Hp", "-o", "name,value", "creation"}, datasets...)
	output, err := utils.RunCommandWithContext(ctx, "zfs", args...)
	if err != nil {
		return nil, fmt.Errorf("replication_dataset_creation_lookup_failed: %w", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		seconds, parseErr := strconv.ParseInt(fields[1], 10, 64)
		if parseErr != nil {
			continue
		}
		created[normalizeDatasetPath(fields[0])] = time.Unix(seconds, 0).UTC()
	}
	return created, nil
}

func (s *Service) localReplicationGuestRecordExists(guestType string, guestID uint) (bool, error) {
	if guestType == clusterModels.ReplicationGuestTypeVM {
		vm, err := s.findVMByRID(guestID)
		return vm != nil, err
	}
	var count int64
	err := s.DB.Model(&jailModels.Jail{}).Where("ct_id = ?", guestID).Count(&count).Error
	return count > 0, err
}

func (s *Service) releaseForceDeletedReplicationGuest(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	roots []string,
) error {
	if err := s.unfenceReplicationGuestDatasetsIfNeeded(ctx, policy); err != nil {
		return err
	}
	properties, err := s.readLocalReplicationProperties(ctx, replicationPropertyPolicyID)
	if err != nil {
		return err
	}
	want := strconv.FormatUint(uint64(policy.ID), 10)
	released := make([]string, 0, len(roots))
	for _, root := range roots {
		root = normalizeDatasetPath(root)
		if properties[root][replicationPropertyPolicyID] != want {
			continue
		}
		for _, property := range replicationProvenancePropertyNames {
			if output, err := utils.RunCommandWithContext(ctx, "zfs", "inherit", "-r", property, root); err != nil {
				return fmt.Errorf("replication_release_provenance_strip_failed_%s: %s: %w", root, strings.TrimSpace(output), err)
			}
		}
		released = append(released, root)
	}
	s.replicationCountersDelete(policy.ID)
	logger.L.Warn().Uint("policy_id", policy.ID).Str("guest_type", policy.GuestType).Uint("guest_id", policy.GuestID).
		Strs("released", released).Msg("replication_force_deleted_guest_released")
	s.notifyReplicationGuestReleased(policy)
	return nil
}

func (s *Service) notifyReplicationGuestReleased(policy *clusterModels.ReplicationPolicy) {
	host, _ := os.Hostname()
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := notifier.Emit(notifyCtx, notifier.EventInput{
		Kind:  "replication.force_deleted",
		Title: fmt.Sprintf("Replication removed for %s %d on %s", policy.GuestType, policy.GuestID, host),
		Body: fmt.Sprintf(
			"The replication policy for %s %d was force deleted while %s was offline. The guest is now an ordinary unprotected guest on %s; Sylve didn't start or stop it. Create a new policy to protect it again.",
			policy.GuestType, policy.GuestID, host, host,
		),
		Severity:    "warning",
		Source:      "replication.force_delete",
		Fingerprint: fmt.Sprintf("replication-force-deleted-%d", policy.ID),
	}); err != nil {
		logger.L.Warn().Err(err).Msg("replication_force_delete_notification_failed")
	}
}

func (s *Service) quarantineReplicationPolicySiblings(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	roots []string,
	epoch uint64,
) error {
	properties, err := s.readLocalReplicationProperties(ctx, replicationPropertyPolicyID)
	if err != nil {
		return err
	}
	want := strconv.FormatUint(uint64(policy.ID), 10)
	siblings := make([]string, 0)
	for name, values := range properties {
		if values[replicationPropertyPolicyID] != want || slices.ContainsFunc(roots, func(root string) bool {
			root = normalizeDatasetPath(root)
			return name == root || strings.HasPrefix(name, root+"/")
		}) {
			continue
		}
		siblings = append(siblings, name)
	}
	if len(siblings) == 0 {
		return nil
	}
	sort.Strings(siblings)
	moved, err := s.quarantineLocalReplicationRoots(ctx, siblings, ReplicationQuarantineKindOrphaned, policy, epoch)
	logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Strs("quarantined", moved).
		Msg("replication_force_deleted_lineage_quarantined")
	return err
}

type replicationGuestPoolsRequest struct {
	GuestType string `json:"guestType"`
	GuestID   uint   `json:"guestId"`
}

func (s *Service) validateReplicationTargetPools(guestType string, guestID uint, ownerNodeID string, targetNodeIDs []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	guestPools, err := cluster.CallNode[replicationGuestPoolsRequest, []string](
		ctx, s.Cluster, ownerNodeID, "replication-guest-pools", replicationGuestPoolsRequest{GuestType: guestType, GuestID: guestID},
	)
	if err != nil || len(guestPools) == 0 {
		return nil
	}
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return nil
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	for _, targetNodeID := range targetNodeIDs {
		if !nodeOnlineByID(nodeByID, targetNodeID) {
			continue
		}
		pools, err := cluster.CallNode[struct{}, []string](ctx, s.Cluster, targetNodeID, "migration-target-pools", struct{}{})
		if err != nil {
			continue
		}
		for _, pool := range guestPools {
			if !slices.Contains(pools, pool) {
				name := strings.TrimSpace(nodeByID[targetNodeID].Hostname)
				if name == "" {
					name = targetNodeID
				}
				return fmt.Errorf("invalid_target_missing_pool: %s has no pool %s", name, pool)
			}
		}
	}
	return nil
}

func (s *Service) recordPromotionError(policy *clusterModels.ReplicationPolicy, activateErr error) {
	message := trimmedReplicationError(activateErr)
	if message == "" || message == strings.TrimSpace(policy.TransitionError) {
		return
	}
	transition := transitionPayloadFromPolicy(policy)
	transition.Error = message
	if err := s.Cluster.UpdateReplicationPolicyTransition(policy.ID, transition); err != nil {
		logger.L.Debug().Err(err).Uint("policy_id", policy.ID).Msg("replication_promotion_error_record_failed")
		return
	}
	policy.TransitionError = message
}

func trimmedReplicationError(err error) string {
	message := strings.TrimSpace(replicationErrorText(err))
	if len(message) > 1024 {
		message = message[:1024]
	}
	return message
}
