// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package authHandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
	authService "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/testutil"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/pkg/system"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/gin-gonic/gin"
)

func newTestAuthService(t *testing.T) *authService.Service {
	t.Helper()
	db := testutil.NewSQLiteTestDB(
		t,
		&models.User{},
		&models.Group{},
		&models.Token{},
		&models.SystemSecrets{},
		&models.BasicSettings{},
		&models.WebAuthnCredential{},
		&models.WebAuthnChallenge{},
		&models.PAMIdentity{},
		&clusterModels.ACLGrant{},
		&clusterModels.ACLRole{},
		&clusterModels.SylveUser{},
		&clusterModels.SylveUserMFA{},
		&clusterModels.ACLGroup{},
		&clusterModels.AuthRealm{},
		&clusterModels.OIDCUser{},
		&clusterModels.ClusterNode{},
	)

	// Prevent real system command execution during tests.
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		return "", nil
	}))

	svc := authService.NewAuthService(db).(*authService.Service)
	fsm := clusterModels.NewFSMDispatcher(db)
	clusterModels.RegisterDefaultHandlers(fsm)
	svc.SetProposer(func(_ context.Context, commandType, action string, payload any) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		cmd := clusterModels.Command{Type: commandType, Action: action, Data: data}
		if err := clusterModels.PrepareCommand(&cmd, time.Now()); err != nil {
			return err
		}
		return fsm.ApplyLocal(cmd)
	})
	return svc
}

func setupRouter(svc *authService.Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/auth/users", ListUsersHandler(svc))
	r.POST("/auth/users", CreateUserHandler(svc))
	r.POST("/auth/users/pam", CreatePamUserHandler(svc))
	r.PUT("/auth/users/:userId", EditUserHandler(svc))
	r.DELETE("/auth/users/:userId", DeleteUserHandler(svc))
	r.GET("/auth/users/uid/next", GetNextUIDHandler(svc))
	r.GET("/auth/users/capabilities", UserCapabilitiesHandler())
	r.POST("/auth/users/import", ImportUserHandler(svc))
	r.GET("/auth/users/importable", ListImportableUsersHandler(svc))
	return r
}

func performJSON(t *testing.T, router *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("failed to encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestChangePasswordOverHTTP(t *testing.T) {
	svc := newTestAuthService(t)
	bob := seedTwoFactorUser(t, svc, "bob")
	pammy := seedTwoFactorUser(t, svc, "pammy")
	if err := svc.DB.Model(&pammy).Update("source", "pam").Error; err != nil {
		t.Fatal(err)
	}
	router := func(userID uint) *gin.Engine {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) { c.Set("UserID", userID) })
		r.POST("/auth/password", ChangePasswordHandler(svc))
		return r
	}
	const newPassword = "a brand new password"

	for _, tt := range []struct {
		name    string
		user    uint
		current string
		next    string
		code    int
		want    string
	}{
		{"wrong current password", bob.ID, "wrong password", newPassword, http.StatusForbidden, "password_incorrect"},
		{"new password too short", bob.ID, twoFactorTestPassword, "short", http.StatusBadRequest, "invalid_password_length"},
		{"pam account", pammy.ID, twoFactorTestPassword, newPassword, http.StatusConflict, "password_managed_externally"},
		{"changed", bob.ID, twoFactorTestPassword, newPassword, http.StatusOK, "password_changed"},
	} {
		w := performJSON(t, router(tt.user), http.MethodPost, "/auth/password", map[string]string{
			"currentPassword": tt.current,
			"newPassword":     tt.next,
		})
		if w.Code != tt.code || !strings.Contains(w.Body.String(), tt.want) {
			t.Fatalf("%s = %d %s", tt.name, w.Code, w.Body)
		}
	}

	var stored models.User
	if err := svc.DB.First(&stored, bob.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !(utils.BcryptPasswordHasher{}).Verify(newPassword, stored.Password) {
		t.Fatal("the new password does not verify")
	}
}

type apiResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Error   string `json:"error"`
	Data    any    `json:"data"`
}

