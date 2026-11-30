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
	"slices"
	"strings"
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
	"github.com/alchemillahq/sylve/pkg/network/iface"
	"gorm.io/gorm"
)

func setupManualSwitchService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	svc, db := newNetworkServiceForTest(t,
		&networkModels.ManualSwitch{},
		&networkModels.StandardSwitch{},
	)

	statements := []string{
		`CREATE TABLE dhcp_manual_switches (dhcp_config_id integer, manual_switch_id integer)`,
		`CREATE TABLE dhcp_ranges (id integer primary key, start_ip text NOT NULL DEFAULT '', end_ip text NOT NULL DEFAULT '', manual_switch_id integer)`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("create manual switch fixture table: %v", err)
		}
	}

	stubManualSwitchInterface(t, func(name string) (*iface.Interface, error) {
		return &iface.Interface{Name: name, Groups: []string{"bridge"}}, nil
	})
	originalInspect := syncInspectBridgeVLAN
	syncInspectBridgeVLAN = func(string) (bridgevlan.BridgeState, error) {
		return bridgevlan.BridgeState{}, nil
	}
	t.Cleanup(func() { syncInspectBridgeVLAN = originalInspect })
	return svc, db
}

func stubManualSwitchInterface(t *testing.T, get func(string) (*iface.Interface, error)) {
	t.Helper()
	original := manualSwitchIfaceGet
	manualSwitchIfaceGet = get
	t.Cleanup(func() {
		manualSwitchIfaceGet = original
	})
}

func seedManualSwitch(t *testing.T, db *gorm.DB, name, bridge string) networkModels.ManualSwitch {
	t.Helper()
	switchModel := networkModels.ManualSwitch{Name: name, Bridge: bridge}
	if err := db.Create(&switchModel).Error; err != nil {
		t.Fatalf("seed manual switch: %v", err)
	}
	return switchModel
}

func TestEnsureManualSwitchEquivalentIsNoOp(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	created, err := svc.EnsureManualSwitchWithContext(context.Background(), "idem-manual", "bridge-idem")
	if err != nil {
		t.Fatalf("create manual switch: %v", err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test_manual_noop", func(tx *gorm.DB) {
		tx.AddError(errors.New("unexpected manual switch update"))
	}); err != nil {
		t.Fatalf("register update failure callback: %v", err)
	}
	again, err := svc.EnsureManualSwitchWithContext(context.Background(), "  idem-manual  ", " bridge-idem ")
	if err != nil {
		t.Fatalf("equivalent manual switch upsert failed: %v", err)
	}
	if again.ID != created.ID || again.Bridge != "bridge-idem" {
		t.Fatalf("equivalent upsert = %#v, want stable ID %d bridge bridge-idem", again, created.ID)
	}
	var count int64
	if err := db.Model(&networkModels.ManualSwitch{}).Count(&count).Error; err != nil {
		t.Fatalf("count manual switches: %v", err)
	}
	if count != 1 {
		t.Fatalf("manual switch count = %d, want 1", count)
	}
}

func TestEnsureManualSwitchChangedBridgeUsesNormalUpdate(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	created, err := svc.EnsureManualSwitchWithContext(context.Background(), "editable-manual", "bridge-first")
	if err != nil {
		t.Fatalf("create manual switch: %v", err)
	}
	updated, err := svc.EnsureManualSwitchWithContext(context.Background(), "editable-manual", "bridge-second")
	if err != nil {
		t.Fatalf("changed manual switch upsert: %v", err)
	}
	if updated.ID != created.ID || updated.Bridge != "bridge-second" {
		t.Fatalf("changed upsert = %+v, want ID %d and bridge-second", updated, created.ID)
	}
	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, created.ID).Error; err != nil {
		t.Fatalf("reload manual switch: %v", err)
	}
	if persisted.Bridge != "bridge-second" {
		t.Fatalf("persisted bridge = %q, want bridge-second", persisted.Bridge)
	}
	var count int64
	if err := db.Model(&networkModels.ManualSwitch{}).Count(&count).Error; err != nil {
		t.Fatalf("count manual switches: %v", err)
	}
	if count != 1 {
		t.Fatalf("manual switch count = %d, want 1 (no duplicate row)", count)
	}
}

