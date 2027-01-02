// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2027 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func RegisterReplicationLegacyHandlers(f *FSMDispatcher) {
	On(f, "replication_policy", "create", func(db *gorm.DB, p *ReplicationPolicyPayload) error {
		if err := legacyUpsertReplicationPolicy(db, &p.Policy, p.Targets); err != nil {
			return err
		}
		return dropDisabledReplicationPolicyLeases(db, &p.Policy)
	})
	On(f, "replication_policy", "update", func(db *gorm.DB, p *ReplicationPolicyPayload) error {
		if err := legacyUpdateReplicationPolicy(db, p); err != nil {
			return err
		}
		return dropDisabledReplicationPolicyLeases(db, &p.Policy)
	})
	On(f, "replication_lease", "upsert_batch", func(db *gorm.DB, leases *[]ReplicationLease) error {
		for i := range *leases {
			if err := upsertReplicationLease(db, &(*leases)[i]); err != nil {
				return err
			}
		}
		return nil
	})
	On(f, "replication_policy_transition", "begin", beginReplicationPolicyTransition)
	On(f, "replication_ownership_transition", "commit", func(db *gorm.DB, p *ReplicationOwnershipTransitionPayload) error {
		return legacyApplyReplicationOwnershipTransition(db, p, 1)
	})
	OnSince(f, ReplicationV2Protocol, "replication_ownership_transition", "commit_v2", func(db *gorm.DB, p *ReplicationOwnershipTransitionPayload) error {
		return legacyApplyReplicationOwnershipTransition(db, p, 2)
	})
	OnSince(f, NodeFenceProtocol, "replication_ownership_transition", "commit_v3", func(db *gorm.DB, p *ReplicationOwnershipTransitionPayload) error {
		return legacyApplyReplicationOwnershipTransition(db, p, 3)
	})
	On(f, "replication_target_readiness", "update", func(db *gorm.DB, update *ReplicationTargetReadinessUpdate) error {
		return legacyApplyReplicationTargetReadiness(db, update, "")
	})
	OnSince(f, ReplicationV2Protocol, "replication_target_readiness", "update_v2", func(db *gorm.DB, update *ReplicationTargetReadinessUpdate) error {
		if update == nil {
			return fmt.Errorf("replication_target_readiness_required")
		}
		return legacyApplyReplicationTargetReadiness(db, update, strings.TrimSpace(update.Committed))
	})
}

