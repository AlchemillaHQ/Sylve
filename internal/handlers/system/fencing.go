// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package systemHandlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/gin-gonic/gin"
)

type fencingService interface {
	ReplicationFencingStatus(context.Context) zelta.ReplicationFencingStatus
	TakeOverWatchdogd(context.Context) error
	StartFencingTest(context.Context) error
}

func RegisterFencingRoutes(group *gin.RouterGroup, service fencingService) {
	group.GET("", GetFencingStatus(service))
	group.POST("/watchdogd-takeover", TakeOverWatchdogd(service))
	group.POST("/test", StartFencingTest(service))
}

func fencingErrorStatus(err error) int {
	switch {
	case errors.Is(err, zelta.ErrFencingUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, zelta.ErrFencingTestNeedsMaintain), errors.Is(err, zelta.ErrFencingTestNodeArmed):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// @Summary Get Fencing Status
// @Description Report this node's watchdog fencing: the mode, the effective timeout, whether it is armed, and the last fencing test
// @Tags System
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[zelta.ReplicationFencingStatus] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Router /system/fencing [get]
func GetFencingStatus(service fencingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, internal.APIResponse[zelta.ReplicationFencingStatus]{
			Status:  "success",
			Message: "fencing_status",
			Data:    service.ReplicationFencingStatus(c.Request.Context()),
		})
	}
}

// @Summary Take Over From watchdogd
// @Description Stop and disable watchdogd(8) so Sylve's fence helper can own the watchdog
// @Tags System
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[zelta.ReplicationFencingStatus] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Fencing Unavailable"
// @Router /system/fencing/watchdogd-takeover [post]
func TakeOverWatchdogd(service fencingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := service.TakeOverWatchdogd(c.Request.Context()); err != nil {
			c.JSON(fencingErrorStatus(err), internal.APIResponse[any]{
				Status: "error", Message: "watchdogd_takeover_failed", Error: err.Error(),
			})
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[zelta.ReplicationFencingStatus]{
			Status:  "success",
			Message: "watchdogd_taken_over",
			Data:    service.ReplicationFencingStatus(c.Request.Context()),
		})
	}
}

// @Summary Test Fencing
// @Description Arm the watchdog without patting it, so the node resets within seconds; the result is recorded when Sylve starts again. The node must be in maintenance with no guests running
// @Tags System
// @Produce json
// @Security BearerAuth
// @Success 202 {object} internal.APIResponse[any] "Accepted"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Not In Maintenance Or Armed"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Fencing Unavailable"
// @Router /system/fencing/test [post]
func StartFencingTest(service fencingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := service.StartFencingTest(c.Request.Context()); err != nil {
			c.JSON(fencingErrorStatus(err), internal.APIResponse[any]{
				Status: "error", Message: "fencing_test_failed", Error: err.Error(),
			})
			return
		}
		c.JSON(http.StatusAccepted, internal.APIResponse[any]{
			Status: "success", Message: "fencing_test_started",
		})
	}
}
