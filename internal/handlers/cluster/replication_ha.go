// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterHandlers

import (
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/gin-gonic/gin"
)

type ReplicationNodeFreezeView struct {
	NodeID                string    `json:"nodeId"`
	Hostname              string    `json:"hostname"`
	Reason                string    `json:"reason"`
	RunningPolicies       []uint    `json:"runningPolicies"`
	GuestsVerifiedStopped bool      `json:"guestsVerifiedStopped"`
	RequestedAt           time.Time `json:"requestedAt"`
	UpdatedAt             time.Time `json:"updatedAt"`
}

type ReplicationHAStatus struct {
	State          string                      `json:"state"`
	Mode           string                      `json:"mode"`
	RequestedBy    string                      `json:"requestedBy"`
	Reason         string                      `json:"reason"`
	UpdatedAt      time.Time                   `json:"updatedAt"`
	Supported      bool                        `json:"supported"`
	ShutdownPolicy string                      `json:"shutdownPolicy"`
	Freezes        []ReplicationNodeFreezeView `json:"freezes"`
}

type ReplicationHADisarmRequest struct {
	Mode   string `json:"mode"`
	Reason string `json:"reason"`
}

type ReplicationHAShutdownPolicyRequest struct {
	Policy string `json:"policy" binding:"required"`
}

type ReplicationClaimRequest struct {
	TargetNodeID    string `json:"targetNodeId"`
	StartGuest      *bool  `json:"startGuest,omitempty"`
	ConfirmOwnerOff bool   `json:"confirmOwnerOff"`
}

func replicationHAStatus(cS *cluster.Service) (ReplicationHAStatus, error) {
	state, err := cS.ReplicationHAState()
	if err != nil {
		return ReplicationHAStatus{}, err
	}
	freezes, err := cS.NodeFreezes()
	if err != nil {
		return ReplicationHAStatus{}, err
	}
	hostnames := map[string]string{}
	if nodes, nodesErr := cS.Nodes(); nodesErr == nil {
		for _, node := range nodes {
			hostnames[strings.TrimSpace(node.NodeUUID)] = node.Hostname
		}
	}
	status := ReplicationHAStatus{
		State:          state.State,
		Mode:           state.Mode,
		RequestedBy:    state.RequestedBy,
		Reason:         state.Reason,
		UpdatedAt:      state.UpdatedAt,
		Supported:      !cS.Standalone() && cS.ClusterProtocolAtLeast(clusterModels.ReplicationHAProtocol),
		ShutdownPolicy: cS.HAShutdownPolicy(),
		Freezes:        make([]ReplicationNodeFreezeView, 0, len(freezes)),
	}
	for nodeID, freeze := range freezes {
		status.Freezes = append(status.Freezes, ReplicationNodeFreezeView{
			NodeID:                nodeID,
			Hostname:              hostnames[nodeID],
			Reason:                freeze.Reason,
			RunningPolicies:       clusterModels.ParseReplicationPolicyIDs(freeze.RunningPolicies),
			GuestsVerifiedStopped: freeze.GuestsVerifiedStopped,
			RequestedAt:           freeze.RequestedAt,
			UpdatedAt:             freeze.UpdatedAt,
		})
	}
	sort.Slice(status.Freezes, func(i, j int) bool { return status.Freezes[i].NodeID < status.Freezes[j].NodeID })
	return status, nil
}

func writeReplicationHAStatus(c *gin.Context, cS *cluster.Service, message string) {
	status, err := replicationHAStatus(cS)
	if err != nil {
		writeReplicationPolicyError(c, "replication_ha_status_failed", err)
		return
	}
	c.JSON(http.StatusOK, internal.APIResponse[ReplicationHAStatus]{Status: "success", Message: message, Data: status})
}

// @Summary Get Replication HA Status
// @Description Cluster-wide HA state, shutdown policy and frozen nodes
// @Tags Cluster Replication
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[ReplicationHAStatus] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /cluster/replication/ha [get]
func ReplicationHA(cS *cluster.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		writeReplicationHAStatus(c, cS, "replication_ha_status")
	}
}