func TestEnsureManualSwitchChangedBridgeHonorsEditSafety(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	existing := seedManualSwitch(t, db, "busy-manual", "bridge-busy")
	if err := db.Exec(`INSERT INTO dhcp_manual_switches (dhcp_config_id, manual_switch_id) VALUES (1, ?)`, existing.ID).Error; err != nil {
		t.Fatalf("seed DHCP reference: %v", err)
	}
	_, err := svc.EnsureManualSwitchWithContext(context.Background(), "busy-manual", "bridge-other")
	if !errors.Is(err, ErrManualSwitchInUse) || ManualSwitchErrorCode(err) != "manual_switch_in_use_by_dhcp_config" {
		t.Fatalf("changed in-use upsert error = %v, want manual_switch_in_use_by_dhcp_config", err)
	}
	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, existing.ID).Error; err != nil {
		t.Fatalf("reload manual switch: %v", err)
	}
	if persisted.Bridge != "bridge-busy" {
		t.Fatalf("in-use switch bridge changed to %q", persisted.Bridge)
	}
}

func TestEnsureManualSwitchEquivalentValidatesHostBridge(t *testing.T) {
	for _, test := range []struct {
		name string
		get  func(string) (*iface.Interface, error)
		code string
	}{
		{
			name: "missing bridge",
			get: func(name string) (*iface.Interface, error) {
				return nil, errors.New("interface " + name + " not found")
			},
			code: "manual_switch_bridge_not_found",
		},
		{
			name: "non-bridge interface",
			get:  func(name string) (*iface.Interface, error) { return &iface.Interface{Name: name}, nil },
			code: "manual_switch_interface_not_bridge",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db := setupManualSwitchService(t)
			existing, err := svc.EnsureManualSwitchWithContext(context.Background(), "gone-manual", "bridge-gone")
			if err != nil {
				t.Fatalf("create manual switch: %v", err)
			}
			stubManualSwitchInterface(t, test.get)
			if _, err := svc.EnsureManualSwitchWithContext(context.Background(), "gone-manual", "bridge-gone"); !errors.Is(err, ErrInvalidManualSwitch) || ManualSwitchErrorCode(err) != test.code {
				t.Fatalf("equivalent missing-bridge error = %v, want %s", err, test.code)
			}
			var persisted networkModels.ManualSwitch
			if err := db.First(&persisted, existing.ID).Error; err != nil {
				t.Fatalf("manual switch row disappeared: %v", err)
			}
			if persisted.Bridge != "bridge-gone" {
				t.Fatalf("failed equivalent upsert changed bridge to %q", persisted.Bridge)
			}
		})
	}
}

func TestEnsureManualSwitchEquivalentRejectsCrossTypeDoubleOwner(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	if err := db.Create(&networkModels.StandardSwitch{Name: "double-manual", BridgeName: "vm-double-manual"}).Error; err != nil {
		t.Fatalf("seed standard switch: %v", err)
	}
	existing := seedManualSwitch(t, db, "double-manual", "bridge-double")
	_, err := svc.EnsureManualSwitchWithContext(context.Background(), "double-manual", "bridge-double")
	if !errors.Is(err, ErrManualSwitchConflict) || ManualSwitchErrorCode(err) != "manual_switch_name_conflict" {
		t.Fatalf("double-owner manual upsert error = %v, want manual_switch_name_conflict", err)
	}
	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, existing.ID).Error; err != nil {
		t.Fatalf("manual switch row disappeared: %v", err)
	}
	if persisted.Bridge != "bridge-double" {
		t.Fatalf("double-owner upsert changed bridge to %q", persisted.Bridge)
	}
}

func TestCreateManualSwitchRejectsATakenName(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	existing := seedManualSwitch(t, db, "taken", "bridge-taken")
	for _, bridge := range []string{"bridge-taken", "bridge-other"} {
		_, err := svc.CreateManualSwitch("taken", bridge)
		if !errors.Is(err, ErrManualSwitchConflict) || ManualSwitchErrorCode(err) != "manual_switch_name_conflict" {
			t.Fatalf("bridge=%s error = %v, want manual_switch_name_conflict", bridge, err)
		}
	}
	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, existing.ID).Error; err != nil {
		t.Fatalf("reload manual switch: %v", err)
	}
	if persisted.Bridge != "bridge-taken" {
		t.Fatalf("create with a taken name moved the switch to %q", persisted.Bridge)
	}
}

