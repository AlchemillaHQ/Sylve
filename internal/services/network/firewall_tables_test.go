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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
)

func stubPhysicalMemory(t *testing.T, bytes uint64, err error) {
	t.Helper()
	previous := pfPhysicalMemory
	pfPhysicalMemory = func() (uint64, error) { return bytes, err }
	t.Cleanup(func() { pfPhysicalMemory = previous })
}

func setFirewallPreRules(t *testing.T, svc *Service, preRules string) {
	t.Helper()
	if err := svc.DB.Model(&networkModels.FirewallAdvancedSettings{}).Where("id = ?", 1).Update("pre_rules", preRules).Error; err != nil {
		t.Fatal(err)
	}
}

func commandsSince(runtime *fakeFirewallApplyRuntime, start int) []string {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return slices.Clone(runtime.commands[start:])
}

func TestPFTableEntriesLimitScalesWithMemory(t *testing.T) {
	for _, test := range []struct {
		memory uint64
		err    error
		want   int
	}{
		{512 << 20, nil, 1_000_000},
		{1 << 30, nil, 1_536_000},
		{4 << 30, nil, 6_144_000},
		{64 << 30, nil, 10_000_000},
		{0, errors.New("unknown oid"), 1_000_000},
	} {
		stubPhysicalMemory(t, test.memory, test.err)
		if got := pfTableEntriesLimit(); got != test.want {
			t.Errorf("memory=%d err=%v: got %d, want %d", test.memory, test.err, got, test.want)
		}
	}
}

func TestEffectivePFTableEntriesLimitUsesTheLastSetting(t *testing.T) {
	stubPhysicalMemory(t, 1<<30, nil)
	for conf, want := range map[string]int{
		"":                                  1_536_000,
		"# set limit table-entries 5\n":     1_536_000,
		"set limit table-entries 2000000\n": 2_000_000,
		"set limit table-entries 2000000\nset limit table-entries 300000\n": 300_000,
		"set limit { states 50000, table-entries 400000 }\n":                400_000,
		"set limit {\n  states 50000,\n  table-entries 700000\n}\n":         700_000,
	} {
		if got := effectivePFTableEntriesLimit(conf); got != want {
			t.Errorf("%q: got %d, want %d", conf, got, want)
		}
	}
}

func TestBuildPFMainConfigSetsTableEntriesBeforePreRulesAndTables(t *testing.T) {
	stubPhysicalMemory(t, 4<<30, nil)
	text := buildPFMainConfig("set limit table-entries 2000000\nscrub in all", "", "", "", "", "",
		"table <sylve_obj_1_inet> persist { 10.0.0.0/8 }", "/x/nat-rules.conf", "/x/traffic-rules.conf")
	ours := strings.Index(text, "set limit table-entries 6144000\n")
	theirs := strings.Index(text, "set limit table-entries 2000000")
	table := strings.Index(text, "table <sylve_obj_1_inet>")
	if ours < 0 || theirs < ours || table < theirs {
		t.Fatalf("table-entries limit must come first and pre rules must be able to override it:\n%s", text)
	}
	if got := effectivePFTableEntriesLimit(text); got != 2_000_000 {
		t.Fatalf("pre rules must win, got %d", got)
	}
}

func TestFirewallTableCapacityCountsBothCopiesDuringReload(t *testing.T) {
	tables := map[uint]firewallObjectTable{1: {InetValues: make([]string, 400_000), Inet6Values: make([]string, 50_000)}}
	if err := checkFirewallTableCapacity(tables, 1_000_000); err != nil {
		t.Fatalf("900000 of 900000 available must fit: %v", err)
	}
	tables[2] = firewallObjectTable{InetValues: make([]string, 1)}
	if err := checkFirewallTableCapacity(tables, 1_000_000); err == nil || !strings.HasPrefix(err.Error(), "firewall_table_entries_exceeded:") {
		t.Fatalf("expected the reserve to be kept, got %v", err)
	}
	if err := checkFirewallTableCapacity(map[uint]firewallObjectTable{1: {InetValues: make([]string, 4)}}, 10); err != nil {
		t.Fatalf("small limits keep a proportional reserve: %v", err)
	}
}

