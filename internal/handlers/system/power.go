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
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	authSvc "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/power"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type powerService interface {
	Status(context.Context) (power.Status, error)
	PreflightWith(context.Context, power.PreflightRequest) (power.Preflight, error)
	StartWith(context.Context, power.StartRequest) (power.Operation, error)
	Get(context.Context, uint) (power.Operation, error)
	History(context.Context, int, int, string, string) (power.HistoryPage, error)
	ForceStop(uint) error
	Cancel(uint) error
	Resume(uint, string) error
	StartGuests(context.Context, uint, string, func(string, uint) bool) ([]power.StartedGuest, error)
	ExitMaintenanceFor(context.Context, string, string, func(string) bool) error
}

type PowerActionRequest struct {
	Action        string                 `json:"action"`
	Maintenance   bool                   `json:"maintenance,omitempty"`
	ExitAfterBoot bool                   `json:"exitAfterBoot,omitempty"`
	Reason        string                 `json:"reason,omitempty"`
	Guests        []power.GuestPlacement `json:"guests,omitempty"`
}

type MaintenanceRequest struct {
	Reason string `json:"reason"`
}

type MaintenanceExitRequest struct {
	NodeID string `json:"nodeId,omitempty"`
}

type PowerDecisionRequest struct {
	Decision string `json:"decision"`
}

func RegisterPowerRoutes(group *gin.RouterGroup, service powerService, authService *authSvc.Service) {
	group.GET("", GetPowerStatus(service))
	group.POST("/preflight", PreflightPower(service))
	group.GET("/operations", ListPowerOperations(service))
	group.POST("/operations", StartPowerOperation(service, authService))
	group.GET("/operations/:id", GetPowerOperation(service))
	group.POST("/operations/:id/force-stop", ForceStopPowerOperation(service))
	group.POST("/operations/:id/cancel", CancelPowerOperation(service))
	group.POST("/operations/:id/resume", ResumePowerOperation(service))
	group.POST("/operations/:id/start-guests", StartPowerGuests(service, authService))
	group.POST("/maintenance/enter", EnterMaintenance(service))
	group.POST("/maintenance/exit", ExitMaintenance(service, authService))
}

var powerErrorStatuses = []struct {
	err    error
	status int
}{
	{power.ErrMaintenanceReasonTooLong, http.StatusBadRequest},
	{clusterModels.ErrNodeAlreadyInMaintenance, http.StatusConflict},
	{clusterModels.ErrNodeNotInMaintenance, http.StatusConflict},
	{clusterModels.ErrMaintenanceNeedsCluster, http.StatusConflict},
	{cluster.ErrClusterProtocolOutdated, http.StatusConflict},
	{power.ErrMaintenanceNodeUnknown, http.StatusNotFound},
	{power.ErrMaintenanceNodeOnline, http.StatusConflict},
	{power.ErrMaintenanceExitNotPermitted, http.StatusForbidden},
	{power.ErrInvalidPlacement, http.StatusBadRequest},
	{power.ErrMigrationNotAllowed, http.StatusForbidden},
	{power.ErrInvalidAction, http.StatusBadRequest},
	{power.ErrInvalidDecision, http.StatusBadRequest},
	{power.ErrUnsupported, http.StatusConflict},
	{power.ErrInProgress, http.StatusConflict},
	{power.ErrNotActive, http.StatusConflict},
	{power.ErrNotCancellable, http.StatusConflict},
	{power.ErrNoDecisionPending, http.StatusConflict},
	{power.ErrStillRunning, http.StatusConflict},
	{power.ErrNotDraining, http.StatusConflict},
}

