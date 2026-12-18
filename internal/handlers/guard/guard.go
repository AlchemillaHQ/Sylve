// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guardHandlers

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/services/guard"
	"github.com/gin-gonic/gin"

	_ "github.com/alchemillahq/sylve/internal/db/models/guard"
)

type SettingsRequest struct {
	NeverBan   []string `json:"neverBan"`
	IPv6Prefix int      `json:"ipv6Prefix"`
}

type BanRequest struct {
	Protection string `json:"protection"`
	Address    string `json:"address"`
	Duration   int    `json:"duration"`
}

func errorStatus(err error) int {
	switch {
	case errors.Is(err, guard.ErrInvalid):
		return http.StatusBadRequest
	case errors.Is(err, guard.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, guard.ErrConflict):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func writeError(c *gin.Context, err error, fallback string) {
	message := guard.ErrorCode(err)
	if message == "" {
		message = fallback
	}
	var data any
	if match := guard.ErrorMatch(err); match != "" {
		data = map[string]string{"match": match}
	}
	c.JSON(errorStatus(err), internal.APIResponse[any]{
		Status:  "error",
		Message: message,
		Error:   err.Error(),
		Data:    data,
	})
}

func writeSuccess(c *gin.Context, status int, message string, data any) {
	c.JSON(status, internal.APIResponse[any]{
		Status:  "success",
		Message: message,
		Error:   "",
		Data:    data,
	})
}

func bindJSON(c *gin.Context, request any) bool {
	if err := c.ShouldBindJSON(request); err != nil {
		c.JSON(http.StatusBadRequest, internal.APIResponse[any]{
			Status:  "error",
			Message: "invalid_request",
			Error:   err.Error(),
			Data:    nil,
		})
		return false
	}
	return true
}

func RejectBanned(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		remaining, banned := guardService.SignInBlocked(c.ClientIP())
		if !banned {
			c.Next()
			return
		}
		if remaining > 0 {
			c.Header("Retry-After", strconv.Itoa(int(math.Ceil(remaining.Seconds()))))
		}
		c.AbortWithStatusJSON(http.StatusTooManyRequests, internal.APIResponse[any]{
			Status:  "error",
			Message: "guard_banned",
			Error:   "guard_banned",
			Data:    nil,
		})
	}
}

// @Summary Get Guard settings
// @Description Retrieve Guard's settings: the addresses and networks that are never banned and the IPv6 prefix bans cover, with whether Guard is running, its last error, and any trusted proxies too wide to all be proxies (broadTrustedProxies)
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[guardModels.GuardSettings] "Success"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/config [get]
func GetSettings(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := guardService.GetSettings()
		if err != nil {
			writeError(c, err, "failed_to_get_guard_settings")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_settings_retrieved", settings)
	}
}

// @Summary Update Guard settings
// @Description Update the never-ban list and the IPv6 prefix that failures and bans cover. Rejected input returns guard_never_ban_invalid or guard_ipv6_prefix_invalid.
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body SettingsRequest true "Guard settings"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/config [put]
func SetSettings(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request SettingsRequest
		if !bindJSON(c, &request) {
			return
		}
		if err := guardService.SetSettings(request.NeverBan, request.IPv6Prefix); err != nil {
			writeError(c, err, "failed_to_set_guard_settings")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_settings_updated", nil)
	}
}

// @Summary List Guard protections
// @Description List the Sylve sign-in and SSH protections with their limits, the ports their bans cover, how many bans are in force, when they last counted a failure and any problem stopping them from working (auth_log_missing or auth_log_unreadable)
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[[]guardModels.GuardProtection] "Success"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/protections [get]
func ListProtections(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		protections, err := guardService.ListProtections()
		if err != nil {
			writeError(c, err, "failed_to_list_guard_protections")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_protections_retrieved", protections)
	}
}

// @Summary Update a Guard protection
// @Description Update a protection's limits. Times are in seconds. Rejected input returns guard_max_failures_invalid, guard_find_time_invalid, guard_ban_time_invalid, guard_max_ban_time_invalid or guard_scope_invalid.
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param name path string true "Protection name (sylve or ssh)"
// @Param request body guard.ProtectionInput true "Protection"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/protections/{name} [put]
func UpdateProtection(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request guard.ProtectionInput
		if !bindJSON(c, &request) {
			return
		}
		if err := guardService.UpdateProtection(c.Param("name"), request); err != nil {
			writeError(c, err, "failed_to_update_guard_protection")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_protection_updated", nil)
	}
}

// @Summary List Guard bans
// @Description List the bans in force for the protections that are on, newest first. expiresAt is null for a ban that lasts until it's removed.
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[[]guardModels.GuardBan] "Success"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/bans [get]
func ListBans(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		bans, err := guardService.ListBans()
		if err != nil {
			writeError(c, err, "failed_to_list_guard_bans")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_bans_retrieved", bans)
	}
}

// @Summary Ban an address
// @Description Ban an address or network for one protection. duration is in seconds, and 0 bans it until it's removed. Rejected input returns guard_address_invalid, guard_duration_invalid, guard_protection_not_found or guard_protection_disabled. An address that's never banned returns guard_address_loopback, guard_address_this_node, guard_address_cluster_peer, guard_address_never_banned or guard_address_trusted_proxy (Sylve sign-ins only), with the entry it overlaps in data.match. A trusted proxy banned from SSH is blocked only on SSH's ports, even when the scope is all traffic.
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body BanRequest true "Ban"
// @Success 201 {object} internal.APIResponse[guardModels.GuardBan] "Created"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/bans [post]
func CreateBan(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request BanRequest
		if !bindJSON(c, &request) {
			return
		}
		ban, err := guardService.CreateBan(request.Protection, request.Address, request.Duration)
		if err != nil {
			writeError(c, err, "failed_to_create_guard_ban")
			return
		}
		writeSuccess(c, http.StatusCreated, "guard_ban_created", ban)
	}
}

// @Summary Remove a ban
// @Description Lift a ban and forget the address's earlier offences
// @Tags Guard
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path int true "Ban ID"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /guard/bans/{id} [delete]
func DeleteBan(guardService *guard.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, strconv.IntSize)
		if err != nil || id == 0 {
			c.JSON(http.StatusBadRequest, internal.APIResponse[any]{
				Status:  "error",
				Message: "invalid_ban_id",
				Error:   "ban ID must be a positive integer",
				Data:    nil,
			})
			return
		}
		if err := guardService.DeleteBan(uint(id)); err != nil {
			writeError(c, err, "failed_to_delete_guard_ban")
			return
		}
		writeSuccess(c, http.StatusOK, "guard_ban_deleted", nil)
	}
}
