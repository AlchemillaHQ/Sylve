// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"gorm.io/gorm"
)

func TestWireGuardClientValidatesPrivateKey(t *testing.T) {
	tests := []struct {
		name       string
		edit       bool
		privateKey string
		wantErr    string
	}{
		{"create requires key", false, "", ErrWireGuardClientPrivateKeyReq.Error()},
		{"create rejects invalid key", false, "invalid-key", "invalid_wireguard_private_key"},
		{"edit requires key", true, "", ErrWireGuardClientPrivateKeyReq.Error()},
		{"edit rejects invalid key", true, "invalid-key", "invalid_wireguard_private_key"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
			seedWireGuardServiceEnabled(t, db)

			var err error
			if tt.edit {
				privateKey := mustGenerateWireGuardPrivateKey(t)
				client := networkModels.WireGuardClient{
					Name:          "client-edit-key",
					EndpointHost:  "198.51.100.10",
					EndpointPort:  51820,
					PrivateKey:    privateKey.String(),
					PublicKey:     privateKey.PublicKey().String(),
					PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
					AllowedIPs:    []string{"10.10.0.0/16"},
					Addresses:     []string{"10.210.1.2/32"},
				}
				if err := db.Create(&client).Error; err != nil {
					t.Fatalf("failed to seed client: %v", err)
				}
				err = svc.EditWireGuardClient(&WireGuardClientRequest{ID: &client.ID, PrivateKey: tt.privateKey})
			} else {
				req := validWireGuardClientRequest(t, "client-create-key", false)
				req.PrivateKey = tt.privateKey
				_, err = svc.CreateWireGuardClient(&req)
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestCreateWireGuardClientUsesProvidedPrivateKey(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	stubWireGuardClientRuntime(t)

	enabled := false
	privateKey := mustGenerateWireGuardPrivateKey(t)
	peerPublicKey := mustGenerateWireGuardPrivateKey(t).PublicKey().String()

	_, err := svc.CreateWireGuardClient(&WireGuardClientRequest{
		Name:          "client-provided-key",
		Enabled:       &enabled,
		EndpointHost:  "198.51.100.11",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PeerPublicKey: peerPublicKey,
		AllowedIPs:    []string{"10.20.0.0/16"},
		Addresses:     []string{"10.220.1.2/32"},
	})
	if err != nil {
		t.Fatalf("expected create to succeed, got: %v", err)
	}

	var created networkModels.WireGuardClient
	if err := db.Where("name = ?", "client-provided-key").First(&created).Error; err != nil {
		t.Fatalf("failed to load created client: %v", err)
	}

	if created.PrivateKey != privateKey.String() {
		t.Fatalf("expected private key to be stored as provided")
	}
	if created.PublicKey != privateKey.PublicKey().String() {
		t.Fatalf("expected public key derived from provided private key")
	}
}

func TestCreateWireGuardClientStoresFIB(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	stubWireGuardClientRuntime(t)

	enabled := false
	fib := uint(3)
	privateKey := mustGenerateWireGuardPrivateKey(t)
	peerPublicKey := mustGenerateWireGuardPrivateKey(t).PublicKey().String()

	_, err := svc.CreateWireGuardClient(&WireGuardClientRequest{
		Name:          "client-fib-create",
		Enabled:       &enabled,
		EndpointHost:  "198.51.100.11",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PeerPublicKey: peerPublicKey,
		AllowedIPs:    []string{"10.20.0.0/16"},
		Addresses:     []string{"10.220.1.2/32"},
		FIB:           &fib,
	})
	if err != nil {
		t.Fatalf("expected create to succeed, got: %v", err)
	}

	var created networkModels.WireGuardClient
	if err := db.Where("name = ?", "client-fib-create").First(&created).Error; err != nil {
		t.Fatalf("failed to load created client: %v", err)
	}
	if created.FIB != fib {
		t.Fatalf("expected client fib=%d, got %d", fib, created.FIB)
	}
}

func TestEditWireGuardClientUpdatesDerivedPublicKey(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	stubWireGuardClientRuntime(t)

	oldPrivateKey := mustGenerateWireGuardPrivateKey(t)
	client := networkModels.WireGuardClient{
		Enabled:       false,
		Name:          "client-key-rotate",
		EndpointHost:  "198.51.100.12",
		EndpointPort:  51820,
		PrivateKey:    oldPrivateKey.String(),
		PublicKey:     oldPrivateKey.PublicKey().String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.20.0.0/16"},
		Addresses:     []string{"10.230.1.2/32"},
	}
	if err := db.Create(&client).Error; err != nil {
		t.Fatalf("failed to seed client: %v", err)
	}

	newPrivateKey := mustGenerateWireGuardPrivateKey(t)
	err := svc.EditWireGuardClient(&WireGuardClientRequest{
		ID:         &client.ID,
		PrivateKey: newPrivateKey.String(),
	})
	if err != nil {
		t.Fatalf("expected edit to succeed, got: %v", err)
	}

	var updated networkModels.WireGuardClient
	if err := db.First(&updated, client.ID).Error; err != nil {
		t.Fatalf("failed to load updated client: %v", err)
	}

	if updated.PrivateKey != newPrivateKey.String() {
		t.Fatalf("expected updated private key to match request")
	}
	if updated.PublicKey != newPrivateKey.PublicKey().String() {
		t.Fatalf("expected updated public key to be derived from private key")
	}
}

func TestEditWireGuardClientUpdatesFIB(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	stubWireGuardClientRuntime(t)

	privateKey := mustGenerateWireGuardPrivateKey(t)
	client := networkModels.WireGuardClient{
		Enabled:       false,
		Name:          "client-fib-edit",
		EndpointHost:  "198.51.100.12",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PublicKey:     privateKey.PublicKey().String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.20.0.0/16"},
		Addresses:     []string{"10.230.1.2/32"},
		FIB:           1,
	}
	if err := db.Create(&client).Error; err != nil {
		t.Fatalf("failed to seed client: %v", err)
	}

	newPrivateKey := mustGenerateWireGuardPrivateKey(t)
	fib := uint(4)
	err := svc.EditWireGuardClient(&WireGuardClientRequest{
		ID:         &client.ID,
		PrivateKey: newPrivateKey.String(),
		FIB:        &fib,
	})
	if err != nil {
		t.Fatalf("expected edit to succeed, got: %v", err)
	}

	var updated networkModels.WireGuardClient
	if err := db.First(&updated, client.ID).Error; err != nil {
		t.Fatalf("failed to load updated client: %v", err)
	}
	if updated.FIB != fib {
		t.Fatalf("expected updated fib=%d, got %d", fib, updated.FIB)
	}
}

func TestCreateWireGuardClientPreservesDisabledStateAndReturnsID(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)

	enabled := false
	privateKey := mustGenerateWireGuardPrivateKey(t)
	clientID, err := svc.CreateWireGuardClient(&WireGuardClientRequest{
		Name:          "disabled-client",
		Enabled:       &enabled,
		EndpointHost:  "198.51.100.30",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.30.0.0/16"},
		Addresses:     []string{"10.230.0.2/32"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if clientID == 0 {
		t.Fatal("created client id was zero")
	}

	var stored networkModels.WireGuardClient
	if err := db.First(&stored, clientID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Enabled {
		t.Fatal("disabled client was persisted as enabled")
	}
}

func TestWireGuardClientValidationAndNameConflict(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	enabled := false
	privateKey := mustGenerateWireGuardPrivateKey(t)
	request := WireGuardClientRequest{
		Name:          "office",
		Enabled:       &enabled,
		EndpointHost:  "invalid host",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.30.0.0/16"},
		Addresses:     []string{"10.230.0.2/32"},
	}
	if _, err := svc.CreateWireGuardClient(&request); !errors.Is(err, ErrInvalidWireGuardClient) {
		t.Fatalf("expected invalid endpoint error, got %v", err)
	}

	request.EndpointHost = "vpn.example.com"
	if _, err := svc.CreateWireGuardClient(&request); err != nil {
		t.Fatal(err)
	}
	request.PrivateKey = mustGenerateWireGuardPrivateKey(t).String()
	if _, err := svc.CreateWireGuardClient(&request); !errors.Is(err, ErrWireGuardClientConflict) {
		t.Fatalf("expected duplicate name conflict, got %v", err)
	}
}

func validWireGuardClientRequest(t *testing.T, name string, enabled bool) WireGuardClientRequest {
	t.Helper()
	privateKey := mustGenerateWireGuardPrivateKey(t)
	return WireGuardClientRequest{
		Name:          name,
		Enabled:       &enabled,
		EndpointHost:  "198.51.100.40",
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.40.0.0/16"},
		Addresses:     []string{"10.240.0.2/32"},
	}
}

func injectNextWireGuardClientApplyFailure(t *testing.T) {
	t.Helper()
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() { wireGuardRunCommand = previousRunCommand })

	failNext := true
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if failNext && len(args) > 0 && args[0] == "syncconf" {
			failNext = false
			return "", errors.New("injected wireguard client apply failure")
		}
		return previousRunCommand(command, args...)
	}
}

func TestWireGuardClientRuntimeFailureRestoresDatabaseState(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
		seedWireGuardServiceEnabled(t, db)
		stubWireGuardClientRuntime(t)
		injectNextWireGuardClientApplyFailure(t)

		request := validWireGuardClientRequest(t, "create-rollback", true)
		if _, err := svc.CreateWireGuardClient(&request); err == nil {
			t.Fatal("expected create runtime failure")
		}
		var count int64
		if err := db.Model(&networkModels.WireGuardClient{}).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("created client remained after rollback: count=%d", count)
		}
	})

	t.Run("edit", func(t *testing.T) {
		svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
		seedWireGuardServiceEnabled(t, db)
		stubWireGuardClientRuntime(t)
		request := validWireGuardClientRequest(t, "before-edit", true)
		clientID, err := svc.CreateWireGuardClient(&request)
		if err != nil {
			t.Fatal(err)
		}
		injectNextWireGuardClientApplyFailure(t)

		request.ID = &clientID
		request.Name = "after-edit"
		if err := svc.EditWireGuardClient(&request); err == nil {
			t.Fatal("expected edit runtime failure")
		}
		var stored networkModels.WireGuardClient
		if err := db.First(&stored, clientID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Name != "before-edit" {
			t.Fatalf("client edit was not rolled back: name=%q", stored.Name)
		}
	})

	t.Run("enabled state", func(t *testing.T) {
		svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
		seedWireGuardServiceEnabled(t, db)
		stubWireGuardClientRuntime(t)
		request := validWireGuardClientRequest(t, "state-rollback", false)
		clientID, err := svc.CreateWireGuardClient(&request)
		if err != nil {
			t.Fatal(err)
		}
		injectNextWireGuardClientApplyFailure(t)

		if err := svc.SetWireGuardClientEnabled(clientID, true); err == nil {
			t.Fatal("expected enabled-state runtime failure")
		}
		var stored networkModels.WireGuardClient
		if err := db.First(&stored, clientID).Error; err != nil {
			t.Fatal(err)
		}
		if stored.Enabled {
			t.Fatal("client enabled state was not rolled back")
		}
	})

	t.Run("delete", func(t *testing.T) {
		svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
		seedWireGuardServiceEnabled(t, db)
		stubWireGuardClientRuntime(t)
		request := validWireGuardClientRequest(t, "delete-rollback", true)
		clientID, err := svc.CreateWireGuardClient(&request)
		if err != nil {
			t.Fatal(err)
		}

		previousRunCommand := wireGuardRunCommand
		failDestroy := true
		wireGuardRunCommand = func(command string, args ...string) (string, error) {
			if failDestroy && command == "/sbin/ifconfig" && len(args) == 2 && args[1] == "destroy" {
				failDestroy = false
				return "", errors.New("injected wireguard client teardown failure")
			}
			return previousRunCommand(command, args...)
		}
		t.Cleanup(func() { wireGuardRunCommand = previousRunCommand })

		if err := svc.DeleteWireGuardClient(clientID); err == nil {
			t.Fatal("expected delete runtime failure")
		}
		var stored networkModels.WireGuardClient
		if err := db.First(&stored, clientID).Error; err != nil {
			t.Fatalf("deleted client was not restored: %v", err)
		}
		if stored.Name != request.Name || !stored.Enabled {
			t.Fatalf("restored client changed: %+v", stored)
		}
	})
}

func seedWireGuardServiceEnabled(t *testing.T, db *gorm.DB) {
	t.Helper()

	basic := models.BasicSettings{
		Services: []models.AvailableService{models.WireGuard},
	}
	if err := db.Create(&basic).Error; err != nil {
		t.Fatalf("failed to seed basic settings: %v", err)
	}
}

func stubWireGuardClientRuntime(t *testing.T) *fakeWireGuardRuntime {
	t.Helper()

	previousRunCommand := wireGuardRunCommand
	previousListInterfaces := wireGuardListInterfaces
	previousResolveWGBinaryPath := wireGuardResolveWGBinaryPath
	previousHasAddress := wireGuardInterfaceHasAddress
	previousRouteTable := wireGuardRouteTable
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardListInterfaces = previousListInterfaces
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardInterfaceHasAddress = previousHasAddress
		wireGuardRouteTable = previousRouteTable
	})

	runtime := newFakeWireGuardRuntime()
	wireGuardRunCommand = runtime.runCommand
	wireGuardListInterfaces = runtime.listInterfaces
	wireGuardRouteTable = runtime.routeTable
	wireGuardResolveWGBinaryPath = func() (string, error) {
		return "/usr/bin/wg", nil
	}
	wireGuardInterfaceHasAddress = func(string, string) (bool, error) {
		return true, nil
	}
	return runtime
}

func TestWireGuardClientListenPortMustBeFree(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardServer{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	if err := db.Create(&networkModels.WireGuardServer{Port: 51820}).Error; err != nil {
		t.Fatal(err)
	}
	port := func(value uint) *uint { return &value }

	request := validWireGuardClientRequest(t, "office", false)
	request.ListenPort = port(51820)
	if _, err := svc.CreateWireGuardClient(&request); WireGuardErrorCode(err) != "wireguard_client_listen_port_used_by_server" {
		t.Fatalf("server port: err=%v", err)
	}
	request.ListenPort = port(51900)
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	other := validWireGuardClientRequest(t, "branch", false)
	other.ListenPort = port(51900)
	if _, err := svc.CreateWireGuardClient(&other); WireGuardErrorCode(err) != "wireguard_client_listen_port_conflict" {
		t.Fatalf("another client's port: err=%v", err)
	}
	request.ID = &id
	if err := svc.EditWireGuardClient(&request); err != nil {
		t.Fatalf("editing a client kept its own port: %v", err)
	}
}

func TestWireGuardClientRoutesAnotherInterfaceUsesAreRejected(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.WireGuardClient{})
	seedWireGuardServiceEnabled(t, db)
	runtime := stubWireGuardClientRuntime(t)
	runtime.routes["10.40.0.0/16"] = "lo0"
	routeAllowedIPs := true

	request := validWireGuardClientRequest(t, "office", true)
	request.RouteAllowedIPs = &routeAllowedIPs
	if _, err := svc.CreateWireGuardClient(&request); WireGuardErrorCode(err) != "wireguard_client_route_conflict" {
		t.Fatalf("create: err=%v", err)
	}
	disabled := false
	request.Enabled = &disabled
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetWireGuardClientEnabled(id, true); WireGuardErrorCode(err) != "wireguard_client_route_conflict" {
		t.Fatalf("enable: err=%v", err)
	}

	running := validWireGuardClientRequest(t, "branch", true)
	running.RouteAllowedIPs = &routeAllowedIPs
	running.AllowedIPs = []string{"10.50.0.0/16"}
	runningID, err := svc.CreateWireGuardClient(&running)
	if err != nil {
		t.Fatal(err)
	}
	running.ID = &runningID
	running.AllowedIPs = []string{"10.50.0.0/16", "10.40.0.0/16"}
	if err := svc.EditWireGuardClient(&running); WireGuardErrorCode(err) != "wireguard_client_route_conflict" {
		t.Fatalf("edit: err=%v", err)
	}
	if runtime.routes["10.40.0.0/16"] != "lo0" {
		t.Fatalf("another interface's route changed: %v", runtime.routes)
	}
}
