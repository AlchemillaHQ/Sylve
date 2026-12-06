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
	"fmt"
	"net"
	"net/netip"

	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestBuildWireGuardSetconfConfigIncludesOptionalFields(t *testing.T) {
	privateKey := mustGenerateWireGuardPrivateKey(t)
	peerKey := mustGenerateWireGuardPrivateKey(t)
	psk := mustGenerateWireGuardPrivateKey(t)
	keepalive := 25 * time.Second

	config := buildWireGuardSetconfConfig(privateKey, 51820, []wgtypes.PeerConfig{
		{
			PublicKey:                   peerKey.PublicKey(),
			PresharedKey:                &psk,
			Endpoint:                    &net.UDPAddr{IP: net.ParseIP("198.51.100.10"), Port: 51820},
			AllowedIPs:                  []net.IPNet{mustParseWireGuardCIDR(t, "10.210.0.2/32"), mustParseWireGuardCIDR(t, "2001:db8::2/128")},
			PersistentKeepaliveInterval: &keepalive,
			ReplaceAllowedIPs:           true,
		},
	})

	expectedSnippets := []string{
		"[Interface]",
		"PrivateKey = " + privateKey.String(),
		"ListenPort = 51820",
		"[Peer]",
		"PublicKey = " + peerKey.PublicKey().String(),
		"PresharedKey = " + psk.String(),
		"Endpoint = 198.51.100.10:51820",
		"AllowedIPs = 10.210.0.2/32, 2001:db8::2/128",
		"PersistentKeepalive = 25",
	}

	for _, snippet := range expectedSnippets {
		if !strings.Contains(config, snippet) {
			t.Fatalf("expected setconf config to include %q, got: %s", snippet, config)
		}
	}
}

func TestExpandedWireGuardRouteCIDRsExpandsDefaultRoutes(t *testing.T) {
	got := expandedWireGuardRouteCIDRs([]string{"0.0.0.0/0", "::/0", "10.254.1.0/24"})
	expected := []string{
		"0.0.0.0/1",
		"10.254.1.0/24",
		"128.0.0.0/1",
		"8000::/1",
		"::/1",
	}

	if strings.Join(got, ",") != strings.Join(expected, ",") {
		t.Fatalf("unexpected expanded routes: got %v want %v", got, expected)
	}
}

func TestAddEndpointHostRouteUsesGatewayFromRouteGet(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
	})

	var calls [][]string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command != "/sbin/route" {
			return "", fmt.Errorf("unexpected command: %s", command)
		}

		full := append([]string{command}, args...)
		calls = append(calls, full)

		if len(args) >= 2 && args[len(args)-2] == "get" {
			return "gateway: 178.63.44.129\ninterface: em0\n", nil
		}
		return "", nil
	}

	if err := addEndpointHostRoute("94.207.111.109", 0); err != nil {
		t.Fatalf("expected host route add success, got error: %v", err)
	}

	if len(calls) != 2 {
		t.Fatalf("expected 2 route calls (get+add), got %d", len(calls))
	}

	expectedAdd := "/sbin/route -n add -host 94.207.111.109 178.63.44.129"
	gotAdd := strings.Join(calls[1], " ")
	if gotAdd != expectedAdd {
		t.Fatalf("unexpected add command: got %q want %q", gotAdd, expectedAdd)
	}
}

func TestAddEndpointHostRouteUsesInterfaceWhenGatewayIsLink(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
	})

	var calls [][]string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command != "/sbin/route" {
			return "", fmt.Errorf("unexpected command: %s", command)
		}

		full := append([]string{command}, args...)
		calls = append(calls, full)

		if len(args) >= 2 && args[len(args)-2] == "get" {
			return "gateway: link#7\ninterface: em0\n", nil
		}
		return "", nil
	}

	if err := addEndpointHostRoute("94.207.111.109", 0); err != nil {
		t.Fatalf("expected host route add success, got error: %v", err)
	}

	expectedAdd := "/sbin/route -n add -host 94.207.111.109 -iface em0"
	gotAdd := strings.Join(calls[1], " ")
	if gotAdd != expectedAdd {
		t.Fatalf("unexpected add command: got %q want %q", gotAdd, expectedAdd)
	}
}

