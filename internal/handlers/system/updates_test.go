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
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/services/hostupdates"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type updateStub struct {
	request  hostupdates.Request
	action   string
	actor    string
	channel  string
	logCalls int
}

func (*updateStub) Get(context.Context) (hostupdates.View, error) { return hostupdates.View{}, nil }
func (*updateStub) History(context.Context, int, int, string, string) (hostupdates.HistoryPage, error) {
	return hostupdates.HistoryPage{}, nil
}
func (*updateStub) GetRelease(context.Context) (hostupdates.ReleaseView, error) {
	return hostupdates.ReleaseView{ReleaseChannel: "rolling"}, nil
}
func (*updateStub) CheckRelease(context.Context) (hostupdates.ReleaseView, error) {
	return hostupdates.ReleaseView{ReleaseChannel: "tagged"}, nil
}
func (s *updateStub) Start(_ context.Context, action string, request hostupdates.Request, actor string) (hostupdates.Job, error) {
	s.request, s.action, s.actor = request, action, actor
	return hostupdates.Job{HostUpdateOperation: models.HostUpdateOperation{ID: 17, Status: "queued"}}, nil
}
func (*updateStub) Job(_ context.Context, id uint) (hostupdates.Job, error) {
	if id == 404 {
		return hostupdates.Job{}, gorm.ErrRecordNotFound
	}
	return hostupdates.Job{}, nil
}
func (*updateStub) Cancel(context.Context, uint) (hostupdates.Job, error) {
	return hostupdates.Job{}, nil
}
func (s *updateStub) Logs(context.Context, uint, int64, int64) (hostupdates.LogChunk, error) {
	s.logCalls++
	return hostupdates.LogChunk{Text: "output", Next: 6}, nil
}
func (*updateStub) SetMonitoring(context.Context, hostupdates.Monitoring) (models.HostUpdateState, error) {
	return models.HostUpdateState{}, nil
}

func (s *updateStub) SetReleaseChannel(_ context.Context, channel string) (models.HostUpdateState, error) {
	s.channel = channel
	return models.HostUpdateState{ReleaseChannel: channel}, nil
}

func TestSylveReleaseReadIsNotCached(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/sylve/release", GetSylveRelease(&updateStub{}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/sylve/release", nil))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "private, no-store" || !strings.Contains(response.Body.String(), `"releaseChannel":"rolling"`) {
		t.Fatalf("release read: %d %v %s", response.Code, response.Header(), response.Body)
	}
	router.POST("/sylve/release/check", CheckSylveRelease(&updateStub{}))
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/sylve/release/check", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"releaseChannel":"tagged"`) {
		t.Fatalf("release check: %d %s", response.Code, response.Body)
	}
}

func TestHostUpdateJobErrorsUseStableCodes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/jobs/:id", GetHostUpdateJob(&updateStub{}, false))
	for path, want := range map[string]struct {
		status int
		code   string
	}{
		"/jobs/abc": {http.StatusBadRequest, "invalid_job_id"},
		"/jobs/404": {http.StatusNotFound, "host_update_not_found"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want.status || !strings.Contains(response.Body.String(), `"message":"`+want.code+`"`) {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body)
		}
	}
}

func TestHostUpdateInputValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &updateStub{}
	router := gin.New()
	router.POST("/actions/:action", StartHostUpdate(stub))
	router.PUT("/sylve/channel", SetSylveReleaseChannel(stub))
	router.GET("/jobs/:id/logs", GetHostUpdateJob(stub, true))
	for _, test := range []struct {
		method, path, body string
	}{
		{"POST", "/actions/check", "{"},
		{"PUT", "/sylve/channel", `{"channel":true}`},
		{"GET", "/jobs/1/logs?offset=-1", ""},
		{"GET", "/jobs/1/logs?offset=NaN", ""},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", test.path, response.Code, response.Body)
		}
	}
	if stub.action != "" || stub.channel != "" || stub.logCalls != 0 {
		t.Fatalf("invalid input reached the service: %+v", stub)
	}
}

func TestHostUpdateStartPreservesApprovalAndAsyncAuditIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &updateStub{}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("Username", "fixture-admin")
		c.Next()
		if id, _ := c.Get("AuditAsyncJobID"); id != uint(17) {
			t.Errorf("audit job ID: %v", id)
		}
		if c.GetString("AuditAsyncJobType") != "host_update" {
			t.Error("wrong async audit type")
		}
	})
	router.POST("/actions/:action", StartHostUpdate(stub))
	response := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/actions/packages-apply", strings.NewReader(`{"planId":"approved-plan","acknowledge":true,"bootEnvironment":true}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || response.Header().Get("Location") != "../jobs/17" {
		t.Fatalf("response: %d %s", response.Code, response.Body)
	}
	for _, base := range []string{"https://node/api/system/updates/actions/packages-apply", "https://node/api/nodes/other/system/updates/actions/packages-apply"} {
		from, _ := url.Parse(base)
		location, _ := url.Parse(response.Header().Get("Location"))
		if want := strings.Replace(base, "actions/packages-apply", "jobs/17", 1); from.ResolveReference(location).String() != want {
			t.Fatalf("Location resolves to %s from %s", from.ResolveReference(location), base)
		}
	}
	if stub.actor != "fixture-admin" || stub.action != "packages-apply" || !stub.request.Acknowledge || !stub.request.BootEnvironment || stub.request.PlanID != "approved-plan" {
		t.Fatalf("request changed: %+v", stub)
	}
}

func TestHostUpdateErrorClassification(t *testing.T) {
	for _, test := range []struct {
		error  error
		status int
		code   string
	}{
		{errors.New("sylve_downgrade_forbidden"), 409, "sylve_downgrade_forbidden"},
		{errors.New("invalid_release_channel"), 400, "invalid_release_channel"},
		{errors.New("pkg_version_unsupported"), 503, "pkg_version_unsupported"},
		{errors.New("host_update_acknowledgement_required"), 400, "host_update_acknowledgement_required"},
		{errors.New("sqlite corruption"), 500, "internal_error"},
		{fmt.Errorf("read: %w", context.DeadlineExceeded), 504, "host_update_timeout"},
	} {
		response := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(response)
		updateResponse(context, nil, test.error, 0)
		if response.Code != test.status || !strings.Contains(response.Body.String(), `"message":"`+test.code+`"`) || !strings.Contains(response.Body.String(), `"error":"`+test.code) {
			t.Fatalf("%s: got %d %s", test.error, response.Code, response.Body)
		}
	}
}
