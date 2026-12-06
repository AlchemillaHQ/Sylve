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
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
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
	previousInterfaceAddrs := wireGuardInterfaceAddrs
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardListInterfaces = previousListInterfaces
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardInterfaceHasAddress = previousHasAddress
		wireGuardRouteTable = previousRouteTable
		wireGuardInterfaceAddrs = previousInterfaceAddrs
	})

	runtime := newFakeWireGuardRuntime()
	wireGuardRunCommand = runtime.runCommand
	wireGuardListInterfaces = runtime.listInterfaces
	wireGuardRouteTable = runtime.routeTable
	wireGuardInterfaceAddrs = runtime.interfaceAddrs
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

func newWireGuardClientRuntimeTest(t *testing.T) (*Service, *gorm.DB, *fakeWireGuardRuntime) {
	t.Helper()
	svc, db := newNetworkServiceForTest(t,
		&models.BasicSettings{},
		&networkModels.WireGuardServer{},
		&networkModels.WireGuardClient{},
		&networkModels.StaticRoute{},
	)
	seedWireGuardServiceEnabled(t, db)
	runtime := stubWireGuardClientRuntime(t)
	runtime.routes["0.0.0.0/0"] = "192.0.2.1"
	return svc, db, runtime
}

func storedWireGuardClient(t *testing.T, db *gorm.DB, id uint) networkModels.WireGuardClient {
	t.Helper()
	var client networkModels.WireGuardClient
	if err := db.First(&client, id).Error; err != nil {
		t.Fatal(err)
	}
	return client
}

func TestWireGuardClientEditsApplyInPlace(t *testing.T) {
	svc, db, runtime := newWireGuardClientRuntimeTest(t)
	routeAllowedIPs := true
	request := validWireGuardClientRequest(t, "office", true)
	request.RouteAllowedIPs = &routeAllowedIPs
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	name := wireGuardClientInterfaceName(id)
	startedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := db.Model(&networkModels.WireGuardClient{}).Where("id = ?", id).Update("restarted_at", startedAt).Error; err != nil {
		t.Fatal(err)
	}

	mtu := uint(1300)
	request.ID = &id
	request.Name = "Office"
	request.MTU = &mtu
	request.AllowedIPs = []string{"10.41.0.0/16"}
	if err := svc.EditWireGuardClient(&request); err != nil {
		t.Fatal(err)
	}
	if runtime.destroyCount(name) != 0 || !storedWireGuardClient(t, db, id).RestartedAt.Equal(startedAt) {
		t.Fatalf("an edit restarted the tunnel: destroyed=%d", runtime.destroyCount(name))
	}
	if runtime.routes["10.40.0.0/16"] != "" || runtime.routes["10.41.0.0/16"] != name {
		t.Fatalf("routes after the edit: %v", runtime.routes)
	}

	fib := uint(3)
	request.FIB = &fib
	if err := svc.EditWireGuardClient(&request); err != nil {
		t.Fatal(err)
	}
	if runtime.destroyCount(name) != 1 || storedWireGuardClient(t, db, id).RestartedAt.Equal(startedAt) {
		t.Fatalf("a FIB change didn't rebuild the tunnel: destroyed=%d", runtime.destroyCount(name))
	}
	if runtime.routes["10.41.0.0/16"] != name {
		t.Fatalf("routes after the rebuild: %v", runtime.routes)
	}
}

