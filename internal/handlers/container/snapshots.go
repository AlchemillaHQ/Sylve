// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package containerHandlers

import (
	"fmt"
	"net/http"
	"strconv"

	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"

	_ "github.com/alchemillahq/sylve/internal"
	_ "github.com/alchemillahq/sylve/internal/db/models/container"

	"github.com/gin-gonic/gin"
)

func parseSnapshotID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("snapshotId"), 10, 32)
	if err != nil || id == 0 {
		fail(c, http.StatusBadRequest, "invalid_snapshot_id", fmt.Errorf("snapshot ID must be a positive integer"))
		return 0, false
	}
	return uint(id), true
}

// @Summary List container snapshots
// @Description List the snapshots a container is in; a stack's snapshots hold all its containers
// @Tags Container
// @Produce json
// @Security BearerAuth
// @Param ocid path int true "Container ID"
// @Success 200 {object} internal.APIResponse[[]containerModels.Snapshot] "Success"
// @Router /container/{ocid}/snapshots [get]
func ListContainerSnapshots(service containerServiceInterfaces.ContainerServiceInterface) gin.HandlerFunc {
	return func(c *gin.Context) {
		ocid, ok := parseOCID(c)
		if !ok {
			return
		}
		snapshots, err := service.ListSnapshots(c.Request.Context(), ocid)
		if err != nil {
			failService(c, "failed_to_list_container_snapshots", err)
			return
		}
		respond(c, http.StatusOK, "container_snapshots_listed", snapshots)
	}
}

// @Summary List what a container backup covers
// @Description The containers and datasets a backup of this container includes (its whole stack if it's in one), and the mounts it leaves out
// @Tags Container
// @Produce json
// @Security BearerAuth
// @Param ocid path int true "Container ID"
// @Success 200 {object} internal.APIResponse[containerServiceInterfaces.BackupSources] "Success"
// @Failure 404 {object} internal.APIResponse[any] "Container not found"
// @Router /container/{ocid}/backup-sources [get]
func ContainerBackupSources(service containerServiceInterfaces.BackupService) gin.HandlerFunc {
	return func(c *gin.Context) {
		ocid, ok := parseOCID(c)
		if !ok {
			return
		}
		sources, err := service.BackupSources(c.Request.Context(), ocid)
		if err != nil {
			failService(c, "failed_to_list_container_backup_sources", err)
			return
		}
		respond(c, http.StatusOK, "container_backup_sources_listed", sources)
	}
}

// @Summary Take a container snapshot
// @Description Queue a snapshot of a container's volumes and settings, with its whole stack if it's in one
// @Tags Container
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param ocid path int true "Container ID"
// @Param request body containerServiceInterfaces.SnapshotRequest true "Snapshot"
// @Success 202 {object} internal.APIResponse[TaskResponse] "Accepted"
// @Router /container/{ocid}/snapshots [post]
func CreateContainerSnapshot(lifecycleService lifecycleRequester) gin.HandlerFunc {
	return func(c *gin.Context) {
		ocid, ok := parseOCID(c)
		if !ok {
			return
		}
		var req containerServiceInterfaces.SnapshotRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, "invalid_request_data", err)
			return
		}
		queueTask(c, lifecycleService, ocid, "snapshot", req)
	}
}

// @Summary Roll a container back to a snapshot
// @Description Queue a rollback of a container, or its whole stack, to a snapshot; newer snapshots are destroyed
// @Tags Container
// @Produce json
// @Security BearerAuth
// @Param ocid path int true "Container ID"
// @Param snapshotId path int true "Snapshot ID"
// @Success 202 {object} internal.APIResponse[TaskResponse] "Accepted"
// @Router /container/{ocid}/snapshots/{snapshotId}/rollback [post]
func RollbackContainerSnapshot(lifecycleService lifecycleRequester) gin.HandlerFunc {
	return func(c *gin.Context) {
		ocid, ok := parseOCID(c)
		if !ok {
			return
		}
		id, ok := parseSnapshotID(c)
		if !ok {
			return
		}
		queueTask(c, lifecycleService, ocid, "rollback", containerServiceInterfaces.SnapshotIDRequest{SnapshotID: id})
	}
}

// @Summary Delete a container snapshot
// @Description Queue deletion of a container snapshot
// @Tags Container
// @Produce json
// @Security BearerAuth
// @Param ocid path int true "Container ID"
// @Param snapshotId path int true "Snapshot ID"
// @Success 202 {object} internal.APIResponse[TaskResponse] "Accepted"
// @Router /container/{ocid}/snapshots/{snapshotId} [delete]
func DeleteContainerSnapshot(lifecycleService lifecycleRequester) gin.HandlerFunc {
	return func(c *gin.Context) {
		ocid, ok := parseOCID(c)
		if !ok {
			return
		}
		id, ok := parseSnapshotID(c)
		if !ok {
			return
		}
		queueTask(c, lifecycleService, ocid, "delete-snapshot", containerServiceInterfaces.SnapshotIDRequest{SnapshotID: id})
	}
}
