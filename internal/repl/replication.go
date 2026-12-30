// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
)

const replicationLeaderCallTimeout = 2 * time.Minute

type ReplicationPolicyStatus struct {
	ID              uint     `json:"id"`
	Name            string   `json:"name"`
	GuestType       string   `json:"guestType"`
	GuestID         uint     `json:"guestId"`
	OwnerNodeID     string   `json:"ownerNodeId"`
	Owner           string   `json:"owner"`
	OwnerEpoch      uint64   `json:"ownerEpoch"`
	Enabled         bool     `json:"enabled"`
	ProtectionState string   `json:"protectionState"`
	TransitionState string   `json:"transitionState"`
	FailoverMode    string   `json:"failoverMode"`
	Targets         []string `json:"targets"`
}

type ReplicationFrozenNode struct {
	NodeID                string `json:"nodeId"`
	Node                  string `json:"node"`
	Reason                string `json:"reason"`
	GuestsVerifiedStopped bool   `json:"guestsVerifiedStopped"`
}

type ReplicationStatus struct {
	HAState        string                                     `json:"haState"`
	HAMode         string                                     `json:"haMode,omitempty"`
	HAReason       string                                     `json:"haReason,omitempty"`
	HARequestedBy  string                                     `json:"haRequestedBy,omitempty"`
	ShutdownPolicy string                                     `json:"shutdownPolicy"`
	Frozen         []ReplicationFrozenNode                    `json:"frozen"`
	Policies       []ReplicationPolicyStatus                  `json:"policies"`
	ForceDeleted   []clusterModels.ReplicationPolicyTombstone `json:"forceDeleted"`
}

func replicationCluster(ctx *Context) (*cluster.Service, error) {
	if ctx == nil || ctx.Cluster == nil {
		return nil, fmt.Errorf("cluster_service_unavailable")
	}
	if ctx.Cluster.Standalone() {
		return nil, fmt.Errorf("replication_requires_a_cluster")
	}
	return ctx.Cluster, nil
}

func replicationConsoleRequester() string {
	host, _ := os.Hostname()
	if host == "" {
		return "console"
	}
	return "console@" + host
}

func buildReplicationStatus(cS *cluster.Service, names map[string]string) (ReplicationStatus, error) {
	nodeName := func(nodeID string) string {
		nodeID = strings.TrimSpace(nodeID)
		if name := names[nodeID]; name != "" {
			return name
		}
		return nodeID
	}
	state, err := cS.ReplicationHAState()
	if err != nil {
		return ReplicationStatus{}, err
	}
	status := ReplicationStatus{
		HAState:        state.State,
		HAMode:         state.Mode,
		HAReason:       state.Reason,
		HARequestedBy:  state.RequestedBy,
		ShutdownPolicy: cS.HAShutdownPolicy(),
		Frozen:         []ReplicationFrozenNode{},
		Policies:       []ReplicationPolicyStatus{},
		ForceDeleted:   []clusterModels.ReplicationPolicyTombstone{},
	}
	if status.ShutdownPolicy == "" {
		status.ShutdownPolicy = "conditional"
	}
	freezes, err := cS.NodeFreezes()
	if err != nil {
		return status, err
	}
	for nodeID, freeze := range freezes {
		status.Frozen = append(status.Frozen, ReplicationFrozenNode{
			NodeID: nodeID, Node: nodeName(nodeID), Reason: freeze.Reason, GuestsVerifiedStopped: freeze.GuestsVerifiedStopped,
		})
	}
	sort.Slice(status.Frozen, func(i, j int) bool { return status.Frozen[i].Node < status.Frozen[j].Node })
	policies, err := cS.ListReplicationPolicies()
	if err != nil {
		return status, err
	}
	for _, policy := range policies {
		owner := strings.TrimSpace(policy.ActiveNodeID)
		if owner == "" {
			owner = strings.TrimSpace(policy.SourceNodeID)
		}
		targets := make([]string, 0, len(policy.Targets))
		for _, target := range policy.Targets {
			targets = append(targets, nodeName(target.NodeID))
		}
		status.Policies = append(status.Policies, ReplicationPolicyStatus{
			ID: policy.ID, Name: policy.Name, GuestType: policy.GuestType, GuestID: policy.GuestID,
			OwnerNodeID: owner, Owner: nodeName(owner), OwnerEpoch: policy.OwnerEpoch, Enabled: policy.Enabled,
			ProtectionState: policy.ProtectionState, TransitionState: policy.TransitionState,
			FailoverMode: policy.FailoverMode, Targets: targets,
		})
	}
	sort.Slice(status.Policies, func(i, j int) bool { return status.Policies[i].ID < status.Policies[j].ID })
	tombstones, err := cS.ReplicationPolicyTombstones()
	if err != nil {
		return status, err
	}
	status.ForceDeleted = append(status.ForceDeleted, tombstones...)
	return status, nil
}