func TestWireGuardClientEndpointRouteFollowsTheGateway(t *testing.T) {
	svc, db, runtime := newWireGuardClientRuntimeTest(t)
	routeAllowedIPs := true
	request := validWireGuardClientRequest(t, "office", true)
	request.RouteAllowedIPs = &routeAllowedIPs
	request.EndpointHost = "203.0.113.5"
	request.AllowedIPs = []string{"203.0.113.0/24"}
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	if stored := storedWireGuardClient(t, db, id); runtime.routes["203.0.113.5"] != "192.0.2.1" || stored.EndpointRouteIP != "203.0.113.5" || stored.EndpointRouteVia != "192.0.2.1" {
		t.Fatalf("endpoint route = %q, stored %q via %q", runtime.routes["203.0.113.5"], stored.EndpointRouteIP, stored.EndpointRouteVia)
	}

	runtime.routes["0.0.0.0/0"] = "192.0.2.254"
	svc.wgClientMetricsCache = map[uint]*wgClientMetricsCache{id: {id: id, endpoint: "203.0.113.5"}}
	if svc.recheckWireGuardClient(id, []string{"203.0.113.5"}, true) {
		t.Fatal("a gateway change restarted the tunnel")
	}
	if runtime.routes["203.0.113.5"] != "192.0.2.254" || storedWireGuardClient(t, db, id).EndpointRouteVia != "192.0.2.254" {
		t.Fatalf("endpoint route after the gateway change: %v", runtime.routes)
	}

	if err := svc.DeleteWireGuardClient(id); err != nil {
		t.Fatal(err)
	}
	if _, ok := runtime.routes["203.0.113.5"]; ok {
		t.Fatalf("the endpoint route outlived the client: %v", runtime.routes)
	}
}

func TestWireGuardClientEndpointRouteOnlyWhenNeeded(t *testing.T) {
	for _, test := range []struct {
		name      string
		allowed   string
		fib       uint
		otherHost string
	}{
		{"routes don't cover the endpoint", "10.40.0.0/16", 0, ""},
		{"the tunnel uses its own table", "203.0.113.0/24", 2, ""},
		{"another host route already exists", "203.0.113.0/24", 0, "lo0"},
	} {
		svc, db, runtime := newWireGuardClientRuntimeTest(t)
		if test.otherHost != "" {
			runtime.routes["203.0.113.5"] = test.otherHost
		}
		routeAllowedIPs := true
		request := validWireGuardClientRequest(t, "office", true)
		request.RouteAllowedIPs = &routeAllowedIPs
		request.EndpointHost = "203.0.113.5"
		request.AllowedIPs = []string{test.allowed}
		request.FIB = &test.fib
		id, err := svc.CreateWireGuardClient(&request)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if runtime.routes["203.0.113.5"] != test.otherHost || storedWireGuardClient(t, db, id).EndpointRouteIP != "" {
			t.Fatalf("%s: endpoint route %q", test.name, runtime.routes["203.0.113.5"])
		}
		if err := svc.DeleteWireGuardClient(id); err != nil || runtime.routes["203.0.113.5"] != test.otherHost {
			t.Fatalf("%s: delete err=%v routes=%v", test.name, err, runtime.routes)
		}
	}
}

