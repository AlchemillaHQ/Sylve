// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/hashicorp/raft"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const (
	DefaultReplicationRenewWindow             = 3 * time.Second
	ReplicationVMFilesystemStorageUnsupported = vmModels.ReplicationFilesystemStorageUnsupported
)

type replicationPolicyMutationIntent string

const (
	replicationPolicyMutationCreate replicationPolicyMutationIntent = "create"
	replicationPolicyMutationUpdate replicationPolicyMutationIntent = "update"
)

func (s *Service) ListReplicationPolicies() ([]clusterModels.ReplicationPolicy, error) {
	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.Preload("Targets").Order("name ASC").Find(&policies).Error; err != nil {
		return policies, err
	}

	runtimeSnapshot := s.buildReplicationHARuntimeSnapshot()
	for idx := range policies {
		eval := s.evaluateReplicationPolicyHA(&policies[idx], ReplicationPolicyHAEvalOptions{
			RuntimeSnapshot: &runtimeSnapshot,
		})
		s.ApplyReplicationPolicyHAState(&policies[idx], eval)
		if err := s.applyBackupJobRunnerRebindHAState(&policies[idx]); err != nil {
			return policies, err
		}
		s.applyReplicationFencingHAState(&policies[idx])
	}

	return policies, nil
}

func (s *Service) GetReplicationPolicyByID(id uint) (*clusterModels.ReplicationPolicy, error) {
	if id == 0 {
		return nil, fmt.Errorf("invalid_policy_id")
	}

	var policy clusterModels.ReplicationPolicy
	if err := s.DB.Preload("Targets").First(&policy, id).Error; err != nil {
		return nil, err
	}
	eval := s.EvaluateReplicationPolicyHA(&policy)
	s.ApplyReplicationPolicyHAState(&policy, eval)
	if err := s.applyBackupJobRunnerRebindHAState(&policy); err != nil {
		return nil, err
	}
	s.applyReplicationFencingHAState(&policy)
	return &policy, nil
}

func (s *Service) ProposeReplicationPolicyCreate(input clusterServiceInterfaces.ReplicationPolicyReq) error {
	if !s.Standalone() {
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
	}

	id, err := s.newRaftObjectID()
	if err != nil {
		return fmt.Errorf("new_replication_policy_id_failed: %w", err)
	}

	policy, targets, err := s.buildReplicationPolicy(id, input, replicationPolicyMutationCreate)
	if err != nil {
		return err
	}

	return s.applyReplicationPolicyPayload("create", clusterModels.ReplicationPolicyPayload{
		Policy:  *policy,
		Targets: targets,
	})
}

func (s *Service) applyReplicationPolicyPayload(action string, payload clusterModels.ReplicationPolicyPayload) error {
	return s.apply("replication_policy", action+"_v2", payload)
}

func (s *Service) ProposeReplicationPolicyUpdate(id uint, input clusterServiceInterfaces.ReplicationPolicyReq) error {
	if !s.Standalone() {
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
	}

	if id == 0 {
		return fmt.Errorf("invalid_policy_id")
	}

	policy, targets, err := s.buildReplicationPolicy(id, input, replicationPolicyMutationUpdate)
	if err != nil {
		return err
	}

	payload := clusterModels.ReplicationPolicyPayload{
		Policy:             *policy,
		Targets:            targets,
		ExpectedOwnerEpoch: policy.OwnerEpoch,
	}
	return s.applyReplicationPolicyPayload("update", payload)
}

func (s *Service) ProposeReplicationPolicyDelete(id uint) error {
	if id == 0 {
		return fmt.Errorf("invalid_policy_id")
	}

	if !s.Standalone() {
		runtimeSnapshot := s.buildReplicationHARuntimeSnapshot()
		if !runtimeSnapshot.QuorumAvailable {
			return NewReplicationHAIneligibleError([]string{ReplicationHAReasonQuorumLost})
		}
	}
	return s.apply("replication_policy", "delete", struct {
		ID uint `json:"id"`
	}{ID: id})
}

type ReplicationPolicyRuntimeState struct {
	Action           string     `json:"action,omitempty"`
	ID               uint       `json:"id"`
	Token            string     `json:"token,omitempty"`
	HolderNodeID     string     `json:"holderNodeId,omitempty"`
	ScheduleRevision uint64     `json:"scheduleRevision,omitempty"`
	OwnerEpoch       uint64     `json:"ownerEpoch,omitempty"`
	LastRunAt        *time.Time `json:"lastRunAt"`
	LastStatus       string     `json:"lastStatus"`
	LastError        string     `json:"lastError"`
	NextRunAt        *time.Time `json:"nextRunAt"`
}

func (s *Service) ProposeReplicationPolicyStateUpdate(update ReplicationPolicyRuntimeState) error {
	if update.ID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	action := strings.ToLower(strings.TrimSpace(update.Action))
	if action == "start" {
		if update.LastRunAt == nil {
			return fmt.Errorf("replication_run_started_at_required")
		}
		return s.StartReplicationRun(clusterModels.ReplicationRunOperationTransition{
			PolicyID: update.ID, Token: update.Token, HolderNodeID: update.HolderNodeID,
			OccurredAt: *update.LastRunAt,
		})
	}
	if action != "" {
		return fmt.Errorf("invalid_replication_policy_runtime_action")
	}
	if update.LastStatus == "" {
		return fmt.Errorf("last_status_required")
	}
	if strings.TrimSpace(update.Token) != "" {
		if update.LastRunAt == nil {
			return fmt.Errorf("replication_policy_run_completed_at_required")
		}
		return s.CompleteReplicationPolicyRun(clusterModels.ReplicationPolicyRunResult{
			PolicyID: update.ID, Token: update.Token, HolderNodeID: update.HolderNodeID,
			ScheduleRevision: update.ScheduleRevision, OwnerEpoch: update.OwnerEpoch,
			CompletedAt: *update.LastRunAt, LastStatus: update.LastStatus,
			LastError: update.LastError, NextRunAt: update.NextRunAt,
		})
	}
	return s.apply("replication_policy", "state_update", update)
}

