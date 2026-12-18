// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package console

const (
	OperationGuardBanList = "guard.bans"
	OperationGuardUnban   = "guard.unban"
)

type GuardBanListPayload struct {
	JSON bool `json:"json"`
}

type GuardUnbanPayload struct {
	Target string `json:"target"`
	JSON   bool   `json:"json"`
}