func TestWireGuardClientDeleteBlockedWhileInUse(t *testing.T) {
	svc, db, _ := newWireGuardClientRuntimeTest(t)
	request := validWireGuardClientRequest(t, "office", false)
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&networkModels.StaticRoute{Name: "Through the Tunnel", Interface: wireGuardClientInterfaceName(id)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteWireGuardClient(id); WireGuardErrorCode(err) != "wireguard_client_in_use_by_static_route" {
		t.Fatalf("err=%v, want wireguard_client_in_use_by_static_route", err)
	}
	clients, err := svc.GetWireGuardClients()
	if err != nil || len(clients) != 1 || len(clients[0].UsedBy) != 1 || clients[0].UsedBy[0].Name != "Through the Tunnel" {
		t.Fatalf("usedBy=%+v err=%v", clients, err)
	}
}

func TestWireGuardClientChecks(t *testing.T) {
	routeAllowedIPs := true
	for _, test := range []struct {
		name   string
		change func(*Service, *gorm.DB, *WireGuardClientRequest)
		code   string
	}{
		{"FIB beyond the node's tables", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) { fib := uint(8); r.FIB = &fib }, "invalid_wireguard_fib"},
		{"numeric host name", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) { r.EndpointHost = "300.1.1.1" }, "invalid_wireguard_endpoint_host"},
		{"peer key is our own", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) {
			key, _ := wgtypes.ParseKey(r.PrivateKey)
			r.PeerPublicKey = key.PublicKey().String()
		}, "wireguard_client_peer_key_is_own"},
		{"IPv6 below 1280", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) {
			mtu := uint(1200)
			r.MTU = &mtu
			r.Addresses = []string{"fd00::2/128"}
		}, "wireguard_ipv6_mtu_too_small"},
		{"full tunnel in the main table", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) {
			r.AllowedIPs = []string{"0.0.0.0/0"}
			r.RouteAllowedIPs = &routeAllowedIPs
		}, "wireguard_client_full_tunnel_requires_fib"},
		{"two full tunnels in one table", func(_ *Service, db *gorm.DB, r *WireGuardClientRequest) {
			if err := db.Create(&networkModels.WireGuardClient{Name: "first", Enabled: true, FIB: 2, RouteAllowedIPs: true, AllowedIPs: []string{"0.0.0.0/0"}}).Error; err != nil {
				panic(err)
			}
			fib := uint(2)
			r.FIB = &fib
			r.AllowedIPs = []string{"0.0.0.0/0"}
			r.RouteAllowedIPs = &routeAllowedIPs
		}, "wireguard_client_full_tunnel_fib_conflict"},
		{"full tunnels of different families share a table", func(_ *Service, db *gorm.DB, r *WireGuardClientRequest) {
			if err := db.Create(&networkModels.WireGuardClient{Name: "first", Enabled: true, FIB: 2, RouteAllowedIPs: true, AllowedIPs: []string{"::/0"}}).Error; err != nil {
				panic(err)
			}
			fib := uint(2)
			r.FIB = &fib
			r.AllowedIPs = []string{"0.0.0.0/0"}
			r.RouteAllowedIPs = &routeAllowedIPs
		}, ""},
		{"listen port in use", func(svc *Service, _ *gorm.DB, r *WireGuardClientRequest) {
			port := uint(51999)
			r.ListenPort = &port
			svc.wireGuardUDPPortInUse = func(int) bool { return true }
		}, "wireguard_client_listen_port_in_use"},
		{"endpoint that doesn't resolve", func(_ *Service, _ *gorm.DB, r *WireGuardClientRequest) {
			r.EndpointHost = "vpn.example.invalid"
			wireGuardResolveUDP = func(string, string) (*net.UDPAddr, error) { return nil, errors.New("no such host") }
		}, "wireguard_client_endpoint_unresolved"},
	} {
		svc, db, _ := newWireGuardClientRuntimeTest(t)
		previousResolveUDP := wireGuardResolveUDP
		request := validWireGuardClientRequest(t, "office", true)
		test.change(svc, db, &request)
		_, err := svc.CreateWireGuardClient(&request)
		wireGuardResolveUDP = previousResolveUDP
		if WireGuardErrorCode(err) != test.code && !(test.code == "" && err == nil) {
			t.Fatalf("%s: err=%v, want %q", test.name, err, test.code)
		}
		var count int64
		if err := db.Model(&networkModels.WireGuardClient{}).Where("name = ?", "office").Count(&count).Error; err != nil || (test.code != "" && count != 0) {
			t.Fatalf("%s: rejected client was kept: count=%d err=%v", test.name, count, err)
		}
	}
}

func TestWireGuardClientWithOldSettingsCanStillBeDisabled(t *testing.T) {
	svc, db, _ := newWireGuardClientRuntimeTest(t)
	key := mustGenerateWireGuardPrivateKey(t)
	client := networkModels.WireGuardClient{
		Name: "legacy", Enabled: true, EndpointHost: "198.51.100.40", EndpointPort: 51820,
		PrivateKey: key.String(), PublicKey: key.PublicKey().String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"0.0.0.0/0"}, Addresses: []string{"10.240.0.2/32"}, RouteAllowedIPs: true, MTU: 1280,
	}
	if err := db.Create(&client).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.SetWireGuardClientEnabled(client.ID, false); err != nil {
		t.Fatalf("a full tunnel in the main table couldn't be disabled: %v", err)
	}
	if err := svc.SetWireGuardClientEnabled(client.ID, true); WireGuardErrorCode(err) != "wireguard_client_full_tunnel_requires_fib" {
		t.Fatalf("enable: err=%v", err)
	}
}

