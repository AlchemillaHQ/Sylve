// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	internalDB "github.com/alchemillahq/sylve/internal/db"
	infoModels "github.com/alchemillahq/sylve/internal/db/models/info"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
)

func TestAsyncWorkerCompletionBeforeRequestLoggerReturnCannotBeOverwritten(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auditDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("UserID", uint(7))
		c.Set("Username", "restore-user")
		c.Set("AuthType", "sylve")
		c.Next()
	})
	router.Use(RequestLoggerMiddleware(auditDB, nil))
	router.POST("/api/cluster/backups/targets/:id/restore", func(c *gin.Context) {
		ref, err := internalDB.PrepareAsyncAuditRecord(
			auditDB,
			c.Request.Context(),
			"backup_target_restore",
			81,
			"target-restore:node-a:fast-worker",
		)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		if err := internalDB.FinalizeAsyncAuditOperation(
			auditDB,
			ref,
			"success",
			"",
			map[string]any{"eventId": 55, "status": "success"},
		); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "success", "message": "restore_job_started"})
	})

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/cluster/backups/targets/81/restore",
		bytes.NewBufferString(`{"snapshot":"@test"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("response=%d body=%s", response.Code, response.Body.String())
	}

	var record infoModels.AuditRecord
	if err := auditDB.First(&record).Error; err != nil {
		t.Fatalf("load audit: %v", err)
	}
	if record.Status != "success" || record.AsyncOperationID != "target-restore:node-a:fast-worker" {
		t.Fatalf("terminal audit was overwritten by middleware: %+v", record)
	}
	if !strings.Contains(record.Action, `"eventId":55`) || strings.Contains(record.Action, "restore_job_started") {
		t.Fatalf("worker outcome was not authoritative: %s", record.Action)
	}
}

func TestRequestLoggerAuditsOIDCSignIns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auditDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"custom_claims": map[string]any{"userId": 12, "username": "alice@company", "authType": "oidc"},
	}).SignedString([]byte("test"))
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(RequestLoggerMiddleware(auditDB, nil))
	router.POST("/api/auth/oidc/:realm/start", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.POST("/api/auth/oidc/callback", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"token": token}})
	})
	for _, path := range []string{"/api/auth/oidc/company/start", "/api/auth/oidc/callback"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(`{"code":"c"}`)))
	}

	var records []infoModels.AuditRecord
	if err := auditDB.Order("id").Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].User != "anonymous" {
		t.Fatalf("records = %+v, want the start audited as anonymous", records)
	}
	signIn := records[1]
	if signIn.User != "alice@company" || signIn.AuthType != "oidc" || signIn.UserID == nil || *signIn.UserID != 12 ||
		strings.Contains(signIn.Action, token) || strings.Contains(signIn.Action, `"code"`) {
		t.Fatalf("sign-in record = %+v", signIn)
	}
}

func TestRequestLoggerMiddlewareWritesAuditToTelemetryDB(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mainDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	telemetryDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})

	router := gin.New()
	router.Use(RequestLoggerMiddleware(telemetryDB, nil))
	router.POST("/api/auth/login", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"data": gin.H{"token": "invalid-jwt"}})
	})

	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var mainCount int64
	if err := mainDB.Model(&infoModels.AuditRecord{}).Count(&mainCount).Error; err != nil {
		t.Fatalf("failed counting main db audit rows: %v", err)
	}
	if mainCount != 0 {
		t.Fatalf("expected 0 main db audit rows, got %d", mainCount)
	}

	var telemetryCount int64
	if err := telemetryDB.Model(&infoModels.AuditRecord{}).Count(&telemetryCount).Error; err != nil {
		t.Fatalf("failed counting telemetry db audit rows: %v", err)
	}
	if telemetryCount != 1 {
		t.Fatalf("expected 1 telemetry db audit row, got %d", telemetryCount)
	}
}

func TestRequestLoggerMiddlewareAuditsWhoTheRequestIsFor(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auditDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	audit := func(scope string, keys map[string]any) infoModels.AuditRecord {
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set("AuthScope", scope)
			c.Set("Username", "admin")
			c.Set("AuthType", "sylve")
			for key, value := range keys {
				c.Set(key, value)
			}
		})
		router.Use(RequestLoggerMiddleware(auditDB, nil))
		router.POST("/api/vm", func(c *gin.Context) { c.Status(http.StatusOK) })
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/vm", nil))
		var record infoModels.AuditRecord
		if err := auditDB.Last(&record).Error; err != nil {
			t.Fatalf("%s request not audited: %v", scope, err)
		}
		return record
	}

	local := audit("local", map[string]any{"UserID": uint(5)})
	if local.UserID == nil || *local.UserID != 5 || local.User != "admin" || local.OriginNode != "" {
		t.Fatalf("local request audited as %+v", local)
	}
	member := audit("cluster", map[string]any{"IssuerNodeID": "node-1"})
	if member.UserID != nil || member.User != "admin" || member.AuthType != "sylve" || member.OriginNode != "node-1" {
		t.Fatalf("member admin's request audited as %+v", member)
	}
}

func TestRequestLoggerMiddlewareSkipsRoutineSSETokenIssuance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auditDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	router := gin.New()
	router.Use(RequestLoggerMiddleware(auditDB, nil))
	router.POST("/api/auth/sse-tokens", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "success"})
	})
	router.POST("/api/system/power/preflight", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "success"})
	})

	for _, path := range []string{"/api/auth/sse-tokens", "/api/system/power/preflight"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", path, response.Code, response.Body.String())
		}
	}

	var count int64
	if err := auditDB.Model(&infoModels.AuditRecord{}).Count(&count).Error; err != nil {
		t.Fatalf("count audit records: %v", err)
	}
	if count != 0 {
		t.Fatalf("audit record count=%d want=0", count)
	}
}

func TestRequestLoggerMiddlewareClassifiesWebSocketUpgradeAsSuccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	auditDB := testutil.NewSQLiteTestDB(t, &infoModels.AuditRecord{})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("UserID", uint(7))
		c.Set("Username", "admin")
		c.Set("AuthType", "sylve")
		c.Next()
	})
	router.Use(RequestLoggerMiddleware(auditDB, nil))
	router.GET("/api/vnc/:port", func(c *gin.Context) {
		c.Status(http.StatusSwitchingProtocols)
	})

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/vnc/5900?auth=private-console-capability&overtake=true",
		nil,
	)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusSwitchingProtocols {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}

	var record infoModels.AuditRecord
	if err := auditDB.First(&record).Error; err != nil {
		t.Fatalf("load audit record: %v", err)
	}
	if record.Status != "success" {
		t.Fatalf("audit status=%q want=success", record.Status)
	}
	if strings.Contains(record.Action, "private-console-capability") ||
		!strings.Contains(record.Action, "%5BREDACTED%5D") ||
		!strings.Contains(record.Action, "overtake=true") {
		t.Fatalf("VNC audit query was not safely retained: %s", record.Action)
	}
}