func powerResponse(c *gin.Context, value any, err error, status int) {
	if err == nil {
		c.JSON(status, internal.APIResponse[any]{Status: "success", Message: "host_power", Data: value})
		return
	}
	var blocked *power.BlockedError
	if errors.As(err, &blocked) {
		c.JSON(http.StatusConflict, internal.APIResponse[any]{Status: "error", Message: blocked.Error(), Error: blocked.Error(), Data: gin.H{"blockers": blocked.Blockers}})
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, internal.APIResponse[any]{Status: "error", Message: "power_operation_not_found", Error: "power_operation_not_found"})
		return
	}
	message := err.Error()
	status = http.StatusInternalServerError
	for _, known := range powerErrorStatuses {
		if errors.Is(err, known.err) {
			message, status = known.err.Error(), known.status
			break
		}
	}
	c.JSON(status, internal.APIResponse[any]{Status: "error", Message: message, Error: err.Error()})
}

func powerOperationID(c *gin.Context) (uint, bool) {
	id, err := utils.ParamUint(c, "id")
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, internal.APIResponse[any]{Status: "error", Message: "invalid_power_operation_id", Error: "invalid_power_operation_id"})
		return 0, false
	}
	return id, true
}

// @Summary Get Host Power Status
// @Description Whether this node can be rebooted or shut down from Sylve, the running power operation if any, and the console shutdown settings
// @Tags System
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[power.Status] "Success"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /system/power [get]
func GetPowerStatus(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, err := service.Status(c.Request.Context())
		powerResponse(c, value, err, http.StatusOK)
	}
}

// @Summary Check A Host Power Action
// @Description List the guests that would be stopped, handed off or migrated, in order, and anything that blocks the action right now. With maintenance, each protected guest lists the nodes it can be handed to, and targetNodes lists the nodes guests can migrate to.
// @Tags System
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body PowerActionRequest true "reboot, poweroff or maintenance"
// @Success 200 {object} internal.APIResponse[power.Preflight] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Router /system/power/preflight [post]
func PreflightPower(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request PowerActionRequest
		if c.ShouldBindJSON(&request) != nil {
			powerResponse(c, nil, power.ErrInvalidAction, 0)
			return
		}
		switch request.Action {
		case models.PowerActionReboot, models.PowerActionPoweroff, models.PowerActionMaintenance:
		default:
			powerResponse(c, nil, power.ErrInvalidAction, 0)
			return
		}
		value, err := service.PreflightWith(c.Request.Context(), power.PreflightRequest{Action: request.Action, Maintenance: request.Maintenance})
		powerResponse(c, value, err, http.StatusOK)
	}
}

// @Summary List Host Power Operations
// @Description Reboots, shutdowns and guest drains on this node, one page at a time, newest first unless sorted otherwise
// @Tags System
// @Produce json
// @Security BearerAuth
// @Param page query int false "Page, from 1"
// @Param size query int false "Operations per page (1-500, default 100)"
// @Param sort[0][field] query string false "id, action, status, requestedBy, createdAt, startedAt or finishedAt"
// @Param sort[0][dir] query string false "asc or desc"
// @Success 200 {object} internal.APIResponse[power.HistoryPage] "Success"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Router /system/power/operations [get]
func ListPowerOperations(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		size, _ := strconv.Atoi(c.DefaultQuery("size", "100"))
		value, err := service.History(c.Request.Context(), page, size, c.Query("sort[0][field]"), c.Query("sort[0][dir]"))
		powerResponse(c, value, err, http.StatusOK)
	}
}

// @Summary Reboot, Shut Down Or Maintain The Host
// @Description Stop every guest on this node in reverse start order, then reboot or power off the host. With maintenance (or action "maintenance"), first mark the node as in maintenance, move cluster leadership away, hand protected guests to other nodes and migrate the guests listed with plan "migrate" (needs Guest.Migrate on each). Refused with the blockers when something is still running.
// @Tags System
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body PowerActionRequest true "reboot, poweroff or maintenance, with maintenance options"
// @Success 202 {object} internal.APIResponse[power.Operation] "Accepted"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Blocked or already running"
// @Router /system/power/operations [post]
func StartPowerOperation(service powerService, authService *authSvc.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request PowerActionRequest
		if c.ShouldBindJSON(&request) != nil {
			powerResponse(c, nil, power.ErrInvalidAction, 0)
			return
		}
		start := power.StartRequest{
			Action: request.Action, Source: models.PowerSourceUser, RequestedBy: c.GetString("Username"),
			Maintenance: request.Maintenance, ExitAfterBoot: request.ExitAfterBoot, Reason: request.Reason, Placements: request.Guests,
		}
		if slices.ContainsFunc(request.Guests, func(guest power.GuestPlacement) bool { return guest.Plan == models.PowerGuestPlanMigrate }) {
			can, ok := middleware.Checker(c, authService)
			if !ok {
				return
			}
			start.CanMigrate = func(guestType string, guestID uint) bool {
				return can(fmt.Sprintf("/%s/%d", guestType, guestID), authSvc.GuestMigrate)
			}
		}
		startPowerOperation(c, service, start)
	}
}

