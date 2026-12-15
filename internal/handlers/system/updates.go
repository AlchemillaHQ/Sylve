// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package systemHandlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/services/hostupdates"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/gin-gonic/gin"
)

type hostUpdateService interface {
	Get(context.Context) (hostupdates.View, error)
	History(context.Context, int, int, string, string) (hostupdates.HistoryPage, error)
	GetRelease(context.Context) (hostupdates.ReleaseView, error)
	CheckRelease(context.Context) (hostupdates.ReleaseView, error)
	Start(context.Context, string, hostupdates.Request, string) (hostupdates.Job, error)
	Job(context.Context, uint) (hostupdates.Job, error)
	Logs(context.Context, uint, int64, int64) (hostupdates.LogChunk, error)
	Cancel(context.Context, uint) (hostupdates.Job, error)
	SetMonitoring(context.Context, hostupdates.Monitoring) (models.HostUpdateState, error)
	SetReleaseChannel(context.Context, string) (models.HostUpdateState, error)
}

func RegisterHostUpdateRoutes(group *gin.RouterGroup, service *hostupdates.Service) {
	group.GET("", GetHostUpdates(service))
	group.GET("/history", GetHostUpdateHistory(service))
	group.GET("/sylve/release", GetSylveRelease(service))
	group.POST("/sylve/release/check", CheckSylveRelease(service))
	group.POST("/actions/:action", StartHostUpdate(service))
	group.GET("/jobs/:id", GetHostUpdateJob(service, false))
	group.GET("/jobs/:id/logs", GetHostUpdateJob(service, true))
	group.POST("/jobs/:id/cancel", CancelHostUpdate(service))
	group.PUT("/monitoring", SetHostUpdateMonitoring(service))
	group.PUT("/sylve/channel", SetSylveReleaseChannel(service))
}

func updateResponse(c *gin.Context, value any, err error, status int) {
	if err == nil {
		c.JSON(status, internal.APIResponse[any]{Status: "success", Message: "host_updates", Data: value})
		return
	}
	code := hostupdates.ErrorCode(err)
	status = http.StatusInternalServerError
	switch {
	case code == "host_update_timeout":
		status = http.StatusGatewayTimeout
	case strings.HasPrefix(code, "pkg_"):
		status = http.StatusServiceUnavailable
	case strings.HasSuffix(code, "_not_found"):
		status = http.StatusNotFound
	case strings.HasPrefix(code, "invalid") || code == "too_many_packages" || code == "host_update_acknowledgement_required":
		status = http.StatusBadRequest
	case strings.HasPrefix(code, "host_") || strings.HasPrefix(code, "sylve_") || strings.HasPrefix(code, "release_") || strings.HasPrefix(code, "package_") || strings.HasPrefix(code, "standalone_") || strings.HasPrefix(code, "boot_environment_"):
		status = http.StatusConflict
	}
	text := pkgmanager.Redact(err.Error())
	if value, _, _ := strings.Cut(text, ":"); strings.TrimSpace(value) != code {
		text = code + ": " + text
	}
	c.JSON(status, internal.APIResponse[any]{Status: "error", Message: code, Error: text})
}

func jobID(c *gin.Context) (uint, error) {
	id, err := utils.ParamUint(c, "id")
	if err != nil {
		return 0, errors.New("invalid_job_id")
	}
	return id, nil
}

func GetHostUpdates(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, err := service.Get(c.Request.Context())
		updateResponse(c, value, err, http.StatusOK)
	}
}

func GetHostUpdateHistory(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, _ := strconv.Atoi(c.DefaultQuery("size", "100"))
		value, err := service.History(c.Request.Context(), page, size, c.Query("sort[0][field]"), c.Query("sort[0][dir]"))
		updateResponse(c, value, err, http.StatusOK)
	}
}

func GetSylveRelease(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		value, err := service.GetRelease(c.Request.Context())
		updateResponse(c, value, err, http.StatusOK)
	}
}

func CheckSylveRelease(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		value, err := service.CheckRelease(c.Request.Context())
		updateResponse(c, value, err, http.StatusOK)
	}
}

func StartHostUpdate(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request hostupdates.Request
		if err := c.ShouldBindJSON(&request); err != nil {
			var limit *http.MaxBytesError
			if errors.As(err, &limit) {
				c.JSON(http.StatusRequestEntityTooLarge, internal.APIResponse[any]{Status: "error", Message: "host_update_request_too_large"})
				return
			}
			updateResponse(c, nil, errors.New("invalid_host_update_request"), 0)
			return
		}
		job, err := service.Start(c.Request.Context(), c.Param("action"), request, c.GetString("Username"))
		if err == nil {
			c.Set("AuditAsyncJobID", job.ID)
			c.Set("AuditAsyncJobType", "host_update")
			c.Header("Location", fmt.Sprintf("../jobs/%d", job.ID))
		}
		updateResponse(c, job, err, http.StatusAccepted)
	}
}

func GetHostUpdateJob(service hostUpdateService, logs bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := jobID(c)
		if err != nil {
			updateResponse(c, nil, err, 0)
			return
		}
		if logs {
			offset, err := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 64)
			tail, tailErr := strconv.ParseInt(c.DefaultQuery("tail", "0"), 10, 64)
			if err != nil || tailErr != nil || offset < 0 || tail < 0 {
				updateResponse(c, nil, errors.New("invalid_log_offset"), 0)
				return
			}
			chunk, err := service.Logs(c.Request.Context(), id, offset, tail)
			updateResponse(c, chunk, err, http.StatusOK)
			return
		}
		job, err := service.Job(c.Request.Context(), id)
		updateResponse(c, job, err, http.StatusOK)
	}
}

func CancelHostUpdate(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := jobID(c)
		if err != nil {
			updateResponse(c, nil, err, 0)
			return
		}
		job, err := service.Cancel(c.Request.Context(), id)
		updateResponse(c, job, err, http.StatusAccepted)
	}
}

func SetHostUpdateMonitoring(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request hostupdates.Monitoring
		if c.ShouldBindJSON(&request) != nil {
			updateResponse(c, nil, errors.New("invalid_host_update_request"), 0)
			return
		}
		state, err := service.SetMonitoring(c.Request.Context(), request)
		updateResponse(c, state, err, http.StatusOK)
	}
}

func SetSylveReleaseChannel(service hostUpdateService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request struct {
			Channel string `json:"channel"`
		}
		if c.ShouldBindJSON(&request) != nil {
			updateResponse(c, nil, errors.New("invalid_host_update_request"), 0)
			return
		}
		state, err := service.SetReleaseChannel(c.Request.Context(), request.Channel)
		updateResponse(c, state, err, http.StatusOK)
	}
}
