// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package networkHandlers

import (
	"errors"
	"net/http"

	"github.com/alchemillahq/sylve/internal"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/network"
	"github.com/gin-gonic/gin"
)

func bindDHCPConfigJSON(c *gin.Context, destination any) bool {
	if err := c.ShouldBindJSON(destination); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			c.JSON(http.StatusRequestEntityTooLarge, internal.APIResponse[any]{
				Status:  "error",
				Message: "dhcp_config_request_too_large",
				Error:   "dhcp_config_request_too_large",
				Data:    nil,
			})
			return false
		}

		c.JSON(http.StatusBadRequest, internal.APIResponse[any]{
			Status:  "error",
			Message: "invalid_request",
			Error:   "invalid_dhcp_config_request",
			Data:    nil,
		})
		return false
	}
	return true
}

func dhcpErrorStatus(err error) int {
	switch {
	case errors.Is(err, network.ErrInvalidDHCPConfig),
		errors.Is(err, network.ErrInvalidDHCPRange),
		errors.Is(err, network.ErrInvalidDHCPLease):
		return http.StatusBadRequest
	case errors.Is(err, network.ErrDHCPRangeNotFound),
		errors.Is(err, network.ErrDHCPLeaseNotFound):
		return http.StatusNotFound
	case errors.Is(err, network.ErrDHCPConfigConflict),
		errors.Is(err, network.ErrDHCPRangeConflict),
		errors.Is(err, network.ErrDHCPLeaseConflict):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func writeDHCPError(c *gin.Context, message string, code string, err error) {
	status := dhcpErrorStatus(err)
	if status == http.StatusInternalServerError {
		logger.L.Error().Err(err).Str("operation", message).Msg("dhcp_request_failed")
	}
	var data any
	if reason := network.DHCPServiceFailureReason(err); reason != "" {
		data = gin.H{"reason": reason}
	}
	c.JSON(status, internal.APIResponse[any]{
		Status:  "error",
		Message: message,
		Error:   code,
		Data:    data,
	})
}

func writeDHCPConfigError(c *gin.Context, err error) {
	writeDHCPError(c, "failed_to_save_dhcp_config", network.DHCPConfigErrorCode(err), err)
}

// @Summary Get DHCP configuration
// @Description Retrieve the current singleton DHCP configuration
// @Tags Network
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[networkModels.DHCPConfig] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /network/dhcp/config [get]
func GetDHCPConfig(svc *network.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		config, err := svc.GetConfig()
		if err != nil {
			logger.L.Error().Err(err).Msg("dhcp_config_retrieval_failed")
			c.JSON(http.StatusInternalServerError, internal.APIResponse[any]{
				Status:  "error",
				Message: "failed_to_get_dhcp_config",
				Error:   "dhcp_config_retrieval_failed",
				Data:    nil,
			})
			return
		}

		c.JSON(http.StatusOK, internal.APIResponse[*networkModels.DHCPConfig]{
			Status:  "success",
			Message: "dhcp_config_retrieved",
			Error:   "",
			Data:    config,
		})
	}
}

// @Summary Update DHCP configuration
// @Description Replace and apply the current singleton DHCP configuration
// @Tags Network
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body networkServiceInterfaces.ModifyDHCPConfigRequest true "Modify DHCP Config Request"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /network/dhcp/config [put]
func ModifyDHCPConfig(svc *network.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req networkServiceInterfaces.ModifyDHCPConfigRequest
		if !bindDHCPConfigJSON(c, &req) {
			return
		}

		if err := svc.SaveConfig(&req); err != nil {
			writeDHCPConfigError(c, err)
			return
		}

		c.JSON(http.StatusOK, internal.APIResponse[any]{
			Status:  "success",
			Message: "dhcp_config_saved",
			Error:   "",
			Data:    nil,
		})
	}
}