func TestGetManualSwitchesReportsWhatUsesThem(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	used := seedManualSwitch(t, db, "used", "bridge70")
	idle := seedManualSwitch(t, db, "idle", "bridge71")
	for _, seed := range []struct {
		statement string
		args      []any
	}{
		{`INSERT INTO vms (id, rid, name) VALUES (1, 100, 'web')`, nil},
		{`INSERT INTO vm_networks (vm_id, switch_id, switch_type) VALUES (1, ?, 'manual'), (1, ?, 'manual'), (1, ?, 'standard')`, []any{used.ID, used.ID, idle.ID}},
		{`INSERT INTO jails (id, ct_id, name) VALUES (2, 7, 'db')`, nil},
		{`INSERT INTO jail_networks (jid, name, switch_id, switch_type) VALUES (2, 'vnet0', ?, 'manual')`, []any{used.ID}},
		{`INSERT INTO container_networks (name, bridge, subnet, gateway, switch_id, switch_type) VALUES ('pods', 'pods0', '', '', ?, 'manual')`, []any{used.ID}},
		{`INSERT INTO dhcp_manual_switches (dhcp_config_id, manual_switch_id) VALUES (1, ?)`, []any{used.ID}},
		{`INSERT INTO dhcp_ranges (id, start_ip, end_ip, manual_switch_id) VALUES (5, '10.0.0.10', '10.0.0.99', ?)`, []any{used.ID}},
	} {
		if err := db.Exec(seed.statement, seed.args...).Error; err != nil {
			t.Fatalf("seed usage: %v", err)
		}
	}

	switches, err := svc.GetManualSwitches()
	if err != nil {
		t.Fatalf("list manual switches: %v", err)
	}
	usage := map[string][]networkModels.SwitchUsage{}
	for _, sw := range switches {
		usage[sw.Name] = sw.UsedBy
	}
	want := []networkModels.SwitchUsage{
		{Type: "vm", ID: 100, Name: "web"},
		{Type: "jail", ID: 7, Name: "db"},
		{Type: "container_network", ID: 1, Name: "pods"},
		{Type: "dhcp_config", ID: 1},
		{Type: "dhcp_range", ID: 5, Name: "10.0.0.10-10.0.0.99"},
	}
	if !slices.Equal(usage["used"], want) {
		t.Fatalf("used switch usage = %+v, want %+v", usage["used"], want)
	}
	if len(usage["idle"]) != 0 {
		t.Fatalf("idle switch usage = %+v, want none", usage["idle"])
	}
}

func TestUpdateManualSwitchBridgeKeepsTheName(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	if _, err := svc.UpdateManualSwitchBridge(999999, "bridge80"); !errors.Is(err, ErrManualSwitchNotFound) {
		t.Fatalf("missing switch error = %v, want not found", err)
	}

	existing := seedManualSwitch(t, db, "uplink", "bridge80")
	updated, err := svc.UpdateManualSwitchBridge(existing.ID, " bridge81 ")
	if err != nil {
		t.Fatalf("move manual switch: %v", err)
	}
	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, existing.ID).Error; err != nil {
		t.Fatalf("reload manual switch: %v", err)
	}
	if updated.Name != "uplink" || persisted.Name != "uplink" || persisted.Bridge != "bridge81" {
		t.Fatalf("updated = %+v persisted = %+v, want uplink on bridge81", updated, persisted)
	}

	if err := db.Exec(`INSERT INTO dhcp_manual_switches (dhcp_config_id, manual_switch_id) VALUES (1, ?)`, existing.ID).Error; err != nil {
		t.Fatalf("seed DHCP reference: %v", err)
	}
	if _, err := svc.UpdateManualSwitchBridge(existing.ID, "bridge82"); !errors.Is(err, ErrManualSwitchInUse) {
		t.Fatalf("in-use move error = %v, want in use", err)
	}
}

