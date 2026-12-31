// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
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
	"strings"
	"time"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/internal/services/cluster"
)

var errReplicationRelinquishNoTarget = errors.New("replication_relinquish_no_promotable_target")

const (
	replicationPoolHealthMissLimit      = 3
	replicationPoolCapacityHoldChecks   = 12
	replicationPoolCapacityCooldown     = 6 * time.Hour
	replicationPoolCapacityTargetMargin = 10
	replicationPoolUsageTimeout         = 5 * time.Second
	replicationRelinquishStopTimeout    = 30 * time.Second

	replicationPoolConditionHealthy  = "healthy"
	replicationPoolConditionDegraded = "degraded"
	replicationPoolConditionBroken   = "broken"
)

func replicationPoolCondition(state gzfs.ZPoolState) string {
	switch state {
	case "", gzfs.ZPoolStateOnline:
		return replicationPoolConditionHealthy
	case gzfs.ZPoolStateDegraded:
		return replicationPoolConditionDegraded
	default:
		return replicationPoolConditionBroken
	}
}

type replicationPoolAction int

const (
	replicationPoolActionNone replicationPoolAction = iota
	replicationPoolActionClear
	replicationPoolActionWarnDegraded
	replicationPoolActionHandoff
	replicationPoolActionWarnBroken
	replicationPoolActionRelinquish
)

func replicationPoolHealthAction(
	mode string,
	condition string,
	sustained bool,
	degradedOptIn bool,
	coolingDown bool,
) replicationPoolAction {
	switch {
	case condition == replicationPoolConditionHealthy:
		return replicationPoolActionClear
	case !sustained:
		return replicationPoolActionNone
	case condition == replicationPoolConditionDegraded:
		if degradedOptIn && mode != clusterModels.ReplicationFailoverManual && !coolingDown {
			return replicationPoolActionHandoff
		}
		return replicationPoolActionWarnDegraded
	case mode == clusterModels.ReplicationFailoverAutoForce:
		return replicationPoolActionRelinquish
	default:
		return replicationPoolActionWarnBroken
	}
}

func replicationPolicyRelinquished(policy *clusterModels.ReplicationPolicy) bool {
	return policy != nil && policy.RelinquishedOwnerEpoch != 0 &&
		policy.RelinquishedOwnerEpoch == replicationPolicyOwnerEpoch(policy)
}

func (s *Service) checkLocalPoolHealth(ctx context.Context, localNodeID string) {
	if s.GZFS == nil || s.GZFS.Zpool == nil {
		return
	}
	if s.poolDownMisses == nil {
		s.poolDownMisses = make(map[string]int)
	}
	if s.poolCapacityHits == nil {
		s.poolCapacityHits = make(map[string]int)
	}
	if s.poolHandoffAt == nil {
		s.poolHandoffAt = make(map[uint]time.Time)
	}

	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.Preload("Targets").Where("enabled = ?", true).Find(&policies).Error; err != nil {
		logger.L.Warn().Err(err).Msg("replication_pool_health_policy_query_failed")
		return
	}

	poolCache := make(map[string]*gzfs.ZPool)
	for i := range policies {
		policy := &policies[i]
		if transitionStateInProgress(policy.TransitionState) || s.IsPolicyTransitionRunning(policy.ID) ||
			strings.EqualFold(strings.TrimSpace(policy.ProtectionState), clusterModels.ReplicationProtectionStateDeleting) ||
			strings.EqualFold(strings.TrimSpace(policy.ProtectionState), clusterModels.ReplicationProtectionStateSuspended) {
			continue
		}
		if replicationPolicyOwnerNode(policy) != localNodeID {
			continue
		}
		if replicationPolicyRelinquished(policy) {
			s.reclaimRelinquishedPolicyIfPoolsRecovered(ctx, policy, poolCache)
			continue
		}
		if err := s.validateLocalReplicationPolicyLease(policy); err != nil {
			continue
		}
		if !policy.PoolHealthCheck {
			continue
		}

		pools, err := s.replicationGuestPools(policy)
		if err != nil {
			logger.L.Warn().Err(err).
				Uint("policy_id", policy.ID).
				Uint("guest_id", policy.GuestID).
				Msg("replication_pool_health_guest_pool_query_failed")
			continue
		}

		for _, pool := range pools {
			p, ok := poolCache[pool]
			if !ok {
				p, err = s.GZFS.Zpool.Get(ctx, pool)
				if err != nil {
					logger.L.Warn().Err(err).Str("pool", pool).Msg("replication_pool_health_get_failed")
					continue
				}
				if p == nil {
					continue
				}
				poolCache[pool] = p
			}
			if s.evaluateReplicationPoolHealth(ctx, policy, pool, p) {
				break
			}
		}
	}
}

