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
	"net"
	"net/netip"
	"strings"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"gorm.io/gorm"
)

const MinDHCPRangeExpirySeconds = 120

type dhcpAddressProblem int

const (
	dhcpAddressFits dhcpAddressProblem = iota
	dhcpAddressNoSubnet
	dhcpAddressOutsideSubnet
	dhcpAddressIsSwitchAddress
)

func liveInterfaceAddrs(name string) ([]netip.Prefix, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		if strings.Contains(err.Error(), "no such network interface") {
			return nil, nil
		}
		return nil, err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, err
	}
	prefixes := make([]netip.Prefix, 0, len(addrs))
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(ipNet.IP)
		if !ok {
			continue
		}
		bits, _ := ipNet.Mask.Size()
		prefixes = append(prefixes, netip.PrefixFrom(ip.Unmap().WithZone(""), bits))
	}
	return prefixes, nil
}

func (s *Service) dhcpSwitchSubnets(iface string, ipv6 bool) ([]netip.Prefix, error) {
	lookup := s.dhcpRuntime.interfaceAddrs
	if lookup == nil {
		lookup = liveInterfaceAddrs
	}
	prefixes, err := lookup(iface)
	if err != nil {
		return nil, fmt.Errorf("read_dhcp_switch_addresses: %w", err)
	}
	subnets := make([]netip.Prefix, 0, len(prefixes))
	for _, prefix := range prefixes {
		addr := prefix.Addr()
		if addr.Is6() != ipv6 || addr.IsLinkLocalUnicast() || !prefix.IsValid() {
			continue
		}
		subnets = append(subnets, prefix)
	}
	return subnets, nil
}

func dhcpUsableAddress(prefix netip.Prefix, addr netip.Addr) bool {
	network := prefix.Masked()
	if !network.Contains(addr) {
		return false
	}
	hostBits := addr.BitLen() - prefix.Bits()
	if hostBits < 2 {
		return true
	}
	if addr == network.Addr() {
		return false
	}
	return !addr.Is4() || addr != dhcpLastAddress(network)
}

func dhcpLastAddress(network netip.Prefix) netip.Addr {
	bytes := network.Addr().AsSlice()
	for bit := network.Bits(); bit < len(bytes)*8; bit++ {
		bytes[bit/8] |= 0x80 >> (bit % 8)
	}
	last, _ := netip.AddrFromSlice(bytes)
	return last
}

func dhcpCheckAddresses(subnets []netip.Prefix, start netip.Addr, end netip.Addr) dhcpAddressProblem {
	if len(subnets) == 0 {
		return dhcpAddressNoSubnet
	}
	for _, subnet := range subnets {
		if start.Compare(subnet.Addr()) <= 0 && subnet.Addr().Compare(end) <= 0 {
			return dhcpAddressIsSwitchAddress
		}
	}
	for _, subnet := range subnets {
		if dhcpUsableAddress(subnet, start) && dhcpUsableAddress(subnet, end) {
			return dhcpAddressFits
		}
	}
	return dhcpAddressOutsideSubnet
}

func dhcpFamilyName(ipv6 bool) string {
	if ipv6 {
		return "ipv6"
	}
	return "ipv4"
}

func (s *Service) checkDHCPRangeAddresses(iface string, req *normalizedDHCPRangeRequest) error {
	ipv6 := req.rangeType == "ipv6"
	subnets, err := s.dhcpSwitchSubnets(iface, ipv6)
	if err != nil {
		return err
	}
	if len(subnets) == 0 {
		return conflictingDHCPRange("dhcp_switch_has_no_"+dhcpFamilyName(ipv6)+"_address", nil)
	}
	if req.startIP == "" {
		return nil
	}
	switch dhcpCheckAddresses(subnets, netip.MustParseAddr(req.startIP), netip.MustParseAddr(req.endIP)) {
	case dhcpAddressIsSwitchAddress:
		return conflictingDHCPRange("dhcp_range_includes_switch_address", nil)
	case dhcpAddressOutsideSubnet:
		return conflictingDHCPRange("dhcp_range_outside_switch_subnet", nil)
	}
	return nil
}

func dhcpRangeInterface(dhcpRange *networkModels.DHCPRange) string {
	if dhcpRange.StandardSwitch != nil {
		return standardSwitchHostInterfaceName(*dhcpRange.StandardSwitch)
	}
	if dhcpRange.ManualSwitch != nil {
		return dhcpRange.ManualSwitch.Bridge
	}
	return ""
}

func (s *Service) checkDHCPLeaseAddress(tx *gorm.DB, rangeID uint, ipValue string) error {
	var dhcpRange networkModels.DHCPRange
	if err := tx.Preload("StandardSwitch").Preload("ManualSwitch").First(&dhcpRange, "id = ?", rangeID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return dhcpLeaseNotFound("dhcp_range_not_found", err)
		}
		return fmt.Errorf("load_dhcp_lease_range: %w", err)
	}
	address := netip.MustParseAddr(ipValue)
	subnets := []netip.Prefix{}
	if iface := dhcpRangeInterface(&dhcpRange); iface != "" {
		var err error
		if subnets, err = s.dhcpSwitchSubnets(iface, address.Is6()); err != nil {
			return err
		}
	}
	switch dhcpCheckAddresses(subnets, address, address) {
	case dhcpAddressNoSubnet:
		return conflictingDHCPLease("dhcp_switch_has_no_"+dhcpFamilyName(address.Is6())+"_address", nil)
	case dhcpAddressIsSwitchAddress:
		return conflictingDHCPLease("dhcp_lease_ip_is_switch_address", nil)
	case dhcpAddressOutsideSubnet:
		return conflictingDHCPLease("dhcp_lease_ip_outside_switch_subnet", nil)
	}
	return nil
}