func TestCreateManualSwitchValidatesAndNormalizesInput(t *testing.T) {
	svc, db := setupManualSwitchService(t)

	created, err := svc.CreateManualSwitch("  uplink_1  ", "  bridge10  ")
	if err != nil {
		t.Fatalf("create manual switch: %v", err)
	}
	if created.ID == 0 || created.Name != "uplink_1" || created.Bridge != "bridge10" {
		t.Fatalf("unexpected created switch: %#v", created)
	}

	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, created.ID).Error; err != nil {
		t.Fatalf("load created switch: %v", err)
	}
	if persisted.Name != created.Name || persisted.Bridge != created.Bridge {
		t.Fatalf("persisted switch = %#v, created = %#v", persisted, created)
	}

	for _, test := range []struct {
		name      string
		bridge    string
		errorCode string
	}{
		{name: "bad name", bridge: "bridge11", errorCode: "invalid_manual_switch_name"},
		{name: strings.Repeat("a", MaxManualSwitchNameBytes+1), bridge: "bridge11", errorCode: "invalid_manual_switch_name"},
		{name: "slirp", bridge: "bridge11", errorCode: "reserved_manual_switch_name"},
		{name: "valid", bridge: "", errorCode: "invalid_manual_switch_bridge"},
		{name: "valid", bridge: strings.Repeat("b", MaxManualSwitchBridgeBytes+1), errorCode: "invalid_manual_switch_bridge"},
	} {
		_, err := svc.CreateManualSwitch(test.name, test.bridge)
		if !errors.Is(err, ErrInvalidManualSwitch) || ManualSwitchErrorCode(err) != test.errorCode {
			t.Fatalf("name=%q bridge=%q error=%v code=%q", test.name, test.bridge, err, ManualSwitchErrorCode(err))
		}
	}
}