func (s *Service) evaluateReplicationPoolHealth(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	pool string,
	p *gzfs.ZPool,
) bool {
	key := replicationPoolHealthCounterKey(policy.ID, pool)
	mode := policyFailoverMode(policy)
	condition := replicationPoolCondition(p.State)

	if condition == replicationPoolConditionHealthy {
		s.poolDownMisses[key] = 0
	} else {
		s.poolDownMisses[key] = min(s.poolDownMisses[key]+1, replicationPoolHealthMissLimit)
	}
	sustained := condition != replicationPoolConditionHealthy &&
		s.poolDownMisses[key] >= replicationPoolHealthMissLimit
	state := strings.ToUpper(strings.TrimSpace(string(p.State)))

	switch replicationPoolHealthAction(mode, condition, sustained, policy.PoolDegradedFailover,
		s.replicationPoolHandoffCoolingDown(policy.ID)) {
	case replicationPoolActionClear:
		s.noteReplicationPoolCondition(policy, pool, "", "", "", "")
	case replicationPoolActionHandoff:
		err := s.enqueueFailoverToLeader(policy.ID, "", replicationFailoverRequestSafe, false, false, replicationReasonPoolDegradedHandoff)
		if err == nil {
			s.poolDownMisses[key] = 0
			s.poolHandoffAt[policy.ID] = s.now()
			s.noteReplicationPoolCondition(policy, pool, "degraded_handoff", "warning",
				fmt.Sprintf("Pool %s is DEGRADED: handing the guest off", pool),
				"The pool lost redundancy, and this policy is set to move the guest when that happens. A safe handoff to a replica has started.")
			return true
		}
		logger.L.Warn().Err(err).Str("pool", pool).Uint("policy_id", policy.ID).
			Msg("replication_pool_degraded_handoff_enqueue_failed")
		fallthrough
	case replicationPoolActionWarnDegraded:
		s.noteReplicationPoolCondition(policy, pool, "degraded", "warning",
			fmt.Sprintf("Pool %s is DEGRADED", pool),
			"The pool lost redundancy but the guest is still running normally. Replace the failed device. The guest stays here unless the policy is set to move it on DEGRADED.")
	case replicationPoolActionWarnBroken:
		s.noteReplicationPoolCondition(policy, pool, "broken", "critical",
			fmt.Sprintf("Pool %s is %s", pool, state),
			"The pool can't serve the guest's data. This policy doesn't fail over on its own from a broken pool: move the guest with a forced failover once you've checked the node.")
		return true
	case replicationPoolActionRelinquish:
		if err := s.relinquishReplicationPolicyForBrokenPool(ctx, policy, pool, state); err != nil {
			logger.L.Warn().Err(err).Str("pool", pool).Uint("policy_id", policy.ID).
				Msg("replication_pool_broken_relinquish_failed")
			if errors.Is(err, errReplicationRelinquishNoTarget) {
				s.noteReplicationPoolCondition(policy, pool, "broken_no_target", "critical",
					fmt.Sprintf("Pool %s is %s: no replica to fail over to", pool, state),
					"The pool can't serve the guest's data, and no online replica has a complete copy, so the guest stays here. Check the node and the replicas.")
				return true
			}
			s.noteReplicationPoolCondition(policy, pool, "broken_unfenced", "critical",
				fmt.Sprintf("Pool %s is %s: guest could not be stopped", pool, state),
				"The pool can't serve the guest's data, but the guest couldn't be stopped and verified, so it isn't failed over automatically. Check the node.")
			return true
		}
		s.noteReplicationPoolCondition(policy, pool, "broken_relinquished", "critical",
			fmt.Sprintf("Pool %s is %s: failing the guest over", pool, state),
			"The pool can't serve the guest's data. The guest was stopped here and will be started from the last good copy on a replica. Writes since that copy are lost.")
		return true
	}

	if condition == replicationPoolConditionBroken {
		return false
	}
	return s.evaluateReplicationPoolCapacity(policy, pool, p, mode)
}

