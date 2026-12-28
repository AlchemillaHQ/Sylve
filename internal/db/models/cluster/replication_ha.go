// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ReplicationHAProtocol = 8

const (
	ReplicationHAStateArmed     = "armed"
	ReplicationHAStateArming    = "arming"
	ReplicationHAStateDisarmed  = "disarmed"
	ReplicationHAModeFreeze     = "freeze"
	ReplicationHAModeIgnore     = "ignore"
	HAShutdownPolicyConditional = "conditional"
	HAShutdownPolicyFreeze      = "freeze"
	HAShutdownPolicyHandoff     = "handoff"
	replicationHATextMaxBytes   = 512
	replicationHAStateID        = 1
)

var (
	ErrReplicationHADisarmed        = errors.New("replication_ha_disarmed")
	ErrReplicationPreviousFrozen    = errors.New("replication_previous_owner_frozen")
	errInvalidReplicationNodeFreeze = errors.New("invalid_replication_node_freeze")
)

type ReplicationNodeFreeze struct {
	NodeID                string    `gorm:"primaryKey" json:"nodeId"`
	Reason                string    `json:"reason"`
	BootID                string    `json:"bootId"`
	RunningPolicies       string    `json:"runningPolicies"`
	GuestsVerifiedStopped bool      `gorm:"not null;default:false" json:"guestsVerifiedStopped"`
	RequestedAt           time.Time `json:"requestedAt"`
	UpdatedAt             time.Time `json:"updatedAt"`
}

type ReplicationNodeUnfreeze struct {
	NodeID string `json:"nodeId"`
}

type ReplicationHAState struct {
	ID          uint      `gorm:"primaryKey;autoIncrement:false" json:"id"`
	State       string    `gorm:"not null;default:armed" json:"state"`
	Mode        string    `gorm:"not null;default:''" json:"mode"`
	RequestedBy string    `json:"requestedBy"`
	Reason      string    `json:"reason"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type ReplicationHAChange struct {
	Mode        string `json:"mode,omitempty"`
	RequestedBy string `json:"requestedBy,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type ReplicationClaim struct {
	PolicyID    uint      `gorm:"primaryKey;autoIncrement:false" json:"policyId"`
	OwnerEpoch  uint64    `gorm:"primaryKey;autoIncrement:false" json:"ownerEpoch"`
	GuestType   string    `gorm:"not null" json:"guestType"`
	GuestID     uint      `gorm:"not null" json:"guestId"`
	ClaimedBy   string    `gorm:"not null" json:"claimedBy"`
	ClaimedFrom string    `gorm:"not null;default:''" json:"claimedFrom"`
	ClaimedAt   time.Time `json:"claimedAt"`
}

type ReplicationGuestOperationAbandon struct {
	GuestType string `json:"guestType"`
	GuestID   uint   `json:"guestId"`
	Token     string `json:"token"`
	Reason    string `json:"reason"`
}

type ClusterHAShutdownPolicy struct {
	Policy string `json:"policy"`
}

func RegisterReplicationHAHandlers(f *FSMDispatcher) {
	OnSince(f, ReplicationHAProtocol, "replication_node", "freeze", freezeReplicationNodeTxn)
	OnSince(f, ReplicationHAProtocol, "replication_node", "unfreeze", unfreezeReplicationNodeTxn)
	OnSince(f, ReplicationHAProtocol, "replication_ha", "disarm", disarmReplicationHATxn)
	OnSince(f, ReplicationHAProtocol, "replication_ha", "arming", armingReplicationHATxn)
	OnSince(f, ReplicationHAProtocol, "replication_ha", "arm", armReplicationHATxn)
	OnSince(f, ReplicationHAProtocol, "replication_policy_transition", "begin_v2", beginReplicationPolicyTransitionV2)
	OnSince(f, ReplicationHAProtocol, "replication_ownership_transition", "commit_v4", applyReplicationOwnershipTransitionV4)
	OnSince(f, ReplicationHAProtocol, "replication_guest_operation", "abandon", abandonReplicationGuestOperationTxn)
	OnSince(f, ReplicationHAProtocol, "cluster_option", "set_ha_shutdown_policy", setHAShutdownPolicyTxn)
}

func ValidHAShutdownPolicy(policy string) bool {
	return policy == HAShutdownPolicyConditional || policy == HAShutdownPolicyFreeze || policy == HAShutdownPolicyHandoff
}

