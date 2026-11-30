// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"encoding/json"
	"net/netip"
	"strconv"
	"strings"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/logger"
)

const (
	staticRouteStatusActive    = "active"
	staticRouteStatusDifferent = "different"
	staticRouteStatusMissing   = "missing"
)

type kernelRoute struct {
	prefix  netip.Prefix
	gateway string
	iface   string
}

func (s *Service) StaticRouteFIBCount() int {
	return getNetFIBCount()
}

func populateStaticRouteStatus(routes []networkModels.StaticRoute) {
	tables := map[uint][]kernelRoute{}
	for index := range routes {
		route := &routes[index]
		if !route.Enabled {
			continue
		}
		table, loaded := tables[route.FIB]
		if !loaded {
			var err error
			table, err = kernelRouteTable(route.FIB)
			if err != nil {
				logger.L.Debug().Err(err).Uint("fib", route.FIB).Msg("static_route_status_unavailable")
			}
			tables[route.FIB] = table
		}
		if table != nil {
			route.Status = staticRouteStatus(route, table)
		}
	}
}

func kernelRouteTable(fib uint) ([]kernelRoute, error) {
	output, err := staticRouteRunCommand("/usr/bin/netstat", "-rn", "-F", strconv.FormatUint(uint64(fib), 10), "--libxo", "json")
	if err != nil {
		return nil, err
	}
	return parseKernelRouteTable(output)
}

func parseKernelRouteTable(output string) ([]kernelRoute, error) {
	var document struct {
		Statistics struct {
			RouteInformation struct {
				RouteTable struct {
					Families []struct {
						Family  string `json:"address-family"`
						Entries []struct {
							Destination string `json:"destination"`
							Gateway     string `json:"gateway"`
							Interface   string `json:"interface-name"`
						} `json:"rt-entry"`
					} `json:"rt-family"`
				} `json:"route-table"`
			} `json:"route-information"`
		} `json:"statistics"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return nil, err
	}
	table := []kernelRoute{}
	for _, family := range document.Statistics.RouteInformation.RouteTable.Families {
		inet6 := family.Family == "Internet6"
		if !inet6 && family.Family != "Internet" {
			continue
		}
		for _, entry := range family.Entries {
			prefix, ok := kernelRoutePrefix(entry.Destination, inet6)
			if !ok {
				continue
			}
			table = append(table, kernelRoute{prefix: prefix, gateway: entry.Gateway, iface: entry.Interface})
		}
	}
	return table, nil
}

func kernelRoutePrefix(destination string, inet6 bool) (netip.Prefix, bool) {
	if destination == "default" {
		if inet6 {
			return netip.PrefixFrom(netip.IPv6Unspecified(), 0), true
		}
		return netip.PrefixFrom(netip.IPv4Unspecified(), 0), true
	}
	host, bits, hasBits := strings.Cut(destination, "/")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Prefix{}, false
	}
	length := addr.BitLen()
	if hasBits {
		if length, err = strconv.Atoi(bits); err != nil {
			return netip.Prefix{}, false
		}
	}
	prefix, err := addr.Prefix(length)
	return prefix, err == nil
}

func staticRoutePrefix(route *networkModels.StaticRoute) (netip.Prefix, bool) {
	if route.DestinationType == staticRouteDestinationHost {
		addr, err := netip.ParseAddr(route.Destination)
		if err != nil {
			return netip.Prefix{}, false
		}
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	prefix, err := netip.ParsePrefix(route.Destination)
	if err != nil {
		return netip.Prefix{}, false
	}
	return prefix.Masked(), true
}

func staticRouteStatus(route *networkModels.StaticRoute, table []kernelRoute) string {
	prefix, ok := staticRoutePrefix(route)
	if !ok {
		return ""
	}
	found := false
	for _, entry := range table {
		if entry.prefix != prefix {
			continue
		}
		found = true
		if kernelRouteMatches(route, entry) {
			return staticRouteStatusActive
		}
	}
	if found {
		return staticRouteStatusDifferent
	}
	return staticRouteStatusMissing
}

func kernelRouteMatches(route *networkModels.StaticRoute, entry kernelRoute) bool {
	if route.NextHopMode != staticRouteNextHopGateway {
		return entry.iface == route.Interface && strings.HasPrefix(entry.gateway, "link#")
	}
	host, zone, _ := strings.Cut(entry.gateway, "%")
	gateway, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	want, err := netip.ParseAddr(route.Gateway)
	if err != nil || gateway != want {
		return false
	}
	return route.GatewayZone == "" || zone == route.GatewayZone
}
