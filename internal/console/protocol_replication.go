// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package console

const (
	OperationReplicationStatus      = "replication.status"
	OperationReplicationClaim       = "replication.claim"
	OperationReplicationForceDelete = "replication.force-delete"
	OperationReplicationArm         = "replication.arm"
	OperationReplicationDisarm      = "replication.disarm"
)

type ReplicationStatusPayload struct {
	JSON bool `json:"json"`
}

type ReplicationClaimPayload struct {
	PolicyID        uint   `json:"policyId"`
	Target          string `json:"target,omitempty"`
	StartGuest      *bool  `json:"startGuest,omitempty"`
	ConfirmOwnerOff bool   `json:"confirmOwnerOff"`
	JSON            bool   `json:"json"`
}

type ReplicationForceDeletePayload struct {
	PolicyID         uint   `json:"policyId"`
	Reason           string `json:"reason,omitempty"`
	ConfirmOwnerLost bool   `json:"confirmOwnerLost"`
	JSON             bool   `json:"json"`
}

type ReplicationHAPayload struct {
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
	JSON   bool   `json:"json"`
}