func (s *Service) evaluateReplicationPoolCapacity(
	policy *clusterModels.ReplicationPolicy,
	pool string,
	p *gzfs.ZPool,
	mode string,
) bool {
	if p.Size == 0 || p.Alloc >= (1<<64)/100 {
		return false
	}
	key := replicationPoolHealthCounterKey(policy.ID, pool)
	threshold := policy.PoolCapacityPct
	if threshold <= 0 {
		threshold = replicationLowPoolCapacityPercent
	}
	usedPercent := int(uint64(p.Alloc) * 100 / uint64(p.Size))
	if usedPercent <= threshold {
		s.poolCapacityHits[key] = 0
		if s.poolHealthNotices[key+":capacity"] != "" {
			s.noteReplicationPoolCapacity(policy, pool, "", "", "", "")
		}
		return false
	}
	s.poolCapacityHits[key] = min(s.poolCapacityHits[key]+1, replicationPoolCapacityHoldChecks)
	if s.poolCapacityHits[key] < replicationPoolCapacityHoldChecks {
		return false
	}
	if mode == clusterModels.ReplicationFailoverManual {
		s.noteReplicationPoolCapacity(policy, pool, "full", "warning",
			fmt.Sprintf("Pool %s is %d%% full", pool, usedPercent),
			fmt.Sprintf("The pool is above the policy's %d%% threshold. This policy doesn't move guests on its own.", threshold))
		return false
	}
	if s.replicationPoolHandoffCoolingDown(policy.ID) {
		return false
	}
	targetNodeID, err := s.capacityHandoffTarget(policy, threshold)
	if err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_pool_capacity_target_lookup_failed")
		return false
	}
	if targetNodeID == "" {
		s.noteReplicationPoolCapacity(policy, pool, "full_no_target", "warning",
			fmt.Sprintf("Pool %s is %d%% full", pool, usedPercent),
			fmt.Sprintf("The pool is above the policy's %d%% threshold, but no replica node has enough room, so the guest stays here.", threshold))
		return false
	}
	if err := s.enqueueFailoverToLeader(policy.ID, targetNodeID, replicationFailoverRequestSafe, false, false, replicationReasonPoolCapacityHandoff); err != nil {
		logger.L.Warn().Err(err).Str("pool", pool).Uint("policy_id", policy.ID).
			Msg("replication_pool_capacity_failover_enqueue_failed")
		return false
	}
	s.poolCapacityHits[key] = 0
	s.poolHandoffAt[policy.ID] = s.now()
	s.noteReplicationPoolCapacity(policy, pool, "full_handoff", "warning",
		fmt.Sprintf("Pool %s is %d%% full: handing the guest off", pool, usedPercent),
		fmt.Sprintf("The pool stayed above the policy's %d%% threshold, so a safe handoff to a replica with more room has started.", threshold))
	return true
}