func TestAddRouteViaInterfaceIncludesFIB(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousRouteTable := wireGuardRouteTable
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardRouteTable = previousRouteTable
	})

	var call []string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		call = append([]string{command}, args...)
		return "", nil
	}
	var tableFIB uint
	wireGuardRouteTable = func(fib uint) ([]kernelRoute, error) {
		tableFIB = fib
		return nil, nil
	}

	if added, err := addRouteViaInterface("10.254.1.0/24", "wgc2", 2); err != nil || !added || tableFIB != 2 {
		t.Fatalf("route add: added=%v fib=%d err=%v", added, tableFIB, err)
	}

	expected := "/usr/sbin/setfib -F 2 /sbin/route -n add -net 10.254.1.0/24 -iface wgc2"
	if got := strings.Join(call, " "); got != expected {
		t.Fatalf("unexpected route add command: got %q want %q", got, expected)
	}
}

func TestConfigureWireGuardInterfaceAppliesFIB(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousHasAddress := wireGuardInterfaceHasAddress
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardInterfaceHasAddress = previousHasAddress
	})

	wireGuardInterfaceHasAddress = func(string, string) (bool, error) {
		return false, nil
	}

	var shellCalls []string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		shellCalls = append(shellCalls, strings.Join(append([]string{command}, args...), " "))
		return "", nil
	}

	if err := configureWireGuardInterface("wgc2", []string{"10.254.1.7/32"}, 1420, 0, 1); err != nil {
		t.Fatalf("expected configure success, got error: %v", err)
	}
	if len(shellCalls) == 0 {
		t.Fatal("expected at least one shell call")
	}
	if !strings.HasSuffix(shellCalls[0], "fib 1") {
		t.Fatalf("expected first shell call to apply fib, got: %s", shellCalls[0])
	}
}

func TestConfigureWireGuardDeviceUsesSyncconf(t *testing.T) {
	previousResolveWGBinaryPath := wireGuardResolveWGBinaryPath
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardRunCommand = previousRunCommand
	})

	wireGuardResolveWGBinaryPath = func() (string, error) {
		return "/usr/bin/wg", nil
	}

	syncconfCalls := 0
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command == "/usr/bin/wg" && len(args) >= 1 && args[0] == "syncconf" {
			syncconfCalls++
		}
		return "", nil
	}

	privateKey := mustGenerateWireGuardPrivateKey(t)
	if err := configureWireGuardDevice(wireGuardServerInterfaceName, privateKey.String(), 51820, nil); err != nil {
		t.Fatalf("expected configure success, got error: %v", err)
	}
	if syncconfCalls == 0 {
		t.Fatal("expected configure to use wg syncconf")
	}
}

func TestConfigureWireGuardDeviceSyncconfFailure(t *testing.T) {
	previousResolveWGBinaryPath := wireGuardResolveWGBinaryPath
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardRunCommand = previousRunCommand
	})

	wireGuardResolveWGBinaryPath = func() (string, error) {
		return "/usr/bin/wg", nil
	}
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command == "/usr/bin/wg" && len(args) >= 1 && args[0] == "syncconf" {
			return "", errors.New("syncconf failed")
		}
		return "", nil
	}

	privateKey := mustGenerateWireGuardPrivateKey(t)
	err := configureWireGuardDevice(wireGuardServerInterfaceName, privateKey.String(), 51820, nil)
	if err == nil {
		t.Fatal("expected configure failure when wg syncconf fails")
	}
	if !strings.Contains(err.Error(), "wg_syncconf_error") {
		t.Fatalf("expected error to include wg_syncconf_error, got: %v", err)
	}
}

func TestApplyWireGuardServerRuntimeFailureRollsBackInterface(t *testing.T) {
	previousResolveWGBinaryPath := wireGuardResolveWGBinaryPath
	previousRunCommand := wireGuardRunCommand
	previousListInterfaces := wireGuardListInterfaces
	t.Cleanup(func() {
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardRunCommand = previousRunCommand
		wireGuardListInterfaces = previousListInterfaces
	})

	runtime := newFakeWireGuardRuntime()
	wireGuardRunCommand = runtime.runCommand
	wireGuardListInterfaces = runtime.listInterfaces
	wireGuardResolveWGBinaryPath = func() (string, error) {
		return "", errors.New("wg binary not available")
	}

	server := &networkModels.WireGuardServer{
		Enabled:    true,
		Port:       51820,
		Addresses:  []string{"10.210.0.1/24"},
		PrivateKey: mustGenerateWireGuardPrivateKey(t).String(),
	}

	svc := &Service{}
	_, err := svc.applyWireGuardServerRuntime(server)
	if err == nil {
		t.Fatal("expected apply failure when configure path fails")
	}

	if runtime.interfaceExists(wireGuardServerInterfaceName) {
		t.Fatal("expected server interface to be destroyed after failed apply")
	}
	if runtime.destroyCount(wireGuardServerInterfaceName) == 0 {
		t.Fatal("expected destroy to be called during server rollback")
	}
}

