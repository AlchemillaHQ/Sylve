// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"strings"
	"testing"
	"time"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func TestReplicationOperationsMutationGate(t *testing.T) {
	if typedSocketOperationRequiresMutation(consoleprotocol.OperationReplicationStatus) {
		t.Fatal("replication status is read-only")
	}
	for _, operation := range []string{
		consoleprotocol.OperationReplicationClaim, consoleprotocol.OperationReplicationForceDelete,
		consoleprotocol.OperationReplicationArm, consoleprotocol.OperationReplicationDisarm,
	} {
		if !typedSocketOperationRequiresMutation(operation) {
			t.Fatalf("%s changes cluster state and must pass the mutation gate", operation)
		}
	}
}

func TestReplicationOperationsNeedACluster(t *testing.T) {
	for operation, payload := range map[string]any{
		consoleprotocol.OperationReplicationStatus:      consoleprotocol.ReplicationStatusPayload{},
		consoleprotocol.OperationReplicationClaim:       consoleprotocol.ReplicationClaimPayload{PolicyID: 1},
		consoleprotocol.OperationReplicationForceDelete: consoleprotocol.ReplicationForceDeletePayload{PolicyID: 1},
		consoleprotocol.OperationReplicationArm:         consoleprotocol.ReplicationHAPayload{},
	} {
		response := hostRequest(t, &Context{}, operation, payload)
		if !strings.Contains(response.Error, "cluster_service_unavailable") {
			t.Fatalf("%s without a cluster = %+v", operation, response)
		}
	}
}

func TestFormatReplicationStatus(t *testing.T) {
	names := map[string]string{"node-a": "hera", "node-b": "zeus"}
	text := formatReplicationStatus(ReplicationStatus{
		HAState: clusterModels.ReplicationHAStateDisarmed, HAMode: clusterModels.ReplicationHAModeIgnore,
		HAReason: "network work", HARequestedBy: "admin", ShutdownPolicy: "conditional",
		Frozen: []ReplicationFrozenNode{{NodeID: "node-a", Node: "hera", Reason: "graceful_stop", GuestsVerifiedStopped: true}},
		Policies: []ReplicationPolicyStatus{{
			ID: 3, Name: "web", GuestType: "jail", GuestID: 140, Owner: "hera", OwnerEpoch: 8, Enabled: true,
			ProtectionState: "armed", TransitionState: "completed", FailoverMode: "auto_force", Targets: []string{"zeus"},
		}},
		ForceDeleted: []clusterModels.ReplicationPolicyTombstone{{
			PolicyID: 7, GuestType: "vm", GuestID: 77, OwnerNodeID: "node-b", OwnerEpoch: 3, RequestedBy: "admin",
			ForcedAt: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC),
		}},
	}, names)
	for _, want := range []string{
		"disarmed (ignore): network work, by admin", "hera (graceful_stop, guests verified stopped)",
		"web", "jail 140", "auto_force", "policy 7 (vm 77, owner zeus at epoch 3) on 2026-12-28T10:00:00Z by admin",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("status output is missing %q:\n%s", want, text)
		}
	}
}