func legacyUpsertReplicationPolicy(db *gorm.DB, policy *ReplicationPolicy, targets []ReplicationPolicyTarget) error {
	if err := validateReplicationPolicy(policy); err != nil {
		return err
	}
	policy.RelinquishedOwnerEpoch = 0
	policy.PoolDegradedFailover = false

	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireNoReplicationGuestOperation(tx, policy.GuestType, policy.GuestID); err != nil {
			return err
		}
		var existing ReplicationPolicy
		existingErr := tx.Preload("Targets").First(&existing, policy.ID).Error
		if existingErr != nil && !errors.Is(existingErr, gorm.ErrRecordNotFound) {
			return existingErr
		}
		if existingErr == nil {
			if err := RequireNoPendingBackupJobRunnerRebindForGuestTxn(tx, existing.GuestType, existing.GuestID); err != nil {
				return err
			}
			if replicationTransitionInProgress(existing.TransitionState) {
				return fmt.Errorf("replication_policy_transition_in_progress")
			}
		}

		preserveTargetReadiness := existingErr == nil &&
			existing.Enabled == policy.Enabled &&
			existing.CronExpr == policy.CronExpr &&
			existing.GuestType == policy.GuestType &&
			existing.GuestID == policy.GuestID &&
			strings.TrimSpace(existing.ActiveNodeID) == policy.ActiveNodeID &&
			existing.OwnerEpoch == policy.OwnerEpoch
		preserveAllTargetReadiness := preserveTargetReadiness &&
			replicationPolicyTargetTopologyEqual(existing.Targets, targets)
		if existingErr == nil {
			switch {
			case existing.Enabled && !policy.Enabled:
				policy.ProtectionState = ReplicationProtectionStateUnprotected
			case !existing.Enabled && policy.Enabled:
				policy.ProtectionState = ReplicationProtectionStateInitializing
			case policy.Enabled && !preserveAllTargetReadiness:
				policy.ProtectionState = ReplicationProtectionStateInitializing
			default:
				policy.ProtectionState = existing.ProtectionState
			}
		}

		crashRecovery, crashRestartMax := policy.CrashRecovery, policy.CrashRestartMax
		poolHealthCheck, poolCapacityPct := policy.PoolHealthCheck, policy.PoolCapacityPct
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"name",
				"description",
				"guest_type",
				"guest_id",
				"source_node_id",
				"active_node_id",
				"owner_epoch",
				"source_mode",
				"failback_mode",
				"failover_mode",
				"cron_expr",
				"crash_recovery",
				"crash_restart_max",
				"pool_health_check",
				"pool_capacity_pct",
				"enabled",
				"protection_state",
				"last_run_at",
				"next_run_at",
				"last_status",
				"last_error",
				"updated_at",
			}),
		}).Create(policy).Error; err != nil {
			return err
		}
		if err := tx.Model(&ReplicationPolicy{}).Where("id = ?", policy.ID).UpdateColumns(map[string]any{
			"crash_recovery":    crashRecovery,
			"crash_restart_max": crashRestartMax,
			"pool_health_check": poolHealthCheck,
			"pool_capacity_pct": poolCapacityPct,
		}).Error; err != nil {
			return err
		}
		policy.CrashRecovery, policy.CrashRestartMax = crashRecovery, crashRestartMax
		policy.PoolHealthCheck, policy.PoolCapacityPct = poolHealthCheck, poolCapacityPct

		return legacyReplaceReplicationPolicyTargets(tx, policy.ID, targets, existing.Targets, preserveTargetReadiness)
	})
}

func legacyUpdateReplicationPolicy(db *gorm.DB, payload *ReplicationPolicyPayload) error {
	if payload == nil {
		return fmt.Errorf("replication_policy_payload_required")
	}
	if payload.ExpectedOwnerEpoch == 0 {
		return fmt.Errorf("replication_policy_expected_owner_epoch_required")
	}

	policy := payload.Policy
	if err := validateReplicationPolicy(&policy); err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var existing ReplicationPolicy
		if err := tx.Preload("Targets").First(&existing, policy.ID).Error; err != nil {
			return err
		}
		if err := requireNoReplicationGuestOperation(tx, existing.GuestType, existing.GuestID); err != nil {
			return err
		}
		if err := RequireNoPendingBackupJobRunnerRebindForGuestTxn(tx, existing.GuestType, existing.GuestID); err != nil {
			return err
		}
		if existing.OwnerEpoch != payload.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_policy_update_cas_conflict")
		}
		if existing.GuestType != policy.GuestType || existing.GuestID != policy.GuestID {
			return fmt.Errorf("replication_policy_guest_identity_immutable")
		}
		if existing.ProtectionState == ReplicationProtectionStateDeleting {
			return fmt.Errorf("replication_policy_deleting")
		}
		if replicationTransitionInProgress(existing.TransitionState) {
			return fmt.Errorf("replication_policy_transition_in_progress")
		}

		protectionState := existing.ProtectionState
		if existing.Enabled && !policy.Enabled {
			protectionState = ReplicationProtectionStateUnprotected
		} else if !existing.Enabled && policy.Enabled {
			protectionState = ReplicationProtectionStateInitializing
		}

		preserveTargetReadiness := existing.Enabled == policy.Enabled &&
			existing.CronExpr == policy.CronExpr
		preserveAllTargetReadiness := preserveTargetReadiness &&
			replicationPolicyTargetTopologyEqual(existing.Targets, payload.Targets)
		if policy.Enabled && !preserveAllTargetReadiness {
			protectionState = ReplicationProtectionStateInitializing
		}

		result := tx.Model(&ReplicationPolicy{}).
			Where("id = ? AND owner_epoch = ?", policy.ID, payload.ExpectedOwnerEpoch).
			Updates(map[string]any{
				"name":              policy.Name,
				"description":       policy.Description,
				"source_node_id":    policy.SourceNodeID,
				"source_mode":       policy.SourceMode,
				"failback_mode":     policy.FailbackMode,
				"failover_mode":     policy.FailoverMode,
				"cron_expr":         policy.CronExpr,
				"crash_recovery":    policy.CrashRecovery,
				"crash_restart_max": policy.CrashRestartMax,
				"pool_health_check": policy.PoolHealthCheck,
				"pool_capacity_pct": policy.PoolCapacityPct,
				"enabled":           policy.Enabled,
				"protection_state":  protectionState,
				"next_run_at":       policy.NextRunAt,
				"schedule_revision": gorm.Expr("schedule_revision + ?", 1),
				"updated_at":        replicatedCommandTime(tx),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("replication_policy_update_cas_conflict")
		}

		return legacyReplaceReplicationPolicyTargets(tx, policy.ID, payload.Targets, existing.Targets, preserveTargetReadiness)
	})
}