func (s *Service) buildReplicationPolicy(
	id uint,
	input clusterServiceInterfaces.ReplicationPolicyReq,
	intent replicationPolicyMutationIntent,
) (*clusterModels.ReplicationPolicy, []clusterModels.ReplicationPolicyTarget, error) {
	if intent != replicationPolicyMutationCreate && intent != replicationPolicyMutationUpdate {
		return nil, nil, fmt.Errorf("invalid_replication_policy_mutation_intent")
	}
	if id == 0 {
		return nil, nil, fmt.Errorf("invalid_policy_id")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, nil, fmt.Errorf("name_required")
	}
	description := strings.TrimSpace(input.Description)
	if len(description) > 1024 {
		return nil, nil, fmt.Errorf("description_too_long")
	}

	guestType := strings.TrimSpace(strings.ToLower(input.GuestType))
	if !clusterModels.ValidReplicationGuestType(guestType) {
		return nil, nil, fmt.Errorf("invalid_guest_type")
	}
	if input.GuestID == 0 {
		return nil, nil, fmt.Errorf("guest_id_required")
	}

	var resolvedCreateOwner string
	var resourceSnapshot []clusterServiceInterfaces.NodeResources
	resourceSnapshotLoaded := false
	if intent == replicationPolicyMutationCreate {
		resources, err := s.Resources()
		if err != nil {
			return nil, nil, fmt.Errorf("failed_to_verify_guest: %w", err)
		}
		resourceSnapshot = resources
		resourceSnapshotLoaded = true
		owners := replicationGuestOwnerMatches(resources, guestType, input.GuestID)
		switch len(owners) {
		case 0:
			return nil, nil, fmt.Errorf("guest_not_found")
		case 1:
			resolvedCreateOwner = owners[0]
		default:
			return nil, nil, fmt.Errorf("guest_owner_ambiguous")
		}
	}

	sourceMode := strings.TrimSpace(strings.ToLower(input.SourceMode))
	if sourceMode == "" {
		sourceMode = clusterModels.ReplicationSourceModeFollowActive
	}
	if sourceMode != clusterModels.ReplicationSourceModeFollowActive && sourceMode != clusterModels.ReplicationSourceModePinned {
		return nil, nil, fmt.Errorf("invalid_source_mode")
	}

	failbackMode := strings.TrimSpace(strings.ToLower(input.FailbackMode))
	if failbackMode == "" {
		failbackMode = clusterModels.ReplicationFailbackManual
	}
	if failbackMode != clusterModels.ReplicationFailbackManual && failbackMode != clusterModels.ReplicationFailbackAuto {
		return nil, nil, fmt.Errorf("invalid_failback_mode")
	}

	sourceNodeID := strings.TrimSpace(input.SourceNodeID)
	var existingByID clusterModels.ReplicationPolicy
	existingByIDFound := false
	if intent == replicationPolicyMutationUpdate {
		if err := s.DB.First(&existingByID, id).Error; err == nil {
			existingByIDFound = true
		} else if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, fmt.Errorf("replication_policy_not_found")
		} else {
			return nil, nil, fmt.Errorf("failed_to_load_replication_policy: %w", err)
		}
		if existingByID.GuestType != guestType || existingByID.GuestID != input.GuestID {
			return nil, nil, fmt.Errorf("replication_policy_guest_identity_immutable")
		}
		if existingByID.ProtectionState == clusterModels.ReplicationProtectionStateDeleting {
			return nil, nil, fmt.Errorf("replication_policy_deleting")
		}
	}

	failoverMode := strings.TrimSpace(strings.ToLower(input.FailoverMode))
	if failoverMode == "" && existingByIDFound {
		failoverMode = strings.TrimSpace(strings.ToLower(existingByID.FailoverMode))
	}
	if failoverMode == "" {
		failoverMode = clusterModels.ReplicationFailoverManual
	}
	if failoverMode != clusterModels.ReplicationFailoverManual &&
		failoverMode != clusterModels.ReplicationFailoverAutoSafe &&
		failoverMode != clusterModels.ReplicationFailoverAutoForce {
		return nil, nil, fmt.Errorf("invalid_failover_mode")
	}

	if sourceMode == clusterModels.ReplicationSourceModePinned {
		if sourceNodeID == "" && existingByIDFound {
			sourceNodeID = strings.TrimSpace(existingByID.SourceNodeID)
		}
		if sourceNodeID == "" {
			return nil, nil, fmt.Errorf("source_node_required_for_pinned_mode")
		}
		if err := s.requireReplicationPolicyNode(sourceNodeID, "source"); err != nil {
			return nil, nil, err
		}
	}

	if sourceMode == clusterModels.ReplicationSourceModeFollowActive {
		if intent == replicationPolicyMutationCreate {
			sourceNodeID = resolvedCreateOwner
		} else if sourceNodeID == "" {
			sourceNodeID = strings.TrimSpace(existingByID.SourceNodeID)
		}
		if sourceNodeID == "" {
			resolvedOwner, err := s.ResolveReplicationGuestOwnerNode(guestType, input.GuestID)
			if err != nil {
				return nil, nil, err
			}
			sourceNodeID = strings.TrimSpace(resolvedOwner)
		}
		if sourceNodeID == "" {
			return nil, nil, fmt.Errorf("guest_owner_node_not_found")
		}
		if err := s.requireReplicationPolicyNode(sourceNodeID, "source"); err != nil {
			return nil, nil, err
		}
	}

	targets, err := s.buildReplicationTargets(id, input.Targets)
	if err != nil {
		return nil, nil, err
	}

	enabled := true
	if existingByIDFound {
		enabled = existingByID.Enabled
	}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if enabled && guestType == clusterModels.ReplicationGuestTypeVM {
		if !resourceSnapshotLoaded {
			resources, err := s.Resources()
			if err != nil {
				return nil, nil, fmt.Errorf("replication_vm_storage_eligibility_unavailable: %w", err)
			}
			resourceSnapshot = resources
			resourceSnapshotLoaded = true
		}
		ownerNodeID := resolvedCreateOwner
		if ownerNodeID == "" && existingByIDFound {
			ownerNodeID = strings.TrimSpace(existingByID.ActiveNodeID)
			if ownerNodeID == "" {
				ownerNodeID = strings.TrimSpace(existingByID.SourceNodeID)
			}
		}
		if err := requireReplicationVMStorageEligibility(
			resourceSnapshot, ownerNodeID, input.GuestID,
		); err != nil && (intent == replicationPolicyMutationCreate || !errors.Is(err, errReplicationVMNotListed)) {
			return nil, nil, err
		}
	}

	cronExpr := strings.TrimSpace(input.CronExpr)
	var next *time.Time
	if cronExpr != "" {
		schedule, err := cron.ParseStandard(cronExpr)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid_cron_expr")
		}
		if enabled {
			n := schedule.Next(time.Now().UTC())
			next = &n
		}
	}

	activeNodeID := resolvedCreateOwner
	ownerEpoch := uint64(1)
	if existingByIDFound {
		previousActiveNodeID := strings.TrimSpace(existingByID.ActiveNodeID)
		if previousActiveNodeID != "" {
			activeNodeID = previousActiveNodeID
		}
		if existingByID.OwnerEpoch > 0 {
			ownerEpoch = existingByID.OwnerEpoch
		}
	}
	if activeNodeID == "" {
		return nil, nil, fmt.Errorf("guest_owner_node_not_found")
	}
	for _, target := range targets {
		if strings.TrimSpace(target.NodeID) == activeNodeID {
			return nil, nil, fmt.Errorf("invalid_target_is_active_node")
		}
	}
	if err := requirePinnedSourceReplicated(sourceMode, sourceNodeID, activeNodeID, targets); err != nil {
		return nil, nil, err
	}
	if check := s.replicationTargetPoolCheck; check != nil {
		targetNodeIDs := make([]string, 0, len(targets))
		for _, target := range targets {
			targetNodeIDs = append(targetNodeIDs, strings.TrimSpace(target.NodeID))
		}
		if err := check(guestType, input.GuestID, activeNodeID, targetNodeIDs); err != nil {
			return nil, nil, err
		}
	}

	protectionState := clusterModels.ReplicationProtectionStateInitializing
	if !enabled {
		protectionState = clusterModels.ReplicationProtectionStateUnprotected
	} else if existingByIDFound {
		protectionState = existingByID.ProtectionState
		if !existingByID.Enabled {
			protectionState = clusterModels.ReplicationProtectionStateInitializing
		}
	}

	crashRecovery := resolveOptional(existingByIDFound, existingByID.CrashRecovery, input.CrashRecovery, true)
	crashRestartMax := resolveOptional(existingByIDFound, existingByID.CrashRestartMax, input.CrashRestartMax, 3)
	poolHealthCheck := resolveOptional(existingByIDFound, existingByID.PoolHealthCheck, input.PoolHealthCheck, true)
	poolCapacityPct := resolveOptional(existingByIDFound, existingByID.PoolCapacityPct, input.PoolCapacityPct, 90)
	poolDegradedFailover := resolveOptional(existingByIDFound, existingByID.PoolDegradedFailover, input.PoolDegradedFailover, false)
	var existingLimits *clusterModels.ReplicationPolicy
	if existingByIDFound {
		existingLimits = &existingByID
	}
	if err := validateReplicationPolicyLimits(existingLimits, name, crashRestartMax, poolCapacityPct); err != nil {
		return nil, nil, err
	}

	policy := &clusterModels.ReplicationPolicy{
		ID:                   id,
		Name:                 name,
		Description:          description,
		GuestType:            guestType,
		GuestID:              input.GuestID,
		SourceNodeID:         sourceNodeID,
		ActiveNodeID:         activeNodeID,
		OwnerEpoch:           ownerEpoch,
		SourceMode:           sourceMode,
		FailbackMode:         failbackMode,
		FailoverMode:         failoverMode,
		CronExpr:             cronExpr,
		Enabled:              enabled,
		ProtectionState:      protectionState,
		CrashRecovery:        crashRecovery,
		CrashRestartMax:      crashRestartMax,
		PoolHealthCheck:      poolHealthCheck,
		PoolCapacityPct:      poolCapacityPct,
		PoolDegradedFailover: poolDegradedFailover,
		NextRunAt:            next,
		ScheduleRevision:     1,
	}

	// Preserve transition state from the existing row.
	// The OnConflict.DoUpdates list already excludes transition columns
	// so the DB preserves them on UPDATE, but explicitly carrying them
	// forward guards against GORM edge cases and the INSERT branch.
	if existingByIDFound {
		policy.TransitionState = existingByID.TransitionState
		policy.TransitionRunID = existingByID.TransitionRunID
		policy.TransitionReason = existingByID.TransitionReason
		policy.TransitionSourceNodeID = existingByID.TransitionSourceNodeID
		policy.TransitionTargetNodeID = existingByID.TransitionTargetNodeID
		policy.TransitionOwnerEpoch = existingByID.TransitionOwnerEpoch
		policy.TransitionRequestedAt = existingByID.TransitionRequestedAt
		policy.TransitionDemotedAt = existingByID.TransitionDemotedAt
		policy.TransitionCatchupAt = existingByID.TransitionCatchupAt
		policy.TransitionPromotedAt = existingByID.TransitionPromotedAt
		policy.TransitionCompletedAt = existingByID.TransitionCompletedAt
		policy.TransitionError = existingByID.TransitionError
		policy.TransitionAllowUnsafe = existingByID.TransitionAllowUnsafe
		policy.TransitionMovePinnedSource = existingByID.TransitionMovePinnedSource
		policy.TransitionTriggerValidationRun = existingByID.TransitionTriggerValidationRun
		policy.TransitionOriginalRunning = existingByID.TransitionOriginalRunning
	}

	var existing clusterModels.ReplicationPolicy
	err = s.DB.Where("guest_type = ? AND guest_id = ?", guestType, input.GuestID).First(&existing).Error
	if err == nil && existing.ID != id {
		return nil, nil, fmt.Errorf("guest_already_protected_by_policy")
	}
	if err != nil && err != gorm.ErrRecordNotFound {
		return nil, nil, fmt.Errorf("failed_to_check_existing_policy: %w", err)
	}

	haEval := s.EvaluateReplicationPolicyHAWithTargets(policy, targets)
	if !haEval.Eligible {
		return nil, nil, NewReplicationHAIneligibleError(haEval.Reasons)
	}
	if enabled && failoverMode == clusterModels.ReplicationFailoverAutoForce {
		if err := s.requireReplicationNodesFenced(activeNodeID, targets); err != nil {
			return nil, nil, err
		}
	}

	return policy, targets, nil
}

