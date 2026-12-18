// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/config"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	"gorm.io/gorm"
)

var hostAddresses = net.InterfaceAddrs

func parseAddr(value string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap().WithZone(""), true
}

func parsePrefix(value string) (netip.Prefix, bool) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "/") {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return netip.Prefix{}, false
		}
		return prefix.Masked(), true
	}
	addr, ok := parseAddr(value)
	if !ok {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(addr, addr.BitLen()), true
}

func banPrefix(addr netip.Addr, ipv6Prefix int) netip.Prefix {
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return netip.PrefixFrom(addr, 32)
	}
	prefix, err := addr.Prefix(ipv6Prefix)
	if err != nil {
		return netip.PrefixFrom(addr, 128)
	}
	return prefix
}

func formatPrefix(prefix netip.Prefix) string {
	if prefix.IsSingleIP() {
		return prefix.Addr().String()
	}
	return prefix.String()
}

const (
	exemptLoopback     = "loopback"
	exemptThisNode     = "this_node"
	exemptClusterPeer  = "cluster_peer"
	exemptNeverBan     = "never_banned"
	exemptTrustedProxy = "trusted_proxy"
)

type exemption struct {
	prefix netip.Prefix
	source string
}

type exemptSet []exemption

func (e exemptSet) covering(protection string, prefix netip.Prefix) (exemption, bool) {
	for _, exempt := range e {
		if exempt.source == exemptTrustedProxy && protection != guardModels.ProtectionSylve {
			continue
		}
		if exempt.prefix.Overlaps(prefix) {
			return exempt, true
		}
	}
	return exemption{}, false
}

func (e exemptSet) trustedProxy(prefix netip.Prefix) bool {
	for _, exempt := range e {
		if exempt.source == exemptTrustedProxy && exempt.prefix.Overlaps(prefix) {
			return true
		}
	}
	return false
}

var alwaysExempt = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("0.0.0.0/32"),
	netip.MustParsePrefix("::/128"),
}

func buildExempt(db *gorm.DB, neverBan []string) exemptSet {
	var exempt exemptSet
	add := func(value, source string) {
		if prefix, ok := parsePrefix(value); ok {
			exempt = append(exempt, exemption{prefix: prefix, source: source})
		}
	}

	for _, prefix := range alwaysExempt {
		exempt = append(exempt, exemption{prefix: prefix, source: exemptLoopback})
	}
	if addrs, err := hostAddresses(); err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok {
				add(ipNet.IP.String(), exemptThisNode)
			}
		}
	}
	if db != nil {
		for _, peer := range clusterPeerAddresses(db) {
			add(peer, exemptClusterPeer)
		}
	}
	for _, value := range neverBan {
		add(value, exemptNeverBan)
	}
	for _, proxy := range config.TrustedProxies() {
		add(proxy, exemptTrustedProxy)
	}
	return exempt
}

func broadTrustedProxies() []string {
	var broad []string
	for _, proxy := range config.TrustedProxies() {
		prefix, ok := parsePrefix(proxy)
		if !ok || prefix.Addr().IsLoopback() {
			continue
		}
		if (prefix.Addr().Is4() && prefix.Bits() < 16) || (prefix.Addr().Is6() && prefix.Bits() < 32) {
			broad = append(broad, proxy)
		}
	}
	return broad
}

func clusterPeerAddresses(db *gorm.DB) []string {
	var peers []string
	if db.Migrator().HasTable(&clusterModels.ClusterNode{}) {
		var apis []string
		if err := db.Model(&clusterModels.ClusterNode{}).Pluck("api", &apis).Error; err == nil {
			for _, api := range apis {
				if host, _, err := net.SplitHostPort(api); err == nil {
					peers = append(peers, host)
				} else {
					peers = append(peers, api)
				}
			}
		}
	}
	if db.Migrator().HasTable(&clusterModels.Cluster{}) {
		var raftIPs []string
		if err := db.Model(&clusterModels.Cluster{}).Pluck("raft_ip", &raftIPs).Error; err == nil {
			peers = append(peers, raftIPs...)
		}
	}
	return peers
}

type activeBan struct {
	prefix  netip.Prefix
	expires time.Time
}

func (b activeBan) activeAt(now time.Time) bool {
	return b.expires.IsZero() || now.Before(b.expires)
}

type banIndex struct {
	ipv6Prefix int
	exact      map[string]map[netip.Prefix]activeBan
	other      map[string][]activeBan
	count      map[string]int
	next       time.Time
}

func newBanIndex(ipv6Prefix int) *banIndex {
	return &banIndex{
		ipv6Prefix: ipv6Prefix,
		exact:      map[string]map[netip.Prefix]activeBan{},
		other:      map[string][]activeBan{},
		count:      map[string]int{},
	}
}

func (i *banIndex) add(protection string, ban activeBan) {
	if ban.prefix == banPrefix(ban.prefix.Addr(), i.ipv6Prefix) {
		if i.exact[protection] == nil {
			i.exact[protection] = map[netip.Prefix]activeBan{}
		}
		i.exact[protection][ban.prefix] = ban
	} else {
		i.other[protection] = append(i.other[protection], ban)
	}
	i.count[protection]++
	if !ban.expires.IsZero() && (i.next.IsZero() || ban.expires.Before(i.next)) {
		i.next = ban.expires
	}
}

func (i *banIndex) lookup(protection string, addr netip.Addr, now time.Time) (activeBan, bool) {
	if i == nil {
		return activeBan{}, false
	}
	if ban, ok := i.exact[protection][banPrefix(addr, i.ipv6Prefix)]; ok && ban.activeAt(now) {
		return ban, true
	}
	for _, ban := range i.other[protection] {
		if ban.prefix.Contains(addr) && ban.activeAt(now) {
			return ban, true
		}
	}
	return activeBan{}, false
}