// @Summary Disarm Replication HA
// @Description Suspend fencing and automatic failover cluster-wide
// @Tags Cluster Replication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body clusterHandlers.ReplicationHADisarmRequest false "Disarm Options"
// @Success 200 {object} internal.APIResponse[ReplicationHAStatus] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/ha/disarm [post]
func DisarmReplicationHA(cS *cluster.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req ReplicationHADisarmRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeClusterJSONBindError(c, err, "invalid_request")
			return
		}
		if err := cS.DisarmReplicationHA(clusterModels.ReplicationHAChange{
			Mode:        strings.TrimSpace(req.Mode),
			RequestedBy: c.GetString("Username"),
			Reason:      strings.TrimSpace(req.Reason),
		}); err != nil {
			writeReplicationPolicyError(c, "replication_ha_disarm_failed", err)
			return
		}
		writeReplicationHAStatus(c, cS, "replication_ha_disarmed")
	}
}

// @Summary Re-arm Replication HA
// @Description Start re-arming; HA is armed once every owner reports a valid lease and armed watchdog, or after one lease TTL
// @Tags Cluster Replication
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[ReplicationHAStatus] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/ha/arm [post]
func ArmReplicationHA(cS *cluster.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := cS.StartArmingReplicationHA(clusterModels.ReplicationHAChange{
			RequestedBy: c.GetString("Username"),
		}); err != nil {
			writeReplicationPolicyError(c, "replication_ha_arm_failed", err)
			return
		}
		writeReplicationHAStatus(c, cS, "replication_ha_arming")
	}
}

// @Summary Set the HA Shutdown Policy
// @Description What reboot and poweroff from the power menu do with protected guests: conditional, freeze or handoff
// @Tags Cluster Replication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body clusterHandlers.ReplicationHAShutdownPolicyRequest true "Shutdown Policy"
// @Success 200 {object} internal.APIResponse[ReplicationHAStatus] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/ha/shutdown-policy [put]
func SetReplicationHAShutdownPolicy(cS *cluster.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req ReplicationHAShutdownPolicyRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			writeClusterJSONBindError(c, err, "invalid_request")
			return
		}
		if err := cS.SetHAShutdownPolicy(req.Policy); err != nil {
			writeReplicationPolicyError(c, "replication_ha_shutdown_policy_failed", err)
			return
		}
		writeReplicationHAStatus(c, cS, "replication_ha_shutdown_policy_updated")
	}
}

// @Summary Claim a Replication Policy
// @Description Take ownership from a frozen or failed owner that is offline
// @Tags Cluster Replication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "Replication Policy ID"
// @Param request body clusterHandlers.ReplicationClaimRequest false "Claim Options"
// @Success 202 {object} internal.APIResponse[any] "Accepted"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Replication Policy Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/policies/{id}/claim [post]
func ClaimReplicationPolicy(zS *zelta.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
		if err != nil || id64 == 0 {
			c.JSON(http.StatusBadRequest, internal.APIResponse[any]{
				Status: "error", Message: "invalid_policy_id", Error: "invalid_policy_id",
			})
			return
		}
		if zS == nil {
			c.JSON(http.StatusServiceUnavailable, internal.APIResponse[any]{
				Status: "error", Message: "replication_service_unavailable", Error: "replication_service_unavailable",
			})
			return
		}
		var req ReplicationClaimRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeClusterJSONBindError(c, err, "invalid_request")
			return
		}
		if err := zS.ClaimReplicationPolicy(c.Request.Context(), zelta.ReplicationClaimRequest{
			PolicyID:        uint(id64),
			TargetNodeID:    strings.TrimSpace(req.TargetNodeID),
			StartGuest:      req.StartGuest,
			ConfirmOwnerOff: req.ConfirmOwnerOff,
		}); err != nil {
			writeReplicationPolicyError(c, "replication_policy_claim_failed", err)
			return
		}
		c.Set("AuditAsyncJobID", uint(id64))
		c.Set("AuditAsyncJobType", "replication_policy_claim")
		c.JSON(http.StatusAccepted, internal.APIResponse[any]{Status: "success", Message: "replication_policy_claim_queued"})
	}
}