const (
	replicationPolicyNameMinRunes   = 2
	replicationPolicyNameMaxRunes   = 128
	replicationCrashRestartMaxLimit = 100
	replicationPoolCapacityPctMin   = 11
	replicationPoolCapacityPctMax   = 99
)

func validateReplicationPolicyLimits(
	existing *clusterModels.ReplicationPolicy,
	name string,
	crashRestartMax, poolCapacityPct int,
) error {
	runes := utf8.RuneCountInString(name)
	if (existing == nil || existing.Name != name) &&
		(runes < replicationPolicyNameMinRunes || runes > replicationPolicyNameMaxRunes) {
		return fmt.Errorf("invalid_policy_name_length")
	}
	if (existing == nil || existing.CrashRestartMax != crashRestartMax) &&
		(crashRestartMax < 1 || crashRestartMax > replicationCrashRestartMaxLimit) {
		return fmt.Errorf("invalid_crash_restart_max")
	}
	if (existing == nil || existing.PoolCapacityPct != poolCapacityPct) &&
		(poolCapacityPct < replicationPoolCapacityPctMin || poolCapacityPct > replicationPoolCapacityPctMax) {
		return fmt.Errorf("invalid_pool_capacity_pct")
	}
	return nil
}

func requirePinnedSourceReplicated(
	sourceMode, sourceNodeID, activeNodeID string,
	targets []clusterModels.ReplicationPolicyTarget,
) error {
	if sourceMode != clusterModels.ReplicationSourceModePinned || sourceNodeID == activeNodeID {
		return nil
	}
	if slices.ContainsFunc(targets, func(target clusterModels.ReplicationPolicyTarget) bool {
		return strings.TrimSpace(target.NodeID) == sourceNodeID
	}) {
		return nil
	}
	return fmt.Errorf("invalid_pinned_source_not_target")
}

