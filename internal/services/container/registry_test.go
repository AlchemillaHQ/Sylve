// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

func TestLoginErrorsSayWhatWentWrong(t *testing.T) {
	if err := loginError(nil); err != nil {
		t.Fatalf("loginError(nil) = %v", err)
	}
	for _, tt := range []struct {
		err  error
		want string
	}{
		{errors.New(`podman_login_failed: login attempt to ghcr.io failed with status: authenticating creds for "ghcr.io": Requesting bearer token: received unexpected HTTP status: 403 Forbidden`), "registry_login_refused: "},
		{errors.New("podman_login_failed: login attempt to docker.io failed with status: 401 Unauthorized"), "registry_login_refused: "},
		{errors.New("podman_login_failed: login attempt to quay.io failed with status: unauthorized: incorrect username or password"), "registry_login_refused: "},
		{errors.New(`podman_login_failed: login attempt to localhost:1 failed with status: authenticating creds for "localhost:1": pinging container registry localhost:1: Get "http://localhost:1/v2/": dial tcp [::1]:1: connect: connection refused`), "registry_unreachable: login attempt to localhost:1"},
		{errors.New(`podman_login_failed: login attempt to nowhere.invalid failed with status: dial tcp: lookup nowhere.invalid: no such host`), "registry_unreachable: "},
		{fmt.Errorf("podman_login_failed: %w", context.DeadlineExceeded), "registry_unreachable: no answer within 30s"},
		{errors.New("podman_service_failed: exit status 125"), "registry_check_unavailable: podman_service_failed: exit status 125"},
		{errors.New("podman_login_failed: dial unix /var/run/sylve/podman/tank/podman.sock: connect: no such file or directory"), "registry_check_unavailable: dial unix"},
	} {
		if got := loginError(tt.err); got == nil || !strings.HasPrefix(got.Error(), tt.want) {
			t.Errorf("loginError(%q) = %v, want %s…", tt.err, got, tt.want)
		}
	}
}

func TestCheckedLoginsAreOnlySavedOnceTheRegistryTakesThem(t *testing.T) {
	service := newTestService(t)
	var checked []containerModels.RegistryCredential
	service.checkLoginFn = func(_ context.Context, credential containerModels.RegistryCredential) error {
		checked = append(checked, credential)
		if credential.Password != "right" {
			return errors.New("podman_login_failed: login attempt to ghcr.io failed with status: 401 Unauthorized")
		}
		return nil
	}
	saved := func() []containerModels.RegistryCredential {
		var credentials []containerModels.RegistryCredential
		if err := service.DB.Find(&credentials).Error; err != nil {
			t.Fatal(err)
		}
		return credentials
	}
	auth := filepath.Join(service.DataDir, "auth.json")

	request := containerServiceInterfaces.RegistryCredentialRequest{Registry: " ghcr.io ", Username: "octo", Password: "wrong", Check: true}
	if _, err := service.SaveRegistryCredential(context.Background(), request); err == nil || !strings.HasPrefix(err.Error(), "registry_login_refused: ") {
		t.Fatalf("refused login saved: %v", err)
	}
	if len(checked) != 1 || checked[0].Registry != "ghcr.io" || checked[0].Username != "octo" {
		t.Fatalf("checked %+v", checked)
	}
	if len(saved()) != 0 {
		t.Fatal("a refused login was stored")
	}
	if _, err := os.Stat(auth); !os.IsNotExist(err) {
		t.Fatalf("auth file written for a refused login: %v", err)
	}

	request.Registry = "ghcr.io/octo"
	if _, err := service.SaveRegistryCredential(context.Background(), request); err == nil || err.Error() != "invalid_registry_credential" {
		t.Fatalf("invalid registry = %v", err)
	}
	if len(checked) != 1 {
		t.Fatal("checked an invalid login")
	}

	request.Registry, request.Check = "ghcr.io", false
	if _, err := service.SaveRegistryCredential(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(checked) != 1 || len(saved()) != 1 {
		t.Fatalf("unchecked save: %d checks, %d saved", len(checked), len(saved()))
	}

	request.Password, request.Check = "right", true
	if _, err := service.SaveRegistryCredential(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(checked) != 2 {
		t.Fatalf("checks = %d, want 2", len(checked))
	}
	if credentials := saved(); len(credentials) != 1 || credentials[0].Password != "right" {
		t.Fatalf("saved %+v", credentials)
	}
	data, err := os.ReadFile(auth)
	if err != nil || !strings.Contains(string(data), base64.StdEncoding.EncodeToString([]byte("octo:right"))) {
		t.Fatalf("auth file = %s, %v", data, err)
	}
}

func TestLoginsCantBeCheckedWithoutAPool(t *testing.T) {
	service := newTestService(t)
	if err := service.DB.Model(&models.BasicSettings{}).Where("1 = 1").Update("pools", []string{}).Error; err != nil {
		t.Fatal(err)
	}
	err := service.checkLogin(context.Background(), containerModels.RegistryCredential{Registry: "ghcr.io", Username: "octo", Password: "right"})
	if err == nil || !strings.HasPrefix(err.Error(), "registry_check_unavailable: ") {
		t.Fatalf("checkLogin = %v", err)
	}
}

func TestRequestsReachLibpodOrTheCompatAPI(t *testing.T) {
	for path, want := range map[string]string{
		"/images/json":      "http://podman/v5.0.0/libpod/images/json",
		podmanURL + "/auth": "http://podman/v5.0.0/auth",
	} {
		request, err := newRequest(context.Background(), "POST", path, map[string]string{"a": "b"})
		if err != nil {
			t.Fatal(err)
		}
		if request.URL.String() != want || request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("newRequest(%q) = %s %v, want %s", path, request.URL, request.Header, want)
		}
	}
}
