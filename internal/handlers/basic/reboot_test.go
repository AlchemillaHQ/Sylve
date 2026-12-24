// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package basicHandlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/services/power"
	"github.com/gin-gonic/gin"
)

type rebootDrainStub struct {
	calls    []string
	blockers []power.Blocker
}

func (s *rebootDrainStub) Start(_ context.Context, action, source, requestedBy string) (power.Operation, error) {
	s.calls = append(s.calls, action+":"+source+":"+requestedBy)
	if len(s.blockers) > 0 {
		return power.Operation{}, &power.BlockedError{Blockers: s.blockers}
	}
	return power.Operation{PowerOperation: models.PowerOperation{ID: 3}}, nil
}

func TestRebootOfASetUpNodeDrainsGuests(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rebootDrainStub{}
	settings := func() (models.BasicSettings, error) {
		return models.BasicSettings{Initialized: true, Restarted: true}, nil
	}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("Username", "alice") })
	router.POST("/reboot", rebootSystem(nil, stub, func() bool { return false }, settings))

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/reboot", nil))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"message":"system_reboot_initiated"`) {
		t.Fatalf("reboot: %d %s", response.Code, response.Body)
	}
	if len(stub.calls) != 1 || stub.calls[0] != "reboot:user:alice" {
		t.Fatalf("drain calls = %v", stub.calls)
	}

	stub.blockers = []power.Blocker{{Kind: power.BlockerBackupRunning, Message: "A backup is running"}}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/reboot", nil))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"blockers"`) {
		t.Fatalf("blocked reboot: %d %s", response.Code, response.Body)
	}
}

func TestRebootRefusesWhenSettingsCantBeRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rebootDrainStub{}
	settings := func() (models.BasicSettings, error) {
		return models.BasicSettings{}, errors.New("database is locked")
	}
	router := gin.New()
	router.POST("/reboot", rebootSystem(nil, stub, func() bool { return false }, settings))

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/reboot", nil))
	if response.Code != http.StatusInternalServerError || len(stub.calls) != 0 {
		t.Fatalf("reboot with unreadable settings: %d %s, drain calls %v", response.Code, response.Body, stub.calls)
	}
}
