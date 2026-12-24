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

const MaintenanceProtocol = 4

const (
	NodeMaintenanceEntering = "entering"
	NodeMaintenanceActive   = "active"

	nodeMaintenanceTextMaxBytes = 512
)

var (
	ErrNodeAlreadyInMaintenance = errors.New("node_already_in_maintenance")
	ErrNodeNotInMaintenance     = errors.New("node_not_in_maintenance")
	ErrMaintenanceNeedsCluster  = errors.New("maintenance_requires_cluster")
	errInvalidNodeMaintenance   = errors.New("invalid_node_maintenance")
)

type NodeMaintenance struct {
	NodeID        string    `gorm:"primaryKey" json:"nodeId"`
	State         string    `gorm:"not null" json:"state"`
	Reason        string    `json:"reason"`
	RequestedBy   string    `json:"requestedBy"`
	OperationUUID string    `json:"operationUuid"`
	ExitAfterBoot bool      `json:"exitAfterBoot"`
	BootID        string    `json:"bootId"`
	RequestedAt   time.Time `json:"requestedAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type NodeMaintenanceStateUpdate struct {
	NodeID        string `json:"nodeId"`
	State         string `json:"state"`
	Reason        string `json:"reason,omitempty"`
	RequestedBy   string `json:"requestedBy,omitempty"`
	OperationUUID string `json:"operationUuid,omitempty"`
	ExitAfterBoot *bool  `json:"exitAfterBoot,omitempty"`
	BootID        string `json:"bootId,omitempty"`
}

type NodeMaintenanceExit struct {
	NodeID string `json:"nodeId"`
}

func validNodeMaintenanceState(state string) bool {
	return state == NodeMaintenanceEntering || state == NodeMaintenanceActive
}

func RegisterNodeMaintenanceHandlers(f *FSMDispatcher) {
	OnSince(f, MaintenanceProtocol, "node_maintenance", "enter", enterNodeMaintenanceTxn)
	OnSince(f, MaintenanceProtocol, "node_maintenance", "set_state", setNodeMaintenanceStateTxn)
	OnSince(f, MaintenanceProtocol, "node_maintenance", "exit", exitNodeMaintenanceTxn)
}

func enterNodeMaintenanceTxn(db *gorm.DB, entry *NodeMaintenance) error {
	nodeID, err := normalizeGuestIdentityNodeID(entry.NodeID)
	if err != nil {
		return err
	}
	if !validNodeMaintenanceState(entry.State) {
		return fmt.Errorf("%w: state %q", errInvalidNodeMaintenance, entry.State)
	}
	for _, text := range []string{entry.Reason, entry.RequestedBy, entry.OperationUUID, entry.BootID} {
		if len(text) > nodeMaintenanceTextMaxBytes {
			return fmt.Errorf("%w: field too long", errInvalidNodeMaintenance)
		}
	}
	var count int64
	if err := db.Model(&NodeMaintenance{}).Where("node_id = ?", nodeID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrNodeAlreadyInMaintenance
	}
	row := *entry
	row.NodeID = nodeID
	row.Reason = strings.TrimSpace(row.Reason)
	row.RequestedAt = replicatedCommandTime(db)
	return db.Create(&row).Error
}

func setNodeMaintenanceStateTxn(db *gorm.DB, update *NodeMaintenanceStateUpdate) error {
	nodeID, err := normalizeGuestIdentityNodeID(update.NodeID)
	if err != nil {
		return err
	}
	if !validNodeMaintenanceState(update.State) {
		return fmt.Errorf("%w: state %q", errInvalidNodeMaintenance, update.State)
	}
	changes := map[string]any{"state": update.State}
	for column, text := range map[string]string{
		"reason":         strings.TrimSpace(update.Reason),
		"requested_by":   update.RequestedBy,
		"operation_uuid": update.OperationUUID,
		"boot_id":        update.BootID,
	} {
		if len(text) > nodeMaintenanceTextMaxBytes {
			return fmt.Errorf("%w: field too long", errInvalidNodeMaintenance)
		}
		if text != "" {
			changes[column] = text
		}
	}
	if update.ExitAfterBoot != nil {
		changes["exit_after_boot"] = *update.ExitAfterBoot
	}
	result := db.Model(&NodeMaintenance{}).Where("node_id = ?", nodeID).Updates(changes)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNodeNotInMaintenance
	}
	return nil
}

func exitNodeMaintenanceTxn(db *gorm.DB, exit *NodeMaintenanceExit) error {
	nodeID, err := normalizeGuestIdentityNodeID(exit.NodeID)
	if err != nil {
		return err
	}
	result := db.Where("node_id = ?", nodeID).Delete(&NodeMaintenance{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNodeNotInMaintenance
	}
	return nil
}

func NodesInMaintenance(db *gorm.DB) (map[string]NodeMaintenance, error) {
	entries := map[string]NodeMaintenance{}
	if db == nil || !db.Migrator().HasTable(&NodeMaintenance{}) {
		return entries, nil
	}
	var rows []NodeMaintenance
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		entries[strings.TrimSpace(row.NodeID)] = row
	}
	return entries, nil
}

func NodeMaintenanceFor(db *gorm.DB, nodeID string) (*NodeMaintenance, error) {
	nodeID = strings.TrimSpace(nodeID)
	if db == nil || nodeID == "" || !db.Migrator().HasTable(&NodeMaintenance{}) {
		return nil, nil
	}
	var row NodeMaintenance
	result := db.Where("node_id = ?", nodeID).Limit(1).Find(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return &row, nil
}