func TestApplyWireGuardClientRuntimeFailureRollsBackInterface(t *testing.T) {
	previousResolveWGBinaryPath := wireGuardResolveWGBinaryPath
	previousRunCommand := wireGuardRunCommand
	previousListInterfaces := wireGuardListInterfaces
	t.Cleanup(func() {
		wireGuardResolveWGBinaryPath = previousResolveWGBinaryPath
		wireGuardRunCommand = previousRunCommand
		wireGuardListInterfaces = previousListInterfaces
	})

	runtime := newFakeWireGuardRuntime()
	wireGuardRunCommand = runtime.runCommand
	wireGuardListInterfaces = runtime.listInterfaces
	wireGuardResolveWGBinaryPath = func() (string, error) {
		return "", errors.New("wg binary not available")
	}

	client := &networkModels.WireGuardClient{
		ID:            7,
		Enabled:       true,
		EndpointHost:  "198.51.100.10",
		EndpointPort:  51820,
		PrivateKey:    mustGenerateWireGuardPrivateKey(t).String(),
		PeerPublicKey: mustGenerateWireGuardPrivateKey(t).PublicKey().String(),
		AllowedIPs:    []string{"10.10.0.0/16"},
		Addresses:     []string{"10.210.1.2/32"},
	}

	svc := &Service{}
	err := svc.applyWireGuardClientRuntime(client)
	if err == nil {
		t.Fatal("expected apply failure when configure path fails")
	}

	clientIface := wireGuardClientInterfaceName(client.ID)
	if runtime.interfaceExists(clientIface) {
		t.Fatal("expected client interface to be destroyed after failed apply")
	}
	if runtime.destroyCount(clientIface) == 0 {
		t.Fatal("expected destroy to be called during client rollback")
	}
}

func TestWireGuardInterfaceExistsUsesNativeListingWithoutCommands(t *testing.T) {
	previousListInterfaces := wireGuardListInterfaces
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardListInterfaces = previousListInterfaces
		wireGuardRunCommand = previousRunCommand
	})

	interfaces := []net.Interface{{Name: "wgs0"}, {Name: "wgc7"}, {Name: "wgc70"}}
	wireGuardListInterfaces = func() ([]net.Interface, error) { return interfaces, nil }
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		t.Fatalf("native existence check ran a command: %s %v", command, args)
		return "", nil
	}

	for _, test := range []struct {
		name   string
		exists bool
	}{
		{name: "wgs0", exists: true},
		{name: "wgc7", exists: true},
		{name: "wgc", exists: false},
		{name: "wgc8", exists: false},
	} {
		exists, err := wireGuardInterfaceExistsNativeOrShell(test.name)
		if err != nil || exists != test.exists {
			t.Fatalf("interface %s: exists=%t err=%v, want %t", test.name, exists, err, test.exists)
		}
	}

	interfaces = nil
	if exists, err := wireGuardInterfaceExistsNativeOrShell("wgc7"); err != nil || exists {
		t.Fatalf("destroyed interface remained available: exists=%t err=%v", exists, err)
	}
	interfaces = []net.Interface{{Name: "wgc8"}}
	if exists, err := wireGuardInterfaceExistsNativeOrShell("wgc8"); err != nil || !exists {
		t.Fatalf("created interface was not available: exists=%t err=%v", exists, err)
	}
}

