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
	"strconv"
	"strings"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/gin-gonic/gin"
)

type ReplicationForceDeleteRequest struct {
	ConfirmOwnerLost bool   `json:"confirmOwnerLost"`
	Reason           string `json:"reason"`
}

type ReplicationQuarantinePurgeRequest struct {
	NodeID  string `json:"nodeId" binding:"required"`
	Dataset string `json:"dataset" binding:"required"`
}

func replicationPolicyIDParam(c *gin.Context) (uint, bool) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		c.JSON(http.StatusBadRequest, internal.APIResponse[any]{
			Status: "error", Message: "invalid_policy_id", Error: "invalid_policy_id",
		})
		return 0, false
	}
	return uint(id64), true
}

func replicationServiceAvailable(c *gin.Context, zS *zelta.Service) bool {
	if zS != nil {
		return true
	}
	c.JSON(http.StatusServiceUnavailable, internal.APIResponse[any]{
		Status: "error", Message: "replication_service_unavailable", Error: "replication_service_unavailable",
	})
	return false
}

// @Summary Force Delete a Replication Policy
// @Description Remove a policy whose owner node is lost. Only cluster state is removed: target replicas are quarantined and the former owner keeps its copy as an ordinary guest if it returns.
// @Tags Cluster Replication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "Replication Policy ID"
// @Param request body clusterHandlers.ReplicationForceDeleteRequest true "Force Delete Confirmation"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Replication Policy Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/policies/{id}/force-delete [post]
func ForceDeleteReplicationPolicy(zS *zelta.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		policyID, ok := replicationPolicyIDParam(c)
		if !ok || !replicationServiceAvailable(c, zS) {
			return
		}
		var req ReplicationForceDeleteRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeClusterJSONBindError(c, err, "invalid_request")
			return
		}
		if err := zS.ForceDeleteReplicationPolicy(c.Request.Context(), zelta.ReplicationForceDeleteRequest{
			PolicyID:         policyID,
			RequestedBy:      strings.TrimSpace(c.GetString("Username")),
			Reason:           strings.TrimSpace(req.Reason),
			ConfirmOwnerLost: req.ConfirmOwnerLost,
		}); err != nil {
			writeReplicationPolicyError(c, "replication_policy_force_delete_failed", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{Status: "success", Message: "replication_policy_force_deleted"})
	}
}

// @Summary Cancel a Replication Policy Delete
// @Description Stop a delete that could not finish. The policy returns to initializing and every target is re-seeded from scratch.
// @Tags Cluster Replication
// @Produce json
// @Security BearerAuth
// @Param id path int true "Replication Policy ID"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Replication Policy Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/policies/{id}/cancel-delete [post]
func CancelReplicationPolicyDelete(zS *zelta.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		policyID, ok := replicationPolicyIDParam(c)
		if !ok || !replicationServiceAvailable(c, zS) {
			return
		}
		if err := zS.CancelReplicationPolicyDelete(c.Request.Context(), policyID); err != nil {
			writeReplicationPolicyError(c, "replication_policy_cancel_delete_failed", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{Status: "success", Message: "replication_policy_delete_cancelled"})
	}
}

// @Summary List Quarantined Replica Data
// @Description List diverged and orphaned replica datasets kept on every reachable node
// @Tags Cluster Replication
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[zelta.ReplicationQuarantineListing] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/quarantine [get]
func ReplicationQuarantine(zS *zelta.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !replicationServiceAvailable(c, zS) {
			return
		}
		listing, err := zS.ListReplicationQuarantine(c.Request.Context())
		if err != nil {
			writeReplicationInternalError(c, "replication_quarantine_list_failed", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[zelta.ReplicationQuarantineListing]{
			Status: "success", Message: "replication_quarantine_listed", Data: listing,
		})
	}
}

// @Summary Purge Quarantined Replica Data
// @Description Destroy one quarantined dataset tree on the node that holds it
// @Tags Cluster Replication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body clusterHandlers.ReplicationQuarantinePurgeRequest true "Dataset To Purge"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /cluster/replication/quarantine/purge [post]
func PurgeReplicationQuarantine(zS *zelta.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !replicationServiceAvailable(c, zS) {
			return
		}
		var req ReplicationQuarantinePurgeRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			writeClusterJSONBindError(c, err, "invalid_request")
			return
		}
		if err := zS.PurgeReplicationQuarantine(c.Request.Context(), req.NodeID, req.Dataset); err != nil {
			writeReplicationPolicyError(c, "replication_quarantine_purge_failed", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{Status: "success", Message: "replication_quarantine_purged"})
	}
}