func (s *Service) replicationNodesWithoutFencing(ownerNodeID string, targets []clusterModels.ReplicationPolicyTarget) ([]string, error) {
	fences, err := s.NodeFences()
	if err != nil {
		return nil, err
	}
	nodeIDs := []string{strings.TrimSpace(ownerNodeID)}
	for _, target := range targets {
		nodeIDs = append(nodeIDs, strings.TrimSpace(target.NodeID))
	}
	missing := make([]string, 0)
	seen := make(map[string]struct{}, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		if _, done := seen[nodeID]; done || nodeID == "" {
			continue
		}
		seen[nodeID] = struct{}{}
		if fence, ok := fences[nodeID]; !ok || !fence.Available() {
			missing = append(missing, nodeID)
		}
	}
	return missing, nil
}

func (s *Service) requireReplicationNodesFenced(ownerNodeID string, targets []clusterModels.ReplicationPolicyTarget) error {
	missing, err := s.replicationNodesWithoutFencing(ownerNodeID, targets)
	if err != nil {
		return fmt.Errorf("replication_fencing_lookup_failed: %w", err)
	}
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, 0, len(missing))
	for _, nodeID := range missing {
		names = append(names, s.replicationNodeDisplayName(nodeID))
	}
	return fmt.Errorf("auto_force_requires_fencing_on_node: %s", strings.Join(names, ", "))
}