func FormatReplicationPolicyIDs(ids []uint) string {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	parts := make([]string, 0, len(sorted))
	for _, id := range sorted {
		if id != 0 {
			parts = append(parts, strconv.FormatUint(uint64(id), 10))
		}
	}
	return strings.Join(parts, ",")
}

func ParseReplicationPolicyIDs(value string) []uint {
	ids := make([]uint, 0)
	for _, part := range strings.Split(value, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 64)
		if err == nil && id != 0 {
			ids = append(ids, uint(id))
		}
	}
	return ids
}

func freezeReplicationNodeTxn(db *gorm.DB, entry *ReplicationNodeFreeze) error {
	nodeID, err := normalizeGuestIdentityNodeID(entry.NodeID)
	if err != nil {
		return err
	}
	for _, text := range []string{entry.Reason, entry.BootID} {
		if len(text) > replicationHATextMaxBytes {
			return fmt.Errorf("%w: field too long", errInvalidReplicationNodeFreeze)
		}
	}
	running := FormatReplicationPolicyIDs(ParseReplicationPolicyIDs(entry.RunningPolicies))
	var unsafe int64
	if err := db.Model(&ReplicationPolicy{}).
		Where("transition_allow_unsafe = ? AND transition_source_node_id = ? AND transition_state IN ?", true, nodeID,
			[]string{ReplicationTransitionStateDemoting, ReplicationTransitionStateCatchup,
				ReplicationTransitionStatePromoting, ReplicationTransitionStateRollingBack}).
		Count(&unsafe).Error; err != nil {
		return err
	}
	if unsafe != 0 {
		return fmt.Errorf("replication_freeze_unsafe_transition_in_progress")
	}
	now := replicatedCommandTime(db)
	row := ReplicationNodeFreeze{
		NodeID:                nodeID,
		Reason:                strings.TrimSpace(entry.Reason),
		BootID:                strings.TrimSpace(entry.BootID),
		RunningPolicies:       running,
		GuestsVerifiedStopped: entry.GuestsVerifiedStopped,
		RequestedAt:           now,
		UpdatedAt:             now,
	}
	var existing ReplicationNodeFreeze
	found := db.Where("node_id = ?", nodeID).Limit(1).Find(&existing)
	if found.Error != nil {
		return found.Error
	}
	if found.RowsAffected != 0 {
		row.RequestedAt = existing.RequestedAt
	}
	return db.Save(&row).Error
}

func unfreezeReplicationNodeTxn(db *gorm.DB, entry *ReplicationNodeUnfreeze) error {
	nodeID, err := normalizeGuestIdentityNodeID(entry.NodeID)
	if err != nil {
		return err
	}
	return db.Where("node_id = ?", nodeID).Delete(&ReplicationNodeFreeze{}).Error
}

func ReplicationNodeFreezes(db *gorm.DB) (map[string]ReplicationNodeFreeze, error) {
	entries := map[string]ReplicationNodeFreeze{}
	if db == nil || !db.Migrator().HasTable(&ReplicationNodeFreeze{}) {
		return entries, nil
	}
	var rows []ReplicationNodeFreeze
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		entries[strings.TrimSpace(row.NodeID)] = row
	}
	return entries, nil
}