func startPowerOperation(c *gin.Context, service powerService, request power.StartRequest) {
	op, err := service.StartWith(c.Request.Context(), request)
	if err == nil {
		c.Set("AuditAsyncJobID", op.ID)
		c.Set("AuditAsyncJobType", "host_power")
		c.Header("Location", fmt.Sprintf("operations/%d", op.ID))
	}
	powerResponse(c, op, err, http.StatusAccepted)
}

// @Summary Get A Host Power Operation
// @Description The operation with every guest it stopped or is stopping
// @Tags System
// @Produce json
// @Security BearerAuth
// @Param id path int true "Operation ID"
// @Success 200 {object} internal.APIResponse[power.Operation] "Success"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Router /system/power/operations/{id} [get]
func GetPowerOperation(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := powerOperationID(c)
		if !ok {
			return
		}
		value, err := service.Get(c.Request.Context(), id)
		powerResponse(c, value, err, http.StatusOK)
	}
}

// @Summary Force-Stop The Remaining Guests
// @Description Stop waiting for guests to shut down and power off the ones still running
// @Tags System
// @Produce json
// @Security BearerAuth
// @Param id path int true "Operation ID"
// @Success 202 {object} internal.APIResponse[power.Operation] "Accepted"
// @Failure 409 {object} internal.APIResponse[any] "Not running"
// @Router /system/power/operations/{id}/force-stop [post]
func ForceStopPowerOperation(service powerService) gin.HandlerFunc {
	return powerOperationAction(service, service.ForceStop)
}

// @Summary Cancel A Host Power Operation
// @Description Stop before the next group of guests. Guests already stopped stay stopped. Not possible once the host command has run.
// @Tags System
// @Produce json
// @Security BearerAuth
// @Param id path int true "Operation ID"
// @Success 202 {object} internal.APIResponse[power.Operation] "Accepted"
// @Failure 409 {object} internal.APIResponse[any] "Not cancellable"
// @Router /system/power/operations/{id}/cancel [post]
func CancelPowerOperation(service powerService) gin.HandlerFunc {
	return powerOperationAction(service, service.Cancel)
}

// @Summary Decide How A Paused Operation Continues
// @Description After a guest couldn't be stopped: retry it, skip it, or abort the operation
// @Tags System
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "Operation ID"
// @Param request body PowerDecisionRequest true "retry, skip or abort"
// @Success 202 {object} internal.APIResponse[power.Operation] "Accepted"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 409 {object} internal.APIResponse[any] "No decision pending"
// @Router /system/power/operations/{id}/resume [post]
func ResumePowerOperation(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request PowerDecisionRequest
		if c.ShouldBindJSON(&request) != nil {
			powerResponse(c, nil, power.ErrInvalidDecision, 0)
			return
		}
		powerOperationAction(service, func(id uint) error { return service.Resume(id, request.Decision) })(c)
	}
}

func powerOperationAction(service powerService, action func(uint) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := powerOperationID(c)
		if !ok {
			return
		}
		if err := action(id); err != nil {
			powerResponse(c, nil, err, 0)
			return
		}
		value, err := service.Get(c.Request.Context(), id)
		powerResponse(c, value, err, http.StatusAccepted)
	}
}

