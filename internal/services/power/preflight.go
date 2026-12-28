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
	"fmt"
	"sort"
	"strings"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	"gorm.io/gorm"
)

const (
	BlockerPowerOperationActive = "power_operation_active"
	BlockerHostUpdateRunning    = "host_update_running"
	BlockerClusterMembership    = "cluster_leave_or_readdress"
	BlockerUnsupportedJailed    = "unsupported_jailed"
	BlockerLifecycleTaskActive  = "lifecycle_task_active"
	BlockerMigrationActive      = "migration_active"
	BlockerRestoreRunning       = "restore_running"
	BlockerBackupRunning        = "backup_running"
	BlockerReplicationRunning   = "replication_running"
	BlockerPolicyTransition     = "policy_transition"
	BlockerJailPackageOperation = "jail_package_operation"
	WarningInventoryUnavailable = "inventory_unavailable"

	BlockerMaintenanceNeedsCluster = "maintenance_requires_cluster"
	BlockerClusterProtocol         = "cluster_protocol_outdated"
	BlockerAlreadyInMaintenance    = "node_already_in_maintenance"
	WarningQuorumLoss              = "quorum_loss"
	WarningNodeIsLeader            = "node_is_leader"
	WarningProtectedGuestsStay     = "protected_guests_no_maintenance"
	WarningProtectedGuestsFrozen   = "protected_guests_frozen"
	WarningNoHandoffTarget         = "no_handoff_target"
)

type PreflightRequest struct {
	Action      string
	Maintenance bool
}

type TargetNode struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname"`
}

type Blocker struct {
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	GuestType string `json:"guestType,omitempty"`
	GuestID   uint   `json:"guestId,omitempty"`
}

type Warning struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type Preflight struct {
	Action           string         `json:"action"`
	Maintenance      bool           `json:"maintenance"`
	Clustered        bool           `json:"clustered"`
	Supported        bool           `json:"supported"`
	Reason           string         `json:"reason,omitempty"`
	Guests           []PlannedGuest `json:"guests"`
	TargetNodes      []TargetNode   `json:"targetNodes"`
	EstimatedSeconds int            `json:"estimatedSeconds"`
	Blockers         []Blocker      `json:"blockers"`
	Warnings         []Warning      `json:"warnings"`
	ShutdownPolicy   string         `json:"shutdownPolicy,omitempty"`
	SuggestHandoff   bool           `json:"suggestHandoff"`
}

func (s *Service) PreflightWith(ctx context.Context, req PreflightRequest) (Preflight, error) {
	action := req.Action
	maintenance := req.Maintenance || action == models.PowerActionMaintenance
	switch action {
	case models.PowerActionReboot, models.PowerActionPoweroff, models.PowerActionDrain, models.PowerActionMaintenance:
	default:
		return Preflight{}, ErrInvalidAction
	}
	result := Preflight{
		Action: action, Maintenance: maintenance, Clustered: s.clustered(), Supported: true,
		Guests: []PlannedGuest{}, TargetNodes: []TargetNode{}, Blockers: []Blocker{}, Warnings: []Warning{},
	}
	if s.isJailed() {
		result.Supported, result.Reason = false, "sylve_jailed"
		result.Blockers = append(result.Blockers, Blocker{Kind: BlockerUnsupportedJailed, Message: "Sylve runs inside a jail and can't power off the host"})
		return result, nil
	}
	blockers, err := s.blockers(ctx)
	if err != nil {
		return Preflight{}, err
	}
	result.Blockers = append(result.Blockers, blockers...)
	if maintenance {
		result.Blockers = append(result.Blockers, s.maintenanceBlockers(action)...)
	}
	s.clusterWarnings(ctx, &result)
	if result.Clustered && s.freezeSupported() {
		result.ShutdownPolicy = s.shutdownPolicy()
		if policies, err := s.ownedPolicies(ctx); err == nil && len(policies) > 0 {
			result.SuggestHandoff = suggestsMaintenance(result.ShutdownPolicy, action)
		}
	}

	var guests []PlannedGuest
	if maintenance && result.Clustered {
		guests, err = s.buildMaintenancePlan(ctx, nil, false)
		result.TargetNodes = s.targetNodes()
	} else {
		guests, err = s.inventory(ctx, false)
	}
	if err != nil {
		result.Warnings = append(result.Warnings, Warning{Kind: WarningInventoryUnavailable, Message: err.Error()})
		return result, nil
	}
	result.Guests = guests
	var stops []PlannedGuest
	for _, guest := range guests {
		if guest.Note == NoteNoHandoffTarget {
			result.Warnings = append(result.Warnings, Warning{Kind: WarningNoHandoffTarget,
				Message: fmt.Sprintf("No other node can take %s %s right now, so it stays here", guestLabel(guest.GuestType), guest.Name)})
		}
		if guest.Plan == models.PowerGuestPlanStop && guest.Running {
			stops = append(stops, guest)
		}
	}
	result.EstimatedSeconds = estimateSeconds(stops)
	return result, nil
}

