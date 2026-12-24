// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
)

const (
	maintenanceReasonMaxBytes = 512

	maintenanceWatchInterval = 10 * time.Second
	autoExitOnlineFor        = 30 * time.Second
	autoExitRetryMin         = 10 * time.Second
	autoExitRetryMax         = 2 * time.Minute
	autoExitNotifyAfter      = 10 * time.Minute

	maintenanceRequesterBoot = "boot"
)

var (
	ErrMaintenanceReasonTooLong    = errors.New("maintenance_reason_too_long")
	ErrMaintenanceNodeUnknown      = errors.New("cluster_node_not_found")
	ErrMaintenanceNodeOnline       = errors.New("maintenance_exit_node_online")
	ErrMaintenanceExitNotPermitted = errors.New("maintenance_exit_not_permitted")
)

type autoExitState struct {
	since       time.Time
	onlineSince time.Time
	nextTry     time.Time
	failures    int
	notified    bool
}

func (s *Service) ExitMaintenanceFor(ctx context.Context, node, requestedBy string, allowed func(nodeID string) bool) error {
	if s.cluster == nil {
		return clusterModels.ErrMaintenanceNeedsCluster
	}
	target, err := s.resolveMaintenanceNode(node)
	if err != nil {
		return err
	}
	if target.NodeUUID == s.localNodeID() {
		entry, err := s.Maintenance()
		if err != nil {
			return err
		}
		if entry == nil {
			return clusterModels.ErrNodeNotInMaintenance
		}
		return s.exitLocal(ctx, entry, requestedBy, fmt.Sprintf("%s is out of maintenance and takes guests again.", s.hostLabel()))
	}
	if allowed != nil && !allowed(target.NodeUUID) {
		return ErrMaintenanceExitNotPermitted
	}
	entry, err := clusterModels.NodeMaintenanceFor(s.DB, target.NodeUUID)
	if err != nil {
		return err
	}
	if entry == nil {
		return clusterModels.ErrNodeNotInMaintenance
	}
	if nodeOnline(target) || s.cluster.NodeAnswers(ctx, target.NodeUUID) {
		return fmt.Errorf("%w: %s is online, so take it out of maintenance on %s itself", ErrMaintenanceNodeOnline, target.Hostname, target.Hostname)
	}
	if err := s.cluster.ExitMaintenance(ctx, target.NodeUUID); err != nil {
		return err
	}
	logger.L.Info().Str("node_id", target.NodeUUID).Str("requested_by", requestedBy).Msg("node_maintenance_exited_remotely")
	s.notifyMaintenance(ctx, entry, "exited", "info", fmt.Sprintf("%s left maintenance", target.Hostname),
		fmt.Sprintf("%s was taken out of maintenance from %s while it was offline. Guests set to start at boot start when it comes back.",
			target.Hostname, s.hostLabel()), requestedBy)
	return nil
}

func (s *Service) exitLocal(ctx context.Context, entry *clusterModels.NodeMaintenance, requestedBy, body string) error {
	s.maintenanceMu.Lock()
	defer s.maintenanceMu.Unlock()
	if s.maintenanceOperationRunning() {
		return ErrInProgress
	}
	if err := s.cluster.ExitMaintenance(ctx, entry.NodeID); err != nil {
		return err
	}
	logger.L.Info().Str("requested_by", requestedBy).Msg("node_maintenance_exited")
	s.resumeDeferredAutostart(ctx)
	s.notifyMaintenance(ctx, entry, "exited", "info", fmt.Sprintf("%s left maintenance", s.hostLabel()), body, requestedBy)
	return nil
}

func (s *Service) settleEnteringMaintenance(ctx context.Context, entry *clusterModels.NodeMaintenance) {
	if s.cluster == nil || !s.cluster.LeaderKnown() {
		return
	}
	s.maintenanceMu.Lock()
	defer s.maintenanceMu.Unlock()
	if s.maintenanceOperationRunning() {
		return
	}
	proposeCtx, cancel := context.WithTimeout(ctx, proposalTimeout)
	defer cancel()
	if err := s.cluster.UpdateMaintenance(proposeCtx, clusterModels.NodeMaintenanceStateUpdate{NodeID: entry.NodeID, State: clusterModels.NodeMaintenanceActive}); err != nil {
		logger.L.Warn().Err(err).Msg("node_maintenance_settle_failed")
		return
	}
	entry.State = clusterModels.NodeMaintenanceActive
	logger.L.Info().Str("operation_uuid", entry.OperationUUID).Msg("node_maintenance_settled_after_operation")
}

func (s *Service) maintenanceOperationRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active != nil && s.active.maintenance
}

func (s *Service) resumeDeferredAutostart(ctx context.Context) {
	if s.resumeAutostart == nil {
		return
	}
	if err := s.resumeAutostart(ctx); err != nil {
		logger.L.Warn().Err(err).Msg("node_maintenance_autostart_resume_failed")
	}
}