func TestWireGuardInterfaceExistsFallsBackWhenNativeListingFails(t *testing.T) {
	previousListInterfaces := wireGuardListInterfaces
	previousRunCommand := wireGuardRunCommand
	t.Cleanup(func() {
		wireGuardListInterfaces = previousListInterfaces
		wireGuardRunCommand = previousRunCommand
	})
	wireGuardListInterfaces = func() ([]net.Interface, error) {
		return nil, errors.New("native enumeration failed")
	}
	permissionErr := errors.New("permission denied")

	for _, test := range []struct {
		name     string
		shellErr error
		exists   bool
		wantErr  error
	}{
		{name: "present", exists: true},
		{name: "missing", shellErr: errors.New("interface does not exist")},
		{name: "error", shellErr: permissionErr, wantErr: permissionErr},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			wireGuardRunCommand = func(command string, args ...string) (string, error) {
				calls++
				if command != "/sbin/ifconfig" || len(args) != 1 || args[0] != "wgc7" {
					t.Fatalf("unexpected fallback: %s %v", command, args)
				}
				return "", test.shellErr
			}
			exists, err := wireGuardInterfaceExistsNativeOrShell("wgc7")
			if exists != test.exists || !errors.Is(err, test.wantErr) || calls != 1 {
				t.Fatalf("exists=%t err=%v calls=%d, want exists=%t err=%v calls=1", exists, err, calls, test.exists, test.wantErr)
			}
		})
	}
}

func TestEnsureWireGuardInterfaceOnlyUsesShellCommandsForCreation(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousListInterfaces := wireGuardListInterfaces
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardListInterfaces = previousListInterfaces
	})

	wireGuardListInterfaces = func() ([]net.Interface, error) { return nil, nil }
	var calls []string
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		all := append([]string{command}, args...)
		calls = append(calls, strings.Join(all, " "))
		if command == "/sbin/ifconfig" && len(args) == 2 && args[0] == "wg" && args[1] == "create" {
			return "wg1\n", nil
		}
		return "", nil
	}

	if err := ensureWireGuardInterface(wireGuardServerInterfaceName); err != nil {
		t.Fatalf("expected ensure to succeed, got error: %v", err)
	}

	expected := []string{
		"/sbin/ifconfig wg create",
		"/sbin/ifconfig wg1 name wgs0",
	}
	if strings.Join(calls, ",") != strings.Join(expected, ",") {
		t.Fatalf("unexpected shell operation order: got %v want %v", calls, expected)
	}
}

func TestConfigureWireGuardInterfaceCallsShellCommands(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousHasAddress := wireGuardInterfaceHasAddress
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardInterfaceHasAddress = previousHasAddress
	})

	wireGuardInterfaceHasAddress = func(string, string) (bool, error) {
		return false, nil
	}

	shellCalls := 0
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		shellCalls++
		if command != "/sbin/ifconfig" {
			t.Fatalf("unexpected shell command %s", command)
		}
		return "", nil
	}

	if err := configureWireGuardInterface("wgs0", []string{"10.210.0.1/24"}, 1420, 10, 0); err != nil {
		t.Fatalf("expected configure to succeed, got error: %v", err)
	}

	if shellCalls != 4 {
		t.Fatalf("expected 4 shell calls (add-address, mtu, metric, up), got %d", shellCalls)
	}
}

func TestConfigureWireGuardInterfaceShellErrorPropagates(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousHasAddress := wireGuardInterfaceHasAddress
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardInterfaceHasAddress = previousHasAddress
	})

	wireGuardInterfaceHasAddress = func(string, string) (bool, error) {
		return false, nil
	}
	wireGuardRunCommand = func(string, ...string) (string, error) {
		return "", errors.New("operation not permitted")
	}

	err := configureWireGuardInterface("wgs0", []string{"10.210.0.1/24"}, 0, 0, 0)
	if err == nil {
		t.Fatal("expected configure failure when shell add-address returns error")
	}
}

func TestConfigureWireGuardInterfaceAddressExistsOnInterfaceIsIdempotent(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousHasAddress := wireGuardInterfaceHasAddress
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardInterfaceHasAddress = previousHasAddress
	})

	wireGuardInterfaceHasAddress = func(name string, hostCIDR string) (bool, error) {
		return true, nil
	}

	addressShellCalls := 0
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command == "/sbin/ifconfig" && len(args) >= 2 && args[1] == "inet" {
			addressShellCalls++
		}
		return "", nil
	}

	if err := configureWireGuardInterface("wgs0", []string{"10.210.0.1/24"}, 0, 0, 0); err != nil {
		t.Fatalf("expected configure success when address already exists on interface, got: %v", err)
	}
	if addressShellCalls != 0 {
		t.Fatalf("expected no add-address shell calls when address already present, got %d", addressShellCalls)
	}
}

