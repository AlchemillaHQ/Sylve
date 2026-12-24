// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jailHandlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	"github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

type bootstrapHandlerStub struct {
	listResult   []jailServiceInterfaces.BootstrapEntry
	listErr      error
	createResult jailServiceInterfaces.BootstrapCreateResult
	createErr    error
	deleteResult jailServiceInterfaces.BootstrapDeleteResult
	deleteErr    error
	deletedPool  string
	deletedName  string
}

func (s *bootstrapHandlerStub) ListBootstraps(
	_ context.Context,
	_ string,
) ([]jailServiceInterfaces.BootstrapEntry, error) {
	return s.listResult, s.listErr
}

func (s *bootstrapHandlerStub) CreateBootstrap(
	_ context.Context,
	_ jailServiceInterfaces.BootstrapRequest,
) (jailServiceInterfaces.BootstrapCreateResult, error) {
	return s.createResult, s.createErr
}

func (s *bootstrapHandlerStub) DeleteBootstrap(
	_ context.Context,
	pool string,
	name string,
) (jailServiceInterfaces.BootstrapDeleteResult, error) {
	s.deletedPool = pool
	s.deletedName = name
	return s.deleteResult, s.deleteErr
}

func bootstrapTestRouter(service jailBootstrapService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/jail/bootstraps", ListBootstraps(service))
	router.POST("/jail/bootstraps", CreateBootstrap(service, nil))
	router.DELETE("/jail/bootstraps/:name", DeleteBootstrap(service, nil))
	return router
}

func TestBootstrapsNeedTemplateRightsOnTheirPool(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.User{}, &models.Migrations{},
		&clusterModels.ACLGrant{}, &clusterModels.ACLRole{}, &clusterModels.ACLGroup{})
	bob := models.User{Username: "bob", Source: "local"}
	for _, record := range []any{&bob, &models.Migrations{Name: "rbac_admin_grants"}, &clusterModels.ACLGrant{
		Path: "/storage/tank", SubjectType: clusterModels.ACLSubjectUser, Subject: "bob@sylve", Role: "DatastoreUser", Propagate: true,
	}} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	stub := &bootstrapHandlerStub{
		createResult: jailServiceInterfaces.BootstrapCreateResult{Outcome: "queued"},
		deleteResult: jailServiceInterfaces.BootstrapDeleteResult{Outcome: "deleted"},
	}
	service := &auth.Service{DB: db}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("UserID", bob.ID) })
	router.POST("/jail/bootstraps", CreateBootstrap(stub, service))
	router.DELETE("/jail/bootstraps/:name", DeleteBootstrap(stub, service))

	for _, tt := range []struct {
		method, target, body string
		want                 int
	}{
		{http.MethodPost, "/jail/bootstraps", `{"pool":"tank","major":15,"type":"base"}`, http.StatusAccepted},
		{http.MethodPost, "/jail/bootstraps", `{"pool":"zroot","major":15,"type":"base"}`, http.StatusForbidden},
		{http.MethodDelete, "/jail/bootstraps/15-0-Base?pool=tank", "", http.StatusOK},
		{http.MethodDelete, "/jail/bootstraps/15-0-Base?pool=zroot", "", http.StatusForbidden},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		if recorder.Code != tt.want {
			t.Errorf("%s %s %s: status %d, want %d", tt.method, tt.target, tt.body, recorder.Code, tt.want)
		}
	}
}

func TestListBootstrapsRequiresPool(t *testing.T) {
	recorder := httptest.NewRecorder()
	bootstrapTestRouter(&bootstrapHandlerStub{}).ServeHTTP(
		recorder,
		httptest.NewRequest(http.MethodGet, "/jail/bootstraps", nil),
	)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if response := testutil.DecodeJSONResponse[internal.APIResponse[json.RawMessage]](t, recorder); response.Message != "pool_required" {
		t.Fatalf("message = %q", response.Message)
	}
}