func (s *Service) replicationNodeDisplayName(nodeID string) string {
	var node clusterModels.ClusterNode
	if err := s.DB.Select("node_uuid", "hostname").Where("node_uuid = ?", nodeID).Limit(1).Find(&node).Error; err == nil &&
		strings.TrimSpace(node.Hostname) != "" {
		return strings.TrimSpace(node.Hostname)
	}
	return nodeID
}

func (s *Service) ResolveReplicationGuestOwnerNode(guestType string, guestID uint) (string, error) {
	guestType = strings.TrimSpace(strings.ToLower(guestType))
	if guestID == 0 {
		return "", fmt.Errorf("guest_id_required")
	}
	if !clusterModels.ValidReplicationGuestType(guestType) {
		return "", fmt.Errorf("invalid_guest_type")
	}

	matches, err := s.resolveReplicationGuestOwnerMatches(guestType, guestID)
	if err != nil {
		return "", err
	}

	statusByNode := map[string]string{}
	nodes, err := s.Nodes()
	if err == nil {
		for _, node := range nodes {
			statusByNode[strings.TrimSpace(node.NodeUUID)] = strings.TrimSpace(strings.ToLower(node.Status))
		}
	}

	if len(matches) == 0 {
		return "", nil
	}

	online := make([]string, 0, len(matches))
	for _, nodeID := range matches {
		if status, ok := statusByNode[nodeID]; ok && status == "online" {
			online = append(online, nodeID)
		}
	}

	if len(online) > 0 {
		sort.Strings(online)
		return online[0], nil
	}

	sort.Strings(matches)
	return matches[0], nil
}

func (s *Service) resolveReplicationGuestOwnerMatches(guestType string, guestID uint) ([]string, error) {
	resources, err := s.Resources()
	if err != nil {
		return nil, fmt.Errorf("resolve_guest_owner_resources_failed: %w", err)
	}
	return replicationGuestOwnerMatches(resources, guestType, guestID), nil
}

func replicationGuestOwnerMatches(
	resources []clusterServiceInterfaces.NodeResources,
	guestType string,
	guestID uint,
) []string {
	seen := make(map[string]struct{}, len(resources))
	matches := make([]string, 0, len(resources))
	for _, node := range resources {
		nodeID := strings.TrimSpace(node.NodeUUID)
		if nodeID == "" {
			continue
		}

		found := false
		switch guestType {
		case clusterModels.ReplicationGuestTypeVM:
			for _, vm := range node.VMs {
				if vm.RID == guestID {
					found = true
					break
				}
			}
		case clusterModels.ReplicationGuestTypeJail:
			for _, jail := range node.Jails {
				if jail.CTID == guestID {
					found = true
					break
				}
			}
		}

		if found {
			if _, exists := seen[nodeID]; !exists {
				seen[nodeID] = struct{}{}
				matches = append(matches, nodeID)
			}
		}
	}
	sort.Strings(matches)
	return matches
}

var errReplicationVMNotListed = errors.New("replication_vm_storage_eligibility_unavailable")

func (s *Service) requireReplicationPolicyNode(nodeID, role string) error {
	if s.Raft() == nil {
		if s.backupRunnerNodeExists(nodeID) {
			return nil
		}
		return fmt.Errorf("%s_node_not_found", role)
	}
	err := s.RequireCurrentRaftVoter(nodeID)
	switch {
	case err == nil:
		return nil
	case strings.Contains(err.Error(), "not_raft_voter"):
		return fmt.Errorf("%s_node_not_voter", role)
	case strings.Contains(err.Error(), "not_raft_member"):
		return fmt.Errorf("%s_node_not_found", role)
	default:
		return fmt.Errorf("%s_node_check_unavailable: %w", role, err)
	}
}

func requireReplicationVMStorageEligibility(
	resources []clusterServiceInterfaces.NodeResources,
	ownerNodeID string,
	rid uint,
) error {
	ownerNodeID = strings.TrimSpace(ownerNodeID)
	if ownerNodeID == "" || rid == 0 {
		return errReplicationVMNotListed
	}
	found := false
	for _, node := range resources {
		if strings.TrimSpace(node.NodeUUID) != ownerNodeID {
			continue
		}
		for _, vm := range node.VMs {
			if vm.RID != rid {
				continue
			}
			if found {
				return fmt.Errorf("replication_vm_storage_eligibility_ambiguous")
			}
			found = true
			if vm.HasEnabledFilesystemStorage {
				return fmt.Errorf(ReplicationVMFilesystemStorageUnsupported)
			}
		}
	}
	if !found {
		return errReplicationVMNotListed
	}
	return nil
}

