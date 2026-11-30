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
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
)

const testKernelRouteTable = `{"statistics": {"route-information": {"route-table": {"rt-family": [
{"address-family":"Internet", "rt-entry": [
 {"destination":"default","gateway":"10.10.30.1","interface-name":"bridge0"},
 {"destination":"10.254.100.0/24","gateway":"link#3","interface-name":"bridge0"},
 {"destination":"192.0.2.10","gateway":"10.10.30.9","interface-name":"bridge0"},
 {"destination":"10.10.30.0/24","gateway":"link#3","interface-name":"bridge0"},
 {"destination":"198.18.0.0/15","gateway":"10.10.30.9","interface-name":"bridge0"}
]},
{"address-family":"Internet6", "rt-entry": [
 {"destination":"default","gateway":"fe80::1%bridge0","interface-name":"bridge0"},
 {"destination":"default","gateway":"fe80::200:17ff:fe44:663a%bridge0","interface-name":"bridge0"},
 {"destination":"fe80::%lo0/64","gateway":"link#2","interface-name":"lo0"}
]}
]}}}}`

func TestStaticRouteStatusComparesWithTheKernelTable(t *testing.T) {
	original := staticRouteRunCommand
	t.Cleanup(func() { staticRouteRunCommand = original })
	var fibs []string
	staticRouteRunCommand = func(command string, args ...string) (string, error) {
		if command != "/usr/bin/netstat" || len(args) < 3 || args[1] != "-F" {
			t.Fatalf("unexpected command %s %v", command, args)
		}
		fibs = append(fibs, args[2])
		if args[2] == "1" {
			return "", errors.New("netstat failed")
		}
		return testKernelRouteTable, nil
	}

	routes := []networkModels.StaticRoute{
		{Name: "iface", Enabled: true, Family: "inet", DestinationType: "network", Destination: "10.254.100.0/24", NextHopMode: "interface", Interface: "bridge0"},
		{Name: "host", Enabled: true, Family: "inet", DestinationType: "host", Destination: "192.0.2.10", NextHopMode: "gateway", Gateway: "10.10.30.9"},
		{Name: "v6-default", Enabled: true, Family: "inet6", DestinationType: "network", Destination: "::/0", NextHopMode: "gateway", Gateway: "fe80::200:17ff:fe44:663a", GatewayZone: "bridge0"},
		{Name: "wrong-zone", Enabled: true, Family: "inet6", DestinationType: "network", Destination: "::/0", NextHopMode: "gateway", Gateway: "fe80::1", GatewayZone: "em0"},
		{Name: "other-default", Enabled: true, Family: "inet", DestinationType: "network", Destination: "0.0.0.0/0", NextHopMode: "gateway", Gateway: "10.10.30.254"},
		{Name: "other-iface", Enabled: true, Family: "inet", DestinationType: "network", Destination: "10.10.30.0/24", NextHopMode: "interface", Interface: "em0"},
		{Name: "link-local", Enabled: true, Family: "inet6", DestinationType: "network", Destination: "fe80::/64", NextHopMode: "interface", Interface: "lo0"},
		{Name: "via-gateway", Enabled: true, Family: "inet", DestinationType: "network", Destination: "198.18.0.0/15", NextHopMode: "interface", Interface: "bridge0"},
		{Name: "missing", Enabled: true, Family: "inet", DestinationType: "network", Destination: "198.51.100.0/24", NextHopMode: "interface", Interface: "bridge0"},
		{Name: "disabled", Enabled: false, Family: "inet", DestinationType: "network", Destination: "10.254.100.0/24", NextHopMode: "interface", Interface: "bridge0"},
		{Name: "unreadable", Enabled: true, FIB: 1, Family: "inet", DestinationType: "network", Destination: "10.254.100.0/24", NextHopMode: "interface", Interface: "bridge0"},
	}
	populateStaticRouteStatus(routes)

	want := map[string]string{
		"iface":         staticRouteStatusActive,
		"host":          staticRouteStatusActive,
		"v6-default":    staticRouteStatusActive,
		"wrong-zone":    staticRouteStatusDifferent,
		"other-default": staticRouteStatusDifferent,
		"other-iface":   staticRouteStatusDifferent,
		"link-local":    staticRouteStatusActive,
		"via-gateway":   staticRouteStatusDifferent,
		"missing":       staticRouteStatusMissing,
		"disabled":      "",
		"unreadable":    "",
	}
	for _, route := range routes {
		if route.Status != want[route.Name] {
			t.Errorf("%s status = %q, want %q", route.Name, route.Status, want[route.Name])
		}
	}
	if !slices.Equal(fibs, []string{"0", "1"}) {
		t.Fatalf("read FIB tables %v, want each used FIB once", fibs)
	}
}