func TestFirewallApplyRejectsTablesThatCannotReload(t *testing.T) {
	svc, runtime, files := setupFirewallApplyTest(t, true)
	setFirewallPreRules(t, svc, "set limit table-entries 1")
	err := svc.ApplyFirewallConfig()
	if err == nil || !strings.Contains(err.Error(), "firewall_table_entries_exceeded") {
		t.Fatalf("expected the capacity check to fail, got %v", err)
	}
	for _, command := range commandsSince(runtime, 0) {
		if strings.HasPrefix(command, "/sbin/pfctl") {
			t.Fatalf("PF was touched before the capacity check: %s", command)
		}
	}
	assertFirewallApplyFilesRestored(t, files)
}

func TestFirewallApplyRaisesRequestLimitBeforeLoading(t *testing.T) {
	stubPhysicalMemory(t, 1<<30, nil)
	svc, runtime, _ := setupFirewallApplyTest(t, true)
	runtime.requestMax = "65535"
	if err := svc.ApplyFirewallConfig(); err != nil {
		t.Fatal(err)
	}
	commands := commandsSince(runtime, 0)
	raised := slices.Index(commands, "/sbin/sysctl net.pf.request_maxcount=1536000")
	loaded := slices.Index(commands, "/sbin/pfctl -f "+pfMainConfPath)
	if raised < 0 || loaded < raised {
		t.Fatalf("request_maxcount must be raised before the load: %v", commands)
	}
	if !strings.Contains(runtime.loads[0], "set limit table-entries 1536000\n") {
		t.Fatalf("missing table-entries limit: %s", runtime.loads[0])
	}

	runtime.requestMax = "4000000"
	start := len(commandsSince(runtime, 0))
	svc.pfLoaded = nil
	if err := svc.ApplyFirewallConfig(); err != nil {
		t.Fatal(err)
	}
	for _, command := range commandsSince(runtime, start) {
		if strings.HasPrefix(command, "/sbin/sysctl net.pf.request_maxcount=") {
			t.Fatalf("a higher request_maxcount must be kept: %s", command)
		}
	}
}

func TestFirewallApplyReplacesChangedTablesWithoutReloading(t *testing.T) {
	svc, runtime, _ := setupFirewallApplyTest(t, true)
	if err := svc.ApplyFirewallConfig(); err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&networkModels.ObjectEntry{}).Where("object_id = ?", 41).Update("value", "10.32.60.0/24").Error; err != nil {
		t.Fatal(err)
	}
	start := len(commandsSince(runtime, 0))
	if err := svc.ApplyFirewallConfig(); err != nil {
		t.Fatal(err)
	}
	if len(runtime.loads) != 1 {
		t.Fatalf("a table-only change reloaded the ruleset: %d loads", len(runtime.loads))
	}
	path := filepath.Join(pfObjectTableEntriesDir, "sylve_obj_41_inet")
	if !slices.Contains(commandsSince(runtime, start), "/sbin/pfctl -t sylve_obj_41_inet -T replace -f "+path) {
		t.Fatalf("table not replaced: %v", commandsSince(runtime, start))
	}
	if runtime.tables["sylve_obj_41_inet"] != "10.32.60.0/24\n" {
		t.Fatalf("live table not updated: %q", runtime.tables["sylve_obj_41_inet"])
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "10.32.60.0/24\n" {
		t.Fatalf("entries file not updated for later reloads: %q %v", data, err)
	}

	if err := svc.ApplyFirewallConfig(); err != nil {
		t.Fatal(err)
	}
	if len(runtime.loads) != 2 {
		t.Fatalf("an apply with nothing changed must still reload, got %d loads", len(runtime.loads))
	}
}