func (s *Service) capacityHandoffTarget(policy *clusterModels.ReplicationPolicy, threshold int) (string, error) {
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return "", err
	}
	maintenance, err := s.nodesInMaintenance()
	if err != nil {
		return "", err
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	pools, poolsErr := s.replicationGuestPools(policy)
	if poolsErr != nil {
		pools = nil
	}
	owner := replicationPolicyOwnerNode(policy)
	candidates := make([]clusterModels.ReplicationPolicyTarget, 0, len(policy.Targets))
	usage := make(map[string]float64, len(policy.Targets))
	for _, target := range policy.Targets {
		nodeID := strings.TrimSpace(target.NodeID)
		if nodeID == "" || nodeID == owner || !nodeOnlineByID(nodeByID, nodeID) {
			continue
		}
		if _, inMaintenance := maintenance[nodeID]; inMaintenance {
			continue
		}
		candidates = append(candidates, target)
		usage[nodeID] = s.targetGuestPoolUsage(nodeID, pools, nodeByID[nodeID].DiskUsage)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Weight != candidates[j].Weight {
			return candidates[i].Weight > candidates[j].Weight
		}
		return usage[strings.TrimSpace(candidates[i].NodeID)] < usage[strings.TrimSpace(candidates[j].NodeID)]
	})
	limit := float64(threshold - replicationPoolCapacityTargetMargin)
	for _, target := range candidates {
		if nodeID := strings.TrimSpace(target.NodeID); usage[nodeID] < limit {
			return nodeID, nil
		}
	}
	return "", nil
}

type replicationPoolUsageRequest struct {
	Pools []string `json:"pools"`
}

func (s *Service) targetGuestPoolUsage(nodeID string, pools []string, nodeDiskUsage float64) float64 {
	if len(pools) == 0 {
		return nodeDiskUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), replicationPoolUsageTimeout)
	defer cancel()
	var used map[string]int
	var err error
	if s.remotePoolUsage != nil {
		used, err = s.remotePoolUsage(ctx, nodeID, pools)
	} else {
		used, err = cluster.CallNode[replicationPoolUsageRequest, map[string]int](
			ctx, s.Cluster, nodeID, "replication-pool-usage", replicationPoolUsageRequest{Pools: pools},
		)
	}
	if err != nil {
		logger.L.Debug().Err(err).Str("node_id", nodeID).Msg("replication_target_pool_usage_unavailable")
		return nodeDiskUsage
	}
	highest := 0
	for _, pool := range pools {
		percent, ok := used[pool]
		if !ok {
			return nodeDiskUsage
		}
		highest = max(highest, percent)
	}
	return float64(highest)
}

func (s *Service) localPoolUsage(ctx context.Context, pools []string) (map[string]int, error) {
	if s.GZFS == nil || s.GZFS.Zpool == nil {
		return nil, fmt.Errorf("zfs_unavailable")
	}
	used := make(map[string]int, len(pools))
	for _, pool := range pools {
		p, err := s.GZFS.Zpool.Get(ctx, pool)
		if err != nil {
			return nil, err
		}
		if p == nil || p.Size == 0 {
			return nil, fmt.Errorf("replication_pool_missing: %s", pool)
		}
		used[pool] = int(uint64(p.Alloc) * 100 / uint64(p.Size))
	}
	return used, nil
}

func (s *Service) relinquishReplicationPolicyForBrokenPool(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	pool string,
	state string,
) error {
	hasTarget, err := s.replicationPolicyHasForcedTarget(policy)
	if err != nil {
		return err
	}
	if !hasTarget {
		return fmt.Errorf("replication_relinquish_no_promotable_target")
	}
	running, err := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID)
	if err != nil {
		running = false
	}
	stopCtx, cancel := context.WithTimeout(ctx, replicationRelinquishStopTimeout)
	defer cancel()
	if err := s.stopReplicationGuestVerified(stopCtx, policy.GuestType, policy.GuestID); err != nil {
		return fmt.Errorf("replication_relinquish_guest_stop_unverified: %w", err)
	}
	s.invalidateReplicationLeaseAuthority(policy.ID)
	s.recordRelinquishedGuest(policy.ID, replicationPolicyOwnerEpoch(policy), running)
	return s.callLeader(ctx, "replication-lease-relinquish", clusterModels.ReplicationLeaseRelinquish{
		PolicyID:     policy.ID,
		OwnerNodeID:  replicationPolicyOwnerNode(policy),
		OwnerEpoch:   replicationPolicyOwnerEpoch(policy),
		GuestStopped: true,
		Reason:       strings.ToLower(fmt.Sprintf("pool_%s_%s", pool, state)),
	})
}