func legacyReplaceReplicationPolicyTargets(
	tx *gorm.DB,
	policyID uint,
	targets []ReplicationPolicyTarget,
	existing []ReplicationPolicyTarget,
	preserveUnchanged bool,
) error {
	existingByNode := make(map[string]ReplicationPolicyTarget, len(existing))
	for _, target := range existing {
		existingByNode[strings.TrimSpace(target.NodeID)] = target
	}

	seen := make(map[string]struct{}, len(targets))
	for i := range targets {
		if err := normalizeReplicationPolicyTarget(&targets[i], policyID); err != nil {
			return err
		}
		if _, ok := seen[targets[i].NodeID]; ok {
			return fmt.Errorf("duplicate_replication_target_node")
		}
		seen[targets[i].NodeID] = struct{}{}

		old, unchanged := existingByNode[targets[i].NodeID]
		if preserveUnchanged && unchanged && old.Weight == targets[i].Weight {
			legacyCopyReplicationTargetReadiness(&targets[i], old)
		} else if preserveUnchanged {
			clearReplicationTargetReadiness(&targets[i])
		}
	}
	return writeReplicationPolicyTargets(tx, policyID, targets)
}

func legacyCopyReplicationTargetReadiness(dst *ReplicationPolicyTarget, src ReplicationPolicyTarget) {
	dst.Ready = src.Ready
	dst.GenerationID = src.GenerationID
	dst.OwnerEpoch = src.OwnerEpoch
	dst.ManifestHash = src.ManifestHash
	dst.RequiredDatasetCount = src.RequiredDatasetCount
	dst.CompletedDatasetCount = src.CompletedDatasetCount
	dst.LastVerifiedAt = src.LastVerifiedAt
	dst.ReadyUntil = src.ReadyUntil
	dst.LastError = src.LastError
	dst.CommittedGenerationID = src.CommittedGenerationID
	dst.CommittedOwnerEpoch = src.CommittedOwnerEpoch
	dst.CommittedManifestHash = src.CommittedManifestHash
	dst.CommittedDatasetCount = src.CommittedDatasetCount
	dst.CommittedVerifiedAt = src.CommittedVerifiedAt
	dst.CommittedReadyUntil = src.CommittedReadyUntil
	dst.PromotingSince = src.PromotingSince
}