func TestWireGuardClientEndpointChangeAppliesInPlace(t *testing.T) {
	svc, _, runtime := newWireGuardClientRuntimeTest(t)
	previousResolveUDP := wireGuardResolveUDP
	t.Cleanup(func() { wireGuardResolveUDP = previousResolveUDP })
	address := "198.51.100.40"
	wireGuardResolveUDP = func(_ string, hostPort string) (*net.UDPAddr, error) {
		return &net.UDPAddr{IP: net.ParseIP(address), Port: 51820}, nil
	}
	var configured []string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if len(args) == 3 && args[0] == "syncconf" {
			config, _ := os.ReadFile(args[2])
			configured = append(configured, string(config))
		}
		return runtime.runCommand(command, args...)
	}

	request := validWireGuardClientRequest(t, "office", true)
	request.EndpointHost = "vpn.example.com"
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	svc.wgClientMetricsCache = map[uint]*wgClientMetricsCache{id: {id: id, endpoint: address}}

	if svc.recheckWireGuardClient(id, []string{address, "198.51.100.41"}, true) || len(configured) != 1 {
		t.Fatalf("an unchanged endpoint was reapplied: %d", len(configured))
	}
	address = "198.51.100.41"
	if svc.recheckWireGuardClient(id, []string{address}, true) {
		t.Fatal("an endpoint change restarted the tunnel")
	}
	name := wireGuardClientInterfaceName(id)
	if len(configured) != 2 || !strings.Contains(configured[1], "Endpoint = 198.51.100.41:51820") || runtime.destroyCount(name) != 0 {
		t.Fatalf("endpoint change: applied=%d destroyed=%d", len(configured), runtime.destroyCount(name))
	}
}

func TestWireGuardClientMetricsKeepTheHandshake(t *testing.T) {
	svc, _, runtime := newWireGuardClientRuntimeTest(t)
	runtime.ifaces[wireGuardClientInterfaceName(4)] = true
	handshake := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	svc.wgClientMetricsCache = map[uint]*wgClientMetricsCache{4: {id: 4, lastHandshake: handshake}}
	previousReadDevice := wireGuardReadDevice
	t.Cleanup(func() { wireGuardReadDevice = previousReadDevice })
	wireGuardReadDevice = func(*Service, string) (*wgtypes.Device, error) {
		return &wgtypes.Device{Peers: []wgtypes.Peer{{Endpoint: &net.UDPAddr{IP: net.ParseIP("198.51.100.40"), Port: 51820}}}}, nil
	}

	svc.collectWireGuardClientMetrics()
	cached := svc.wgClientMetricsCache[4]
	if !cached.lastHandshake.Equal(handshake) || cached.endpoint != "198.51.100.40" {
		t.Fatalf("handshake=%s endpoint=%q", cached.lastHandshake, cached.endpoint)
	}
}

func TestWireGuardClientUptimeAndRestarts(t *testing.T) {
	svc, db, _ := newWireGuardClientRuntimeTest(t)
	request := validWireGuardClientRequest(t, "office", false)
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&networkModels.WireGuardClient{}).Where("id = ?", id).Update("uptime", 50).Error; err != nil {
		t.Fatal(err)
	}
	clients, err := svc.GetWireGuardClients()
	if err != nil || clients[0].Uptime != 0 {
		t.Fatalf("a disabled client reported uptime: %+v err=%v", clients, err)
	}

	startedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := db.Model(&networkModels.WireGuardClient{}).Where("id = ?", id).Updates(map[string]any{"enabled": true, "restarted_at": startedAt}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.syncWireGuardRuntime(); err != nil {
		t.Fatal(err)
	}
	if storedWireGuardClient(t, db, id).RestartedAt.Equal(startedAt) {
		t.Fatal("starting the client at boot kept the old start time")
	}
}