func (s *Service) stopReplicationGuestVerified(ctx context.Context, guestType string, guestID uint) error {
	done := make(chan error, 1)
	go func() {
		if err := s.emergencyStopReplicationGuest(guestType, guestID); err != nil {
			done <- err
			return
		}
		for {
			running, err := s.isReplicationGuestRunning(guestType, guestID)
			if err != nil {
				done <- err
				return
			}
			if !running {
				done <- nil
				return
			}
			select {
			case <-ctx.Done():
				done <- ctx.Err()
				return
			case <-time.After(500 * time.Millisecond):
			}
		}
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) noteReplicationPoolCapacity(
	policy *clusterModels.ReplicationPolicy,
	pool, condition, severity, title, body string,
) {
	s.noteReplicationPoolNotice(policy, pool, ":capacity", condition, severity, title, body)
}

func (s *Service) noteReplicationPoolCondition(
	policy *clusterModels.ReplicationPolicy,
	pool, condition, severity, title, body string,
) {
	s.noteReplicationPoolNotice(policy, pool, ":state", condition, severity, title, body)
}

func (s *Service) noteReplicationPoolNotice(
	policy *clusterModels.ReplicationPolicy,
	pool, suffix, condition, severity, title, body string,
) {
	if s.poolHealthNotices == nil {
		s.poolHealthNotices = make(map[string]string)
	}
	if s.poolHealthEvents == nil {
		s.poolHealthEvents = make(map[string]string)
	}
	key := replicationPoolHealthCounterKey(policy.ID, pool) + suffix
	if s.poolHealthNotices[key] == condition && s.poolHealthEvents[key] == condition {
		return
	}
	if condition == "" {
		s.poolHealthNotices[key], s.poolHealthEvents[key] = "", ""
		return
	}

	localNodeID := s.localNodeID()
	if s.poolHealthEvents[key] != condition {
		now := s.now().UTC()
		eventCtx, cancelEvent := context.WithTimeout(context.Background(), 15*time.Second)
		_, err := s.Cluster.RecordLocalReplicationEvent(eventCtx, clusterModels.ReplicationEvent{
			PolicyID:    &policy.ID,
			EventType:   "pool_health",
			Status:      replicationEventStatusDegraded,
			Message:     "replication_pool_" + condition,
			Error:       title,
			GuestType:   policy.GuestType,
			GuestID:     policy.GuestID,
			StartedAt:   now,
			CompletedAt: &now,
		})
		cancelEvent()
		if err != nil {
			logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_pool_health_event_failed")
		} else {
			s.poolHealthEvents[key] = condition
		}
	}
	if s.poolHealthNotices[key] == condition {
		return
	}
	s.poolHealthNotices[key] = condition

	host, _ := os.Hostname()
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := notifier.Emit(notifyCtx, notifier.EventInput{
		Kind:        "replication.pool",
		Title:       fmt.Sprintf("%s (%s)", title, host),
		Body:        fmt.Sprintf("Replication policy %q, %s %d. %s", policy.Name, policy.GuestType, policy.GuestID, body),
		Severity:    severity,
		Source:      "replication.pool_health",
		Fingerprint: fmt.Sprintf("replication-pool-%d-%s-%s", policy.ID, pool, condition),
		Metadata: map[string]string{
			"policy_id": fmt.Sprint(policy.ID),
			"pool":      pool,
			"condition": condition,
			"node":      localNodeID,
		},
	}); err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_pool_health_notification_failed")
	}
}