func (s *Service) buildReplicationTargets(policyID uint, input []clusterServiceInterfaces.ReplicationPolicyTargetReq) ([]clusterModels.ReplicationPolicyTarget, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("targets_required")
	}

	seen := make(map[string]struct{}, len(input))
	targets := make([]clusterModels.ReplicationPolicyTarget, 0, len(input))
	for _, t := range input {
		nodeID := strings.TrimSpace(t.NodeID)
		if nodeID == "" {
			return nil, fmt.Errorf("target_node_required")
		}
		if err := s.requireReplicationPolicyNode(nodeID, "target"); err != nil {
			return nil, err
		}
		if _, ok := seen[nodeID]; ok {
			return nil, fmt.Errorf("duplicate_target_node")
		}
		seen[nodeID] = struct{}{}

		weight := t.Weight
		if weight == 0 {
			weight = 100
		}
		targets = append(targets, clusterModels.ReplicationPolicyTarget{
			PolicyID: policyID,
			NodeID:   nodeID,
			Weight:   weight,
		})
	}

	sort.SliceStable(targets, func(i, j int) bool {
		if targets[i].Weight == targets[j].Weight {
			return targets[i].NodeID < targets[j].NodeID
		}
		return targets[i].Weight > targets[j].Weight
	})

	return targets, nil
}

func (s *Service) ListReplicationLeases() ([]clusterModels.ReplicationLease, error) {
	var leases []clusterModels.ReplicationLease
	if err := s.DB.Order("policy_id ASC").Find(&leases).Error; err != nil {
		return nil, err
	}
	return leases, nil
}

func (s *Service) GetReplicationLeaseByPolicyID(policyID uint) (*clusterModels.ReplicationLease, error) {
	if policyID == 0 {
		return nil, fmt.Errorf("invalid_policy_id")
	}

	var lease clusterModels.ReplicationLease
	if err := s.DB.Where("policy_id = ?", policyID).First(&lease).Error; err != nil {
		return nil, err
	}
	return &lease, nil
}

func (s *Service) UpsertReplicationLease(lease clusterModels.ReplicationLease) error {
	if !s.Standalone() {
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
		if err := s.RequireCurrentRaftVoter(lease.OwnerNodeID); err != nil {
			return fmt.Errorf("replication_lease_owner_not_current_voter: %w", err)
		}
	}
	return s.apply("replication_lease", "upsert", lease)
}

func (s *Service) UpsertReplicationLeasesBatch(leases []clusterModels.ReplicationLease) error {
	if len(leases) == 0 {
		return nil
	}

	s.clusterJoinMu.Lock()
	defer s.clusterJoinMu.Unlock()
	voterOwners := make(map[string]bool, len(leases))
	renewals := make([]clusterModels.ReplicationLease, 0, len(leases))
	for _, lease := range leases {
		ownerNodeID := strings.TrimSpace(lease.OwnerNodeID)
		voter, checked := voterOwners[ownerNodeID]
		if !checked {
			err := s.RequireCurrentRaftVoter(ownerNodeID)
			voter = err == nil
			voterOwners[ownerNodeID] = voter
			if err != nil {
				logger.L.Warn().Err(err).Str("owner_node_id", ownerNodeID).
					Msg("replication_lease_renewal_skipped_owner_not_current_voter")
			}
		}
		if voter {
			renewals = append(renewals, lease)
		}
	}
	if len(renewals) == 0 {
		return nil
	}

	s.logReplicationLeaseRenewalSkips(renewals)
	return s.apply("replication_lease", "upsert_batch_v2", renewals)
}

func (s *Service) requireReplicationRaftLeader() error {
	if s == nil || s.Raft() == nil {
		return fmt.Errorf("raft_not_initialized")
	}
	if s.Raft().State() != raft.Leader {
		return fmt.Errorf("not_leader")
	}
	return nil
}

func (s *Service) UpdateReplicationPolicyTransition(
	policyID uint,
	transition clusterModels.ReplicationPolicyTransition,
) error {
	if policyID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	if err := s.requireReplicationRaftLeader(); err != nil {
		return err
	}

	data, err := json.Marshal(struct {
		PolicyID   uint                                      `json:"policyId"`
		Transition clusterModels.ReplicationPolicyTransition `json:"transition"`
	}{
		PolicyID:   policyID,
		Transition: transition,
	})
	if err != nil {
		return fmt.Errorf("failed_to_marshal_replication_policy_transition_payload: %w", err)
	}

	return s.applyRaftCommand(clusterModels.Command{
		Type:   "replication_policy_transition",
		Action: "update",
		Data:   data,
	})
}

// BeginReplicationPolicyTransition durably acquires a policy transition lock.
// The same RunID may be replayed, while a competing RunID is rejected until
// the persisted transition reaches a terminal state.
func (s *Service) BeginReplicationPolicyTransition(
	begin clusterModels.ReplicationPolicyTransitionBegin,
) error {
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
		for _, nodeID := range []string{begin.Transition.SourceNodeID, begin.Transition.TargetNodeID} {
			if strings.TrimSpace(nodeID) == "" {
				continue
			}
			if err := s.RequireCurrentRaftVoter(nodeID); err != nil {
				return fmt.Errorf("replication_transition_node_not_current_voter: %w", err)
			}
		}
	}
	return s.apply("replication_policy_transition", "begin_v2", begin)
}

