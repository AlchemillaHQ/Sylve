// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"time"

	"gorm.io/gorm"
)

type ClusterNode struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	NodeUUID     string     `json:"nodeUUID" gorm:"column:node_uuid;uniqueIndex;default:'';not null"`
	Status       string     `json:"status"`
	Hostname     string     `json:"hostname"`
	SylveVersion string     `json:"sylveVersion"`
	SylveCommit  string     `json:"sylveCommit"`
	Protocol     int        `json:"protocol"`
	API          string     `json:"api"`
	CPU          int        `json:"cpu"`
	CPUUsage     float64    `json:"cpuUsage"`
	Memory       uint64     `json:"memory"`
	MemoryUsage  float64    `json:"memoryUsage"`
	Disk         uint64     `json:"disk"`
	DiskUsage    float64    `json:"diskUsage"`
	GuestIDs     []uint     `json:"guestIDs" gorm:"serializer:json;type:json"`
	LastSeenAt   *time.Time `json:"lastSeenAt"`
	CreatedAt    time.Time  `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt    time.Time  `json:"updatedAt" gorm:"autoUpdateTime"`
}

const MemberForgetProtocol = 5

type ClusterMemberRemoval struct {
	NodeID string `json:"nodeId"`
}

func forgetClusterMemberTxn(tx *gorm.DB, p *ClusterMemberRemoval) error {
	nodeID, err := normalizeGuestIdentityNodeID(p.NodeID)
	if err != nil {
		return err
	}
	if err := tx.Where("owner_node_id = ?", nodeID).Delete(&GuestIdentityClaim{}).Error; err != nil {
		return err
	}
	if err := tx.Where("node_uuid = ?", nodeID).Delete(&ClusterSSHIdentity{}).Error; err != nil {
		return err
	}
	if err := tx.Where("node_id = ?", nodeID).Delete(&NodeMaintenance{}).Error; err != nil {
		return err
	}
	if err := tx.Where("node_id = ?", nodeID).Delete(&NodeFence{}).Error; err != nil {
		return err
	}
	return tx.Where("node_id = ?", nodeID).Delete(&ReplicationNodeFreeze{}).Error
}

func removeClusterMemberTxn(tx *gorm.DB, p *ClusterMemberRemoval) error {
	if err := forgetClusterMemberTxn(tx, p); err != nil {
		return err
	}
	// A removal rotates the join key: one taken before can't bring a node back.
	return setClusterJoinKeyTxn(tx, &ClusterJoinKey{})
}
