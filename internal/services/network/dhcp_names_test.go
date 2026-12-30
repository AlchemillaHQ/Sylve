// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"gorm.io/gorm"
)

func newDHCPNameServiceForTest(t *testing.T, leaseLines ...string) (*Service, *gorm.DB) {
	t.Helper()
	svc, db := newDHCPObjectEditServiceForTest(t)
	seedDHCPConfig(t, db, "lan", nil, true)
	svc.dhcpRuntime.serviceEnabled = func() (bool, error) { return true, nil }
	svc.dhcpRuntime.leasePath = filepath.Join(t.TempDir(), "dnsmasq.leases")
	writeDHCPNameLeases(t, svc, leaseLines...)
	return svc, db
}

func writeDHCPNameLeases(t *testing.T, svc *Service, lines ...string) {
	t.Helper()
	if err := os.WriteFile(svc.dhcpLeasePath(), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write lease file: %v", err)
	}
}

func dhcpNameLease(expiresIn time.Duration, identity, ip, hostname string) string {
	return fmt.Sprintf("%d %s %s %s *", time.Now().Add(expiresIn).Unix(), identity, ip, hostname)
}

func stubFQDNLookups(t *testing.T, answers map[string][]string) *[]string {
	t.Helper()
	asked := []string{}
	previous := refreshNetworkObjectFQDN
	refreshNetworkObjectFQDN = func(_ context.Context, name string) ([]string, error) {
		asked = append(asked, name)
		if values, ok := answers[name]; ok {
			return values, nil
		}
		return nil, errors.New("no such host")
	}
	t.Cleanup(func() { refreshNetworkObjectFQDN = previous })
	return &asked
}

func createFQDNObjectForTest(t *testing.T, db *gorm.DB, name string, values ...string) networkModels.Object {
	t.Helper()
	object := networkModels.Object{Name: name, Type: "FQDN", AutoUpdate: true}
	for _, value := range values {
		object.Entries = append(object.Entries, networkModels.ObjectEntry{Value: value})
	}
	if err := db.Create(&object).Error; err != nil {
		t.Fatalf("create FQDN object: %v", err)
	}
	return object
}

func resolvedValuesForTest(t *testing.T, svc *Service, id uint) []string {
	t.Helper()
	values, _, err := svc.ResolvedObjectValues(id)
	if err != nil {
		t.Fatalf("resolved values for object %d: %v", id, err)
	}
	slices.Sort(values)
	return values
}

func TestDHCPNameAddressesUseLeasesAndReservations(t *testing.T) {
	svc, db := newDHCPNameServiceForTest(t,
		"duid 00:01:00:01:aa:bb:cc:dd",
		dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:01", "192.0.2.50", "jail1"),
		dhcpNameLease(time.Hour, "00000001", "2001:db8::50", "jail1"),
		dhcpNameLease(-time.Hour, "aa:bb:cc:dd:ee:02", "192.0.2.51", "old"),
		"0 aa:bb:cc:dd:ee:03 192.0.2.52 forever *",
		dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:04", "192.0.2.99", "caddy"),
		dhcpNameLease(time.Hour, "00000002", "2001:db8::99", "caddy"),
	)
	dhcpRange := networkModels.DHCPRange{Type: "ipv4", StartIP: "192.0.2.10", EndIP: "192.0.2.100"}
	if err := db.Create(&dhcpRange).Error; err != nil {
		t.Fatalf("seed range: %v", err)
	}
	if err := db.Create(&networkModels.DHCPStaticLease{
		Hostname: "Caddy", IPRaw: "192.0.2.60", MACRaw: "aa:bb:cc:dd:ee:05", DHCPRangeID: dhcpRange.ID,
	}).Error; err != nil {
		t.Fatalf("seed reservation: %v", err)
	}
	if err := db.Create(&networkModels.DHCPStaticLease{
		Hostname: "printer", IPRaw: "192.0.2.70", MACRaw: "aa:bb:cc:dd:ee:06", DHCPRangeID: dhcpRange.ID,
	}).Error; err != nil {
		t.Fatalf("seed reservation without lease: %v", err)
	}

	for name, want := range map[string][]string{
		"jail1.lan":         {"192.0.2.50", "2001:db8::50"},
		" JAIL1.Lan. ":      {"192.0.2.50", "2001:db8::50"},
		"forever.lan":       {"192.0.2.52"},
		"caddy.lan":         {"192.0.2.60", "2001:db8::99"},
		"printer.lan":       {"192.0.2.70"},
		"old.lan":           nil,
		"nas.lan":           nil,
		"jail1.example.com": nil,
		"a.jail1.lan":       nil,
		"lan":               nil,
	} {
		got, err := svc.dhcpNameAddresses(name)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: got %v err=%v, want %v", name, got, err, want)
		}
	}

	svc.dhcpRuntime.serviceEnabled = func() (bool, error) { return false, nil }
	if got, err := svc.dhcpNameAddresses("jail1.lan"); err != nil || len(got) != 0 {
		t.Fatalf("disabled DHCP service must not answer names: got %v err=%v", got, err)
	}
	svc.dhcpRuntime.serviceEnabled = func() (bool, error) { return true, nil }
	if err := db.Model(&networkModels.DHCPConfig{}).Where("1 = 1").Update("domain", "").Error; err != nil {
		t.Fatalf("clear domain: %v", err)
	}
	if got, err := svc.dhcpNameAddresses("jail1.lan"); err != nil || len(got) != 0 {
		t.Fatalf("no DHCP domain must not answer names: got %v err=%v", got, err)
	}
}

