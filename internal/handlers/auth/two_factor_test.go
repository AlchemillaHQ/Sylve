// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package authHandlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	authService "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/pkg/totp"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/gin-gonic/gin"
)

const twoFactorTestPassword = "correct horse battery"

func twoFactorRouter(svc *authService.Service, userID uint, token string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/auth/login", LoginHandler(svc))
	router.POST("/api/auth/login/2fa", SecondFactorLoginHandler(svc))
	session := router.Group("/api/auth")
	session.Use(func(c *gin.Context) {
		c.Set("UserID", userID)
		c.Set("AuthScope", "local")
		c.Set("Token", token)
	})
	session.Use(middleware.RequireLocalSession())
	session.GET("/2fa", TwoFactorStatusHandler(svc))
	session.POST("/2fa/enroll/begin", BeginTOTPEnrollmentHandler(svc))
	session.POST("/2fa/enroll/finish", FinishTOTPEnrollmentHandler(svc))
	session.POST("/2fa/recovery-codes", RegenerateRecoveryCodesHandler(svc))
	session.POST("/2fa/disable", DisableTwoFactorHandler(svc))
	session.GET("/users/:userId/2fa", UserTwoFactorStatusHandler(svc))
	session.POST("/users/:userId/2fa/enroll/begin", BeginUserTOTPEnrollmentHandler(svc))
	session.POST("/users/:userId/2fa/enroll/finish", FinishUserTOTPEnrollmentHandler(svc))
	session.POST("/users/:userId/2fa/recovery-codes", RegenerateUserRecoveryCodesHandler(svc))
	session.POST("/users/:userId/2fa/unlock", UnlockUserSignInHandler(svc))
	session.DELETE("/users/:userId/2fa", ResetUserTwoFactorHandler(svc))
	return router
}