func formatReplicationStatus(status ReplicationStatus, names map[string]string) string {
	ha := status.HAState
	if status.HAMode != "" && status.HAState != clusterModels.ReplicationHAStateArmed {
		ha += " (" + status.HAMode + ")"
	}
	if status.HAReason != "" {
		ha += ": " + status.HAReason
	}
	if status.HARequestedBy != "" && status.HAState != clusterModels.ReplicationHAStateArmed {
		ha += ", by " + status.HARequestedBy
	}
	lines := []string{
		styledKeyValue("HA:", ha),
		styledKeyValue("Shutdown policy:", status.ShutdownPolicy),
	}
	for _, frozen := range status.Frozen {
		detail := frozen.Reason
		if frozen.GuestsVerifiedStopped {
			detail += ", guests verified stopped"
		}
		lines = append(lines, styledKeyValue("Frozen:", frozen.Node+" ("+detail+")"))
	}
	if len(status.Policies) == 0 {
		lines = append(lines, "", "No replication policies.")
	} else {
		rows := make([][]string, 0, len(status.Policies))
		for _, policy := range status.Policies {
			protection := policy.ProtectionState
			if !policy.Enabled {
				protection = "disabled"
			}
			rows = append(rows, []string{
				fmt.Sprint(policy.ID), policy.Name, fmt.Sprintf("%s %d", policy.GuestType, policy.GuestID),
				policy.Owner, fmt.Sprint(policy.OwnerEpoch), protection, policy.TransitionState,
				policy.FailoverMode, strings.Join(policy.Targets, ", "),
			})
		}
		lines = append(lines, "", strings.TrimRight(styledTable(
			[]string{"ID", "Policy", "Guest", "Owner", "Epoch", "Protection", "Transition", "Failover", "Targets"}, rows,
		), "\n"))
	}
	for _, tombstone := range status.ForceDeleted {
		owner := names[strings.TrimSpace(tombstone.OwnerNodeID)]
		if owner == "" {
			owner = tombstone.OwnerNodeID
		}
		detail := fmt.Sprintf("policy %d (%s %d, owner %s at epoch %d) on %s",
			tombstone.PolicyID, tombstone.GuestType, tombstone.GuestID, owner, tombstone.OwnerEpoch,
			tombstone.ForcedAt.UTC().Format(time.RFC3339))
		if tombstone.RequestedBy != "" {
			detail += " by " + tombstone.RequestedBy
		}
		lines = append(lines, styledKeyValue("Force deleted:", detail))
	}
	return strings.Join(lines, "\n")
}

func processReplicationStatusSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.ReplicationStatusPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_replication_status_request: " + err.Error()}
	}
	cS, err := replicationCluster(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	names := hostNodeNames(ctx)
	status, err := buildReplicationStatus(cS, names)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, status, formatReplicationStatus(status, names))
}

func resolveReplicationNode(ctx *Context, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	for nodeID, name := range hostNodeNames(ctx) {
		if nodeID == value || strings.EqualFold(name, value) {
			return nodeID, nil
		}
	}
	return "", fmt.Errorf("replication_node_not_found: %s", value)
}

func replicationLeaderCall[Req any](ctx *Context, name string, req Req) error {
	cS, err := replicationCluster(ctx)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(operationContext(ctx), replicationLeaderCallTimeout)
	defer cancel()
	_, err = cluster.CallLeader[Req, struct{}](callCtx, cS, name, req)
	return err
}

func replicationStatusAfter(ctx *Context, jsonMode bool, message string) socketResponse {
	cS, err := replicationCluster(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	names := hostNodeNames(ctx)
	status, err := buildReplicationStatus(cS, names)
	if err != nil {
		return operationSuccess(jsonMode, map[string]string{"message": message}, message)
	}
	return operationSuccess(jsonMode, status, message+"\n\n"+formatReplicationStatus(status, names))
}

func processReplicationClaimSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.ReplicationClaimPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_replication_claim_request: " + err.Error()}
	}
	if request.PolicyID == 0 {
		return socketResponse{Error: "invalid_policy_id"}
	}
	target, err := resolveReplicationNode(ctx, request.Target)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	if err := replicationLeaderCall(ctx, cluster.CallReplicationClaim, cluster.ReplicationClaimCall{
		PolicyID: request.PolicyID, TargetNodeID: target, StartGuest: request.StartGuest, ConfirmOwnerOff: request.ConfirmOwnerOff,
	}); err != nil {
		return socketResponse{Error: err.Error()}
	}
	return replicationStatusAfter(ctx, request.JSON, fmt.Sprintf("Claim of policy %d queued.", request.PolicyID))
}

func processReplicationForceDeleteSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.ReplicationForceDeletePayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_replication_force_delete_request: " + err.Error()}
	}
	if request.PolicyID == 0 {
		return socketResponse{Error: "invalid_policy_id"}
	}
	if err := replicationLeaderCall(ctx, cluster.CallReplicationForceDelete, cluster.ReplicationForceDeleteCall{
		PolicyID: request.PolicyID, RequestedBy: replicationConsoleRequester(), Reason: request.Reason,
		ConfirmOwnerLost: request.ConfirmOwnerLost,
	}); err != nil {
		return socketResponse{Error: err.Error()}
	}
	return replicationStatusAfter(ctx, request.JSON, fmt.Sprintf(
		"Policy %d force deleted. Target replicas are being quarantined; the former owner keeps its copy as an ordinary guest when it returns.",
		request.PolicyID,
	))
}

func processReplicationHASocketRequest(ctx *Context, payload json.RawMessage, arm bool) socketResponse {
	var request consoleprotocol.ReplicationHAPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_replication_ha_request: " + err.Error()}
	}
	change := clusterModels.ReplicationHAChange{
		Mode: strings.TrimSpace(request.Mode), RequestedBy: replicationConsoleRequester(), Reason: strings.TrimSpace(request.Reason),
	}
	name, message := cluster.CallReplicationHADisarm, "HA disarmed."
	if arm {
		change.Mode, change.Reason = "", ""
		name, message = cluster.CallReplicationHAArm, "HA re-arming; it is armed once every owner reports a valid lease and an armed watchdog."
	}
	if err := replicationLeaderCall(ctx, name, change); err != nil {
		return socketResponse{Error: err.Error()}
	}
	return replicationStatusAfter(ctx, request.JSON, message)
}