func TestConfigureWireGuardInterfaceAddressExistsErrorStillFailsWhenAddressMissing(t *testing.T) {
	previousRunCommand := wireGuardRunCommand
	previousHasAddress := wireGuardInterfaceHasAddress
	t.Cleanup(func() {
		wireGuardRunCommand = previousRunCommand
		wireGuardInterfaceHasAddress = previousHasAddress
	})

	wireGuardInterfaceHasAddress = func(name string, hostCIDR string) (bool, error) {
		return false, nil
	}
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if command == "/sbin/ifconfig" && len(args) >= 2 && args[1] == "inet" {
			return "", errors.New("file exists")
		}
		return "", nil
	}

	err := configureWireGuardInterface("wgs0", []string{"10.210.0.1/24"}, 0, 0, 0)
	if err == nil {
		t.Fatal("expected configure failure when address does not exist on the interface after add error")
	}
}

func TestListManagedWireGuardInterfacesFiltersAndSorts(t *testing.T) {
	previousListInterfaces := wireGuardListInterfaces
	t.Cleanup(func() {
		wireGuardListInterfaces = previousListInterfaces
	})

	wireGuardListInterfaces = func() ([]net.Interface, error) {
		return []net.Interface{
			{Name: "em0"},
			{Name: "wgc12"},
			{Name: "wgs0"},
			{Name: "wgc2"},
			{Name: "wg1"},
			{Name: "wgcx"},
			{Name: "lo0"},
		}, nil
	}

	got, err := listManagedWireGuardInterfaces()
	if err != nil {
		t.Fatalf("expected managed interface listing to succeed, got: %v", err)
	}

	expected := []string{"wgc12", "wgc2", "wgs0"}
	if strings.Join(got, ",") != strings.Join(expected, ",") {
		t.Fatalf("unexpected managed interfaces: got %v want %v", got, expected)
	}
}

func TestWireGuardRuntimeIsolatesFailuresAndRetries(t *testing.T) {
	svc, db := newNetworkServiceForTest(t,
		&models.BasicSettings{},
		&networkModels.WireGuardServer{},
		&networkModels.WireGuardServerPeer{},
		&networkModels.WireGuardClient{},
		&networkModels.StaticRoute{},
	)
	seedWireGuardServiceEnabled(t, db)
	runtime := stubWireGuardServerRuntime(t)
	svc.wgEndpointCache = make(map[string][]string)

	serverKey := mustGenerateWireGuardPrivateKey(t)
	server := networkModels.WireGuardServer{
		Enabled:    true,
		Port:       51820,
		Addresses:  []string{"10.70.0.1/24"},
		PrivateKey: serverKey.String(),
		PublicKey:  serverKey.PublicKey().String(),
	}
	if err := db.Create(&server).Error; err != nil {
		t.Fatalf("failed to seed wireguard server: %v", err)
	}

	failedClient := wireGuardRuntimeClient(t, 31, "office.invalid")
	healthyClient := wireGuardRuntimeClient(t, 32, "198.51.100.10")
	if err := db.Create(&failedClient).Error; err != nil {
		t.Fatalf("failed to seed failing client: %v", err)
	}
	if err := db.Create(&healthyClient).Error; err != nil {
		t.Fatalf("failed to seed healthy client: %v", err)
	}

	route := networkModels.StaticRoute{
		Name:            "wireguard route",
		Enabled:         true,
		DestinationType: staticRouteDestinationNetwork,
		Destination:     "10.80.0.0/24",
		Family:          staticRouteFamilyINET,
		NextHopMode:     staticRouteNextHopInterface,
		Interface:       wireGuardClientInterfaceName(failedClient.ID),
	}
	if err := db.Create(&route).Error; err != nil {
		t.Fatalf("failed to seed static route: %v", err)
	}

	previousLookupIP := wireGuardLookupIP
	previousResolveUDP := wireGuardResolveUDP
	previousRouteRunCommand := staticRouteRunCommand
	t.Cleanup(func() {
		wireGuardLookupIP = previousLookupIP
		wireGuardResolveUDP = previousResolveUDP
		staticRouteRunCommand = previousRouteRunCommand
	})

	dnsAvailable := false
	wireGuardLookupIP = func(host string) ([]net.IP, error) {
		if host == failedClient.EndpointHost && !dnsAvailable {
			return nil, errors.New("dns unavailable")
		}
		return []net.IP{net.ParseIP("203.0.113.20")}, nil
	}
	wireGuardResolveUDP = func(_ string, address string) (*net.UDPAddr, error) {
		if strings.Contains(address, failedClient.EndpointHost) && !dnsAvailable {
			return nil, errors.New("dns unavailable")
		}
		return &net.UDPAddr{IP: net.ParseIP("203.0.113.20"), Port: 51820}, nil
	}

	routeAdds := 0
	staticRouteRunCommand = func(string, ...string) (string, error) {
		routeAdds++
		return "", nil
	}

	if err := svc.syncWireGuardRuntime(); err != nil {
		t.Fatalf("a failing client stopped the runtime sync: %v", err)
	}
	if runtime.interfaceExists(wireGuardClientInterfaceName(failedClient.ID)) {
		t.Fatal("failing client interface should not exist")
	}
	if !runtime.interfaceExists(wireGuardClientInterfaceName(healthyClient.ID)) {
		t.Fatal("healthy client interface should remain active")
	}

	dnsAvailable = true
	delete(runtime.ifaces, wireGuardServerInterfaceName)
	svc.retryWireGuardRuntime()

	if !runtime.interfaceExists(wireGuardServerInterfaceName) {
		t.Fatal("wireguard server interface was not restored")
	}
	if !runtime.interfaceExists(wireGuardClientInterfaceName(failedClient.ID)) {
		t.Fatal("wireguard client interface was not restored")
	}
	if routeAdds != 1 {
		t.Fatalf("expected one route reconciliation, got %d", routeAdds)
	}
}