func TestFQDNObjectRefreshPrefersDHCPNamesOverDNS(t *testing.T) {
	svc, db := newDHCPNameServiceForTest(t, dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:01", "192.0.2.50", "jail1"))
	asked := stubFQDNLookups(t, map[string][]string{"nas.lan": {"198.51.100.7"}})
	object := createFQDNObjectForTest(t, db, "targets", "jail1.lan", "nas.lan")

	if err := svc.RefreshObjectByID(object.ID); err != nil {
		t.Fatalf("refresh FQDN object: %v", err)
	}
	if got := resolvedValuesForTest(t, svc, object.ID); !slices.Equal(got, []string{"192.0.2.50", "198.51.100.7"}) {
		t.Fatalf("resolutions = %v", got)
	}
	if !slices.Equal(*asked, []string{"nas.lan"}) {
		t.Fatalf("DNS was asked for %v, want only the name DHCP doesn't know", *asked)
	}
}

func TestRefreshDHCPNameObjectsOnlyRefreshesObjectsInTheDomains(t *testing.T) {
	svc, db := newDHCPNameServiceForTest(t, dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:01", "192.0.2.50", "jail1"))
	asked := stubFQDNLookups(t, map[string][]string{"jail1.old": {"203.0.113.9"}})
	current := createFQDNObjectForTest(t, db, "current", "jail1.lan")
	previous := createFQDNObjectForTest(t, db, "previous", "jail1.old")
	unrelated := createFQDNObjectForTest(t, db, "unrelated", "example.com")

	changed, err := svc.refreshDHCPNameObjects("lan", "old")
	if err != nil || !changed {
		t.Fatalf("refresh DHCP name objects: changed=%v err=%v", changed, err)
	}
	if got := resolvedValuesForTest(t, svc, current.ID); !slices.Equal(got, []string{"192.0.2.50"}) {
		t.Fatalf("current-domain resolutions = %v", got)
	}
	if got := resolvedValuesForTest(t, svc, previous.ID); !slices.Equal(got, []string{"203.0.113.9"}) {
		t.Fatalf("previous-domain resolutions = %v", got)
	}
	if got := resolvedValuesForTest(t, svc, unrelated.ID); len(got) != 0 {
		t.Fatalf("an object outside the DHCP domains was refreshed: %v", got)
	}
	if slices.Contains(*asked, "example.com") {
		t.Fatalf("DNS was asked for an object outside the DHCP domains: %v", *asked)
	}

	changed, err = svc.refreshDHCPNameObjects("lan")
	if err != nil || changed {
		t.Fatalf("an unchanged lease must not report a change: changed=%v err=%v", changed, err)
	}
}

func TestDHCPLeaseFileWatchDetectsChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dnsmasq.leases")
	var watch dhcpLeaseFileWatch
	if watch.changed(path) {
		t.Fatal("a file that stays missing must not count as a change")
	}
	if err := os.WriteFile(path, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !watch.changed(path) {
		t.Fatal("a new file must count as a change")
	}
	if watch.changed(path) {
		t.Fatal("an untouched file must not count as a change")
	}
	if err := os.WriteFile(path, []byte("ab"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !watch.changed(path) {
		t.Fatal("an in-place rewrite must count as a change")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	replacement := path + ".new"
	if err := os.WriteFile(replacement, []byte("xy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if !watch.changed(path) {
		t.Fatal("a replaced file with the same size and mtime must count as a change")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if !watch.changed(path) {
		t.Fatal("a removed file must count as a change")
	}
}

func TestStaticMapChangesSignalTheDHCPNameWatcher(t *testing.T) {
	fixture := setupDHCPLeaseService(t, func() error { return nil })
	fixture.svc.dhcpNamesChanged = make(chan struct{}, 1)
	request := validIPv4StaticMapRequest(fixture)
	if _, err := fixture.svc.CreateStaticMap(&request); err != nil {
		t.Fatalf("create static lease: %v", err)
	}
	select {
	case <-fixture.svc.dhcpNamesChanged:
	default:
		t.Fatal("a static lease change did not signal the DHCP name watcher")
	}
}

func TestWatchDHCPNamesRefreshesWhenSignalled(t *testing.T) {
	svc, db := newDHCPNameServiceForTest(t, dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:01", "192.0.2.50", "jail1"))
	stubFQDNLookups(t, nil)
	object := createFQDNObjectForTest(t, db, "jail1", "jail1.lan")
	svc.dhcpNamesChanged = make(chan struct{}, 1)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.watchDHCPNames(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	waitForResolutions := func(want []string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got := resolvedValuesForTest(t, svc, object.ID)
			if slices.Equal(got, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("resolutions = %v, want %v", got, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitForResolutions([]string{"192.0.2.50"})

	writeDHCPNameLeases(t, svc, dhcpNameLease(time.Hour, "aa:bb:cc:dd:ee:01", "192.0.2.51", "jail1"))
	svc.notifyDHCPNamesChanged()
	waitForResolutions([]string{"192.0.2.51"})
}