// CommitReplicationOwnershipTransition performs the ownership cutover as one
// Raft/FSM transaction. Callers must first persist the transition run and pass
// its run ID in ExpectedTransitionRunID.
func (s *Service) CommitReplicationOwnershipTransition(
	payload clusterModels.ReplicationOwnershipTransitionPayload,
) error {
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
		nodeIDs := []string{payload.ActiveNodeID, payload.Lease.OwnerNodeID}
		if payload.SourceNodeID != nil {
			nodeIDs = append(nodeIDs, *payload.SourceNodeID)
		}
		for _, target := range payload.Targets {
			nodeIDs = append(nodeIDs, target.NodeID)
		}
		for _, nodeID := range nodeIDs {
			if strings.TrimSpace(nodeID) == "" {
				continue
			}
			if err := s.RequireCurrentRaftVoter(nodeID); err != nil {
				return fmt.Errorf("replication_ownership_node_not_current_voter: %w", err)
			}
		}
	}
	return s.apply("replication_ownership_transition", "commit_v4", payload)
}

func (s *Service) ReassignDisabledReplicationPolicyOwner(
	payload clusterModels.ReplicationDisabledOwnerReassignment,
) error {
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
		nodeIDs := []string{payload.ActiveNodeID, payload.SourceNodeID}
		for _, target := range payload.Targets {
			nodeIDs = append(nodeIDs, target.NodeID)
		}
		for _, nodeID := range nodeIDs {
			if strings.TrimSpace(nodeID) == "" {
				continue
			}
			if err := s.RequireCurrentRaftVoter(nodeID); err != nil {
				return fmt.Errorf("replication_owner_reassignment_node_not_current_voter: %w", err)
			}
		}
	}
	return s.apply("replication_ownership_transition", "reassign_disabled", payload)
}

func (s *Service) AcquireReplicationGuestOperation(
	payload clusterModels.ReplicationGuestOperationAcquire,
) error {
	if payload.AcquiredAt.IsZero() {
		payload.AcquiredAt = time.Now().UTC()
	}
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
		s.clusterJoinMu.Lock()
		defer s.clusterJoinMu.Unlock()
		if err := s.RequireCurrentRaftVoter(payload.OwnerNodeID); err != nil {
			return fmt.Errorf("replication_guest_operation_owner_not_current_voter: %w", err)
		}
		if strings.TrimSpace(payload.TargetNodeID) != "" {
			if err := s.RequireCurrentRaftVoter(payload.TargetNodeID); err != nil {
				return fmt.Errorf("replication_guest_operation_target_not_current_voter: %w", err)
			}
		}
	}
	return s.apply("replication_guest_operation", "acquire", payload)
}

func (s *Service) applyReplicationGuestOperationTransition(
	action string,
	payload clusterModels.ReplicationGuestOperationTransition,
) error {
	if action != "seal" && action != "abort" && action != "complete" {
		return fmt.Errorf("invalid_replication_guest_operation_action")
	}
	if (action == "seal" || action == "complete") && payload.OccurredAt.IsZero() {
		payload.OccurredAt = time.Now().UTC()
	}
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
	}
	return s.apply("replication_guest_operation", action, payload)
}

func (s *Service) SealReplicationGuestOperation(payload clusterModels.ReplicationGuestOperationTransition) error {
	return s.applyReplicationGuestOperationTransition("seal", payload)
}

func (s *Service) AbortReplicationGuestOperation(payload clusterModels.ReplicationGuestOperationTransition) error {
	return s.applyReplicationGuestOperationTransition("abort", payload)
}

func (s *Service) CompleteReplicationGuestOperation(payload clusterModels.ReplicationGuestOperationTransition) error {
	return s.applyReplicationGuestOperationTransition("complete", payload)
}

type ReplicationGuestOperationRequest struct {
	Action     string                                            `json:"action"`
	Acquire    clusterModels.ReplicationGuestOperationAcquire    `json:"acquire"`
	Transition clusterModels.ReplicationGuestOperationTransition `json:"transition"`
}

func (s *Service) replicationGuestOperationCall(
	_ context.Context,
	_ string,
	req ReplicationGuestOperationRequest,
) (struct{}, error) {
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "acquire":
		return struct{}{}, s.AcquireReplicationGuestOperation(req.Acquire)
	case "seal":
		return struct{}{}, s.SealReplicationGuestOperation(req.Transition)
	case "abort":
		return struct{}{}, s.AbortReplicationGuestOperation(req.Transition)
	case "complete":
		return struct{}{}, s.CompleteReplicationGuestOperation(req.Transition)
	default:
		return struct{}{}, fmt.Errorf("invalid_replication_guest_operation_action")
	}
}

// UpdateReplicationTargetReadiness publishes a verified per-target generation
// through Raft. ExpectedOwnerEpoch rejects late results from an old owner.
func (s *Service) UpdateReplicationTargetReadiness(
	update clusterModels.ReplicationTargetReadinessUpdate,
) error {
	if update.EvaluatedAt.IsZero() {
		update.EvaluatedAt = time.Now().UTC()
	}
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
	}
	return s.apply("replication_target_readiness", "update_v3", update)
}

func (s *Service) RelinquishReplicationLease(payload clusterModels.ReplicationLeaseRelinquish) error {
	if payload.PolicyID == 0 {
		return fmt.Errorf("invalid_policy_id")
	}
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
	}
	return s.apply("replication_lease", "relinquish", payload)
}

func (s *Service) UpdateReplicationPolicyProtectionState(
	policyID uint,
	expectedOwnerEpoch uint64,
	state string,
) error {
	if !s.Standalone() {
		if err := s.requireReplicationRaftLeader(); err != nil {
			return err
		}
	}
	return s.apply("replication_policy_protection_state", "update", clusterModels.ReplicationPolicyProtectionStateUpdate{
		PolicyID:           policyID,
		ExpectedOwnerEpoch: expectedOwnerEpoch,
		State:              state,
	})
}

