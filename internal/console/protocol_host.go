// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package console

const (
	OperationHostStatus         = "host.status"
	OperationHostPreflight      = "host.preflight"
	OperationHostStart          = "host.start"
	OperationHostGet            = "host.get"
	OperationHostForceStop      = "host.force-stop"
	OperationHostCancel         = "host.cancel"
	OperationHostResume         = "host.resume"
	OperationHostStartGuests    = "host.start-guests"
	OperationHostShutdownGuests = "host.shutdown-guests"
	OperationHostInstallHook    = "host.install-hook"
	OperationHostMaintenance    = "host.maintenance"
)

type HostMaintenancePayload struct {
	Action string `json:"action"`
	Node   string `json:"node,omitempty"`
	JSON   bool   `json:"json"`
}

type HostInstallHookPayload struct {
	DryRun bool `json:"dryRun"`
	JSON   bool `json:"json"`
}

type HostStatusPayload struct {
	JSON bool `json:"json"`
}

type HostPreflightPayload struct {
	Action      string `json:"action"`
	Maintenance bool   `json:"maintenance"`
	JSON        bool   `json:"json"`
}

type HostStartPayload struct {
	Action        string `json:"action"`
	Maintenance   bool   `json:"maintenance"`
	ExitAfterBoot bool   `json:"exitAfterBoot"`
	Reason        string `json:"reason"`
	Wait          bool   `json:"wait"`
	JSON          bool   `json:"json"`
}

type HostOperationPayload struct {
	ID   uint `json:"id"`
	JSON bool `json:"json"`
}

type HostResumePayload struct {
	ID       uint   `json:"id"`
	Decision string `json:"decision"`
	JSON     bool   `json:"json"`
}

type HostShutdownGuestsPayload struct {
	BudgetSeconds int  `json:"budgetSeconds"`
	JSON          bool `json:"json"`
}