func wireGuardRuntimeClient(t *testing.T, id uint, endpoint string) networkModels.WireGuardClient {
	t.Helper()

	privateKey := mustGenerateWireGuardPrivateKey(t)
	peerKey := mustGenerateWireGuardPrivateKey(t)
	return networkModels.WireGuardClient{
		ID:            id,
		Enabled:       true,
		Name:          fmt.Sprintf("client-%d", id),
		EndpointHost:  endpoint,
		EndpointPort:  51820,
		PrivateKey:    privateKey.String(),
		PublicKey:     privateKey.PublicKey().String(),
		PeerPublicKey: peerKey.PublicKey().String(),
		AllowedIPs:    []string{fmt.Sprintf("10.%d.0.0/16", id)},
		Addresses:     []string{fmt.Sprintf("172.20.%d.2/32", id)},
	}
}

func mustGenerateWireGuardPrivateKey(t *testing.T) wgtypes.Key {
	t.Helper()

	key, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("failed to generate wireguard key: %v", err)
	}

	return key
}

func mustParseWireGuardCIDR(t *testing.T, cidr string) net.IPNet {
	t.Helper()

	_, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatalf("failed to parse cidr %q: %v", cidr, err)
	}

	return *network
}

type fakeWireGuardRuntime struct {
	ifaces         map[string]bool
	ifaceCounter   int
	destroyCounter map[string]int
	addrs          map[string][]string
	routes         map[string]string
}

func newFakeWireGuardRuntime() *fakeWireGuardRuntime {
	return &fakeWireGuardRuntime{
		ifaces:         make(map[string]bool),
		destroyCounter: make(map[string]int),
		addrs:          make(map[string][]string),
		routes:         make(map[string]string),
	}
}

func (f *fakeWireGuardRuntime) interfaceAddrs(name string) ([]net.Addr, error) {
	addrs := make([]net.Addr, 0, len(f.addrs[name]))
	for _, value := range f.addrs[name] {
		addrs = append(addrs, &net.IPNet{IP: net.ParseIP(value)})
	}
	return addrs, nil
}

func (f *fakeWireGuardRuntime) routeTable(uint) ([]kernelRoute, error) {
	table := make([]kernelRoute, 0, len(f.routes))
	for cidr, iface := range f.routes {
		table = append(table, kernelRoute{prefix: netip.MustParsePrefix(cidr).Masked(), iface: iface})
	}
	return table, nil
}

func (f *fakeWireGuardRuntime) interfaceExists(name string) bool {
	return f.ifaces[name]
}

