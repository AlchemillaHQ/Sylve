// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package networkHandlers

import (
	"net/http"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkService "github.com/alchemillahq/sylve/internal/services/network"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

func TestResetFirewallStates(t *testing.T) {
	for _, test := range []struct {
		name       string
		services   []models.AvailableService
		status     int
		code       string
		data       string
		connection string
		commands   []string
	}{
		{name: "closes the connection after a reset", services: []models.AvailableService{models.Firewall},
			status: http.StatusOK, data: `{"cleared":7}`, connection: "close", commands: []string{"/sbin/pfctl -F states"}},
		{name: "refuses while the firewall is off", status: http.StatusConflict, code: "firewall_not_enabled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := newNetworkHandlerTestDB(t, &models.BasicSettings{})
			if err := db.Create(&models.BasicSettings{Services: test.services}).Error; err != nil {
				t.Fatal(err)
			}
			var commands []string
			t.Cleanup(networkService.SetFirewallCommandForTest(func(command string, args ...string) (string, error) {
				commands = append(commands, command+" "+strings.Join(args, " "))
				return "7 states cleared\n", nil
			}))
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.POST("/network/firewall/states/reset", ResetFirewallStates(&networkService.Service{DB: db}))

			rr := performNetworkJSONRequest(t, router, http.MethodPost, "/network/firewall/states/reset", nil)
			response := testutil.DecodeJSONResponse[firewallTrafficHandlerResponse](t, rr)
			if rr.Code != test.status || response.Error != test.code {
				t.Fatalf("status = %d error = %q, want %d %q", rr.Code, response.Error, test.status, test.code)
			}
			if test.data != "" && string(response.Data) != test.data {
				t.Fatalf("data = %s, want %s", response.Data, test.data)
			}
			if got := rr.Header().Get("Connection"); got != test.connection {
				t.Fatalf("Connection = %q, want %q", got, test.connection)
			}
			if strings.Join(commands, "\n") != strings.Join(test.commands, "\n") {
				t.Fatalf("commands = %q, want %q", commands, test.commands)
			}
		})
	}
}