func ReplicationNodeFreezeFor(db *gorm.DB, nodeID string) (*ReplicationNodeFreeze, error) {
	nodeID = strings.TrimSpace(nodeID)
	if db == nil || nodeID == "" || !db.Migrator().HasTable(&ReplicationNodeFreeze{}) {
		return nil, nil
	}
	var row ReplicationNodeFreeze
	result := db.Where("node_id = ?", nodeID).Limit(1).Find(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}

func CurrentReplicationHAState(db *gorm.DB) (ReplicationHAState, error) {
	state := ReplicationHAState{ID: replicationHAStateID, State: ReplicationHAStateArmed}
	if db == nil || !db.Migrator().HasTable(&ReplicationHAState{}) {
		return state, nil
	}
	var row ReplicationHAState
	result := db.Where("id = ?", replicationHAStateID).Limit(1).Find(&row)
	if result.Error != nil {
		return state, result.Error
	}
	if result.RowsAffected == 0 || strings.TrimSpace(row.State) == "" {
		return state, nil
	}
	return row, nil
}

func requireReplicationHAArmedTxn(tx *gorm.DB) error {
	state, err := CurrentReplicationHAState(tx)
	if err != nil {
		return err
	}
	if state.State != ReplicationHAStateArmed {
		return ErrReplicationHADisarmed
	}
	return nil
}

func saveReplicationHAState(db *gorm.DB, state, mode string, change *ReplicationHAChange) error {
	if len(change.RequestedBy) > replicationHATextMaxBytes || len(change.Reason) > replicationHATextMaxBytes {
		return fmt.Errorf("invalid_replication_ha_change: field too long")
	}
	return db.Save(&ReplicationHAState{
		ID:          replicationHAStateID,
		State:       state,
		Mode:        mode,
		RequestedBy: strings.TrimSpace(change.RequestedBy),
		Reason:      strings.TrimSpace(change.Reason),
		UpdatedAt:   replicatedCommandTime(db),
	}).Error
}

func disarmReplicationHATxn(db *gorm.DB, change *ReplicationHAChange) error {
	mode := strings.TrimSpace(change.Mode)
	if mode == "" {
		mode = ReplicationHAModeFreeze
	}
	if mode != ReplicationHAModeFreeze && mode != ReplicationHAModeIgnore {
		return fmt.Errorf("invalid_replication_ha_mode")
	}
	var inProgress int64
	if err := db.Model(&ReplicationPolicy{}).
		Where("transition_state IN ?", []string{ReplicationTransitionStateDemoting, ReplicationTransitionStateCatchup,
			ReplicationTransitionStatePromoting, ReplicationTransitionStateRollingBack}).
		Count(&inProgress).Error; err != nil {
		return err
	}
	if inProgress != 0 {
		return fmt.Errorf("replication_ha_disarm_transition_in_progress")
	}
	return saveReplicationHAState(db, ReplicationHAStateDisarmed, mode, change)
}

func armingReplicationHATxn(db *gorm.DB, change *ReplicationHAChange) error {
	state, err := CurrentReplicationHAState(db)
	if err != nil {
		return err
	}
	if state.State == ReplicationHAStateArmed {
		return nil
	}
	return saveReplicationHAState(db, ReplicationHAStateArming, state.Mode, change)
}

func armReplicationHATxn(db *gorm.DB, change *ReplicationHAChange) error {
	state, err := CurrentReplicationHAState(db)
	if err != nil {
		return err
	}
	if state.State == ReplicationHAStateArmed {
		return nil
	}
	if state.State != ReplicationHAStateArming {
		return fmt.Errorf("replication_ha_arm_requires_arming")
	}
	return saveReplicationHAState(db, ReplicationHAStateArmed, "", change)
}

func beginReplicationPolicyTransitionV2(db *gorm.DB, begin *ReplicationPolicyTransitionBegin) error {
	if begin == nil || begin.PolicyID == 0 {
		return fmt.Errorf("replication_policy_id_required")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := requireReplicationHAArmedTxn(tx); err != nil {
			return err
		}
		if begin.Transition.AllowUnsafe && !begin.Claim {
			var policy ReplicationPolicy
			if err := tx.First(&policy, begin.PolicyID).Error; err != nil {
				return err
			}
			freeze, err := ReplicationNodeFreezeFor(tx, replicationPolicyOwnerNodeID(&policy))
			if err != nil {
				return err
			}
			if freeze != nil {
				return ErrReplicationPreviousFrozen
			}
		}
		if err := beginReplicationPolicyTransition(tx, begin); err != nil {
			return err
		}
		runID := strings.TrimSpace(begin.Transition.RunID)
		if !begin.OwnerOffConfirmed || !begin.Transition.AllowUnsafe || runID == "" {
			return nil
		}
		return tx.Model(&ReplicationPolicy{}).Where("id = ? AND transition_run_id = ?", begin.PolicyID, runID).
			Update("transition_owner_off_run_id", runID).Error
	})
}

func replicationPolicyOwnerNodeID(policy *ReplicationPolicy) string {
	if owner := strings.TrimSpace(policy.ActiveNodeID); owner != "" {
		return owner
	}
	return strings.TrimSpace(policy.SourceNodeID)
}

func applyReplicationOwnershipTransitionV4(db *gorm.DB, payload *ReplicationOwnershipTransitionPayload) error {
	return applyReplicationOwnershipTransitionVersion(db, payload, 4)
}

func requireReplicationHACommitTxn(
	tx *gorm.DB,
	policy *ReplicationPolicy,
	payload *ReplicationOwnershipTransitionPayload,
) (verifiedStopped bool, err error) {
	if err := requireReplicationHAArmedTxn(tx); err != nil {
		return false, err
	}
	if !payload.Transition.AllowUnsafe {
		return false, nil
	}
	freeze, err := ReplicationNodeFreezeFor(tx, payload.ExpectedActiveNodeID)
	if err != nil {
		return false, err
	}
	if freeze == nil {
		return false, nil
	}
	if !payload.Claim {
		return false, ErrReplicationPreviousFrozen
	}
	return freeze.GuestsVerifiedStopped, nil
}