func (f *fakeWireGuardRuntime) listInterfaces() ([]net.Interface, error) {
	interfaces := make([]net.Interface, 0, len(f.ifaces))
	for name := range f.ifaces {
		interfaces = append(interfaces, net.Interface{Name: name})
	}
	return interfaces, nil
}

func (f *fakeWireGuardRuntime) destroyCount(name string) int {
	return f.destroyCounter[name]
}

func (f *fakeWireGuardRuntime) runCommand(command string, args ...string) (string, error) {
	switch command {
	case "/sbin/ifconfig":
		return f.handleIfconfig(args...)
	case "/sbin/route":
		for index, arg := range args {
			if index+2 >= len(args) {
				continue
			}
			switch arg {
			case "add":
				f.routes[args[index+2]] = args[len(args)-1]
			case "delete":
				delete(f.routes, args[index+2])
			}
		}
		return "", nil
	default:
		return "", nil
	}
}

func (f *fakeWireGuardRuntime) handleIfconfig(args ...string) (string, error) {
	if len(args) == 1 {
		if f.ifaces[args[0]] {
			return "", nil
		}
		return "", errors.New("does not exist")
	}

	if len(args) == 2 && args[0] == "wg" && args[1] == "create" {
		f.ifaceCounter++
		name := fmt.Sprintf("wg%d", f.ifaceCounter)
		f.ifaces[name] = true
		return name + "\n", nil
	}

	if len(args) == 3 && args[1] == "name" {
		oldName := args[0]
		newName := args[2]
		if !f.ifaces[oldName] {
			return "", errors.New("does not exist")
		}
		delete(f.ifaces, oldName)
		f.ifaces[newName] = true
		return "", nil
	}

	if len(args) == 2 && args[1] == "destroy" {
		name := args[0]
		if !f.ifaces[name] {
			return "", errors.New("does not exist")
		}
		delete(f.ifaces, name)
		f.destroyCounter[name]++
		return "", nil
	}

	if len(args) >= 2 {
		iface := args[0]
		if !f.ifaces[iface] {
			return "", errors.New("does not exist")
		}
		if len(args) == 4 && (args[1] == "inet" || args[1] == "inet6") {
			ip, _, _ := strings.Cut(args[2], "/")
			addrs := slices.DeleteFunc(f.addrs[iface], func(value string) bool { return value == ip })
			if args[3] == "alias" {
				addrs = append(addrs, ip)
			}
			f.addrs[iface] = addrs
		}
		return "", nil
	}

	return "", nil
}

func TestApplyWireGuardServerRuntimeUpdatesTheRunningInterfaceInPlace(t *testing.T) {
	runtime := stubWireGuardServerRuntime(t)
	peer := func(id uint, clientIP string) networkModels.WireGuardServerPeer {
		key := mustGenerateWireGuardPrivateKey(t)
		return networkModels.WireGuardServerPeer{
			ID: id, Enabled: true, RouteIPs: true, ClientIPs: []string{clientIP},
			PrivateKey: key.String(), PublicKey: key.PublicKey().String(),
		}
	}
	server := &networkModels.WireGuardServer{
		Enabled: true, Port: 51820, MTU: 1420, Addresses: []string{"10.210.0.1/24"},
		PrivateKey: mustGenerateWireGuardPrivateKey(t).String(),
		Peers:      []networkModels.WireGuardServerPeer{peer(1, "10.210.0.2/32"), peer(2, "10.210.0.3/32")},
	}
	svc := &Service{}
	if created, err := svc.applyWireGuardServerRuntime(server); err != nil || !created {
		t.Fatalf("first apply: created=%v err=%v", created, err)
	}
	if runtime.routes["10.210.0.2/32"] != wireGuardServerInterfaceName || runtime.routes["10.210.0.3/32"] != wireGuardServerInterfaceName {
		t.Fatalf("peer routes missing: %v", runtime.routes)
	}

	runtime.addrs[wireGuardServerInterfaceName] = []string{"10.210.0.1", "10.99.0.1", "fe80::1"}
	server.Peers = server.Peers[:1]
	if created, err := svc.applyWireGuardServerRuntime(server); err != nil || created {
		t.Fatalf("second apply: created=%v err=%v", created, err)
	}
	if runtime.destroyCount(wireGuardServerInterfaceName) != 0 {
		t.Fatal("the running interface was rebuilt for a peer change")
	}
	if runtime.routes["10.210.0.3/32"] != "" || runtime.routes["10.210.0.2/32"] != wireGuardServerInterfaceName {
		t.Fatalf("routes after removing a peer: %v", runtime.routes)
	}
	if got := strings.Join(runtime.addrs[wireGuardServerInterfaceName], ","); got != "10.210.0.1,fe80::1" {
		t.Fatalf("addresses after the change = %s, want the stale address gone", got)
	}
}