func seedTwoFactorUser(t *testing.T, svc *authService.Service, username string) models.User {
	t.Helper()
	hash, err := utils.BcryptPasswordHasher{}.Hash(twoFactorTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	user := models.User{Username: username, Password: hash, Source: "local", Admin: true}
	if err := svc.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	return user
}

func decodeData[T any](t *testing.T, body []byte) internal.APIResponse[T] {
	t.Helper()
	var response internal.APIResponse[T]
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return response
}

func nowCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.Code(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestTwoFactorOverHTTP(t *testing.T) {
	svc := newTestAuthService(t)
	if err := svc.DB.Create(&models.SystemSecrets{Name: "JWTSecret", Data: "handler-two-factor-secret"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := utils.GetSystemHostname(); err != nil {
		t.Skipf("login responses need a hostname: %v", err)
	}
	bob := seedTwoFactorUser(t, svc, "bob")
	router := twoFactorRouter(svc, bob.ID, "bob-session")

	status := decodeData[authService.TwoFactorStatus](t, performJSON(t, router, http.MethodGet, "/api/auth/2fa", nil).Body.Bytes())
	if !status.Data.Eligible || status.Data.Enabled {
		t.Fatalf("status = %+v", status.Data)
	}

	w := performJSON(t, router, http.MethodPost, "/api/auth/2fa/enroll/begin", map[string]string{"password": "wrong password"})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "password_incorrect") {
		t.Fatalf("enroll with a wrong password = %d %s; it must not be 401, which ends the session in the UI", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/enroll/begin", map[string]string{"password": twoFactorTestPassword})
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("enroll begin = %d %s", w.Code, w.Body)
	}
	enrollment := decodeData[authService.TOTPEnrollment](t, w.Body.Bytes()).Data

	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/enroll/finish", map[string]string{"requestId": enrollment.RequestID, "code": "12345"})
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "invalid_second_factor") {
		t.Fatalf("enroll finish with a wrong code = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/enroll/finish", map[string]string{"requestId": enrollment.RequestID, "code": nowCode(t, enrollment.Secret)})
	if w.Code != http.StatusOK {
		t.Fatalf("enroll finish = %d %s", w.Code, w.Body)
	}
	codes := decodeData[RecoveryCodesResponse](t, w.Body.Bytes()).Data.RecoveryCodes
	if len(codes) != 10 {
		t.Fatalf("recovery codes = %v", codes)
	}
	if err := svc.DB.Model(&models.User{}).Where("id = ?", bob.ID).Update("totp_last_step", 0).Error; err != nil {
		t.Fatal(err)
	}

	login := map[string]any{"username": "bob", "password": twoFactorTestPassword, "authType": "sylve"}
	w = performJSON(t, router, http.MethodPost, "/api/auth/login", login)
	challenge := decodeData[authService.SecondFactorChallenge](t, w.Body.Bytes())
	if w.Code != http.StatusOK || challenge.Message != "second_factor_required" || challenge.Data.RequestID == "" || strings.Contains(w.Body.String(), `"token"`) {
		t.Fatalf("password step = %d %s", w.Code, w.Body)
	}

	for name, tt := range map[string]struct {
		body map[string]string
		code int
		want string
	}{
		"wrong code":     {map[string]string{"requestId": challenge.Data.RequestID, "method": "totp", "code": "12345"}, http.StatusUnauthorized, "invalid_second_factor"},
		"unknown method": {map[string]string{"requestId": challenge.Data.RequestID, "method": "sms", "code": "123456"}, http.StatusBadRequest, "validation_error"},
		"bad request id": {map[string]string{"requestId": "nope", "method": "totp", "code": "123456"}, http.StatusBadRequest, "validation_error"},
	} {
		w = performJSON(t, router, http.MethodPost, "/api/auth/login/2fa", tt.body)
		if w.Code != tt.code || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s = %d %s", name, w.Code, w.Body)
		}
	}

	w = performJSON(t, router, http.MethodPost, "/api/auth/login/2fa", map[string]string{"requestId": challenge.Data.RequestID, "method": "totp", "code": nowCode(t, enrollment.Secret)})
	if w.Code != http.StatusOK {
		t.Fatalf("second factor = %d %s", w.Code, w.Body)
	}
	if login := decodeData[SuccessfulLogin](t, w.Body.Bytes()).Data; login.Token == "" || login.RecoveryCodesLeft != nil {
		t.Fatalf("login = %+v", login)
	}

	w = performJSON(t, router, http.MethodPost, "/api/auth/login", login)
	challenge = decodeData[authService.SecondFactorChallenge](t, w.Body.Bytes())
	w = performJSON(t, router, http.MethodPost, "/api/auth/login/2fa", map[string]string{"requestId": challenge.Data.RequestID, "method": "recovery", "code": codes[0]})
	if left := decodeData[SuccessfulLogin](t, w.Body.Bytes()).Data.RecoveryCodesLeft; w.Code != http.StatusOK || left == nil || *left != 9 {
		t.Fatalf("recovery login = %d %s", w.Code, w.Body)
	}

	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/disable", map[string]string{"method": "recovery", "code": codes[0]})
	if w.Code != http.StatusForbidden {
		t.Fatalf("disable with a used recovery code = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/disable", map[string]string{"method": "recovery", "code": codes[1]})
	if w.Code != http.StatusOK {
		t.Fatalf("disable = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodPost, "/api/auth/2fa/disable", map[string]string{"method": "recovery", "code": codes[2]})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "two_factor_not_enabled") {
		t.Fatalf("disable twice = %d %s", w.Code, w.Body)
	}
}

func TestResetUserTwoFactorHandler(t *testing.T) {
	svc := newTestAuthService(t)
	admin := seedTwoFactorUser(t, svc, "carol")
	target := models.User{Username: "dave", Source: "local", TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&models.User{}).Where("id = ?", admin.ID).Update("totp", target.TOTP).Error; err != nil {
		t.Fatal(err)
	}
	router := twoFactorRouter(svc, admin.ID, "")

	w := performJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d/2fa", admin.ID), nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "use_account_settings") {
		t.Fatalf("reset own 2FA = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d/2fa", target.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("reset = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d/2fa", target.ID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("reset twice = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodDelete, "/api/auth/users/9999/2fa", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("reset a missing user = %d %s", w.Code, w.Body)
	}
}

func TestPublicUserShowsTwoFactorWithoutSecrets(t *testing.T) {
	svc := newTestAuthService(t)
	if err := svc.DB.Create(&models.User{
		Username: "erin", Password: "hashed", Source: "local",
		TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", RecoveryCodes: models.StringList{"recovery-hash"},
	}).Error; err != nil {
		t.Fatal(err)
	}
	w := performJSON(t, setupRouter(svc), http.MethodGet, "/auth/users", nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `"twoFactorEnabled":true`) ||
		strings.Contains(body, "GEZDGNBV") || strings.Contains(body, "recovery-hash") || strings.Contains(body, "totp") {
		t.Fatalf("users = %d %s", w.Code, body)
	}
}

func TestForwardedCallerCannotResetTheirOwnTwoFactor(t *testing.T) {
	svc := newTestAuthService(t)
	erin := seedTwoFactorUser(t, svc, "erin")
	if err := svc.DB.Model(&models.User{}).Where("id = ?", erin.ID).Update("totp", "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ").Error; err != nil {
		t.Fatal(err)
	}
	reset := func(caller string) int {
		gin.SetMode(gin.TestMode)
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Set("AuthScope", "cluster")
			c.Set("ClusterCaller", authService.ClusterCallerUser)
			c.Set("Username", caller)
			c.Set("AuthType", "sylve")
			c.Set("Principal", authService.ForwardedPrincipal(authService.ProxiedUser{Username: caller, AuthType: "sylve"}))
		})
		router.DELETE("/api/auth/users/:userId/2fa", ResetUserTwoFactorHandler(svc))
		w := performJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/auth/users/%d/2fa", erin.ID), nil)
		if w.Code == http.StatusForbidden && !strings.Contains(w.Body.String(), "use_account_settings") {
			t.Fatalf("forwarded %s = %d %s", caller, w.Code, w.Body)
		}
		return w.Code
	}

	if code := reset("erin"); code != http.StatusForbidden {
		t.Fatalf("erin reset her own 2FA through another node: %d", code)
	}
	if code := reset("carol"); code != http.StatusOK {
		t.Fatalf("another admin through another node = %d", code)
	}
}

func TestAdminTwoFactorOverHTTP(t *testing.T) {
	svc := newTestAuthService(t)
	admin := seedTwoFactorUser(t, svc, "carol")
	target := seedTwoFactorUser(t, svc, "dave")
	if err := svc.DB.Create(&models.Token{UserID: target.ID, Token: "dave-session", AuthType: "sylve"}).Error; err != nil {
		t.Fatal(err)
	}
	router := twoFactorRouter(svc, admin.ID, "carol-session")
	base := fmt.Sprintf("/api/auth/users/%d/2fa", target.ID)

	status := decodeData[authService.TwoFactorStatus](t, performJSON(t, router, http.MethodGet, base, nil).Body.Bytes())
	if !status.Data.Eligible || status.Data.Enabled {
		t.Fatalf("status = %+v", status.Data)
	}

	w := performJSON(t, router, http.MethodPost, base+"/enroll/begin", nil)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("begin = %d %s", w.Code, w.Body)
	}
	enrollment := decodeData[authService.TOTPEnrollment](t, w.Body.Bytes()).Data
	if !strings.Contains(enrollment.URI, "Sylve:dave") {
		t.Fatalf("uri = %s, want it labelled for the user", enrollment.URI)
	}
	w = performJSON(t, router, http.MethodPost, base+"/enroll/finish", map[string]string{"requestId": enrollment.RequestID, "code": "12345"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("finish with a wrong code = %d %s", w.Code, w.Body)
	}
	w = performJSON(t, router, http.MethodPost, base+"/enroll/finish", map[string]string{"requestId": enrollment.RequestID, "code": nowCode(t, enrollment.Secret)})
	if codes := decodeData[RecoveryCodesResponse](t, w.Body.Bytes()).Data.RecoveryCodes; w.Code != http.StatusOK || len(codes) != 10 {
		t.Fatalf("finish = %d %s", w.Code, w.Body)
	}
	var sessions int64
	svc.DB.Model(&models.Token{}).Where("user_id = ?", target.ID).Count(&sessions)
	if sessions != 0 {
		t.Fatal("the user's sessions survived an admin setting up their 2FA")
	}

	w = performJSON(t, router, http.MethodPost, base+"/recovery-codes", nil)
	if codes := decodeData[RecoveryCodesResponse](t, w.Body.Bytes()).Data.RecoveryCodes; w.Code != http.StatusOK || len(codes) != 10 {
		t.Fatalf("recovery codes = %d %s", w.Code, w.Body)
	}
	if w = performJSON(t, router, http.MethodPost, base+"/enroll/begin", nil); w.Code != http.StatusConflict {
		t.Fatalf("setting up twice = %d %s", w.Code, w.Body)
	}
	if w = performJSON(t, router, http.MethodPost, base+"/unlock", nil); w.Code != http.StatusOK {
		t.Fatalf("unlock = %d %s", w.Code, w.Body)
	}

	self := fmt.Sprintf("/api/auth/users/%d/2fa", admin.ID)
	for _, call := range []struct{ method, path string }{
		{http.MethodGet, self},
		{http.MethodPost, self + "/enroll/begin"},
		{http.MethodPost, self + "/recovery-codes"},
		{http.MethodPost, self + "/unlock"},
		{http.MethodDelete, self},
	} {
		if w := performJSON(t, router, call.method, call.path, nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "use_account_settings") {
			t.Errorf("%s %s on your own account = %d %s", call.method, call.path, w.Code, w.Body)
		}
	}
}