func TestListUsersHandlerEmpty(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	resp := testutil.DecodeJSONResponse[apiResponse](t, w)
	if resp.Status != "success" {
		t.Fatalf("expected status 'success', got: %s", resp.Status)
	}
}

func TestListUsersHandlerWithUsers(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "user1", Password: "hashed"})
	svc.DB.Create(&models.User{Username: "user2", Password: "hashed"})
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp internal.APIResponse[[]PublicUser]
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("expected 2 users, got: %d", len(resp.Data))
	}
}

func TestListUsersHandlerFlagsTakenNames(t *testing.T) {
	svc := newTestAuthService(t)
	for _, value := range []any{
		&clusterModels.SylveUser{Username: "alice", Password: "hash-alice"},
		&clusterModels.SylveUser{Username: "bob", Password: "hash-bob-elsewhere"},
		&models.User{Username: "alice", Password: "hash-alice", Source: "local", Shared: true},
		&models.User{Username: "bob", Password: "hash-bob-here", Source: "local"},
		&models.User{Username: "admin", Password: "hash-admin", Source: "local"},
	} {
		if err := svc.DB.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}

	w := performJSON(t, setupRouter(svc), http.MethodGet, "/auth/users?source=local", nil)
	resp := testutil.DecodeJSONResponse[internal.APIResponse[[]PublicUser]](t, w)
	got := map[string][2]bool{}
	for _, user := range resp.Data {
		got[user.Username] = [2]bool{user.Shared, user.NameTaken}
	}
	want := map[string][2]bool{"alice": {true, false}, "bob": {false, true}, "admin": {false, false}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shared, nameTaken = %v, want %v", got, want)
	}
}

func TestListUsersHandlerUsesPublicRepresentation(t *testing.T) {
	svc := newTestAuthService(t)
	if err := svc.DB.Create(&models.User{
		Username: "user1",
		Password: "hashed",
		TOTP:     "private-seed",
		Admin:    true,
		Source:   "local",
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private-seed") || strings.Contains(w.Body.String(), `"totp"`) {
		t.Fatalf("public user response exposed database-only authentication state: %s", w.Body.String())
	}

	var resp internal.APIResponse[[]PublicUser]
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Data) != 1 || !resp.Data[0].PasskeyEligible {
		t.Fatalf("expected a password-backed public user, got: %+v", resp.Data)
	}
}

func TestListUsersHandlerRejectsUnknownSource(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users?source=bogus", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	resp := testutil.DecodeJSONResponse[apiResponse](t, w)
	if resp.Error != "invalid_user_source" {
		t.Fatalf("expected invalid_user_source, got: %s", resp.Error)
	}
}