func (s *Service) CreateOrUpdateReplicationEvent(event clusterModels.ReplicationEvent) (uint, error) {
	action, transition, err := s.prepareReplicationTransitionEvent(event)
	if err != nil {
		return 0, err
	}
	if err := s.apply("replication_transition_event", action, transition); err != nil {
		return 0, err
	}
	return transition.ID, nil
}

func (s *Service) RecordLocalReplicationEvent(ctx context.Context, event clusterModels.ReplicationEvent) (uint, error) {
	if event.ID != 0 {
		return 0, fmt.Errorf("local_replication_event_must_be_new")
	}
	event.SourceNodeID = s.LocalNodeID()
	_, transition, err := s.prepareReplicationTransitionEvent(event)
	if err != nil {
		return 0, err
	}
	if err := s.Propose(ctx, "replication_transition_event", "create", transition); err != nil {
		return 0, err
	}
	return transition.ID, nil
}

func (s *Service) prepareReplicationTransitionEvent(
	event clusterModels.ReplicationEvent,
) (string, clusterModels.ReplicationTransitionEvent, error) {
	action := "create"
	if event.ID == 0 {
		id, err := s.newRaftObjectID()
		if err != nil {
			return "", clusterModels.ReplicationTransitionEvent{}, fmt.Errorf("new_replication_transition_event_id_failed: %w", err)
		}
		event.ID = id
	} else {
		action = "update"
	}
	decidedAt := time.Now().UTC()
	if event.StartedAt.IsZero() {
		event.StartedAt = decidedAt
	}
	if event.CreatedAt.IsZero() {
		event.CreatedAt = decidedAt
	}
	event.UpdatedAt = decidedAt
	return action, clusterModels.ReplicationTransitionEventFromEvent(event), nil
}

func (s *Service) ListReplicationEvents(limit int, policyID uint) ([]clusterModels.ReplicationEvent, error) {
	if limit <= 0 {
		limit = defaultEventListLimit
	}
	localQuery := s.DB.Order("started_at DESC, id DESC").Limit(limit)
	if policyID > 0 {
		localQuery = localQuery.Where("policy_id = ?", policyID)
	}

	var localEvents []clusterModels.ReplicationEvent
	if err := localQuery.Find(&localEvents).Error; err != nil {
		return nil, err
	}
	for i := range localEvents {
		localEvents[i].Scope = clusterModels.ReplicationEventScopeLocal
	}

	events := localEvents
	transitionQuery := s.DB.Order("started_at DESC, id DESC").Limit(limit)
	if policyID > 0 {
		transitionQuery = transitionQuery.Where("policy_id = ?", policyID)
	}
	var transitions []clusterModels.ReplicationTransitionEvent
	if err := transitionQuery.Find(&transitions).Error; err != nil {
		return nil, err
	}
	for _, transition := range transitions {
		events = append(events, transition.AsReplicationEvent())
	}

	sort.SliceStable(events, func(i, j int) bool {
		if events[i].StartedAt.Equal(events[j].StartedAt) {
			if events[i].Scope == events[j].Scope {
				return events[i].ID > events[j].ID
			}
			return events[i].Scope < events[j].Scope
		}
		return events[i].StartedAt.After(events[j].StartedAt)
	})
	if len(events) > limit {
		events = events[:limit]
	}
	for i := range events {
		events[i].SummarizeOutput()
	}
	return events, nil
}

func (s *Service) GetReplicationEventByID(id uint, scope string) (*clusterModels.ReplicationEvent, error) {
	if id == 0 {
		return nil, fmt.Errorf("invalid_event_id")
	}
	if strings.TrimSpace(scope) == clusterModels.ReplicationEventScopeTransition {
		var transition clusterModels.ReplicationTransitionEvent
		if err := s.DB.First(&transition, id).Error; err != nil {
			return nil, err
		}
		event := transition.AsReplicationEvent()
		event.ParseTargetResults()
		return &event, nil
	}

	var event clusterModels.ReplicationEvent
	if err := s.DB.First(&event, id).Error; err != nil {
		return nil, err
	}
	event.Scope = clusterModels.ReplicationEventScopeLocal
	event.ParseTargetResults()
	return &event, nil
}

func (s *Service) ListClusterSSHIdentities() ([]clusterModels.ClusterSSHIdentity, error) {
	var identities []clusterModels.ClusterSSHIdentity
	if err := s.DB.Order("node_uuid ASC").Find(&identities).Error; err != nil {
		return nil, err
	}
	return identities, nil
}

func (s *Service) UpsertClusterSSHIdentity(ctx context.Context, identity clusterModels.ClusterSSHIdentity) error {
	return s.Propose(ctx, "cluster_ssh_identity", "upsert", identity)
}

func (s *Service) LocalNodeID() string {
	if nodeID := strings.TrimSpace(s.NodeID); nodeID != "" {
		return nodeID
	}
	detail := s.Detail()
	if detail == nil {
		return ""
	}
	return strings.TrimSpace(detail.NodeID)
}

func (s *Service) LocalNodeIsLeader() bool {
	return s.Raft() != nil && s.Raft().State() == raft.Leader
}

func resolveOptional[T any](hasExisting bool, existing T, input *T, defaultVal T) T {
	if input != nil {
		return *input
	}
	if hasExisting {
		return existing
	}
	return defaultVal
}
