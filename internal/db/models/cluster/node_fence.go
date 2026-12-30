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
	"strings"
	"time"

	"gorm.io/gorm"
)

const NodeFenceProtocol = 7

const (
	NodeFenceStateArmed       = "armed"
	NodeFenceStateStandby     = "standby"
	NodeFenceStateDisarming   = "disarming"
	NodeFenceStateDisarmed    = "disarmed"
	NodeFenceStateUnavailable = "unavailable"

	NodeFenceModeSoftware = "software"
	NodeFenceModeHardware = "hardware"
	NodeFenceModeNone     = "none"

	nodeFenceTextMaxBytes = 256
	nodeFenceMaxEffective = int64(10 * time.Minute / time.Millisecond)
)

var (
	errInvalidNodeFence = errors.New("invalid_node_fence")
	ErrStaleNodeFence   = errors.New("node_fence_generation_stale")
)

type NodeFence struct {
	NodeID      string    `gorm:"primaryKey" json:"nodeId"`
	Mode        string    `gorm:"not null;default:none" json:"mode"`
	Drivers     string    `json:"drivers"`
	EffectiveMs int64     `gorm:"not null;default:0" json:"effectiveMs"`
	State       string    `gorm:"not null;default:unavailable" json:"state"`
	Reason      string    `json:"reason"`
	Kernel      string    `json:"kernel"`
	Generation  uint64    `gorm:"not null;default:0" json:"generation"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func validNodeFenceState(state string) bool {
	switch state {
	case NodeFenceStateArmed, NodeFenceStateStandby, NodeFenceStateDisarming,
		NodeFenceStateDisarmed, NodeFenceStateUnavailable:
		return true
	}
	return false
}

func validNodeFenceMode(mode string) bool {
	return mode == NodeFenceModeSoftware || mode == NodeFenceModeHardware || mode == NodeFenceModeNone
}

func (f NodeFence) Available() bool {
	return f.Mode != NodeFenceModeNone && f.State != NodeFenceStateUnavailable && f.EffectiveMs > 0
}

func (f NodeFence) Effective() time.Duration {
	return time.Duration(f.EffectiveMs) * time.Millisecond
}

func RegisterNodeFenceHandlers(f *FSMDispatcher) {
	OnSince(f, NodeFenceProtocol, "cluster_node_fence", "set", setNodeFenceTxn)
}

func setNodeFenceTxn(db *gorm.DB, entry *NodeFence) error {
	nodeID, err := normalizeGuestIdentityNodeID(entry.NodeID)
	if err != nil {
		return err
	}
	mode := strings.TrimSpace(entry.Mode)
	state := strings.TrimSpace(entry.State)
	if !validNodeFenceMode(mode) || !validNodeFenceState(state) {
		return fmt.Errorf("%w: mode %q state %q", errInvalidNodeFence, mode, state)
	}
	for _, text := range []string{entry.Drivers, entry.Reason, entry.Kernel} {
		if len(text) > nodeFenceTextMaxBytes {
			return fmt.Errorf("%w: field too long", errInvalidNodeFence)
		}
	}
	if entry.EffectiveMs < 0 || entry.EffectiveMs > nodeFenceMaxEffective {
		return fmt.Errorf("%w: effective timeout out of range", errInvalidNodeFence)
	}
	if state == NodeFenceStateArmed && (mode == NodeFenceModeNone || entry.EffectiveMs == 0) {
		return fmt.Errorf("%w: armed without a watchdog", errInvalidNodeFence)
	}
	var existing NodeFence
	found := db.Where("node_id = ?", nodeID).Limit(1).Find(&existing)
	if found.Error != nil {
		return found.Error
	}
	if found.RowsAffected != 0 && entry.Generation <= existing.Generation {
		return ErrStaleNodeFence
	}
	row := NodeFence{
		NodeID:      nodeID,
		Mode:        mode,
		Drivers:     strings.TrimSpace(entry.Drivers),
		EffectiveMs: entry.EffectiveMs,
		State:       state,
		Reason:      strings.TrimSpace(entry.Reason),
		Kernel:      strings.TrimSpace(entry.Kernel),
		Generation:  entry.Generation,
		UpdatedAt:   replicatedCommandTime(db),
	}
	return db.Save(&row).Error
}

func NodeFences(db *gorm.DB) (map[string]NodeFence, error) {
	entries := map[string]NodeFence{}
	if db == nil || !db.Migrator().HasTable(&NodeFence{}) {
		return entries, nil
	}
	var rows []NodeFence
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		entries[strings.TrimSpace(row.NodeID)] = row
	}
	return entries, nil
}

func NodeFenceFor(db *gorm.DB, nodeID string) (*NodeFence, error) {
	nodeID = strings.TrimSpace(nodeID)
	if db == nil || nodeID == "" || !db.Migrator().HasTable(&NodeFence{}) {
		return nil, nil
	}
	var row NodeFence
	result := db.Where("node_id = ?", nodeID).Limit(1).Find(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}

func requirePreviousOwnerFencedTxn(tx *gorm.DB, policy *ReplicationPolicy, payload *ReplicationOwnershipTransitionPayload) error {
	if payload.OwnerOffConfirmed {
		return nil
	}
	if policy.RelinquishedOwnerEpoch != 0 && policy.RelinquishedOwnerEpoch == payload.ExpectedOwnerEpoch {
		return nil
	}
	fence, err := NodeFenceFor(tx, payload.ExpectedActiveNodeID)
	if err != nil {
		return err
	}
	if fence == nil || fence.State != NodeFenceStateArmed {
		return fmt.Errorf("replication_force_previous_owner_not_fenced")
	}
	return nil
}