func recordReplicationClaimTxn(tx *gorm.DB, policy *ReplicationPolicy, payload *ReplicationOwnershipTransitionPayload) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ReplicationClaim{
		PolicyID:    policy.ID,
		OwnerEpoch:  payload.OwnerEpoch,
		GuestType:   policy.GuestType,
		GuestID:     policy.GuestID,
		ClaimedBy:   payload.ActiveNodeID,
		ClaimedFrom: payload.ExpectedActiveNodeID,
		ClaimedAt:   replicatedCommandTime(tx),
	}).Error
}

func ReplicationClaimsForGuest(db *gorm.DB, guestType string, guestID uint) ([]ReplicationClaim, error) {
	if db == nil || !db.Migrator().HasTable(&ReplicationClaim{}) {
		return nil, nil
	}
	var rows []ReplicationClaim
	err := db.Where("guest_type = ? AND guest_id = ?", strings.TrimSpace(guestType), guestID).
		Order("owner_epoch DESC").Find(&rows).Error
	return rows, err
}

func abandonReplicationGuestOperationTxn(db *gorm.DB, abandon *ReplicationGuestOperationAbandon) error {
	guestType, err := normalizeReplicationGuestOperationIdentity(abandon.GuestType, abandon.GuestID)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(abandon.Token)
	if token == "" {
		return fmt.Errorf("replication_guest_operation_token_required")
	}
	var operation ReplicationGuestOperation
	if err := db.Where("guest_type = ? AND guest_id = ?", guestType, abandon.GuestID).First(&operation).Error; err != nil {
		return err
	}
	if strings.TrimSpace(operation.Token) != token {
		return fmt.Errorf("replication_guest_operation_token_mismatch")
	}
	if operation.Operation == ReplicationGuestOperationMigration && operation.State == ReplicationGuestOperationCutover {
		return fmt.Errorf("replication_guest_operation_cutover_cannot_be_abandoned")
	}
	released, err := replicationGuestOperationHolderReleasedTxn(db, &operation)
	if err != nil {
		return err
	}
	if !released {
		return fmt.Errorf("replication_guest_operation_holder_still_active")
	}
	if err := AbortBackupJobRunnerRebindTxn(db, token); err != nil {
		return err
	}
	return db.Where("guest_type = ? AND guest_id = ? AND token = ?", guestType, abandon.GuestID, token).
		Delete(&ReplicationGuestOperation{}).Error
}

func replicationGuestOperationHolderReleasedTxn(tx *gorm.DB, operation *ReplicationGuestOperation) (bool, error) {
	holder := strings.TrimSpace(operation.OwnerNodeID)
	if holder == "" {
		return true, nil
	}
	freeze, err := ReplicationNodeFreezeFor(tx, holder)
	if err != nil || freeze != nil {
		return freeze != nil, err
	}
	var policy ReplicationPolicy
	found := tx.Where("guest_type = ? AND guest_id = ?", operation.GuestType, operation.GuestID).Limit(1).Find(&policy)
	if found.Error != nil {
		return false, found.Error
	}
	if found.RowsAffected == 0 || replicationPolicyOwnerNodeID(&policy) != holder {
		return true, nil
	}
	var fence NodeFence
	fenced := tx.Where("node_id = ?", holder).Limit(1).Find(&fence)
	if fenced.Error != nil {
		return false, fenced.Error
	}
	return fenced.RowsAffected != 0 && fence.State == NodeFenceStateArmed, nil
}

func setHAShutdownPolicyTxn(tx *gorm.DB, policy *ClusterHAShutdownPolicy) error {
	value := strings.TrimSpace(policy.Policy)
	if !ValidHAShutdownPolicy(value) {
		return fmt.Errorf("invalid_ha_shutdown_policy")
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"ha_shutdown_policy", "updated_at"}),
	}).Create(&ClusterOption{ID: 1, HAShutdownPolicy: value}).Error
}

func HAShutdownPolicy(db *gorm.DB) string {
	var option ClusterOption
	if db == nil || db.Select("ha_shutdown_policy").Where("id = ?", 1).Limit(1).Find(&option).Error != nil ||
		!ValidHAShutdownPolicy(option.HAShutdownPolicy) {
		return HAShutdownPolicyConditional
	}
	return option.HAShutdownPolicy
}