func TestCreateUserHandlerMissingUsername(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	body := map[string]any{
		"password": "password123",
		"admin":    false,
	}
	w := performJSON(t, router, "POST", "/auth/users", body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateUserHandlerWithoutAdmin(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	body := map[string]any{
		"username": "testuser",
		"password": "password123",
	}
	w := performJSON(t, router, "POST", "/auth/users", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	user, err := svc.GetUserByUsername("testuser")
	if err != nil || user.Admin {
		t.Fatalf("expected a non-admin user, got %+v (%v)", user, err)
	}
}

func TestCreateUserHandlerShortUsername(t *testing.T) {
	for _, username := range []string{"m", "mk"} {
		t.Run(username, func(t *testing.T) {
			svc := newTestAuthService(t)
			router := setupRouter(svc)

			w := performJSON(t, router, http.MethodPost, "/auth/users", map[string]any{
				"username": username,
				"password": strings.Repeat("a", 64) + "!@#$%^&*",
				"admin":    false,
			})
			if w.Code != http.StatusCreated {
				t.Fatalf("expected 201 for short username, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCreateUserHandlerDoesNotReturnSubmittedPassword(t *testing.T) {
	for _, submittedPassword := range []string{"leaky", strings.Repeat("a", 73), strings.Repeat("é", 37)} {
		svc := newTestAuthService(t)
		router := setupRouter(svc)
		w := performJSON(t, router, http.MethodPost, "/auth/users", map[string]any{
			"username": "testuser",
			"password": submittedPassword,
			"admin":    false,
		})
		if w.Code != http.StatusBadRequest || testutil.DecodeJSONResponse[apiResponse](t, w).Error != "invalid_password_length" {
			t.Fatalf("expected password validation error, got %d: %s", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), submittedPassword) {
			t.Fatalf("response exposed submitted password: %s", w.Body.String())
		}
	}
}

func TestEditUserHandlerInvalidID(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	body := map[string]any{
		"username": "testuser",
		"admin":    false,
	}
	w := performJSON(t, router, "PUT", "/auth/users/0", body)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestEditUserHandlerWithoutAdminKeepsFlag(t *testing.T) {
	svc := newTestAuthService(t)
	user := models.User{Username: "testuser", Password: "hashed", Admin: true, Source: "local"}
	if err := svc.DB.Create(&user).Error; err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	router := setupRouter(svc)

	body := map[string]any{
		"username": "testuser",
		"fullName": "Test User",
	}
	w := performJSON(t, router, "PUT", "/auth/users/1", body)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	updated, err := svc.GetUserByID(user.ID)
	if err != nil || !updated.Admin || updated.FullName != "Test User" {
		t.Fatalf("expected the admin flag kept, got %+v (%v)", updated, err)
	}
}

func TestEditUserHandlerChangesAdminPassword(t *testing.T) {
	svc := newTestAuthService(t)
	admin := models.User{
		Username: "admin",
		Email:    "admin@sylve.local",
		Password: "old-hash",
		Admin:    true,
		Source:   "local",
	}
	if err := svc.DB.Create(&admin).Error; err != nil {
		t.Fatalf("failed to seed admin: %v", err)
	}
	router := setupRouter(svc)

	w := performJSON(t, router, http.MethodPut, "/auth/users/1", map[string]any{
		"username": "admin",
		"password": strings.Repeat("é", 37),
		"admin":    true,
	})
	if w.Code != http.StatusBadRequest || testutil.DecodeJSONResponse[apiResponse](t, w).Error != "invalid_password_length" {
		t.Fatalf("expected password validation error, got %d: %s", w.Code, w.Body.String())
	}
	unchanged, err := svc.GetUserByID(admin.ID)
	if err != nil || unchanged.Password != "old-hash" {
		t.Fatalf("invalid password changed persisted credentials: %v", err)
	}

	newPassword := strings.Repeat("é", 36)
	w = performJSON(t, router, http.MethodPut, "/auth/users/1", map[string]any{
		"username": "admin",
		"email":    "admin@sylve.local",
		"password": newPassword,
		"admin":    true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var updated models.User
	if err := svc.DB.First(&updated, admin.ID).Error; err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	if updated.Password == "old-hash" || updated.Password == newPassword {
		t.Fatal("admin password was not safely updated")
	}
}

func TestEditUserHandlerNonExistentUser(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	body := map[string]any{
		"username": "testuser",
		"admin":    false,
	}
	w := performJSON(t, router, "PUT", "/auth/users/999", body)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
	resp := testutil.DecodeJSONResponse[apiResponse](t, w)
	if resp.Message != "user_not_found" {
		t.Fatalf("expected user_not_found, got: %s", resp.Message)
	}
}

func TestEditUserHandlerNewPrimaryGroupField(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "testuser", Password: "hashed"})
	router := setupRouter(svc)

	body := map[string]any{
		"username":        "testuser",
		"admin":           false,
		"newPrimaryGroup": true,
	}
	w := performJSON(t, router, "PUT", "/auth/users/1", body)

	if w.Code == http.StatusBadRequest {
		t.Fatalf("newPrimaryGroup should be accepted in request body, got 400: %s", w.Body.String())
	}
}

func TestEditUserHandlerAuxGroupIDs(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "testuser", Password: "hashed"})
	svc.DB.Create(&models.Group{Name: "dev_group"})
	router := setupRouter(svc)

	body := map[string]any{
		"username":    "testuser",
		"admin":       false,
		"auxGroupIds": []uint{1},
	}
	w := performJSON(t, router, "PUT", "/auth/users/1", body)
	if w.Code == http.StatusBadRequest {
		t.Fatalf("auxGroupIds should be accepted, got 400: %s", w.Body.String())
	}
}

func TestDeleteUserHandlerInvalidID(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, "DELETE", "/auth/users/abc", nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestDeleteUserHandlerNonExistentUser(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, "DELETE", "/auth/users/999", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUserCapabilitiesHandler(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users/capabilities", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Status string `json:"status"`
		Data   struct {
			DoasAvailable bool `json:"doasAvailable"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected status 'success', got: %s", resp.Status)
	}
}

func TestCreateUserHandlerSuccess(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	body := map[string]any{
		"username": "newuser",
		"password": "password123",
		"admin":    false,
	}
	w := performJSON(t, router, "POST", "/auth/users", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var resp internal.APIResponse[UserMutationResult]
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Status != "success" || resp.Data.ID == 0 || resp.Data.Username != "newuser" {
		t.Fatalf("unexpected create result: %+v", resp)
	}
}

func TestCreateUserHandlerDuplicateWithPAM(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "pamuser", Password: "hashed", Source: "pam"})
	router := setupRouter(svc)

	body := map[string]any{
		"username": "pamuser",
		"password": "password123",
		"admin":    false,
	}
	w := performJSON(t, router, "POST", "/auth/users", body)
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	resp := testutil.DecodeJSONResponse[apiResponse](t, w)
	if resp.Error != "user_source_conflict" {
		t.Fatalf("expected user_source_conflict, got: %s", resp.Error)
	}
}

func TestEditUserHandlerSuccess(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "editme", Password: "hashed", Source: "local"})
	router := setupRouter(svc)

	body := map[string]any{
		"username": "editme",
		"fullName": "New Name",
		"admin":    false,
	}
	w := performJSON(t, router, "PUT", "/auth/users/1", body)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	resp := testutil.DecodeJSONResponse[apiResponse](t, w)
	if resp.Status != "success" {
		t.Fatalf("expected status 'success', got: %s", resp.Status)
	}
}

func TestListUsersHandlerFilterBySource(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "local1", Password: "hashed", Source: "local"})
	svc.DB.Create(&models.User{Username: "local2", Password: "hashed", Source: "local"})
	svc.DB.Create(&models.User{Username: "pam1", Password: "hashed", Source: "pam"})
	router := setupRouter(svc)

	w := performJSON(t, router, "GET", "/auth/users?source=local", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp1 internal.APIResponse[[]PublicUser]
	if err := json.Unmarshal(w.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if len(resp1.Data) != 2 {
		t.Fatalf("expected 2 local users, got: %d", len(resp1.Data))
	}

	w = performJSON(t, router, "GET", "/auth/users?source=pam", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var resp2 internal.APIResponse[[]PublicUser]
	if err := json.Unmarshal(w.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if len(resp2.Data) != 1 {
		t.Fatalf("expected 1 PAM user, got: %d", len(resp2.Data))
	}
}

func TestDeleteUserHandlerSuccess(t *testing.T) {
	svc := newTestAuthService(t)
	svc.DB.Create(&models.User{Username: "delete_me", Password: "hashed", Source: "local"})
	router := setupRouter(svc)

	w := performJSON(t, router, "DELETE", "/auth/users/1", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp internal.APIResponse[UserMutationResult]
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Status != "success" || resp.Data.ID != 1 || resp.Data.Username != "delete_me" {
		t.Fatalf("unexpected delete result: %+v", resp)
	}

	var count int64
	svc.DB.Model(&models.User{}).Where("username = ?", "delete_me").Count(&count)
	if count != 0 {
		t.Fatalf("expected user to be deleted, got: %d rows", count)
	}
}

func TestDeleteUserHandlerHomeRemovalFlag(t *testing.T) {
	svc := newTestAuthService(t)
	if err := svc.DB.Create(&models.User{Username: "alice", UID: 1001, Source: "pam"}).Error; err != nil {
		t.Fatalf("seed PAM user: %v", err)
	}
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		if command == "/usr/bin/id" {
			return "uid=1001(alice) gid=1001(alice)", nil
		}
		if command == "/usr/sbin/pw" && len(args) > 0 && args[0] == "usershow" {
			return "alice:*:1001:1001::0:0:Alice:/var/restic:/bin/sh", nil
		}
		return "", errors.New("unexpected Unix command")
	}))
	router := setupRouter(svc)
	for _, test := range []struct {
		query  string
		status int
		code   string
	}{
		{"true", http.StatusConflict, "unsafe_home_directory"},
		{"invalid", http.StatusBadRequest, "invalid_removehome_param"},
		{"", http.StatusBadRequest, "invalid_removehome_param"},
		{"false&removehome=true", http.StatusBadRequest, "invalid_removehome_param"},
	} {
		t.Run(test.query, func(t *testing.T) {
			w := performJSON(t, router, http.MethodDelete, "/auth/users/1?removehome="+test.query, nil)
			if w.Code != test.status || testutil.DecodeJSONResponse[apiResponse](t, w).Error != test.code {
				t.Fatalf("status=%d want=%d: %s", w.Code, test.status, w.Body.String())
			}
		})
	}
}

func TestCreatePamUserHandlerRequiresPassword(t *testing.T) {
	svc := newTestAuthService(t)
	router := setupRouter(svc)

	w := performJSON(t, router, http.MethodPost, "/auth/users/pam", map[string]any{
		"username":     "pamuser",
		"admin":        false,
		"uid":          1001,
		"homeDirPerms": 493,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "Password") {
		t.Fatalf("binding response exposed request internals: %s", w.Body.String())
	}
}

func TestImportUserHandlerMapsSourceConflict(t *testing.T) {
	svc := newTestAuthService(t)
	if err := svc.DB.Create(&models.User{
		Username: "existing",
		Password: "hashed",
		Source:   "local",
	}).Error; err != nil {
		t.Fatalf("seed local user: %v", err)
	}
	router := setupRouter(svc)

	w := performJSON(t, router, http.MethodPost, "/auth/users/import", map[string]any{
		"username": "existing",
		"admin":    false,
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	response := testutil.DecodeJSONResponse[apiResponse](t, w)
	if response.Error != "user_source_conflict" {
		t.Fatalf("expected user_source_conflict, got %q", response.Error)
	}
}

func TestListImportableUsersHandlerReturnsUnixCandidateDTO(t *testing.T) {
	svc := newTestAuthService(t)
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		if command == "/usr/sbin/pw" {
			return "alice:*:1001:1001::0:0:Alice Example:/home/alice:/bin/sh\n", nil
		}
		return "", nil
	}))
	router := setupRouter(svc)

	w := performJSON(t, router, http.MethodGet, "/auth/users/importable", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var response internal.APIResponse[[]authService.ImportableUnixUser]
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Data) != 1 || response.Data[0].GID != 1001 {
		t.Fatalf("unexpected importable users: %+v", response.Data)
	}
	if strings.Contains(w.Body.String(), `"id"`) || strings.Contains(w.Body.String(), `"source"`) {
		t.Fatalf("response fabricated database-user fields: %s", w.Body.String())
	}
}

func TestGetNextUIDHandlerReportsDiscoveryFailure(t *testing.T) {
	svc := newTestAuthService(t)
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		return "", errors.New("pw unavailable")
	}))
	router := setupRouter(svc)

	w := performJSON(t, router, http.MethodGet, "/auth/users/uid/next", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
	response := testutil.DecodeJSONResponse[apiResponse](t, w)
	if response.Error != "unix_user_discovery_failed" {
		t.Fatalf("expected unix_user_discovery_failed, got %q", response.Error)
	}
	if strings.Contains(w.Body.String(), "pw unavailable") {
		t.Fatalf("response exposed dependency details: %s", w.Body.String())
	}
}

func TestImportExternalUserHandlerWithoutEnumeration(t *testing.T) {
	service := newTestAuthService(t)
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		switch command {
		case "/usr/bin/id":
			if len(args) == 2 && args[0] == "-Gn" {
				return "directory-users", nil
			}
			return "uid=344200007(mhahl-a) gid=344200007(directory-users)", nil
		case "/usr/bin/getent":
			return "directory-users:*:344200007:", nil
		case "/usr/sbin/pw":
			if len(args) == 5 && args[0] == "-V" {
				return "no such user or group", errors.New("exit status 67")
			}
			if len(args) == 2 && args[0] == "usershow" && args[1] == "-a" {
				return "", nil
			}
			if len(args) == 3 && args[0] == "usershow" && args[1] == "-n" {
				return "mhahl-a:*:344200007:344200007::0:0:Mark Hahl:/nonexistent:/usr/local/bin/bash", nil
			}
		}
		t.Fatalf("unexpected Unix mutation: %s %v", command, args)
		return "", nil
	}))
	router := setupRouter(service)
	w := performJSON(t, router, http.MethodGet, "/auth/users/importable", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("discovery failed: %s", w.Body.String())
	}
	var candidates internal.APIResponse[[]authService.ImportableUnixUser]
	if err := json.Unmarshal(w.Body.Bytes(), &candidates); err != nil || len(candidates.Data) != 0 {
		t.Fatalf("enumeration should be empty: %s", w.Body.String())
	}
	w = performJSON(t, router, http.MethodPost, "/auth/users/import", map[string]any{
		"username": "mhahl-a", "admin": true,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("import failed: %s", w.Body.String())
	}
	user, err := service.GetUserByUsername("mhahl-a")
	if err != nil {
		t.Fatal(err)
	}
	w = performJSON(t, router, http.MethodGet, "/auth/users?source=pam", nil)
	var users internal.APIResponse[[]PublicUser]
	if err := json.Unmarshal(w.Body.Bytes(), &users); err != nil || len(users.Data) != 1 ||
		!users.Data[0].ExternallyManaged || !users.Data[0].Groups[0].ExternallyManaged {
		t.Fatalf("ownership missing from public DTO: %s", w.Body.String())
	}
	path := fmt.Sprintf("/auth/users/%d", user.ID)
	payload := map[string]any{
		"username": user.Username, "admin": true, "uid": user.UID,
		"shell": user.Shell, "homeDirectory": user.HomeDirectory, "homeDirPerms": user.HomeDirPerms,
		"primaryGroupId": user.PrimaryGroupID, "email": "admin@example.com",
	}
	w = performJSON(t, router, http.MethodPut, path, payload)
	if w.Code != http.StatusOK {
		t.Fatalf("Sylve metadata edit failed: %s", w.Body.String())
	}
	payload["uid"] = 1001
	w = performJSON(t, router, http.MethodPut, path, payload)
	if w.Code != http.StatusConflict || testutil.DecodeJSONResponse[apiResponse](t, w).Error != "external_user_read_only" {
		t.Fatalf("Unix mutation was not rejected: %s", w.Body.String())
	}
	w = performJSON(t, router, http.MethodDelete, path+"?removehome=true", nil)
	if w.Code != http.StatusConflict || testutil.DecodeJSONResponse[apiResponse](t, w).Error != "external_user_read_only" {
		t.Fatalf("home removal was not rejected: %s", w.Body.String())
	}
	w = performJSON(t, router, http.MethodDelete, path, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("unregister failed: %s", w.Body.String())
	}
}

func TestImportUserHandlerDistinguishesInvalidAndProtectedUIDs(t *testing.T) {
	for _, test := range []struct {
		uid    int
		status int
		code   string
	}{
		{0, http.StatusConflict, "protected_system_user"},
		{65534, http.StatusConflict, "protected_system_user"},
		{-1, http.StatusBadRequest, "invalid_uid"},
		{4294967295, http.StatusBadRequest, "invalid_uid"},
	} {
		t.Run(fmt.Sprint(test.uid), func(t *testing.T) {
			service := newTestAuthService(t)
			t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
				if command == "/usr/bin/id" {
					return "found", nil
				}
				return fmt.Sprintf("alias:*:%d:1001::0:0:Alias:/nonexistent:/bin/sh", test.uid), nil
			}))
			w := performJSON(t, setupRouter(service), http.MethodPost, "/auth/users/import", map[string]any{
				"username": "alias", "admin": true,
			})
			if w.Code != test.status || testutil.DecodeJSONResponse[apiResponse](t, w).Error != test.code {
				t.Fatalf("unexpected UID error: status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestUserHandlersPersistGuestActionSetting(t *testing.T) {
	for _, source := range []string{"local", "pam"} {
		for _, enabled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", source, enabled), func(t *testing.T) {
				service := newTestAuthService(t)
				router := setupRouter(service)
				unixCreated := false
				if source == "pam" {
					if err := service.DB.Create(&models.Group{Name: "sylve_g"}).Error; err != nil {
						t.Fatal(err)
					}
					t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
						switch command {
						case "/usr/bin/id":
							if !unixCreated {
								return "no such user", errors.New("exit status 1")
							}
							if len(args) > 0 && args[0] == "-Gn" {
								return "sylve_g", nil
							}
							return "uid=1001(testuser) gid=1001(sylve_g)", nil
						case "/usr/bin/getent":
							return "sylve_g:*:1001:", nil
						case "/usr/sbin/pw":
							if len(args) > 1 && args[0] == "usershow" {
								return "no such user", errors.New("exit status 67")
							}
							if len(args) > 1 && args[0] == "user" && args[1] == "add" {
								unixCreated = true
							}
						}
						return "", nil
					}))
					t.Cleanup(system.SetRunCommandWithInput(func(string, string, ...string) (string, error) {
						return "", nil
					}))
				}

				body := map[string]any{
					"username":            "testuser",
					"password":            "password123",
					"admin":               true,
					"confirmGuestActions": enabled,
					"uid":                 1001,
					"shell":               "/bin/sh",
					"homeDirectory":       "/nonexistent",
					"homeDirPerms":        493,
				}
				endpoint := "/auth/users"
				if source == "pam" {
					endpoint += "/pam"
				}
				response := performJSON(t, router, http.MethodPost, endpoint, body)
				if response.Code != http.StatusCreated {
					t.Fatalf("create: status=%d body=%s", response.Code, response.Body.String())
				}
				user, err := service.GetUserByUsername("testuser")
				if err != nil {
					t.Fatal(err)
				}
				if user.ConfirmGuestActions != enabled {
					t.Fatalf("create: confirmGuestActions=%v want=%v", user.ConfirmGuestActions, enabled)
				}
				if err := service.DB.Create(&models.Token{UserID: user.ID, Token: "unchanged-session"}).Error; err != nil {
					t.Fatal(err)
				}
				delete(body, "password")
				for _, edit := range []struct {
					value any
					want  bool
				}{
					{value: true, want: true},
					{value: nil, want: true},
					{value: false, want: false},
					{value: nil, want: false},
				} {
					if edit.value == nil {
						delete(body, "confirmGuestActions")
					} else {
						body["confirmGuestActions"] = edit.value
					}
					response = performJSON(t, router, http.MethodPut, fmt.Sprintf("/auth/users/%d", user.ID), body)
					if response.Code != http.StatusOK {
						t.Fatalf("edit: status=%d body=%s", response.Code, response.Body.String())
					}
					updated, err := service.GetUserByID(user.ID)
					if err != nil {
						t.Fatal(err)
					}
					if updated.ConfirmGuestActions != edit.want || publicUserFromModel(*updated).ConfirmGuestActions != edit.want {
						t.Fatalf("edit: confirmGuestActions=%v want=%v", updated.ConfirmGuestActions, edit.want)
					}
					var count int64
					if err := service.DB.Model(&models.Token{}).Where("user_id = ?", user.ID).Count(&count).Error; err != nil {
						t.Fatal(err)
					}
					if count != 1 {
						t.Fatal("changing confirmation settings must not revoke sessions")
					}
				}
			})
		}
	}
}
