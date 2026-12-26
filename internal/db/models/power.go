// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package models

import "time"

const (
	PowerActionReboot       = "reboot"
	PowerActionPoweroff     = "poweroff"
	PowerActionHostShutdown = "host_shutdown"
	PowerActionDrain        = "drain"
	PowerActionMaintenance  = "maintenance"

	PowerSourceUser       = "user"
	PowerSourceConsole    = "console"
	PowerSourceRCShutdown = "rc_shutdown"

	PowerStatusRunning        = "running"
	PowerStatusNeedsAttention = "needs_attention"
	PowerStatusSuccess        = "success"
	PowerStatusFailed         = "failed"
	PowerStatusCancelled      = "cancelled"
	PowerStatusInterrupted    = "interrupted"

	PowerPhasePlanning            = "planning"
	PowerPhaseEnteringMaintenance = "entering_maintenance"
	PowerPhaseLeadershipTransfer  = "leadership_transfer"
	PowerPhaseHandoff             = "handoff"
	PowerPhaseMigrate             = "migrate"
	PowerPhaseMaintenanceActive   = "maintenance_active"
	PowerPhaseDrainContainers     = "drain_containers"
	PowerPhaseDrainVMs            = "drain_vms"
	PowerPhaseDrainJails          = "drain_jails"
	PowerPhaseHostCommand         = "host_command"
	PowerPhaseWaitingForHost      = "waiting_for_host"
	PowerPhaseCompleted           = "completed"

	PowerGuestPlanStop    = "stop"
	PowerGuestPlanHandoff = "handoff"
	PowerGuestPlanMigrate = "migrate"

	PowerGuestStatusPending = "pending"
	PowerGuestStatusRunning = "running"
	PowerGuestStatusDone    = "done"
	PowerGuestStatusFailed  = "failed"
	PowerGuestStatusSkipped = "skipped"
)

type PowerOperation struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	UUID          string     `gorm:"uniqueIndex;not null" json:"uuid"`
	Active        *uint      `gorm:"uniqueIndex" json:"-"`
	Action        string     `gorm:"not null" json:"action"`
	Source        string     `gorm:"not null" json:"source"`
	RequestedBy   string     `json:"requestedBy"`
	Maintenance   bool       `json:"maintenance"`
	ExitAfterBoot bool       `json:"exitAfterBoot"`
	Reason        string     `json:"reason"`
	Status        string     `gorm:"index;not null" json:"status"`
	Phase         string     `json:"phase"`
	Message       string     `json:"message"`
	Error         string     `gorm:"type:text" json:"error"`
	Deadline      *time.Time `json:"deadline"`
	BootID        string     `json:"-"`
	StartedAt     *time.Time `json:"startedAt"`
	FinishedAt    *time.Time `json:"finishedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type PowerOperationGuest struct {
	ID           uint              `gorm:"primaryKey" json:"id"`
	OperationID  uint              `gorm:"index;not null" json:"operationId"`
	GuestType    string            `gorm:"not null" json:"guestType"`
	GuestID      uint              `gorm:"not null" json:"guestId"`
	Name         string            `json:"name"`
	Step         int               `json:"step"`
	StartOrder   int               `json:"startOrder"`
	Plan         string            `gorm:"not null" json:"plan"`
	PolicyID     *uint             `json:"policyId"`
	TargetNodeID string            `json:"targetNodeId"`
	TargetPools  map[string]string `gorm:"serializer:json" json:"targetPools,omitempty"`
	WasRunning   bool              `json:"wasRunning"`
	StartAtBoot  bool              `json:"startAtBoot"`
	TimeoutSec   int               `json:"timeoutSeconds"`
	Status       string            `gorm:"not null" json:"status"`
	Result       string            `json:"result"`
	TaskID       *uint             `json:"taskId"`
	Error        string            `gorm:"type:text" json:"error"`
	StartedAt    *time.Time        `json:"startedAt"`
	FinishedAt   *time.Time        `json:"finishedAt"`
}
