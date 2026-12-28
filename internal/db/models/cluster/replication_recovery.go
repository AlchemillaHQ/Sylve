// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

const ReplicationRecoveryProtocol = 9

const replicationTransitionAbortErrorMaxBytes = 1024

type ReplicationPolicyTransitionAbort struct {
	PolicyID           uint   `json:"policyId"`
	RunID              string `json:"runId"`
	ExpectedOwnerEpoch uint64 `json:"expectedOwnerEpoch"`
	Error              string `json:"error,omitempty"`
}

func RegisterReplicationRecoveryHandlers(f *FSMDispatcher) {
	OnSince(f, ReplicationRecoveryProtocol, "replication_policy_transition", "abort", abortReplicationPolicyTransitionTxn)
	OnSince(f, ReplicationRecoveryProtocol, "replication_policy", "force_delete", forceDeleteReplicationPolicyTxn)
	OnSince(f, ReplicationRecoveryProtocol, "replication_protection_state", "cancel_delete", cancelDeleteReplicationPolicyTxn)
	OnSince(f, ReplicationRecoveryProtocol, "replication_policy_target", "remove", removeReplicationPolicyTargetTxn)
	OnSince(f, ReplicationRecoveryProtocol, "replication_policy_schedule", "abandon", abandonReplicationRunOperationTxn)
}

func abortReplicationPolicyTransitionTxn(db *gorm.DB, abort *ReplicationPolicyTransitionAbort) error {
	runID := strings.TrimSpace(abort.RunID)
	if abort.PolicyID == 0 || runID == "" || abort.ExpectedOwnerEpoch == 0 {
		return fmt.Errorf("invalid_replication_transition_abort")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, abort.PolicyID).Error; err != nil {
			return err
		}
		if strings.TrimSpace(policy.TransitionRunID) != runID {
			return fmt.Errorf("replication_transition_run_mismatch")
		}
		state := strings.ToLower(strings.TrimSpace(policy.TransitionState))
		if state == ReplicationTransitionStateRollingBack {
			return nil
		}
		if state != ReplicationTransitionStateDemoting && state != ReplicationTransitionStateCatchup {
			return fmt.Errorf("replication_transition_invalid_predecessor_state")
		}
		owner := replicationPolicyOwnerNodeID(&policy)
		if policy.OwnerEpoch != abort.ExpectedOwnerEpoch || owner == "" ||
			owner != strings.TrimSpace(policy.TransitionSourceNodeID) || policy.TransitionDemotedAt == nil {
			return fmt.Errorf("replication_transition_predecessor_mismatch")
		}
		message := strings.TrimSpace(abort.Error)
		if len(message) > replicationTransitionAbortErrorMaxBytes {
			message = message[:replicationTransitionAbortErrorMaxBytes]
		}
		return tx.Model(&ReplicationPolicy{}).
			Where("id = ? AND transition_run_id = ?", policy.ID, runID).
			Updates(map[string]any{
				"transition_state": ReplicationTransitionStateRollingBack,
				"transition_error": message,
			}).Error
	})
}

func ReplicationTransitionAbortedBeforePromotion(policy *ReplicationPolicy) bool {
	if policy == nil || !strings.EqualFold(strings.TrimSpace(policy.TransitionState), ReplicationTransitionStateRollingBack) {
		return false
	}
	owner := replicationPolicyOwnerNodeID(policy)
	return owner != "" && owner == strings.TrimSpace(policy.TransitionSourceNodeID)
}

type ReplicationPolicyTombstone struct {
	PolicyID    uint      `gorm:"primaryKey;autoIncrement:false" json:"policyId"`
	GuestType   string    `gorm:"not null" json:"guestType"`
	GuestID     uint      `gorm:"not null;index" json:"guestId"`
	OwnerNodeID string    `gorm:"not null;default:''" json:"ownerNodeId"`
	OwnerEpoch  uint64    `gorm:"not null;default:0" json:"ownerEpoch"`
	RequestedBy string    `gorm:"not null;default:''" json:"requestedBy"`
	Reason      string    `gorm:"not null;default:''" json:"reason"`
	ForcedAt    time.Time `json:"forcedAt"`
}

