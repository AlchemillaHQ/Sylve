// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package networkHandlers

import (
	"net/http"

	"github.com/alchemillahq/sylve/internal"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/services/network"
	"github.com/gin-gonic/gin"
)

type ListSwitchResponse struct {
	Standard []networkModels.StandardSwitch `json:"standard"`
	Manual   []networkModels.ManualSwitch   `json:"manual"`
}

// @Summary List network switches
// @Description List all configured standard and manual network switches. Manual switches include live VLAN-state availability and an observation error without failing the whole list. Both kinds include usedBy: the VMs (by RID), jails (by CTID), container networks and DHCP config/ranges using them, and for standard switches the static routes, firewall rules, Dynamic DNS entries, mDNS, Samba and WireGuard settings that name their interface. Entries the caller may not audit keep only their type.
// @Tags Network
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[ListSwitchResponse] "Success"
// @Failure 401 {object} internal.APIResponse[any] "Unauthorized"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /network/switch [get]
func ListSwitches(networkService *network.Service, authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		standardSwitches, err := networkService.GetStandardSwitches()
		if err != nil {
			logger.L.Error().Err(err).Msg("failed_to_list_standard_switches")
			c.JSON(http.StatusInternalServerError, internal.APIResponse[any]{
				Status:  "error",
				Message: "failed_to_get_switches",
				Error:   "network_switch_list_failed",
				Data:    nil,
			})
			return
		}

		manualSwitches, err := networkService.GetManualSwitches()
		if err != nil {
			logger.L.Error().Err(err).Msg("failed_to_list_manual_switches")
			c.JSON(http.StatusInternalServerError, internal.APIResponse[any]{
				Status:  "error",
				Message: "failed_to_get_switches",
				Error:   "network_switch_list_failed",
				Data:    nil,
			})
			return
		}
		standardSwitches, ok := middleware.Visible(c, authService, standardSwitches, auth.NetworkAudit, func(sw networkModels.StandardSwitch) string { return "/switch/" + sw.Name })
		if !ok {
			return
		}
		manualSwitches, ok = middleware.Visible(c, authService, manualSwitches, auth.NetworkAudit, func(sw networkModels.ManualSwitch) string { return "/switch/" + sw.Name })
		if !ok {
			return
		}
		can, ok := middleware.Checker(c, authService)
		if !ok {
			return
		}
		for index := range standardSwitches {
			hideSwitchUsage(standardSwitches[index].UsedBy, can)
		}
		for index := range manualSwitches {
			hideSwitchUsage(manualSwitches[index].UsedBy, can)
		}

		c.JSON(http.StatusOK, internal.APIResponse[ListSwitchResponse]{
			Status:  "success",
			Message: "switches_list",
			Error:   "",
			Data: ListSwitchResponse{
				Standard: standardSwitches,
				Manual:   manualSwitches,
			},
		})
	}
}

func hideSwitchUsage(usage []networkModels.SwitchUsage, can func(string, ...string) bool) {
	for index, use := range usage {
		path, privilege := middleware.NodePath(), auth.SysAudit
		if use.Type == "vm" || use.Type == "jail" {
			path, privilege = auth.GuestPath(use.Type, use.ID), auth.GuestAudit
		}
		if !can(path, privilege) {
			usage[index] = networkModels.SwitchUsage{Type: use.Type}
		}
	}
}