func (s *Service) resolveMaintenanceNode(node string) (clusterModels.ClusterNode, error) {
	node = strings.TrimSpace(node)
	if node == "" {
		node = s.localNodeID()
	}
	nodes, err := s.cluster.Nodes()
	if err != nil {
		return clusterModels.ClusterNode{}, err
	}
	for _, candidate := range nodes {
		if strings.TrimSpace(candidate.NodeUUID) == node || strings.EqualFold(strings.TrimSpace(candidate.Hostname), node) {
			candidate.NodeUUID = strings.TrimSpace(candidate.NodeUUID)
			return candidate, nil
		}
	}
	if node == s.localNodeID() {
		return clusterModels.ClusterNode{NodeUUID: node, Hostname: s.hostLabel()}, nil
	}
	return clusterModels.ClusterNode{}, fmt.Errorf("%w: %s", ErrMaintenanceNodeUnknown, node)
}

func nodeOnline(node clusterModels.ClusterNode) bool {
	return strings.EqualFold(strings.TrimSpace(node.Status), "online")
}

func (s *Service) WatchMaintenance(ctx context.Context) {
	ticker := time.NewTicker(maintenanceWatchInterval)
	defer ticker.Stop()
	for {
		s.checkMaintenance(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) checkMaintenance(ctx context.Context) {
	entry, err := s.Maintenance()
	if err != nil {
		logger.L.Warn().Err(err).Msg("node_maintenance_check_failed")
		return
	}
	if entry == nil {
		s.autoExit = autoExitState{}
		s.resumeDeferredAutostart(ctx)
		return
	}
	if entry.State == clusterModels.NodeMaintenanceEntering {
		s.settleEnteringMaintenance(ctx, entry)
	}
	if !entry.ExitAfterBoot || s.cluster == nil || s.bootID == nil {
		return
	}
	bootID, err := s.bootID()
	if err != nil || bootID == "" || entry.BootID == "" || entry.BootID == bootID {
		return
	}

	now := s.now()
	state := &s.autoExit
	if state.since.IsZero() {
		state.since = now
	}
	reason := s.autoExitWaitReason(now)
	if reason == "" {
		if now.Before(state.nextTry) {
			return
		}
		err := s.exitLocal(ctx, entry, maintenanceRequesterBoot,
			fmt.Sprintf("%s is back after the reboot and left maintenance, so it takes guests again.", s.hostLabel()))
		if err == nil {
			s.autoExit = autoExitState{}
			return
		}
		state.failures++
		state.nextTry = now.Add(min(autoExitRetryMin<<min(state.failures-1, 4), autoExitRetryMax))
		reason = err.Error()
		logger.L.Warn().Err(err).Int("attempt", state.failures).Msg("node_maintenance_auto_exit_failed")
	}
	if !state.notified && now.Sub(state.since) >= autoExitNotifyAfter {
		state.notified = true
		s.notifyMaintenance(ctx, entry, "auto_exit_stalled", "warning", fmt.Sprintf("%s is still in maintenance", s.hostLabel()),
			fmt.Sprintf("%s came back after the reboot but couldn't leave maintenance by itself (%s). Take it out of maintenance when it's ready.",
				s.hostLabel(), reason), maintenanceRequesterBoot)
	}
}

func (s *Service) autoExitWaitReason(now time.Time) string {
	state := &s.autoExit
	s.mu.Lock()
	busy := s.active != nil
	s.mu.Unlock()
	if busy {
		return "a power operation is running"
	}
	if !s.cluster.LeaderKnown() {
		state.onlineSince = time.Time{}
		return "the cluster has no leader"
	}
	online := false
	if nodes, err := s.cluster.Nodes(); err == nil {
		localNodeID := s.localNodeID()
		for _, node := range nodes {
			if strings.TrimSpace(node.NodeUUID) == localNodeID {
				online = nodeOnline(node)
				break
			}
		}
	}
	if !online {
		state.onlineSince = time.Time{}
		return "the cluster doesn't see this node online"
	}
	if state.onlineSince.IsZero() {
		state.onlineSince = now
	}
	if now.Sub(state.onlineSince) < autoExitOnlineFor {
		return "waiting for this node to stay online"
	}
	return ""
}

func (s *Service) notifyMaintenance(ctx context.Context, entry *clusterModels.NodeMaintenance, event, severity, title, body, requestedBy string) {
	if s.notify == nil || entry == nil {
		return
	}
	s.notify(ctx, notifier.EventInput{
		Kind:        notificationKind,
		Title:       title,
		Body:        body,
		Severity:    severity,
		Source:      notificationSource,
		Fingerprint: fmt.Sprintf("maintenance-%s-%d-%s", entry.NodeID, entry.RequestedAt.UnixNano(), event),
		Metadata:    map[string]string{"event": "maintenance_" + event, "node_id": entry.NodeID, "requested_by": requestedBy},
	})
}