func (s *Service) maintenanceBlockers(action string) []Blocker {
	if !s.clustered() {
		return []Blocker{{Kind: BlockerMaintenanceNeedsCluster, Message: "Maintenance is only available on cluster members"}}
	}
	var blockers []Blocker
	if nodes, err := s.cluster.Nodes(); err == nil {
		for _, node := range nodes {
			if node.Protocol < clusterModels.MaintenanceProtocol {
				blockers = append(blockers, Blocker{Kind: BlockerClusterProtocol,
					Message: fmt.Sprintf("%s runs an older Sylve without maintenance support; upgrade it first", node.Hostname)})
			}
		}
	}
	if action == models.PowerActionMaintenance {
		if entry, err := s.Maintenance(); err == nil && entry != nil && entry.State == clusterModels.NodeMaintenanceActive {
			blockers = append(blockers, Blocker{Kind: BlockerAlreadyInMaintenance, Message: "This node is already in maintenance"})
		}
	}
	return blockers
}

func (s *Service) clusterWarnings(ctx context.Context, result *Preflight) {
	if !result.Clustered {
		return
	}
	goesDown := result.Action == models.PowerActionReboot || result.Action == models.PowerActionPoweroff
	if s.cluster.LocalNodeIsLeader() && (goesDown || result.Maintenance) {
		result.Warnings = append(result.Warnings, Warning{Kind: WarningNodeIsLeader,
			Message: "This node leads the cluster; leadership moves to another node first"})
	}
	if !goesDown {
		return
	}
	if nodes, err := s.cluster.Nodes(); err == nil && len(nodes) > 0 {
		online := 0
		for _, node := range nodes {
			if nodeOnline(node) {
				online++
			}
		}
		if online-1 < len(nodes)/2+1 {
			result.Warnings = append(result.Warnings, Warning{Kind: WarningQuorumLoss,
				Message: "While this node is down the cluster has no quorum, so cluster changes stop until it's back"})
		}
	}
	if !result.Maintenance {
		if policies, err := s.ownedPolicies(ctx); err == nil && len(policies) > 0 {
			kind, message := WarningProtectedGuestsStay, fmt.Sprintf("%d protected %s owned here stay down until the node is back; maintenance would hand them to another node first",
				len(policies), plural(len(policies), "guest", "guests"))
			if s.freezeSupported() {
				kind, message = WarningProtectedGuestsFrozen, fmt.Sprintf("%d protected %s owned here are frozen while the node is down: other nodes don't fail them over, and they start again once it's back. Maintenance would hand them to another node first",
					len(policies), plural(len(policies), "guest", "guests"))
			}
			result.Warnings = append(result.Warnings, Warning{Kind: kind, Message: message})
		}
	}
}

func (s *Service) targetNodes() []TargetNode {
	targets := []TargetNode{}
	nodes, err := s.cluster.Nodes()
	if err != nil {
		return targets
	}
	maintenance, _ := clusterModels.NodesInMaintenance(s.DB)
	localNodeID := s.localNodeID()
	for _, node := range nodes {
		id := strings.TrimSpace(node.NodeUUID)
		if _, inMaintenance := maintenance[id]; id == localNodeID || inMaintenance || !nodeOnline(node) {
			continue
		}
		targets = append(targets, TargetNode{ID: id, Hostname: node.Hostname})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Hostname < targets[j].Hostname })
	return targets
}