// @Summary Start The Guests An Operation Stopped
// @Description Queue a start for every guest the operation found running, in startup order. Guests the caller can't power on are reported as permission_denied.
// @Tags System
// @Produce json
// @Security BearerAuth
// @Param id path int true "Operation ID"
// @Success 202 {object} internal.APIResponse[[]power.StartedGuest] "Accepted"
// @Failure 409 {object} internal.APIResponse[any] "Operation still running"
// @Router /system/power/operations/{id}/start-guests [post]
func StartPowerGuests(service powerService, authService *authSvc.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := powerOperationID(c)
		if !ok {
			return
		}
		can, ok := middleware.Checker(c, authService)
		if !ok {
			return
		}
		allowed := func(guestType string, guestID uint) bool {
			switch guestType {
			case taskModels.GuestTypeVM, taskModels.GuestTypeJail, taskModels.GuestTypeContainer:
				return can(fmt.Sprintf("/%s/%d", guestType, guestID), authSvc.GuestPowerMgmt)
			}
			return false
		}
		value, err := service.StartGuests(c.Request.Context(), id, c.GetString("Username"), allowed)
		powerResponse(c, value, err, http.StatusAccepted)
	}
}

// @Summary Put This Node Into Maintenance
// @Description Start a maintenance operation: mark this node as in maintenance across the cluster, hand cluster leadership to another node, hand protected guests to other nodes one at a time, then stop the remaining guests. While the node is in maintenance, failovers, failbacks and migrations don't pick it, forced promotion of the guests it owns is held back, crash recovery stands down, and guests can't be started or created on it. Same as POST /system/power/operations with action "maintenance".
// @Tags System
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body MaintenanceRequest false "Optional reason, up to 512 bytes"
// @Success 202 {object} internal.APIResponse[power.Operation] "Accepted"
// @Failure 400 {object} internal.APIResponse[any] "Reason too long"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Blocked (already in maintenance, a member runs an older Sylve, ...), not clustered, or another operation is running"
// @Router /system/power/maintenance/enter [post]
func EnterMaintenance(service powerService) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request MaintenanceRequest
		if c.Request.ContentLength != 0 && c.ShouldBindJSON(&request) != nil {
			c.JSON(http.StatusBadRequest, internal.APIResponse[any]{Status: "error", Message: "invalid_request", Error: "invalid_request"})
			return
		}
		startPowerOperation(c, service, power.StartRequest{
			Action: models.PowerActionMaintenance, Source: models.PowerSourceUser, RequestedBy: c.GetString("Username"), Reason: request.Reason,
		})
	}
}

// @Summary Take A Node Out Of Maintenance
// @Description Clear a node's maintenance mark. Without nodeId (or with this node's ID) it clears this node's mark, and guests set to start at boot that waited because Sylve started while the node was in maintenance start now. With another node's ID or hostname it clears that node's mark, which is only allowed while that node is offline (an online node is taken out of maintenance through /nodes/<host>/...); this needs Sys.PowerMgmt on that node too.
// @Tags System
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body MaintenanceExitRequest false "Optional node ID or hostname"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Unknown node"
// @Failure 409 {object} internal.APIResponse[any] "Not in maintenance, the other node is online, or a maintenance operation is running"
// @Router /system/power/maintenance/exit [post]
func ExitMaintenance(service powerService, authService *authSvc.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request MaintenanceExitRequest
		if c.Request.ContentLength != 0 && c.ShouldBindJSON(&request) != nil {
			c.JSON(http.StatusBadRequest, internal.APIResponse[any]{Status: "error", Message: "invalid_request", Error: "invalid_request"})
			return
		}
		var allowed func(string) bool
		if strings.TrimSpace(request.NodeID) != "" {
			can, ok := middleware.Checker(c, authService)
			if !ok {
				return
			}
			allowed = func(nodeID string) bool { return can("/nodes/"+nodeID, authSvc.SysPowerMgmt) }
		}
		err := service.ExitMaintenanceFor(c.Request.Context(), request.NodeID, c.GetString("Username"), allowed)
		powerResponse(c, nil, err, http.StatusOK)
	}
}