func legacyApplyReplicationOwnershipTransition(db *gorm.DB, payload *ReplicationOwnershipTransitionPayload, version int) error {
	if payload == nil {
		return fmt.Errorf("replication_ownership_transition_required")
	}
	payload.ExpectedActiveNodeID = strings.TrimSpace(payload.ExpectedActiveNodeID)
	payload.ExpectedTransitionRunID = strings.TrimSpace(payload.ExpectedTransitionRunID)
	payload.BackupJobRunnerRebindToken = strings.TrimSpace(payload.BackupJobRunnerRebindToken)
	payload.ActiveNodeID = strings.TrimSpace(payload.ActiveNodeID)
	payload.ProtectionState = strings.TrimSpace(strings.ToLower(payload.ProtectionState))
	if payload.SourceNodeID != nil {
		value := strings.TrimSpace(*payload.SourceNodeID)
		payload.SourceNodeID = &value
	}

	if payload.PolicyID == 0 {
		return fmt.Errorf("replication_policy_id_required")
	}
	if payload.ExpectedActiveNodeID == "" || payload.ActiveNodeID == "" {
		return fmt.Errorf("replication_ownership_node_required")
	}
	if payload.ExpectedOwnerEpoch == 0 || payload.OwnerEpoch == 0 {
		return fmt.Errorf("replication_ownership_epoch_required")
	}
	if payload.ExpectedTransitionRunID == "" {
		return fmt.Errorf("replication_transition_run_id_required")
	}
	if payload.BackupJobRunnerRebindToken != "" &&
		payload.BackupJobRunnerRebindToken != payload.ExpectedTransitionRunID {
		return fmt.Errorf("backup_job_runner_rebind_transition_run_id_mismatch")
	}
	if payload.ExpectedOwnerEpoch == ^uint64(0) || payload.OwnerEpoch != payload.ExpectedOwnerEpoch+1 {
		return fmt.Errorf("replication_ownership_epoch_must_increment")
	}
	if payload.SourceNodeID != nil && *payload.SourceNodeID == "" {
		return fmt.Errorf("replication_source_node_required")
	}
	if payload.ProtectionState != "" && !validReplicationProtectionState(payload.ProtectionState) {
		return fmt.Errorf("invalid_replication_protection_state")
	}
	if payload.ProtectionState == ReplicationProtectionStateUnprotected {
		return fmt.Errorf("replication_transition_cannot_unprotect_policy")
	}
	if payload.PreviousLeaseExpiresAtOrBefore != nil {
		if payload.PreviousLeaseExpiresAtOrBefore.IsZero() {
			return fmt.Errorf("replication_previous_lease_cutoff_required")
		}
		cutoff := NormalizeCommandTime(*payload.PreviousLeaseExpiresAtOrBefore)
		payload.PreviousLeaseExpiresAtOrBefore = &cutoff
	}

	if err := normalizeAndValidateReplicationPolicyTransition(&payload.Transition); err != nil {
		return err
	}
	if payload.Transition.RunID != payload.ExpectedTransitionRunID {
		return fmt.Errorf("replication_transition_run_id_mismatch")
	}
	if payload.Transition.OwnerEpoch != payload.OwnerEpoch {
		return fmt.Errorf("replication_transition_owner_epoch_mismatch")
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, payload.PolicyID).Error; err != nil {
			return err
		}
		if !policy.Enabled {
			return fmt.Errorf("replication_policy_unprotected")
		}
		if err := requireNoReplicationGuestOperation(tx, policy.GuestType, policy.GuestID); err != nil {
			return err
		}
		if strings.TrimSpace(policy.ActiveNodeID) != payload.ExpectedActiveNodeID ||
			policy.OwnerEpoch != payload.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_ownership_cas_conflict")
		}
		if payload.Transition.RequestedAt == nil {
			payload.Transition.RequestedAt = policy.TransitionRequestedAt
		}
		if payload.Transition.DemotedAt == nil {
			payload.Transition.DemotedAt = policy.TransitionDemotedAt
		}
		if payload.Transition.CatchupAt == nil {
			payload.Transition.CatchupAt = policy.TransitionCatchupAt
		}
		if payload.Transition.RecoveryDeadlineAt == nil {
			payload.Transition.RecoveryDeadlineAt = policy.TransitionRecoveryDeadlineAt
		}
		if payload.Transition.OriginalRunning == nil {
			payload.Transition.OriginalRunning = policy.TransitionOriginalRunning
		}
		if payload.Transition.OriginalSourceNodeID == "" {
			payload.Transition.OriginalSourceNodeID = strings.TrimSpace(policy.TransitionOriginalSourceNodeID)
		}
		if payload.Transition.GenerationID == "" && strings.TrimSpace(policy.TransitionGenerationID) != "" {
			payload.Transition.GenerationID = strings.TrimSpace(policy.TransitionGenerationID)
			payload.Transition.GenerationOwnerEpoch = policy.TransitionGenerationOwnerEpoch
			payload.Transition.GenerationManifest = strings.TrimSpace(policy.TransitionGenerationManifest)
			payload.Transition.GenerationRootCount = policy.TransitionGenerationRootCount
		}
		if err := validateReplicationOwnershipTransitionPredecessor(&policy, payload); err != nil {
			return err
		}

		if payload.Transition.AllowUnsafe && payload.Transition.State == ReplicationTransitionStatePromoting &&
			payload.Transition.GenerationID != "" {
			var target ReplicationPolicyTarget
			if err := tx.Where("policy_id = ? AND node_id = ?", payload.PolicyID, payload.ActiveNodeID).
				First(&target).Error; err != nil {
				return fmt.Errorf("replication_force_target_generation_revalidation_failed: %w", err)
			}
			matches := replicationTargetReadyGenerationMatches(&target, payload)
			if version >= 2 {
				matches = target.PromotingSince == nil &&
					(matches || replicationTargetCommittedGenerationMatches(&target, payload))
			}
			if !matches {
				return fmt.Errorf("replication_force_target_generation_changed")
			}
		}
		if version >= 3 && payload.Transition.AllowUnsafe {
			if err := requirePreviousOwnerFencedTxn(tx, &policy, payload); err != nil {
				return err
			}
		}

		if payload.PreviousLeaseExpiresAtOrBefore != nil || payload.ExpectedPreviousLeaseVersion != nil {
			var previousLease ReplicationLease
			err := tx.Where("policy_id = ?", payload.PolicyID).First(&previousLease).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) && payload.ExpectedPreviousLeaseVersion != nil &&
				*payload.ExpectedPreviousLeaseVersion != 0 {
				return fmt.Errorf("replication_previous_owner_lease_version_changed")
			}
			if err == nil {
				leaseOwner := strings.TrimSpace(previousLease.OwnerNodeID)
				if previousLease.OwnerEpoch > payload.ExpectedOwnerEpoch ||
					(previousLease.OwnerEpoch == payload.ExpectedOwnerEpoch && leaseOwner != payload.ExpectedActiveNodeID) {
					return fmt.Errorf("replication_previous_owner_lease_mismatch")
				}
				if payload.ExpectedPreviousLeaseVersion != nil &&
					previousLease.Version != *payload.ExpectedPreviousLeaseVersion {
					return fmt.Errorf("replication_previous_owner_lease_version_changed")
				}
				if payload.PreviousLeaseExpiresAtOrBefore != nil &&
					previousLease.OwnerEpoch == payload.ExpectedOwnerEpoch &&
					leaseOwner == payload.ExpectedActiveNodeID &&
					previousLease.ExpiresAt.After(*payload.PreviousLeaseExpiresAtOrBefore) {
					return fmt.Errorf("replication_previous_owner_lease_not_expired")
				}
			}
		}

		lease := payload.Lease
		if lease.PolicyID == 0 {
			lease.PolicyID = payload.PolicyID
		}
		if lease.PolicyID != payload.PolicyID ||
			strings.TrimSpace(strings.ToLower(lease.GuestType)) != policy.GuestType ||
			lease.GuestID != policy.GuestID ||
			strings.TrimSpace(lease.OwnerNodeID) != payload.ActiveNodeID ||
			lease.OwnerEpoch != payload.OwnerEpoch {
			return fmt.Errorf("replication_transition_lease_mismatch")
		}

		if err := moveReplicationPolicyGuestIdentityClaimTxn(tx, &policy, payload.ExpectedActiveNodeID, payload.ActiveNodeID); err != nil {
			return err
		}

		updates := map[string]any{
			"active_node_id":    payload.ActiveNodeID,
			"owner_epoch":       payload.OwnerEpoch,
			"schedule_revision": gorm.Expr("schedule_revision + ?", 1),
			"updated_at":        replicatedCommandTime(tx),
		}
		if payload.SourceNodeID != nil {
			updates["source_node_id"] = *payload.SourceNodeID
		}
		if payload.ProtectionState != "" {
			updates["protection_state"] = payload.ProtectionState
		}

		result := tx.Model(&ReplicationPolicy{}).
			Where("id = ? AND active_node_id = ? AND owner_epoch = ?", payload.PolicyID, payload.ExpectedActiveNodeID, payload.ExpectedOwnerEpoch).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("replication_ownership_cas_conflict")
		}

		if payload.ReplaceTargets {
			if err := replaceReplicationPolicyTargetsExact(
				tx,
				payload.PolicyID,
				payload.OwnerEpoch,
				payload.ActiveNodeID,
				payload.Targets,
			); err != nil {
				return err
			}
		}
		if err := upsertReplicationLease(tx, &lease); err != nil {
			return err
		}
		if version >= 2 {
			if err := abandonReplicationRunOperationsBeforeEpochTxn(tx, payload.PolicyID, payload.ExpectedOwnerEpoch); err != nil {
				return err
			}
		}
		if err := persistReplicationPolicyTransition(tx, payload.PolicyID, &payload.Transition); err != nil {
			return err
		}
		if payload.BackupJobRunnerRebindToken != "" {
			switch payload.Transition.State {
			case ReplicationTransitionStatePromoting:
				if err := readyBackupJobRunnerRebind(tx, &BackupJobRunnerRebindReady{
					Token: payload.BackupJobRunnerRebindToken,
				}); err != nil {
					return err
				}
			case ReplicationTransitionStateRollingBack:
				if err := RollbackFailoverBackupJobRunnerRebindTxn(
					tx,
					payload.BackupJobRunnerRebindToken,
					payload.ExpectedActiveNodeID,
					payload.ActiveNodeID,
				); err != nil {
					return err
				}
			default:
				return fmt.Errorf("backup_job_runner_rebind_transition_state_invalid")
			}
		}
		return nil
	})
}