type ReplicationPolicyForceDelete struct {
	PolicyID           uint   `json:"policyId"`
	ExpectedOwnerEpoch uint64 `json:"expectedOwnerEpoch"`
	RequestedBy        string `json:"requestedBy,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

type ReplicationPolicyCancelDelete struct {
	PolicyID           uint   `json:"policyId"`
	ExpectedOwnerEpoch uint64 `json:"expectedOwnerEpoch"`
}

type ReplicationPolicyTargetRemoval struct {
	PolicyID uint   `json:"policyId"`
	NodeID   string `json:"nodeId"`
}

func trimmedReplicationText(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > replicationTransitionAbortErrorMaxBytes {
		value = value[:replicationTransitionAbortErrorMaxBytes]
	}
	return value
}

func forceDeleteReplicationPolicyTxn(db *gorm.DB, payload *ReplicationPolicyForceDelete) error {
	if payload.PolicyID == 0 || payload.ExpectedOwnerEpoch == 0 {
		return fmt.Errorf("invalid_replication_force_delete")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, payload.PolicyID).Error; err != nil {
			return err
		}
		if policy.OwnerEpoch != payload.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_policy_owner_epoch_mismatch")
		}
		if err := abandonReplicationRunOperationsBeforeEpochTxn(tx, policy.ID, policy.OwnerEpoch); err != nil {
			return err
		}
		var operations []ReplicationGuestOperation
		if err := tx.Where("guest_type = ? AND guest_id = ?", policy.GuestType, policy.GuestID).Find(&operations).Error; err != nil {
			return err
		}
		for _, operation := range operations {
			if err := AbortBackupJobRunnerRebindTxn(tx, operation.Token); err != nil {
				return err
			}
		}
		if err := tx.Where("guest_type = ? AND guest_id = ?", policy.GuestType, policy.GuestID).
			Delete(&ReplicationGuestOperation{}).Error; err != nil {
			return err
		}
		var rebinds []BackupJobRunnerRebind
		if err := tx.Where("guest_type = ? AND guest_id = ? AND state = ?",
			strings.ToLower(strings.TrimSpace(policy.GuestType)), policy.GuestID, BackupJobRunnerRebindStatePlanned).
			Find(&rebinds).Error; err != nil {
			return err
		}
		for _, rebind := range rebinds {
			if err := AbortBackupJobRunnerRebindTxn(tx, rebind.Token); err != nil {
				return err
			}
		}
		for _, model := range []any{&ReplicationPolicyTarget{}, &ReplicationLease{}, &ReplicationTransitionEvent{}} {
			if err := tx.Where("policy_id = ?", policy.ID).Delete(model).Error; err != nil {
				return err
			}
		}
		if err := tx.Delete(&ReplicationPolicy{}, policy.ID).Error; err != nil {
			return err
		}
		return tx.Save(&ReplicationPolicyTombstone{
			PolicyID:    policy.ID,
			GuestType:   policy.GuestType,
			GuestID:     policy.GuestID,
			OwnerNodeID: replicationPolicyOwnerNodeID(&policy),
			OwnerEpoch:  policy.OwnerEpoch,
			RequestedBy: trimmedReplicationText(payload.RequestedBy),
			Reason:      trimmedReplicationText(payload.Reason),
			ForcedAt:    replicatedCommandTime(tx),
		}).Error
	})
}

func cancelDeleteReplicationPolicyTxn(db *gorm.DB, payload *ReplicationPolicyCancelDelete) error {
	if payload.PolicyID == 0 || payload.ExpectedOwnerEpoch == 0 {
		return fmt.Errorf("invalid_replication_cancel_delete")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, payload.PolicyID).Error; err != nil {
			return err
		}
		if policy.OwnerEpoch != payload.ExpectedOwnerEpoch {
			return fmt.Errorf("replication_policy_owner_epoch_mismatch")
		}
		if policy.ProtectionState != ReplicationProtectionStateDeleting {
			return fmt.Errorf("replication_policy_not_deleting")
		}
		if replicationTransitionInProgress(policy.TransitionState) {
			return fmt.Errorf("replication_policy_transition_in_progress")
		}
		var targets []ReplicationPolicyTarget
		if err := tx.Where("policy_id = ?", policy.ID).Find(&targets).Error; err != nil {
			return err
		}
		for i := range targets {
			clearReplicationTargetReadiness(&targets[i])
			if err := tx.Save(&targets[i]).Error; err != nil {
				return err
			}
		}
		return tx.Model(&ReplicationPolicy{}).Where("id = ?", policy.ID).
			Update("protection_state", ReplicationProtectionStateInitializing).Error
	})
}

func removeReplicationPolicyTargetTxn(db *gorm.DB, payload *ReplicationPolicyTargetRemoval) error {
	nodeID := strings.TrimSpace(payload.NodeID)
	if payload.PolicyID == 0 || nodeID == "" {
		return fmt.Errorf("invalid_replication_target_removal")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var policy ReplicationPolicy
		if err := tx.First(&policy, payload.PolicyID).Error; err != nil {
			return err
		}
		for _, role := range []string{
			replicationPolicyOwnerNodeID(&policy), policy.SourceNodeID, policy.TransitionSourceNodeID,
			policy.TransitionTargetNodeID, policy.TransitionOriginalSourceNodeID,
		} {
			if strings.TrimSpace(role) == nodeID {
				return fmt.Errorf("replication_target_removal_node_has_other_role")
			}
		}
		if replicationTransitionInProgress(policy.TransitionState) {
			return fmt.Errorf("replication_policy_transition_in_progress")
		}
		var targets []ReplicationPolicyTarget
		if err := tx.Where("policy_id = ?", policy.ID).Find(&targets).Error; err != nil {
			return err
		}
		found := false
		for _, target := range targets {
			if strings.TrimSpace(target.NodeID) == nodeID {
				found = true
			}
		}
		if !found {
			return nil
		}
		if err := tx.Where("policy_id = ? AND node_id = ?", policy.ID, nodeID).Delete(&ReplicationPolicyTarget{}).Error; err != nil {
			return err
		}
		if len(targets) > 1 || policy.ProtectionState == ReplicationProtectionStateDeleting {
			return nil
		}
		return tx.Model(&ReplicationPolicy{}).Where("id = ?", policy.ID).
			Update("protection_state", ReplicationProtectionStateInitializing).Error
	})
}

func ReplicationPolicyTombstones(db *gorm.DB) ([]ReplicationPolicyTombstone, error) {
	if db == nil || !db.Migrator().HasTable(&ReplicationPolicyTombstone{}) {
		return nil, nil
	}
	var rows []ReplicationPolicyTombstone
	err := db.Order("policy_id ASC").Find(&rows).Error
	return rows, err
}

type ReplicationRunOperationAbandon struct {
	PolicyID   uint   `json:"policyId"`
	Token      string `json:"token"`
	OwnerEpoch uint64 `json:"ownerEpoch"`
}

func abandonReplicationRunOperationTxn(db *gorm.DB, abandon *ReplicationRunOperationAbandon) error {
	token := strings.TrimSpace(abandon.Token)
	if abandon.PolicyID == 0 || token == "" {
		return fmt.Errorf("invalid_replication_run_abandon")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var operation ReplicationRunOperation
		found := tx.Where("policy_id = ? AND token = ?", abandon.PolicyID, token).Limit(1).Find(&operation)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected == 0 {
			return nil
		}
		if operation.OwnerEpoch != abandon.OwnerEpoch {
			return fmt.Errorf("replication_run_operation_epoch_mismatch")
		}
		released, err := replicationRunOperationHolderReleasedTxn(tx, &operation)
		if err != nil {
			return err
		}
		if !released {
			return fmt.Errorf("replication_run_operation_holder_still_active")
		}
		var existing ScheduledRunReceipt
		receipt := tx.Where("token = ?", operation.Token).Limit(1).Find(&existing)
		if receipt.Error != nil {
			return receipt.Error
		}
		if receipt.RowsAffected == 0 {
			if err := tx.Create(&ScheduledRunReceipt{
				Token: operation.Token, Kind: ScheduledRunKindReplication, ObjectID: operation.PolicyID,
				HolderNodeID: operation.HolderNodeID, Scheduled: operation.Scheduled,
				OccurrenceAt: operation.OccurrenceAt, ScheduleRevision: operation.ScheduleRevision,
				OwnerEpoch: operation.OwnerEpoch, Status: "interrupted",
				Error: "replication_run_abandoned_holder_released", Applied: false,
				CompletedAt: replicatedCommandTime(tx),
			}).Error; err != nil {
				return err
			}
		}
		return tx.Where("policy_id = ? AND token = ?", operation.PolicyID, operation.Token).
			Delete(&ReplicationRunOperation{}).Error
	})
}

func replicationRunOperationHolderReleasedTxn(tx *gorm.DB, operation *ReplicationRunOperation) (bool, error) {
	holder := strings.TrimSpace(operation.HolderNodeID)
	if holder == "" {
		return true, nil
	}
	var policy ReplicationPolicy
	found := tx.Where("id = ?", operation.PolicyID).Limit(1).Find(&policy)
	if found.Error != nil {
		return false, found.Error
	}
	if found.RowsAffected == 0 || replicationPolicyOwnerNodeID(&policy) != holder || policy.OwnerEpoch != operation.OwnerEpoch {
		return true, nil
	}
	freeze, err := ReplicationNodeFreezeFor(tx, holder)
	if err != nil || freeze != nil {
		return freeze != nil, err
	}
	var fence NodeFence
	fenced := tx.Where("node_id = ?", holder).Limit(1).Find(&fence)
	if fenced.Error != nil {
		return false, fenced.Error
	}
	return fenced.RowsAffected != 0 && fence.State == NodeFenceStateArmed, nil
}

func ReplicationPolicyTombstoneFor(db *gorm.DB, policyID uint) (*ReplicationPolicyTombstone, error) {
	if db == nil || policyID == 0 || !db.Migrator().HasTable(&ReplicationPolicyTombstone{}) {
		return nil, nil
	}
	var row ReplicationPolicyTombstone
	found := db.Where("policy_id = ?", policyID).Limit(1).Find(&row)
	if found.Error != nil || found.RowsAffected == 0 {
		return nil, found.Error
	}
	return &row, nil
}
