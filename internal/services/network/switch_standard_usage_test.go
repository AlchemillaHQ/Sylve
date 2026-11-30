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
	"slices"
	"strings"
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	"github.com/alchemillahq/sylve/pkg/network/iface"
)

func TestNewStandardSwitchRejectsATakenName(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &networkModels.ManualSwitch{}, &networkModels.NetworkPort{})
	existing := networkModels.StandardSwitch{Name: "taken", BridgeName: "vm-taken", MTU: 9000}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatal(err)
	}

	_, err := svc.NewStandardSwitch(CreateStandardSwitchRequest{
		Name:                 "taken",
		StandardSwitchConfig: StandardSwitchConfig{MTU: 1500, DisableIPv6: true},
	})
	if !errors.Is(err, ErrStandardSwitchConflict) || StandardSwitchErrorCode(err) != "standard_switch_name_conflict" {
		t.Fatalf("create with a taken name: %v", err)
	}
	stored, err := svc.GetStandardSwitch(existing.ID)
	if err != nil || stored.MTU != 9000 {
		t.Fatalf("create with a taken name changed the switch: mtu=%d err=%v", stored.MTU, err)
	}
}

func TestGetStandardSwitchesReportsWhatUsesThem(t *testing.T) {
	svc, db := newNetworkServiceForTest(t,
		&networkModels.NetworkPort{},
		&networkModels.StaticRoute{},
		&sambaModels.SambaSettings{},
	)
	hostVLAN := 10
	used := networkModels.StandardSwitch{Name: "used", BridgeName: "vm-used"}
	filtered := networkModels.StandardSwitch{Name: "filtered", BridgeName: "vm-filt", VLANFiltering: true, HostVLAN: &hostVLAN}
	idle := networkModels.StandardSwitch{Name: "idle", BridgeName: "vm-idle"}
	for _, sw := range []*networkModels.StandardSwitch{&used, &filtered, &idle} {
		if err := db.Create(sw).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, seed := range []struct {
		statement string
		args      []any
	}{
		{`CREATE TABLE dhcp_standard_switches (dhcp_config_id integer, standard_switch_id integer)`, nil},
		{`CREATE TABLE dhcp_ranges (id integer primary key, start_ip text NOT NULL, end_ip text NOT NULL, standard_switch_id integer)`, nil},
		{`INSERT INTO vms (id, rid, name) VALUES (1, 100, 'web')`, nil},
		{`INSERT INTO vm_networks (vm_id, switch_id, switch_type) VALUES (1, ?, 'standard'), (1, ?, 'standard'), (1, ?, 'manual')`, []any{used.ID, used.ID, idle.ID}},
		{`INSERT INTO jails (id, ct_id, name) VALUES (2, 7, 'db')`, nil},
		{`INSERT INTO jail_networks (jid, name, switch_id, switch_type) VALUES (2, 'vnet0', ?, 'standard')`, []any{used.ID}},
		{`INSERT INTO container_networks (name, bridge, subnet, gateway, switch_id, switch_type) VALUES ('pods', 'pods0', '', '', ?, 'standard')`, []any{used.ID}},
		{`INSERT INTO dhcp_standard_switches (dhcp_config_id, standard_switch_id) VALUES (1, ?)`, []any{used.ID}},
		{`INSERT INTO dhcp_ranges (id, start_ip, end_ip, standard_switch_id) VALUES (5, '10.0.0.10', '10.0.0.99', ?)`, []any{used.ID}},
	} {
		if err := db.Exec(seed.statement, seed.args...).Error; err != nil {
			t.Fatalf("seed usage: %v", err)
		}
	}
	bridgeRoute := networkModels.StaticRoute{Name: "to-lab", DestinationType: "network", Destination: "10.9.0.0/24", Family: "inet", NextHopMode: "interface", Interface: "vm-used"}
	hostVLANRoute := networkModels.StaticRoute{Name: "via-host-vlan", DestinationType: "host", Destination: "fe80::1", Family: "inet6", NextHopMode: "gateway", GatewayZone: "vm-filt.10"}
	for _, route := range []*networkModels.StaticRoute{&bridgeRoute, &hostVLANRoute} {
		if err := db.Create(route).Error; err != nil {
			t.Fatal(err)
		}
	}
	samba := sambaModels.SambaSettings{Interfaces: "lo0,vm-used"}
	if err := db.Create(&samba).Error; err != nil {
		t.Fatal(err)
	}

	switches, err := svc.GetStandardSwitches()
	if err != nil {
		t.Fatalf("list standard switches: %v", err)
	}
	usage := map[string][]networkModels.SwitchUsage{}
	for _, sw := range switches {
		usage[sw.Name] = sw.UsedBy
	}
	want := map[string][]networkModels.SwitchUsage{
		"used": {
			{Type: "vm", ID: 100, Name: "web"},
			{Type: "jail", ID: 7, Name: "db"},
			{Type: "container_network", ID: 1, Name: "pods"},
			{Type: "dhcp_config", ID: 1},
			{Type: "dhcp_range", ID: 5, Name: "10.0.0.10-10.0.0.99"},
			{Type: "static_route", ID: bridgeRoute.ID, Name: "to-lab"},
			{Type: "samba", ID: uint(samba.ID)},
		},
		"filtered": {{Type: "static_route", ID: hostVLANRoute.ID, Name: "via-host-vlan"}},
		"idle":     nil,
	}
	for name, expected := range want {
		if !slices.Equal(usage[name], expected) {
			t.Fatalf("%s usage = %+v, want %+v", name, usage[name], expected)
		}
	}

	if err := svc.DeleteStandardSwitch(filtered.ID); !errors.Is(err, ErrStandardSwitchInUse) ||
		StandardSwitchErrorCode(err) != "standard_switch_in_use_by_static_route" {
		t.Fatalf("delete of a switch whose host VLAN is routed: %v", err)
	}
}

func TestDeleteStandardSwitchRemovesItsGeneratedMACObject(t *testing.T) {
	for _, test := range []struct {
		name    string
		prepare func(t *testing.T, svc *Service, object networkModels.Object)
		kept    bool
	}{
		{name: "unused generated object", prepare: func(*testing.T, *Service, networkModels.Object) {}},
		{
			name: "object another switch uses",
			prepare: func(t *testing.T, svc *Service, object networkModels.Object) {
				other := networkModels.StandardSwitch{Name: "other", BridgeName: "vm-other", BridgeMACMode: networkModels.StandardSwitchMACModeObject, BridgeMACObjectID: &object.ID}
				if err := svc.DB.Create(&other).Error; err != nil {
					t.Fatal(err)
				}
			},
			kept: true,
		},
		{
			name: "renamed object",
			prepare: func(t *testing.T, svc *Service, object networkModels.Object) {
				if err := svc.DB.Model(&object).Update("name", "my-bridge-mac").Error; err != nil {
					t.Fatal(err)
				}
			},
			kept: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, db := newNetworkServiceForTest(t,
				&networkModels.ManualSwitch{},
				&networkModels.NetworkPort{},
				&networkModels.Object{},
				&networkModels.ObjectEntry{},
				&networkModels.ObjectResolution{},
			)
			stubSyncFunctions(t, syncStubSet{
				ifaceGet: func(name string) (*iface.Interface, error) {
					return nil, errors.New("interface " + name + " not found")
				},
				createBridge: func(networkModels.StandardSwitch) error { return nil },
				deleteBridge: func(networkModels.StandardSwitch) error { return nil },
			})

			id, err := svc.NewStandardSwitch(CreateStandardSwitchRequest{
				Name:                 "portless",
				StandardSwitchConfig: StandardSwitchConfig{MTU: 1500, DisableIPv6: true},
			})
			if err != nil {
				t.Fatalf("create portless switch: %v", err)
			}
			stored, err := svc.GetStandardSwitch(id)
			if err != nil || stored.BridgeMACObject == nil ||
				!strings.HasPrefix(stored.BridgeMACObject.Name, standardSwitchGeneratedMACPrefix(stored.BridgeName)) {
				t.Fatalf("portless switch has no generated MAC object: %+v err=%v", stored.BridgeMACObject, err)
			}
			object := *stored.BridgeMACObject
			test.prepare(t, svc, object)

			if err := svc.DeleteStandardSwitch(id); err != nil {
				t.Fatalf("delete switch: %v", err)
			}
			var objects, entries int64
			db.Model(&networkModels.Object{}).Where("id = ?", object.ID).Count(&objects)
			db.Model(&networkModels.ObjectEntry{}).Where("object_id = ?", object.ID).Count(&entries)
			if kept := objects == 1 && entries == 1; kept != test.kept {
				t.Fatalf("object kept = %v (objects=%d entries=%d), want %v", kept, objects, entries, test.kept)
			}
		})
	}
}