func TestFirewallApplyReloadsWhenRulesChangeOrReplaceFails(t *testing.T) {
	t.Run("rules", func(t *testing.T) {
		svc, runtime, _ := setupFirewallApplyTest(t, true)
		if err := svc.ApplyFirewallConfig(); err != nil {
			t.Fatal(err)
		}
		if err := svc.DB.Model(&networkModels.ObjectEntry{}).Where("object_id = ?", 41).Update("value", "10.32.60.0/24").Error; err != nil {
			t.Fatal(err)
		}
		if err := svc.DB.Model(&networkModels.FirewallTrafficRule{}).Where("name = ?", "LAN").Update("direction", "out").Error; err != nil {
			t.Fatal(err)
		}
		start := len(commandsSince(runtime, 0))
		if err := svc.ApplyFirewallConfig(); err != nil {
			t.Fatal(err)
		}
		if len(runtime.loads) != 2 || runtime.tables["sylve_obj_41_inet"] != "10.32.60.0/24\n" {
			t.Fatalf("rule change was not reloaded: loads=%d table=%q", len(runtime.loads), runtime.tables["sylve_obj_41_inet"])
		}
		for _, command := range commandsSince(runtime, start) {
			if strings.Contains(command, "-T replace") {
				t.Fatalf("tables were replaced alongside a rule change: %s", command)
			}
		}
	})
	t.Run("replace", func(t *testing.T) {
		svc, runtime, _ := setupFirewallApplyTest(t, true)
		if err := svc.ApplyFirewallConfig(); err != nil {
			t.Fatal(err)
		}
		if err := svc.DB.Model(&networkModels.ObjectEntry{}).Where("object_id = ?", 41).Update("value", "10.32.60.0/24").Error; err != nil {
			t.Fatal(err)
		}
		runtime.replaceErr = errors.New("pfctl: Cannot allocate memory")
		if err := svc.ApplyFirewallConfig(); err != nil {
			t.Fatal(err)
		}
		if len(runtime.loads) != 2 || runtime.tables["sylve_obj_41_inet"] != "10.32.60.0/24\n" {
			t.Fatalf("failed replace did not fall back to a reload: loads=%d table=%q", len(runtime.loads), runtime.tables["sylve_obj_41_inet"])
		}
	})
}

func TestFirewallObjectCapacityChecksTheNewValues(t *testing.T) {
	svc, _, _ := setupFirewallApplyTest(t, true)
	setFirewallPreRules(t, svc, "set limit table-entries 10")
	if err := svc.checkFirewallObjectCapacity(41, []string{"10.0.0.1", "10.0.0.2", "2001:db8::1", "10.0.0.2"}); err != nil {
		t.Fatalf("3 unique values need 6 of 9: %v", err)
	}
	five := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5"}
	if err := svc.checkFirewallObjectCapacity(41, five); NetworkObjectErrorCode(err) != "firewall_table_entries_exceeded" {
		t.Fatalf("5 values need 10 of 9, got %v", err)
	}
	if err := svc.checkFirewallObjectCapacity(99, five); err != nil {
		t.Fatalf("objects no rule uses don't count: %v", err)
	}
}

func TestListRefreshKeepsOldAddressesWhenTheFirewallCannotHoldThem(t *testing.T) {
	svc, db := newNetworkServiceForTest(t,
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.ObjectResolution{},
		&networkModels.FirewallAdvancedSettings{},
		&networkModels.FirewallTrafficRule{},
		&networkModels.FirewallNATRule{},
	)
	if err := db.Create(&networkModels.FirewallAdvancedSettings{PreRules: "set limit table-entries 10"}).Error; err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	body := "198.51.100.1\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	listID, err := svc.CreateObject("blocklist", "List", []string{server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&networkModels.FirewallTrafficRule{Name: "block", Enabled: true, Priority: 1, Action: "block",
		Direction: "in", Protocol: "any", Family: "inet", SourceObjID: &listID, DestRaw: "any"}).Error; err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	body = "198.51.100.1\n198.51.100.2\n198.51.100.3\n198.51.100.4\n198.51.100.5\n"
	mu.Unlock()
	if err := svc.RefreshObjectByID(listID); NetworkObjectErrorCode(err) != "firewall_table_entries_exceeded" {
		t.Fatalf("expected the refresh to be refused, got %v", err)
	}
	var object networkModels.Object
	if err := db.First(&object, listID).Error; err != nil || object.LastRefreshError != "firewall_table_entries_exceeded" {
		t.Fatalf("refresh error not recorded: %+v %v", object, err)
	}
	values, err := svc.loadListSnapshotValues(listID)
	if err != nil || !slices.Equal(values, []string{"198.51.100.1"}) {
		t.Fatalf("old addresses not kept: %v %v", values, err)
	}
}
