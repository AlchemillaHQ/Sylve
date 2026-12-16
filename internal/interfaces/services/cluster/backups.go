// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterServiceInterfaces

type BackupTargetReq struct {
	ID               uint   `json:"id,omitempty"`
	Name             string `json:"name" binding:"required,min=2"`
	SSHHost          string `json:"sshHost" binding:"required,min=3"`
	SSHPort          int    `json:"sshPort"`
	SSHKey           string `json:"sshKey"`
	SSHKeyPath       string `json:"-"`
	BackupRoot       string `json:"backupRoot" binding:"required,min=2"`
	CreateBackupRoot *bool  `json:"createBackupRoot"`
	Description      string `json:"description"`
	Enabled          *bool  `json:"enabled"`
}

type BackupJobReq struct {
	Name                 string `json:"name" binding:"required,min=2"`
	TargetID             uint   `json:"targetId" binding:"required"`
	RunnerNodeID         string `json:"runnerNodeId"`
	Mode                 string `json:"mode" binding:"required"`
	SourceDataset        string `json:"sourceDataset"`
	JailRootDataset      string `json:"jailRootDataset"`
	PruneKeepLast        int    `json:"pruneKeepLast"`
	PruneKeepGenerations int    `json:"pruneKeepGenerations"`
	PruneTarget          bool   `json:"pruneTarget"`
	StopBeforeBackup     bool   `json:"stopBeforeBackup"`
	IncludeImages        bool   `json:"includeImages"`
	Recursive            bool   `json:"recursive"`
	Encrypted            *bool  `json:"encrypted,omitempty"`
	CronExpr             string `json:"cronExpr"`
	Enabled              *bool  `json:"enabled"`
}