func TestCreateManualSwitchValidatesTheHostBridge(t *testing.T) {
	t.Run("missing interface", func(t *testing.T) {
		svc, _ := setupManualSwitchService(t)
		stubManualSwitchInterface(t, func(name string) (*iface.Interface, error) {
			return nil, fmt.Errorf("interface %s not found", name)
		})

		_, err := svc.CreateManualSwitch("uplink", "bridge20")
		if !errors.Is(err, ErrInvalidManualSwitch) || ManualSwitchErrorCode(err) != "manual_switch_bridge_not_found" {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("non-bridge interface", func(t *testing.T) {
		svc, _ := setupManualSwitchService(t)
		stubManualSwitchInterface(t, func(name string) (*iface.Interface, error) {
			return &iface.Interface{Name: name}, nil
		})

		_, err := svc.CreateManualSwitch("uplink", "em0")
		if !errors.Is(err, ErrInvalidManualSwitch) || ManualSwitchErrorCode(err) != "manual_switch_interface_not_bridge" {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestManualSwitchRejectsCrossTypeNameAndBridgeConflicts(t *testing.T) {
	tests := []struct {
		name       string
		standard   networkModels.StandardSwitch
		createName string
		bridge     string
		code       string
	}{
		{
			name:       "standard name",
			standard:   networkModels.StandardSwitch{Name: "shared", BridgeName: "vm-standard-name"},
			createName: "shared",
			bridge:     "bridge30",
			code:       "manual_switch_name_conflict",
		},
		{
			name:       "standard managed bridge",
			standard:   networkModels.StandardSwitch{Name: "standard", BridgeName: "bridge31"},
			createName: "manual",
			bridge:     "bridge31",
			code:       "manual_switch_bridge_conflict",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, db := setupManualSwitchService(t)
			if err := db.Create(&test.standard).Error; err != nil {
				t.Fatalf("seed standard switch: %v", err)
			}

			_, err := svc.CreateManualSwitch(test.createName, test.bridge)
			if !errors.Is(err, ErrManualSwitchConflict) || ManualSwitchErrorCode(err) != test.code {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDeleteManualSwitchRejectsEveryKnownReference(t *testing.T) {
	tests := []struct {
		name      string
		insert    string
		errorCode string
	}{
		{name: "VM", insert: `INSERT INTO vm_networks (switch_id, switch_type) VALUES (?, 'manual')`, errorCode: "manual_switch_in_use_by_vm"},
		{name: "jail", insert: `INSERT INTO jail_networks (name, switch_id, switch_type) VALUES ('vnet0', ?, 'manual')`, errorCode: "manual_switch_in_use_by_jail"},
		{name: "container network", insert: `INSERT INTO container_networks (name, bridge, subnet, gateway, switch_id, switch_type) VALUES ('pods', 'pods0', '', '', ?, 'manual')`, errorCode: "manual_switch_in_use_by_container_network"},
		{name: "DHCP config", insert: `INSERT INTO dhcp_manual_switches (dhcp_config_id, manual_switch_id) VALUES (1, ?)`, errorCode: "manual_switch_in_use_by_dhcp_config"},
		{name: "DHCP range", insert: `INSERT INTO dhcp_ranges (manual_switch_id) VALUES (?)`, errorCode: "manual_switch_in_use_by_dhcp_range"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, db := setupManualSwitchService(t)
			switchModel := seedManualSwitch(t, db, "in-use", "bridge40")
			if err := db.Exec(test.insert, switchModel.ID).Error; err != nil {
				t.Fatalf("seed %s reference: %v", test.name, err)
			}

			err := svc.DeleteManualSwitch(switchModel.ID)
			if !errors.Is(err, ErrManualSwitchInUse) || ManualSwitchErrorCode(err) != test.errorCode {
				t.Fatalf("unexpected error: %v", err)
			}
			if err := db.First(&networkModels.ManualSwitch{}, switchModel.ID).Error; err != nil {
				t.Fatalf("referenced switch was deleted: %v", err)
			}
		})
	}
}

func TestManualSwitchDeleteAndUpdateReturnStableErrors(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	if err := svc.DeleteManualSwitch(999999); !errors.Is(err, ErrManualSwitchNotFound) || ManualSwitchErrorCode(err) != "manual_switch_not_found" {
		t.Fatalf("unexpected missing-delete error: %v", err)
	}

	switchModel := seedManualSwitch(t, db, "editable", "bridge50")
	if err := db.Exec(`INSERT INTO dhcp_manual_switches (dhcp_config_id, manual_switch_id) VALUES (1, ?)`, switchModel.ID).Error; err != nil {
		t.Fatalf("seed DHCP config reference: %v", err)
	}
	if _, err := svc.UpdateManualSwitch(switchModel.ID, "renamed", "bridge51"); !errors.Is(err, ErrManualSwitchInUse) || ManualSwitchErrorCode(err) != "manual_switch_in_use_by_dhcp_config" {
		t.Fatalf("unexpected referenced-update error: %v", err)
	}
}

func TestManualSwitchReportsLiveVLANStateWithoutPersistingIt(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	liveState := bridgevlan.BridgeState{VLANFiltering: true, DefaultPVID: 10}
	syncInspectBridgeVLAN = func(bridge string) (bridgevlan.BridgeState, error) {
		if bridge != "bridge60" {
			t.Fatalf("inspected bridge = %q, want bridge60", bridge)
		}
		return liveState, nil
	}

	created, err := svc.CreateManualSwitch("filtered", "bridge60")
	if err != nil {
		t.Fatalf("create filtered manual switch: %v", err)
	}
	if !created.VLANStateAvailable || !created.VLANFiltering ||
		created.DefaultAccessVLAN == nil || *created.DefaultAccessVLAN != 10 {
		t.Fatalf("created live VLAN state = %#v", created)
	}
	if db.Migrator().HasColumn("manual_switches", "vlan_filtering") ||
		db.Migrator().HasColumn("manual_switches", "default_access_vlan") {
		t.Fatal("manual switch VLAN status was added to the database schema")
	}

	var persisted networkModels.ManualSwitch
	if err := db.First(&persisted, created.ID).Error; err != nil {
		t.Fatalf("load manual switch: %v", err)
	}
	if persisted.VLANFiltering || persisted.DefaultAccessVLAN != nil {
		t.Fatalf("database load unexpectedly contained runtime VLAN state: %#v", persisted)
	}

	liveState = bridgevlan.BridgeState{}
	switches, err := svc.GetManualSwitches()
	if err != nil {
		t.Fatalf("list manual switches: %v", err)
	}
	if len(switches) != 1 || !switches[0].VLANStateAvailable ||
		switches[0].VLANFiltering || switches[0].DefaultAccessVLAN != nil {
		t.Fatalf("manual switch did not reflect changed live state: %#v", switches)
	}
}

func TestGetManualSwitchesIsolatesVLANInspectionFailures(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	seedManualSwitch(t, db, "healthy", "bridge-ok")
	seedManualSwitch(t, db, "broken", "bridge-broken")
	syncInspectBridgeVLAN = func(bridge string) (bridgevlan.BridgeState, error) {
		if bridge == "bridge-broken" {
			return bridgevlan.BridgeState{}, errors.New("ioctl failed")
		}
		return bridgevlan.BridgeState{VLANFiltering: true, DefaultPVID: 30}, nil
	}

	switches, err := svc.GetManualSwitches()
	if err != nil {
		t.Fatalf("one failed inspection broke the list: %v", err)
	}
	if len(switches) != 2 {
		t.Fatalf("switch count = %d, want 2", len(switches))
	}
	byName := map[string]networkModels.ManualSwitch{}
	for _, sw := range switches {
		byName[sw.Name] = sw
	}
	healthy := byName["healthy"]
	if !healthy.VLANStateAvailable || !healthy.VLANFiltering ||
		healthy.DefaultAccessVLAN == nil || *healthy.DefaultAccessVLAN != 30 ||
		healthy.VLANStateError != "" {
		t.Fatalf("healthy state = %#v", healthy)
	}
	broken := byName["broken"]
	if broken.VLANStateAvailable || broken.VLANFiltering || broken.DefaultAccessVLAN != nil ||
		broken.VLANStateError != "manual_switch_vlan_state_unavailable" {
		t.Fatalf("broken state = %#v", broken)
	}
}

func TestManualSwitchVLANInspectionFailureStillCreatesObservationOnlyImport(t *testing.T) {
	svc, db := setupManualSwitchService(t)
	syncInspectBridgeVLAN = func(string) (bridgevlan.BridgeState, error) {
		return bridgevlan.BridgeState{}, errors.New("ioctl failed")
	}

	created, err := svc.CreateManualSwitch("broken", "bridge61")
	if err != nil {
		t.Fatalf("create observation-only import: %v", err)
	}
	if created.VLANStateAvailable || created.VLANStateError != "manual_switch_vlan_state_unavailable" {
		t.Fatalf("unexpected unavailable state: %#v", created)
	}
	var count int64
	if err := db.Model(&networkModels.ManualSwitch{}).Count(&count).Error; err != nil {
		t.Fatalf("count manual switches: %v", err)
	}
	if count != 1 {
		t.Fatalf("manual switch import count = %d, want 1", count)
	}
}

func TestManualSwitchImportsUnsupportedLiveVLANStateAsUnavailable(t *testing.T) {
	for _, test := range []struct {
		name  string
		state bridgevlan.BridgeState
		code  string
	}{
		{
			name:  "Q-in-Q",
			state: bridgevlan.BridgeState{VLANFiltering: true, DefaultQinQ: true},
			code:  "filtered_switch_qinq_unsupported",
		},
		{
			name:  "reserved default PVID",
			state: bridgevlan.BridgeState{VLANFiltering: true, DefaultPVID: 4095},
			code:  "invalid_manual_switch_default_pvid",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db := setupManualSwitchService(t)
			syncInspectBridgeVLAN = func(string) (bridgevlan.BridgeState, error) {
				return test.state, nil
			}

			created, err := svc.CreateManualSwitch("unsupported", "bridge62")
			if err != nil {
				t.Fatalf("create observation-only import: %v", err)
			}
			if created.VLANStateAvailable || created.VLANStateError != test.code {
				t.Fatalf("unexpected unavailable state: %#v", created)
			}
			var count int64
			if err := db.Model(&networkModels.ManualSwitch{}).Count(&count).Error; err != nil {
				t.Fatalf("count manual switches: %v", err)
			}
			if count != 1 {
				t.Fatalf("manual switch import count = %d, want 1", count)
			}
		})
	}
}