func legacyApplyReplicationTargetReadiness(
	db *gorm.DB,
	update *ReplicationTargetReadinessUpdate,
	committedOp string,
) error {
	if update == nil {
		return fmt.Errorf("replication_target_readiness_required")
	}
	update.NodeID = strings.TrimSpace(update.NodeID)
	update.GenerationID = strings.TrimSpace(update.GenerationID)
	update.ManifestHash = strings.TrimSpace(update.ManifestHash)
	update.LastError = strings.TrimSpace(update.LastError)
	update.TransitionRunID = strings.TrimSpace(update.TransitionRunID)
	if update.PolicyID == 0 {
		return fmt.Errorf("replication_policy_id_required")
	}
	if update.NodeID == "" {
		return fmt.Errorf("replication_target_node_required")
	}
	if update.ExpectedOwnerEpoch == 0 {
		return fmt.Errorf("replication_target_owner_epoch_required")
	}
	if update.EvaluatedAt.IsZero() {
		return fmt.Errorf("replication_target_readiness_evaluated_at_required")
	}
	update.EvaluatedAt = NormalizeCommandTime(update.EvaluatedAt)
	if update.LastVerifiedAt != nil {
		normalized := NormalizeCommandTime(*update.LastVerifiedAt)
		update.LastVerifiedAt = &normalized
	}
	if update.ReadyUntil != nil {
		normalized := NormalizeCommandTime(*update.ReadyUntil)
		update.ReadyUntil = &normalized
	}
	if update.RequiredDatasetCount < 0 || update.CompletedDatasetCount < 0 ||
		update.CompletedDatasetCount > update.RequiredDatasetCount {
		return fmt.Errorf("invalid_replication_target_dataset_counts")
	}
	if update.Ready {
		target := ReplicationPolicyTarget{
			Ready:                 true,
			GenerationID:          update.GenerationID,
			OwnerEpoch:            update.ExpectedOwnerEpoch,
			ManifestHash:          update.ManifestHash,
			RequiredDatasetCount:  update.RequiredDatasetCount,
			CompletedDatasetCount: update.CompletedDatasetCount,
			LastVerifiedAt:        update.LastVerifiedAt,
			ReadyUntil:            update.ReadyUntil,
		}
		if err := validateReadyReplicationTarget(&target, update.ExpectedOwnerEpoch); err != nil {
			return err
		}
		if !update.ReadyUntil.After(*update.LastVerifiedAt) {
			return fmt.Errorf("replication_target_invalid_freshness_window")
		}
	}
	committedUpdates, err := replicationTargetCommittedUpdates(update, committedOp)
	if err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, update.PolicyID).Error; err != nil {
			return err
		}
		if !policy.Enabled {
			return fmt.Errorf("replication_policy_unprotected")
		}
		if policy.OwnerEpoch != update.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_target_readiness_cas_conflict")
		}
		if policy.ProtectionState == ReplicationProtectionStateDeleting {
			return fmt.Errorf("replication_policy_deleting")
		}
		inTransition := replicationTransitionInProgress(policy.TransitionState)
		if inTransition {
			if update.TransitionRunID == "" ||
				strings.TrimSpace(policy.TransitionRunID) != update.TransitionRunID ||
				strings.TrimSpace(policy.TransitionTargetNodeID) != update.NodeID {
				return fmt.Errorf("replication_policy_transition_in_progress")
			}
		} else if update.TransitionRunID != "" {
			return fmt.Errorf("replication_transition_run_mismatch")
		}
		var existingTarget ReplicationPolicyTarget
		if err := tx.Where("policy_id = ? AND node_id = ?", update.PolicyID, update.NodeID).
			First(&existingTarget).Error; err != nil {
			return err
		}
		if existingTarget.OwnerEpoch > update.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_target_readiness_stale")
		}
		if existingTarget.OwnerEpoch == update.ExpectedOwnerEpoch {
			existingEvaluation := existingTarget.UpdatedAt.UTC()
			incomingEvaluation := update.EvaluatedAt
			if incomingEvaluation.Before(existingEvaluation) ||
				(incomingEvaluation.Equal(existingEvaluation) &&
					!replicationReadinessAssessmentEqual(&existingTarget, update)) {
				return fmt.Errorf("replication_target_readiness_stale")
			}
		}

		targetUpdates := map[string]any{
			"ready":                   update.Ready,
			"generation_id":           update.GenerationID,
			"owner_epoch":             update.ExpectedOwnerEpoch,
			"manifest_hash":           update.ManifestHash,
			"required_dataset_count":  update.RequiredDatasetCount,
			"completed_dataset_count": update.CompletedDatasetCount,
			"last_verified_at":        update.LastVerifiedAt,
			"ready_until":             update.ReadyUntil,
			"last_error":              update.LastError,
			"updated_at":              NormalizeCommandTime(update.EvaluatedAt),
		}
		for column, value := range committedUpdates {
			targetUpdates[column] = value
		}
		result := tx.Model(&ReplicationPolicyTarget{}).
			Where("policy_id = ? AND node_id = ?", update.PolicyID, update.NodeID).
			Updates(targetUpdates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if inTransition {
			return nil
		}

		var targets []ReplicationPolicyTarget
		if err := tx.Where("policy_id = ?", update.PolicyID).Find(&targets).Error; err != nil {
			return err
		}
		protectionState := replicationProtectionStateFromTargets(
			targets,
			update.ExpectedOwnerEpoch,
			update.EvaluatedAt,
		)
		result = tx.Model(&ReplicationPolicy{}).
			Where("id = ? AND owner_epoch = ?", update.PolicyID, update.ExpectedOwnerEpoch).
			Updates(map[string]any{
				"protection_state": protectionState,
				"updated_at":       NormalizeCommandTime(update.EvaluatedAt),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("replication_target_readiness_cas_conflict")
		}
		return nil
	})
}