func TestWireGuardClientRebuildResetsTheTransferBaseline(t *testing.T) {
	svc, db, _ := newWireGuardClientRuntimeTest(t)
	request := validWireGuardClientRequest(t, "office", true)
	id, err := svc.CreateWireGuardClient(&request)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&networkModels.WireGuardClient{}).Where("id = ?", id).
		Updates(map[string]any{"kernel_last_rx": 5000, "kernel_last_tx": 5000}).Error; err != nil {
		t.Fatal(err)
	}
	svc.wgClientMetricsCache = map[uint]*wgClientMetricsCache{id: {id: id, rx: 100, tx: 100, kernelLastRX: 5000, kernelLastTX: 5000}}

	fib := uint(3)
	request.ID, request.FIB = &id, &fib
	if err := svc.EditWireGuardClient(&request); err != nil {
		t.Fatal(err)
	}
	if stored := storedWireGuardClient(t, db, id); stored.KernelLastRX != 0 || stored.KernelLastTX != 0 {
		t.Fatalf("stored baseline after the rebuild = %d/%d", stored.KernelLastRX, stored.KernelLastTX)
	}

	previousReadDevice := wireGuardReadDevice
	t.Cleanup(func() { wireGuardReadDevice = previousReadDevice })
	wireGuardReadDevice = func(*Service, string) (*wgtypes.Device, error) {
		return &wgtypes.Device{Peers: []wgtypes.Peer{{ReceiveBytes: 6000, TransmitBytes: 6000}}}, nil
	}
	svc.collectWireGuardClientMetrics()
	if cached := svc.wgClientMetricsCache[id]; cached.rx != 6100 || cached.tx != 6100 {
		t.Fatalf("transfer after the rebuild = %d/%d, want 6100/6100", cached.rx, cached.tx)
	}
}

func TestWireGuardServerRestartResetsTheTransferBaseline(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &networkModels.WireGuardServer{}, &networkModels.WireGuardServerPeer{})
	stubWireGuardClientRuntime(t)
	server := networkModels.WireGuardServer{
		Enabled: true, Port: 51820, Addresses: []string{"10.210.0.1/24"},
		PrivateKey: mustGenerateWireGuardPrivateKey(t).String(), LastKernelRX: 5000, LastKernelTX: 5000,
	}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	peer := networkModels.WireGuardServerPeer{
		Name: "laptop", WireGuardServerID: server.ID, PublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		ClientIPs: []string{"10.210.0.2/32"}, LastKernelRX: 4000, LastKernelTX: 4000,
	}
	if err := db.Create(&peer).Error; err != nil {
		t.Fatal(err)
	}
	svc.wgServerCache = &wgServerMetricsCache{
		lastKernelRX: 5000, lastKernelTX: 5000,
		peers: map[string]*wgPeerMetrics{peer.PublicKey: {lastKernelRX: 4000, lastKernelTX: 4000}},
	}

	if created, err := svc.applyWireGuardServerRuntime(&server); err != nil || !created {
		t.Fatalf("apply = %v, %v", created, err)
	}
	if svc.wgServerCache.lastKernelRX != 0 || svc.wgServerCache.peers[peer.PublicKey].lastKernelRX != 0 {
		t.Fatal("recreating wgs0 kept the old counter baseline")
	}
	if err := svc.markWireGuardServerRestarted(&server); err != nil {
		t.Fatal(err)
	}
	var storedServer networkModels.WireGuardServer
	var storedPeer networkModels.WireGuardServerPeer
	if err := db.First(&storedServer, server.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&storedPeer, peer.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedServer.LastKernelRX != 0 || storedPeer.LastKernelRX != 0 || storedServer.RestartedAt.IsZero() || server.RestartedAt.IsZero() {
		t.Fatalf("stored after restart: server=%d peer=%d restarted=%v", storedServer.LastKernelRX, storedPeer.LastKernelRX, storedServer.RestartedAt)
	}
}