func (s *Service) blockers(ctx context.Context) ([]Blocker, error) {
	database := s.DB.WithContext(ctx)
	blockers := []Blocker{}
	add := func(kind, message, guestType string, guestID uint) {
		blockers = append(blockers, Blocker{Kind: kind, Message: message, GuestType: guestType, GuestID: guestID})
	}
	has := func(table any) bool { return database.Migrator().HasTable(table) }

	var count int64
	if err := database.Model(&models.PowerOperation{}).Where("active IS NOT NULL").Count(&count).Error; err != nil {
		return nil, err
	}
	if count > 0 {
		add(BlockerPowerOperationActive, "Another power operation is already running on this node", "", 0)
	}

	if has(&models.HostUpdateOperation{}) {
		if err := database.Model(&models.HostUpdateOperation{}).Where("active IS NOT NULL").Count(&count).Error; err != nil {
			return nil, err
		}
		if count > 0 {
			add(BlockerHostUpdateRunning, "A host update is running", "", 0)
		}
	}

	if has(&clusterModels.Cluster{}) {
		var cluster clusterModels.Cluster
		result := database.Limit(1).Find(&cluster)
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected > 0 && (strings.TrimSpace(cluster.LeavePhase) != "" || strings.TrimSpace(cluster.ReaddressPhase) != "") {
			add(BlockerClusterMembership, "This node is leaving the cluster or changing its address", "", 0)
		}
	}

	if has(&taskModels.GuestLifecycleTask{}) {
		var tasks []taskModels.GuestLifecycleTask
		if err := database.Where("status IN ?", []string{taskModels.LifecycleTaskStatusQueued, taskModels.LifecycleTaskStatusRunning}).
			Order("id").Find(&tasks).Error; err != nil {
			return nil, err
		}
		for _, task := range tasks {
			kind := BlockerLifecycleTaskActive
			if task.Action == "migrate" {
				kind = BlockerMigrationActive
			}
			add(kind, fmt.Sprintf("%s of %s %d is %s", taskLabel(task.Action), guestLabel(task.GuestType), task.GuestID, task.Status), task.GuestType, task.GuestID)
		}
	}

	if has(&jailModels.JailPackageOperation{}) {
		var operations []jailModels.JailPackageOperation
		if err := database.Where("active_jail_id IS NOT NULL").Find(&operations).Error; err != nil {
			return nil, err
		}
		for _, operation := range operations {
			add(BlockerJailPackageOperation, fmt.Sprintf("A package operation is running in jail %d", operation.CTID), taskModels.GuestTypeJail, operation.CTID)
		}
	}

	if has(&clusterModels.BackupEvent{}) {
		var events []clusterModels.BackupEvent
		if err := database.Where("status = ?", "running").Find(&events).Error; err != nil {
			return nil, err
		}
		for _, event := range events {
			add(BlockerBackupRunning, fmt.Sprintf("A backup of %s is running", event.SourceDataset), "", 0)
		}
	}

	if has(&clusterModels.ReplicationEvent{}) {
		var events []clusterModels.ReplicationEvent
		if err := database.Where("status = ?", "running").Find(&events).Error; err != nil {
			return nil, err
		}
		for _, event := range events {
			add(BlockerReplicationRunning, fmt.Sprintf("Replication of %s %d is running", guestLabel(event.GuestType), event.GuestID), event.GuestType, event.GuestID)
		}
	}

	nodeID, err := s.nodeID()
	if err != nil || nodeID == "" {
		return blockers, nil
	}
	return s.clusterBlockers(database, nodeID, blockers)
}