func TestEnsureWireGuardInterfaceDestroysTheNewInterfaceWhenRenameFails(t *testing.T) {
	runtime := stubWireGuardServerRuntime(t)
	wireGuardRunCommand = func(command string, args ...string) (string, error) {
		if len(args) == 3 && args[1] == "name" {
			return "", errors.New("rename failed")
		}
		return runtime.runCommand(command, args...)
	}
	if err := ensureWireGuardInterface(wireGuardServerInterfaceName); err == nil {
		t.Fatal("expected the rename failure to be returned")
	}
	if runtime.interfaceExists("wg1") || runtime.destroyCount("wg1") != 1 {
		t.Fatalf("the unnamed interface was left behind: %v", runtime.ifaces)
	}
}

func TestWireGuardRoutesNeverTakeOverAnotherInterfaceRoute(t *testing.T) {
	runtime := stubWireGuardServerRuntime(t)
	runtime.routes["198.51.100.0/24"] = "lo0"
	runtime.routes["10.99.0.0/24"] = wireGuardServerInterfaceName
	key := mustGenerateWireGuardPrivateKey(t)
	server := &networkModels.WireGuardServer{
		Enabled: true, Port: 51820, MTU: 1420, Addresses: []string{"10.210.0.1/24"},
		PrivateKey: mustGenerateWireGuardPrivateKey(t).String(),
		Peers: []networkModels.WireGuardServerPeer{{
			ID: 1, Enabled: true, RouteIPs: true,
			ClientIPs: []string{"10.210.0.2/32"}, RoutableIPs: []string{"10.99.0.0/24", "198.51.100.0/24"},
			PrivateKey: key.String(), PublicKey: key.PublicKey().String(),
		}},
	}
	svc := &Service{}
	if _, err := svc.applyWireGuardServerRuntime(server); err != nil {
		t.Fatalf("a route another interface uses stopped the server: %v", err)
	}
	if runtime.routes["198.51.100.0/24"] != "lo0" || runtime.routes["10.210.0.2/32"] != wireGuardServerInterfaceName {
		t.Fatalf("routes after apply: %v", runtime.routes)
	}

	server.Peers = nil
	if _, err := svc.applyWireGuardServerRuntime(server); err != nil {
		t.Fatal(err)
	}
	if runtime.routes["198.51.100.0/24"] != "lo0" || runtime.routes["10.99.0.0/24"] != wireGuardServerInterfaceName || runtime.routes["10.210.0.2/32"] != "" {
		t.Fatalf("removing the peer touched a route it never added: %v", runtime.routes)
	}
	if err := deleteRouteViaInterface("198.51.100.0/24", wireGuardServerInterfaceName, 0); err != nil || runtime.routes["198.51.100.0/24"] != "lo0" {
		t.Fatalf("delete removed another interface's route: err=%v routes=%v", err, runtime.routes)
	}
}

func TestWireGuardClientRuntimeSkipsRoutesAnotherInterfaceUses(t *testing.T) {
	runtime := stubWireGuardClientRuntime(t)
	runtime.routes["10.40.0.0/16"] = "lo0"
	client := wireGuardRuntimeClient(t, 5, "198.51.100.10")
	client.RouteAllowedIPs = true
	client.AllowedIPs = []string{"10.40.0.0/16", "10.41.0.0/16"}

	svc := &Service{}
	if err := svc.applyWireGuardClientRuntime(&client); err != nil {
		t.Fatalf("a route another interface uses stopped the client: %v", err)
	}
	if runtime.routes["10.40.0.0/16"] != "lo0" || runtime.routes["10.41.0.0/16"] != wireGuardClientInterfaceName(client.ID) {
		t.Fatalf("routes after apply: %v", runtime.routes)
	}
}
