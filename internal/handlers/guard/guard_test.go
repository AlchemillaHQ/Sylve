// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guardHandlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	"github.com/alchemillahq/sylve/internal/services/guard"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

func newGuardRouter(t *testing.T) (*gin.Engine, *guard.Service) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testutil.NewSQLiteTestDB(t,
		&models.BasicSettings{},
		&guardModels.GuardSettings{},
		&guardModels.GuardProtection{},
		&guardModels.GuardBan{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Guard}}).Error; err != nil {
		t.Fatal(err)
	}
	service := guard.NewService(db)
	if err := service.Rebuild(); err != nil {
		t.Fatal(err)
	}
	sshOff := guard.ProtectionInput{MaxFailures: 5, FindTime: 600, BanTime: 3600, MaxBanTime: 3600, Scope: guardModels.ScopePorts}
	if err := service.UpdateProtection(guardModels.ProtectionSSH, sshOff); err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"10.10.30.0/24"}); err != nil {
		t.Fatal(err)
	}
	router.POST("/auth/login", RejectBanned(service), func(c *gin.Context) { c.Status(http.StatusOK) })
	router.POST("/guard/bans", CreateBan(service))
	router.DELETE("/guard/bans/:id", DeleteBan(service))
	return router, service
}

func signIn(router *gin.Engine, remoteAddr, forwardedFor string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	request.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func ban(t *testing.T, router *gin.Engine, body BanRequest) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/guard/bans", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRejectBannedRefusesBannedClients(t *testing.T) {
	router, _ := newGuardRouter(t)
	if rr := ban(t, router, BanRequest{Protection: "sylve", Address: "203.0.113.7", Duration: 3600}); rr.Code != http.StatusCreated {
		t.Fatalf("ban: %d %s", rr.Code, rr.Body)
	}
	if rr := ban(t, router, BanRequest{Protection: "sylve", Address: "198.51.100.0/24"}); rr.Code != http.StatusCreated {
		t.Fatalf("ban: %d %s", rr.Code, rr.Body)
	}

	tests := []struct {
		name         string
		remoteAddr   string
		forwardedFor string
		status       int
		retryAfter   string
	}{
		{"banned client", "203.0.113.7:4000", "", http.StatusTooManyRequests, "3600"},
		{"banned until removed", "198.51.100.9:4000", "", http.StatusTooManyRequests, ""},
		{"banned client behind a trusted proxy", "10.10.30.2:4000", "203.0.113.7", http.StatusTooManyRequests, "3600"},
		{"other client", "203.0.113.8:4000", "", http.StatusOK, ""},
		{"untrusted client claiming another address", "203.0.113.8:4000", "203.0.113.7", http.StatusOK, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rr := signIn(router, test.remoteAddr, test.forwardedFor)
			if rr.Code != test.status || rr.Header().Get("Retry-After") != test.retryAfter {
				t.Fatalf("got %d Retry-After %q, want %d %q", rr.Code, rr.Header().Get("Retry-After"), test.status, test.retryAfter)
			}
			if test.status == http.StatusTooManyRequests {
				response := testutil.DecodeJSONResponse[internal.APIResponse[any]](t, rr)
				if response.Message != "guard_banned" {
					t.Fatalf("got message %q", response.Message)
				}
			}
		})
	}
}

func TestGuardHandlersReportErrorCodes(t *testing.T) {
	router, _ := newGuardRouter(t)
	tests := []struct {
		body    BanRequest
		status  int
		message string
	}{
		{BanRequest{Protection: "sylve", Address: "nope"}, http.StatusBadRequest, "guard_address_invalid"},
		{BanRequest{Protection: "telnet", Address: "203.0.113.7"}, http.StatusNotFound, "guard_protection_not_found"},
		{BanRequest{Protection: "ssh", Address: "203.0.113.7"}, http.StatusConflict, "guard_protection_disabled"},
		{BanRequest{Protection: "sylve", Address: "127.0.0.1"}, http.StatusConflict, "guard_address_loopback"},
	}
	for _, test := range tests {
		rr := ban(t, router, test.body)
		response := testutil.DecodeJSONResponse[internal.APIResponse[any]](t, rr)
		if rr.Code != test.status || response.Message != test.message {
			t.Errorf("%+v: got %d %q, want %d %q", test.body, rr.Code, response.Message, test.status, test.message)
		}
	}

	rr := ban(t, router, BanRequest{Protection: "sylve", Address: "127.0.0.1"})
	response := testutil.DecodeJSONResponse[internal.APIResponse[map[string]string]](t, rr)
	if response.Data["match"] != "127.0.0.0/8" {
		t.Fatalf("expected the loopback network to be named, got %+v", response)
	}

	for path, want := range map[string]int{"/guard/bans/0": http.StatusBadRequest, "/guard/bans/99": http.StatusNotFound} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, path, nil))
		if recorder.Code != want {
			t.Errorf("DELETE %s: got %d, want %d", path, recorder.Code, want)
		}
	}
}
