// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
)

func switchAddresses(values ...string) func(string) ([]netip.Prefix, error) {
	return func(string) ([]netip.Prefix, error) {
		prefixes := make([]netip.Prefix, 0, len(values))
		for _, value := range values {
			prefixes = append(prefixes, netip.MustParsePrefix(value))
		}
		return prefixes, nil
	}
}

func TestDHCPRangeMustFitTheSwitchSubnet(t *testing.T) {
	for _, test := range []struct {
		name      string
		addresses []string
		rangeType string
		start     string
		end       string
		code      string
	}{
		{"inside", []string{"192.0.2.1/24"}, "ipv4", "192.0.2.10", "192.0.2.20", ""},
		{"outside", []string{"192.0.2.1/24"}, "ipv4", "198.51.100.10", "198.51.100.20", "dhcp_range_outside_switch_subnet"},
		{"spans the subnet end", []string{"192.0.2.1/24"}, "ipv4", "192.0.2.200", "192.0.3.10", "dhcp_range_outside_switch_subnet"},
		{"network address", []string{"192.0.2.254/24"}, "ipv4", "192.0.2.0", "192.0.2.20", "dhcp_range_outside_switch_subnet"},
		{"broadcast address", []string{"192.0.2.1/24"}, "ipv4", "192.0.2.10", "192.0.2.255", "dhcp_range_outside_switch_subnet"},
		{"switch address", []string{"192.0.2.15/24"}, "ipv4", "192.0.2.10", "192.0.2.20", "dhcp_range_includes_switch_address"},
		{"alias address", []string{"192.0.2.1/24", "192.0.2.12/24"}, "ipv4", "192.0.2.10", "192.0.2.20", "dhcp_range_includes_switch_address"},
		{"second subnet", []string{"192.0.2.1/24", "198.51.100.1/24"}, "ipv4", "198.51.100.10", "198.51.100.20", ""},
		{"no IPv4 address", []string{"2001:db8::1/64"}, "ipv4", "192.0.2.10", "192.0.2.20", "dhcp_switch_has_no_ipv4_address"},
		{"IPv6 inside", []string{"2001:db8::1/64"}, "ipv6", "2001:db8::10", "2001:db8::ff", ""},
		{"IPv6 outside", []string{"2001:db8::1/64"}, "ipv6", "2001:db8:1::10", "2001:db8:1::ff", "dhcp_range_outside_switch_subnet"},
		{"IPv6 link-local only", []string{"192.0.2.1/24", "fe80::1/64"}, "ipv6", "fe80::10", "fe80::ff", "dhcp_switch_has_no_ipv6_address"},
		{"IPv6 constructor", []string{"2001:db8::1/64"}, "ipv6", "", "", ""},
		{"IPv6 constructor without address", []string{"192.0.2.1/24"}, "ipv6", "", "", "dhcp_switch_has_no_ipv6_address"},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db, standard, _ := setupDHCPRangeService(t, func() error { return nil })
			svc.dhcpRuntime.interfaceAddrs = switchAddresses(test.addresses...)
			request := validCreateDHCPRangeRequest(standard.ID)
			request.Type, request.StartIP, request.EndIP = test.rangeType, test.start, test.end
			_, err := svc.CreateRange(&request)
			if test.code == "" {
				if err != nil {
					t.Fatalf("create range: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrDHCPRangeConflict) || DHCPRangeErrorCode(err) != test.code {
				t.Fatalf("create range error = %v (%q), want %q", err, DHCPRangeErrorCode(err), test.code)
			}
			var count int64
			if err := db.Model(&networkModels.DHCPRange{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("rejected range persisted: count=%d err=%v", count, err)
			}
		})
	}
}

func TestDHCPRangeChecksTheSwitchHostInterface(t *testing.T) {
	svc, db, standard, _ := setupDHCPRangeService(t, func() error { return nil })
	hostVLAN := 30
	if err := db.Model(&standard).Updates(map[string]any{"vlan_filtering": true, "host_vlan": hostVLAN}).Error; err != nil {
		t.Fatal(err)
	}
	var asked []string
	svc.dhcpRuntime.interfaceAddrs = func(name string) ([]netip.Prefix, error) {
		asked = append(asked, name)
		return []netip.Prefix{netip.MustParsePrefix("192.0.2.1/24")}, nil
	}
	request := validCreateDHCPRangeRequest(standard.ID)
	if _, err := svc.CreateRange(&request); err != nil {
		t.Fatalf("create range: %v", err)
	}
	if len(asked) != 1 || asked[0] != "bridge0.30" {
		t.Fatalf("looked up %v, want the host VLAN interface bridge0.30", asked)
	}
}

func TestDHCPRangeExpiryHasADnsmasqMinimum(t *testing.T) {
	for _, test := range []struct {
		expiry uint
		ok     bool
	}{{0, true}, {119, false}, {1, false}, {120, true}} {
		request := validCreateDHCPRangeRequest(1)
		request.Expiry = dhcpUintPtr(test.expiry)
		_, err := normalizeDHCPRangeRequest(request.Type, request.StartIP, request.EndIP, request.StandardSwitch, request.ManualSwitch, request.Expiry, nil, nil)
		if test.ok != (err == nil) {
			t.Fatalf("expiry %d: err=%v, want ok=%v", test.expiry, err, test.ok)
		}
		if !test.ok && DHCPRangeErrorCode(err) != "invalid_dhcp_range_expiry" {
			t.Fatalf("expiry %d code = %q", test.expiry, DHCPRangeErrorCode(err))
		}
	}
}

func TestModifyDHCPRangeWithoutChangesSkipsAddressChecks(t *testing.T) {
	svc, _, standard, _ := setupDHCPRangeService(t, func() error { return nil })
	request := validCreateDHCPRangeRequest(standard.ID)
	id, err := svc.CreateRange(&request)
	if err != nil {
		t.Fatal(err)
	}
	svc.dhcpRuntime.interfaceAddrs = switchAddresses("198.51.100.1/24")
	if err := svc.ModifyRange(id, ptrTo(validModifyDHCPRangeRequest(standard.ID))); err != nil {
		t.Fatalf("unchanged modify after the switch moved: %v", err)
	}
	changed := validModifyDHCPRangeRequest(standard.ID)
	changed.EndIP = "192.0.2.30"
	if err := svc.ModifyRange(id, &changed); DHCPRangeErrorCode(err) != "dhcp_range_outside_switch_subnet" {
		t.Fatalf("changed modify error = %v", err)
	}
}

func ptrTo[T any](value T) *T {
	return &value
}

func TestStaticLeaseIPMustFitTheSwitchSubnet(t *testing.T) {
	for _, test := range []struct {
		ip   string
		code string
	}{
		{"192.0.2.200", ""},
		{"192.0.2.1", "dhcp_lease_ip_is_switch_address"},
		{"192.0.2.255", "dhcp_lease_ip_outside_switch_subnet"},
		{"198.51.100.20", "dhcp_lease_ip_outside_switch_subnet"},
	} {
		fixture := setupDHCPLeaseService(t, func() error { return nil })
		request := validIPv4StaticMapRequest(fixture)
		request.IPObjectID, request.IPRaw = nil, test.ip
		_, err := fixture.svc.CreateStaticMap(&request)
		if test.code == "" {
			if err != nil {
				t.Fatalf("%s: %v", test.ip, err)
			}
			continue
		}
		if !errors.Is(err, ErrDHCPLeaseConflict) || DHCPLeaseErrorCode(err) != test.code {
			t.Fatalf("%s: error = %v (%q), want %q", test.ip, err, DHCPLeaseErrorCode(err), test.code)
		}
	}

	fixture := setupDHCPLeaseService(t, func() error { return nil })
	fixture.svc.dhcpRuntime.interfaceAddrs = switchAddresses("2001:db8::1/64")
	request := validIPv4StaticMapRequest(fixture)
	if _, err := fixture.svc.CreateStaticMap(&request); DHCPLeaseErrorCode(err) != "dhcp_switch_has_no_ipv4_address" {
		t.Fatalf("lease on a switch without IPv4: %v", err)
	}
}

func TestStaticLeaseAcceptsATypedMACOrDUID(t *testing.T) {
	fixture := setupDHCPLeaseService(t, func() error { return nil })
	request := validIPv4StaticMapRequest(fixture)
	request.MACObjectID, request.MACRaw = nil, "AA-BB-CC-00-11-22"
	id, err := fixture.svc.CreateStaticMap(&request)
	if err != nil {
		t.Fatalf("create with typed MAC: %v", err)
	}
	var stored networkModels.DHCPStaticLease
	if err := fixture.db.First(&stored, id).Error; err != nil || stored.MACRaw != "aa:bb:cc:00:11:22" || stored.MACObjectID != nil {
		t.Fatalf("stored lease = %+v, err=%v", stored, err)
	}
	assertFileContains(t, fixture.configPath, "dhcp-host=aa:bb:cc:00:11:22,192.0.2.20,client-a,infinite")

	ipv6 := networkServiceInterfaces.CreateStaticMapRequest{
		Hostname:    "client-v6",
		IPRaw:       "2001:db8::30",
		DUIDRaw:     "0001000164AB",
		DHCPRangeID: fixture.ipv6Range.ID,
	}
	if _, err := fixture.svc.CreateStaticMap(&ipv6); err != nil {
		t.Fatalf("create with typed DUID: %v", err)
	}
	assertFileContains(t, fixture.configPath, "dhcp-host=id:00:01:00:01:64:ab,[2001:db8::30],client-v6,infinite")

	for _, test := range []struct {
		name   string
		mutate func(*networkServiceInterfaces.CreateStaticMapRequest)
		code   string
	}{
		{"both sources", func(r *networkServiceInterfaces.CreateStaticMapRequest) {
			r.MACObjectID, r.MACRaw = &fixture.macObject.ID, testDHCPMAC
		}, "dhcp_mac_source_conflict"},
		{"invalid MAC", func(r *networkServiceInterfaces.CreateStaticMapRequest) { r.MACRaw = "aa:bb:cc:dd:ee:ff:00:11" }, "invalid_dhcp_lease_mac"},
		{"DUID on IPv4", func(r *networkServiceInterfaces.CreateStaticMapRequest) { r.MACRaw, r.DUIDRaw = "", "00:01:00:01" }, "dhcp_ipv4_mac_required"},
		{"DUID beside MAC", func(r *networkServiceInterfaces.CreateStaticMapRequest) {
			r.MACRaw, r.DUIDRaw = testDHCPMAC, "00:01:00:01"
		}, "dhcp_ipv4_duid_not_allowed"},
	} {
		attempt := validIPv4StaticMapRequest(fixture)
		attempt.Hostname, attempt.IPObjectID, attempt.IPRaw, attempt.MACObjectID = "other", nil, "192.0.2.40", nil
		test.mutate(&attempt)
		if _, err := fixture.svc.CreateStaticMap(&attempt); !errors.Is(err, ErrInvalidDHCPLease) || DHCPLeaseErrorCode(err) != test.code {
			t.Fatalf("%s: error = %v (%q), want %q", test.name, err, DHCPLeaseErrorCode(err), test.code)
		}
	}
}

func TestStaticLeaseDuplicatesCompareTheMACValue(t *testing.T) {
	fixture := setupDHCPLeaseService(t, func() error { return nil })
	first := validIPv4StaticMapRequest(fixture)
	firstID, err := fixture.svc.CreateStaticMap(&first)
	if err != nil {
		t.Fatal(err)
	}
	typed := validIPv4StaticMapRequest(fixture)
	typed.Hostname, typed.IPObjectID, typed.IPRaw, typed.MACObjectID, typed.MACRaw = "other", nil, "192.0.2.41", nil, strings.ToUpper(testDHCPMAC)
	if _, err := fixture.svc.CreateStaticMap(&typed); DHCPLeaseErrorCode(err) != "duplicate_mac_in_range" {
		t.Fatalf("typed MAC equal to an object MAC: %v", err)
	}

	if err := fixture.db.Model(&networkModels.DHCPStaticLease{}).Create(&networkModels.DHCPStaticLease{
		Hostname: "legacy", IPRaw: "192.0.2.42", MACRaw: testDHCPMAC, DHCPRangeID: fixture.ipv4Range.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	edit := networkServiceInterfaces.ModifyStaticMapRequest{
		Hostname: "renamed", IPObjectID: first.IPObjectID, MACObjectID: first.MACObjectID, DHCPRangeID: first.DHCPRangeID,
	}
	if err := fixture.svc.ModifyStaticMap(firstID, &edit); err != nil {
		t.Fatalf("unrelated edit of a lease whose MAC was already duplicated: %v", err)
	}
}

func TestDHCPChangesOnlyRestartDnsmasqWhileTheServiceIsEnabled(t *testing.T) {
	restarts := 0
	svc, _, standard, path := setupDHCPRangeService(t, func() error { restarts++; return nil })
	svc.dhcpRuntime.serviceEnabled = func() (bool, error) { return false, nil }
	request := validCreateDHCPRangeRequest(standard.ID)
	if _, err := svc.CreateRange(&request); err != nil {
		t.Fatal(err)
	}
	if restarts != 0 {
		t.Fatalf("restarted dnsmasq %d times while the service is disabled", restarts)
	}
	assertFileContains(t, path, "dhcp-range=bridge0,192.0.2.10,192.0.2.20,43200")
}

func TestApplyDHCPServiceStateWritesTheConfigAndStartsOrStops(t *testing.T) {
	var calls []string
	svc, _, _, path := setupDHCPRangeService(t, func() error { calls = append(calls, "restart"); return nil })
	svc.dhcpRuntime.start = func() error { calls = append(calls, "start"); return nil }
	svc.dhcpRuntime.stop = func() error { calls = append(calls, "stop"); return nil }

	if err := svc.ApplyDHCPServiceState(true); err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, path, "interface=bridge0")
	if err := svc.ApplyDHCPServiceState(true); err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplyDHCPServiceState(false); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "restart,start,stop" {
		t.Fatalf("calls = %v, want restart for a changed file, start for an unchanged one, then stop", calls)
	}

	if err := os.WriteFile(path, []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.dhcpRuntime.restart = func() error {
		return fmt.Errorf("failed to onerestart service dnsmasq: command execution failed: exit status 1, output: Starting dnsmasq.\ndnsmasq: bad option at line 3 of /usr/local/etc/dnsmasq.conf\n/usr/local/etc/rc.d/dnsmasq: WARNING: failed to start dnsmasq\n")
	}
	err := svc.ApplyDHCPServiceState(true)
	if !errors.Is(err, ErrDHCPServiceFailed) || DHCPConfigErrorCode(err) != "dhcp_service_restart_failed" {
		t.Fatalf("failed apply error = %v", err)
	}
	if reason := DHCPServiceFailureReason(err); reason != "dnsmasq: bad option at line 3 of /usr/local/etc/dnsmasq.conf" {
		t.Fatalf("reason = %q", reason)
	}
	assertFileContains(t, path, "stale")
}

func TestDHCPChangesReadTheServiceStateInsideTheirTransaction(t *testing.T) {
	for _, test := range []struct {
		name     string
		settings *models.BasicSettings
		restarts int
	}{
		{"enabled", &models.BasicSettings{Services: []models.AvailableService{models.DHCPServer}}, 1},
		{"disabled", &models.BasicSettings{Services: []models.AvailableService{}}, 0},
		{"no settings", nil, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			restarts := 0
			svc, db, standard, _ := setupDHCPRangeService(t, func() error { restarts++; return nil })
			if err := db.AutoMigrate(&models.BasicSettings{}); err != nil {
				t.Fatal(err)
			}
			if test.settings != nil {
				if err := db.Create(test.settings).Error; err != nil {
					t.Fatal(err)
				}
			}
			svc.dhcpRuntime.serviceEnabled = nil
			done := make(chan error, 1)
			go func() {
				request := validCreateDHCPRangeRequest(standard.ID)
				_, err := svc.CreateRange(&request)
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("create range: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("create range hung while reading the DHCP service state")
			}
			if restarts != test.restarts {
				t.Fatalf("restarts = %d, want %d", restarts, test.restarts)
			}
		})
	}
}

func TestStaticLeaseDuplicatesCompareTheDUIDValue(t *testing.T) {
	fixture := setupDHCPLeaseService(t, func() error { return nil })
	first := networkServiceInterfaces.CreateStaticMapRequest{
		Hostname: "client-v6", IPObjectID: &fixture.ipv6Object.ID, DUIDObjectID: &fixture.duidObject.ID, DHCPRangeID: fixture.ipv6Range.ID,
	}
	if _, err := fixture.svc.CreateStaticMap(&first); err != nil {
		t.Fatal(err)
	}
	typed := networkServiceInterfaces.CreateStaticMapRequest{
		Hostname: "other", IPRaw: "2001:db8::31", DUIDRaw: strings.ToUpper(strings.ReplaceAll(testDHCPDUID, ":", "")), DHCPRangeID: fixture.ipv6Range.ID,
	}
	if _, err := fixture.svc.CreateStaticMap(&typed); DHCPLeaseErrorCode(err) != "duplicate_duid_in_range" {
		t.Fatalf("typed DUID equal to an object DUID: %v", err)
	}
	typed.DUIDRaw = "00:01" + strings.Repeat(":ab", 130)
	if _, err := fixture.svc.CreateStaticMap(&typed); DHCPLeaseErrorCode(err) != "invalid_dhcp_lease_duid" {
		t.Fatalf("over-long DUID: %v", err)
	}
}

func TestDHCPReferencedObjectsMustStayUsableForTheirLease(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	seedDHCPConfig(t, db, "lan", nil, true)
	mac := createDHCPLeaseObject(t, db, "client-mac", "Mac", testDHCPMAC)
	duid := createDHCPLeaseObject(t, db, "client-duid", "DUID", testDHCPDUID)
	ipv4 := createDHCPLeaseObject(t, db, "ipv4-host", "Host", "192.0.2.20")
	ipv6 := createDHCPLeaseObject(t, db, "ipv6-host", "Host", "2001:db8::20")
	ranges := []networkModels.DHCPRange{
		{Type: "ipv4", StartIP: "192.0.2.10", EndIP: "192.0.2.100"},
		{Type: "ipv6", StartIP: "2001:db8::10", EndIP: "2001:db8::100"},
	}
	if err := db.Create(&ranges).Error; err != nil {
		t.Fatal(err)
	}
	leases := []networkModels.DHCPStaticLease{
		{Hostname: "client-v4", IPObjectID: &ipv4.ID, MACObjectID: &mac.ID, DHCPRangeID: ranges[0].ID},
		{Hostname: "client-v6", IPObjectID: &ipv6.ID, DUIDObjectID: &duid.ID, DHCPRangeID: ranges[1].ID},
	}
	if err := db.Create(&leases).Error; err != nil {
		t.Fatal(err)
	}
	configureDHCPRuntimeForTest(t, svc, "old config\n", func() error { return nil })
	if err := svc.EditObject(mac.ID, mac.Name, mac.Type, []string{"aa:bb:cc:dd:ee:ff:00:11"}); NetworkObjectErrorCode(err) != "network_object_dhcp_requires_six_byte_mac" {
		t.Fatalf("EUI-64 MAC for a lease: %v", err)
	}
	long := "00:01" + strings.Repeat(":ab", 130)
	if err := svc.EditObject(duid.ID, duid.Name, duid.Type, []string{long}); NetworkObjectErrorCode(err) != "network_object_dhcp_invalid_duid" {
		t.Fatalf("over-long DUID for a lease: %v", err)
	}
}

func TestDHCPServiceFailureReasonFallsBackToTheLastLine(t *testing.T) {
	err := dhcpServiceFailed(errors.New("command execution failed: exit status 1, output: dnsmasq: syntax check OK.\nStarting dnsmasq.\nport 53 is busy\n"))
	if reason := DHCPServiceFailureReason(err); reason != "port 53 is busy" {
		t.Fatalf("reason = %q", reason)
	}
	if DHCPServiceFailureReason(errors.New("other")) != "" || dhcpServiceFailed(nil) != nil {
		t.Fatal("non-service errors must have no reason")
	}
}