func (s *Service) clusterBlockers(database *gorm.DB, nodeID string, blockers []Blocker) ([]Blocker, error) {
	add := func(kind, message, guestType string, guestID uint) {
		blockers = append(blockers, Blocker{Kind: kind, Message: message, GuestType: guestType, GuestID: guestID})
	}
	has := func(table any) bool { return database.Migrator().HasTable(table) }

	if has(&clusterModels.ReplicationGuestOperation{}) {
		var operations []clusterModels.ReplicationGuestOperation
		if err := database.Where("owner_node_id = ? OR target_node_id = ?", nodeID, nodeID).Find(&operations).Error; err != nil {
			return nil, err
		}
		for _, operation := range operations {
			kind, label := BlockerRestoreRunning, "Restore"
			if operation.Operation == clusterModels.ReplicationGuestOperationMigration {
				kind, label = BlockerMigrationActive, "Migration"
			}
			add(kind, fmt.Sprintf("%s of %s %d is in progress", label, guestLabel(operation.GuestType), operation.GuestID), operation.GuestType, operation.GuestID)
		}
	}

	if has(&clusterModels.BackupJobOperation{}) {
		var operations []clusterModels.BackupJobOperation
		if err := database.Where("holder_node_id = ? AND state IN ?", nodeID, []string{
			clusterModels.BackupJobOperationRunning,
			clusterModels.BackupJobOperationFinishing,
		}).Find(&operations).Error; err != nil {
			return nil, err
		}
		for _, operation := range operations {
			add(BlockerBackupRunning, fmt.Sprintf("Backup job %d is %s on this node", operation.JobID, operation.State), "", 0)
		}
	}

	if has(&clusterModels.BackupTargetRestoreOperation{}) {
		var operations []clusterModels.BackupTargetRestoreOperation
		if err := database.Where("holder_node_id = ? AND state IN ?", nodeID, []string{
			clusterModels.BackupTargetRestoreOperationRunning,
			clusterModels.BackupTargetRestoreOperationFinishing,
		}).Find(&operations).Error; err != nil {
			return nil, err
		}
		for _, operation := range operations {
			add(BlockerRestoreRunning, fmt.Sprintf("A restore into %s is in progress", operation.DestinationDataset), "", 0)
		}
	}

	if has(&clusterModels.ReplicationRunOperation{}) {
		var operations []clusterModels.ReplicationRunOperation
		if err := database.Where("holder_node_id = ? AND state = ?", nodeID, clusterModels.ReplicationRunOperationRunning).Find(&operations).Error; err != nil {
			return nil, err
		}
		for _, operation := range operations {
			add(BlockerReplicationRunning, fmt.Sprintf("Replication policy %d is %s on this node", operation.PolicyID, operation.State), "", 0)
		}
	}

	if has(&clusterModels.ReplicationPolicy{}) {
		var policies []clusterModels.ReplicationPolicy
		if err := database.Where("transition_state IN ?", []string{
			clusterModels.ReplicationTransitionStateDemoting,
			clusterModels.ReplicationTransitionStateCatchup,
			clusterModels.ReplicationTransitionStatePromoting,
			clusterModels.ReplicationTransitionStateRollingBack,
		}).Where("transition_source_node_id = ? OR transition_target_node_id = ? OR active_node_id = ?", nodeID, nodeID, nodeID).
			Find(&policies).Error; err != nil {
			return nil, err
		}
		for _, policy := range policies {
			add(BlockerPolicyTransition, fmt.Sprintf("Failover of %s %d is in progress", guestLabel(policy.GuestType), policy.GuestID), policy.GuestType, policy.GuestID)
		}
	}
	return blockers, nil
}

func guestLabel(guestType string) string {
	switch guestType {
	case taskModels.GuestTypeVM:
		return "VM"
	case taskModels.GuestTypeJail:
		return "jail"
	case taskModels.GuestTypeContainer:
		return "container"
	case taskModels.GuestTypeVMTemplate:
		return "VM template"
	case taskModels.GuestTypeJailTemplate:
		return "jail template"
	}
	return guestType
}

func taskLabel(action string) string {
	if action == "" {
		return "Task"
	}
	return strings.ToUpper(action[:1]) + action[1:]
}