func (s *Service) replicationPoolHandoffCoolingDown(policyID uint) bool {
	moved, ok := s.poolHandoffAt[policyID]
	return ok && s.now().Sub(moved) < replicationPoolCapacityCooldown
}

type replicationRelinquishedGuest struct {
	ownerEpoch uint64
	running    bool
}

func (s *Service) recordRelinquishedGuest(policyID uint, ownerEpoch uint64, running bool) {
	s.relinquishMu.Lock()
	defer s.relinquishMu.Unlock()
	if s.relinquishedRunning == nil {
		s.relinquishedRunning = make(map[uint]replicationRelinquishedGuest)
	}
	s.relinquishedRunning[policyID] = replicationRelinquishedGuest{ownerEpoch: ownerEpoch, running: running}
}

func (s *Service) relinquishedGuestRunning(policyID uint, ownerEpoch uint64) (bool, bool) {
	s.relinquishMu.Lock()
	defer s.relinquishMu.Unlock()
	guest, ok := s.relinquishedRunning[policyID]
	if !ok || guest.ownerEpoch != ownerEpoch {
		return false, false
	}
	return guest.running, true
}

func (s *Service) replicationPolicyRelinquishedByID(policyID uint) bool {
	var row struct {
		RelinquishedOwnerEpoch uint64
		OwnerEpoch             uint64
	}
	err := s.DB.Model(&clusterModels.ReplicationPolicy{}).
		Select("relinquished_owner_epoch", "owner_epoch").
		Where("id = ?", policyID).
		Take(&row).Error
	return err == nil && row.RelinquishedOwnerEpoch != 0 && row.RelinquishedOwnerEpoch == row.OwnerEpoch
}

func (s *Service) replicationPolicyHasForcedTarget(policy *clusterModels.ReplicationPolicy) (bool, error) {
	nodes, err := s.Cluster.Nodes()
	if err != nil {
		return false, err
	}
	nodeByID := make(map[string]clusterModels.ClusterNode, len(nodes))
	for _, node := range nodes {
		nodeByID[strings.TrimSpace(node.NodeUUID)] = node
	}
	epoch := replicationPolicyOwnerEpoch(policy)
	for i := range policy.Targets {
		target := &policy.Targets[i]
		if !nodeOnlineByID(nodeByID, strings.TrimSpace(target.NodeID)) {
			continue
		}
		if _, ok := replicationTargetForcedEvidence(target, epoch); ok {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) reclaimRelinquishedPolicyIfPoolsRecovered(
	ctx context.Context,
	policy *clusterModels.ReplicationPolicy,
	poolCache map[string]*gzfs.ZPool,
) {
	pools, err := s.replicationGuestPools(policy)
	if err != nil || len(pools) == 0 {
		return
	}
	for _, pool := range pools {
		p, ok := poolCache[pool]
		if !ok {
			p, err = s.GZFS.Zpool.Get(ctx, pool)
			if err != nil || p == nil {
				return
			}
			poolCache[pool] = p
		}
		if replicationPoolCondition(p.State) == replicationPoolConditionBroken {
			return
		}
	}
	if err := s.callLeader(ctx, "replication-lease-relinquish", clusterModels.ReplicationLeaseRelinquish{
		PolicyID:    policy.ID,
		OwnerNodeID: replicationPolicyOwnerNode(policy),
		OwnerEpoch:  replicationPolicyOwnerEpoch(policy),
		Reason:      "pool_recovered",
		Reclaim:     true,
	}); err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_relinquish_reclaim_failed")
		return
	}
	for _, pool := range pools {
		s.poolDownMisses[replicationPoolHealthCounterKey(policy.ID, pool)] = 0
		s.noteReplicationPoolCondition(policy, pool, "", "", "", "")
	}
	logger.L.Info().Uint("policy_id", policy.ID).Msg("replication_relinquish_reclaimed_pool_recovered")
}