func TestCreateBootstrapReturnsDistinctQueuedAndCompletedOutcomes(t *testing.T) {
	for _, test := range []struct {
		name       string
		outcome    string
		status     string
		wantStatus int
		wantCode   string
	}{
		{name: "queued", outcome: "queued", status: "pending", wantStatus: http.StatusAccepted, wantCode: "bootstrap_queued"},
		{name: "completed", outcome: "already_completed", status: "completed", wantStatus: http.StatusOK, wantCode: "bootstrap_already_completed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stub := &bootstrapHandlerStub{createResult: jailServiceInterfaces.BootstrapCreateResult{
				Pool: "tank", Name: "15-0-Base", Status: test.status, Outcome: test.outcome,
			}}
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(
				http.MethodPost,
				"/jail/bootstraps",
				strings.NewReader(`{"pool":"tank","major":15,"minor":0,"type":"base"}`),
			)
			request.Header.Set("Content-Type", "application/json")
			bootstrapTestRouter(stub).ServeHTTP(recorder, request)

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
			}
			if response := testutil.DecodeJSONResponse[internal.APIResponse[json.RawMessage]](t, recorder); response.Message != test.wantCode {
				t.Fatalf("message = %q", response.Message)
			}
			if got := recorder.Header().Get("Location"); got != "/api/jail/bootstraps/15-0-Base?pool=tank" {
				t.Fatalf("Location = %q", got)
			}
		})
	}
}

func TestBootstrapErrorsUseStableCodesAndStatuses(t *testing.T) {
	for _, test := range []struct {
		err        string
		wantStatus int
		wantCode   string
	}{
		{err: "unsupported_bootstrap_version: 99.0", wantStatus: http.StatusBadRequest, wantCode: "unsupported_bootstrap_version"},
		{err: "bootstrap_version_eol: FreeBSD 15.0 reached end of life on 2026-09-30", wantStatus: http.StatusBadRequest, wantCode: "bootstrap_version_eol"},
		{err: "pool_not_found", wantStatus: http.StatusNotFound, wantCode: "pool_not_found"},
		{err: "bootstrap_already_in_progress", wantStatus: http.StatusConflict, wantCode: "bootstrap_already_in_progress"},
		{err: "pkg_not_found", wantStatus: http.StatusServiceUnavailable, wantCode: "pkg_not_found"},
		{err: "pkg_version_unsupported: resolved=/usr/sbin/pkg output=\"2.3.0\"", wantStatus: http.StatusServiceUnavailable, wantCode: "pkg_version_unsupported"},
		{err: "failed_to_get_bootstrap_record: sqlite busy", wantStatus: http.StatusInternalServerError, wantCode: "failed_to_get_bootstrap_record"},
	} {
		t.Run(test.wantCode, func(t *testing.T) {
			stub := &bootstrapHandlerStub{createErr: errors.New(test.err)}
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(
				http.MethodPost,
				"/jail/bootstraps",
				strings.NewReader(`{"pool":"tank","major":15,"minor":0,"type":"base"}`),
			)
			request.Header.Set("Content-Type", "application/json")
			bootstrapTestRouter(stub).ServeHTTP(recorder, request)

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
			}
			if response := testutil.DecodeJSONResponse[internal.APIResponse[json.RawMessage]](t, recorder); response.Message != test.wantCode {
				t.Fatalf("message = %q", response.Message)
			}
		})
	}
}

func TestDeleteBootstrapUsesPathNameAndReportsIdempotentOutcome(t *testing.T) {
	stub := &bootstrapHandlerStub{deleteResult: jailServiceInterfaces.BootstrapDeleteResult{
		Pool: "tank", Name: "15-0-Base", Outcome: "already_absent",
	}}
	recorder := httptest.NewRecorder()
	bootstrapTestRouter(stub).ServeHTTP(
		recorder,
		httptest.NewRequest(http.MethodDelete, "/jail/bootstraps/15-0-Base?pool=tank", nil),
	)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.deletedPool != "tank" || stub.deletedName != "15-0-Base" {
		t.Fatalf("delete identity = %q/%q", stub.deletedPool, stub.deletedName)
	}
	if response := testutil.DecodeJSONResponse[internal.APIResponse[json.RawMessage]](t, recorder); response.Message != "bootstrap_already_absent" {
		t.Fatalf("message = %q", response.Message)
	}
}
