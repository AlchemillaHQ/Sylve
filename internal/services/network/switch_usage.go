// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"fmt"
	"strings"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	dynamicDNSModels "github.com/alchemillahq/sylve/internal/db/models/dynamicdns"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	mdnsModels "github.com/alchemillahq/sylve/internal/db/models/mdns"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"gorm.io/gorm"
)

func (s *Service) switchUsage(kind string, ids []uint) (map[uint][]networkModels.SwitchUsage, error) {
	usage := make(map[uint][]networkModels.SwitchUsage, len(ids))
	if len(ids) == 0 {
		return usage, nil
	}

	type usageSource struct {
		kind  string
		query *gorm.DB
	}
	dhcpColumn := kind + "_switch_id"
	sources := []usageSource{
		{"vm", s.DB.Model(&vmModels.Network{}).
			Select("DISTINCT vm_networks.switch_id, COALESCE(vms.rid, 0) AS id, COALESCE(vms.name, '') AS name").
			Joins("LEFT JOIN vms ON vms.id = vm_networks.vm_id").
			Where("vm_networks.switch_type = ? AND vm_networks.switch_id IN ?", kind, ids)},
		{"jail", s.DB.Model(&jailModels.Network{}).
			Select("DISTINCT jail_networks.switch_id, COALESCE(jails.ct_id, 0) AS id, COALESCE(jails.name, '') AS name").
			Joins("LEFT JOIN jails ON jails.id = jail_networks.jid").
			Where("jail_networks.switch_type = ? AND jail_networks.switch_id IN ?", kind, ids)},
		{"container_network", s.DB.Model(&containerModels.Network{}).
			Select("switch_id, id, name").
			Where("switch_type = ? AND switch_id IN ?", kind, ids)},
	}
	if table := "dhcp_" + kind + "_switches"; s.DB.Migrator().HasTable(table) {
		sources = append(sources, usageSource{"dhcp_config", s.DB.Table(table).
			Select(dhcpColumn+" AS switch_id, dhcp_config_id AS id, '' AS name").
			Where(dhcpColumn+" IN ?", ids)})
	}
	if s.DB.Migrator().HasTable(&networkModels.DHCPRange{}) {
		sources = append(sources, usageSource{"dhcp_range", s.DB.Model(&networkModels.DHCPRange{}).
			Select(dhcpColumn+" AS switch_id, id, start_ip || '-' || end_ip AS name").
			Where(dhcpColumn+" IN ?", ids)})
	}

	for _, source := range sources {
		var references []struct {
			SwitchID uint
			ID       uint
			Name     string
		}
		if err := source.query.Scan(&references).Error; err != nil {
			return nil, fmt.Errorf("check %s switch %s usage: %w", kind, source.kind, err)
		}
		for _, reference := range references {
			usage[reference.SwitchID] = append(usage[reference.SwitchID], networkModels.SwitchUsage{
				Type: source.kind,
				ID:   reference.ID,
				Name: reference.Name,
			})
		}
	}
	return usage, nil
}

func (s *Service) standardSwitchUsage(switches []networkModels.StandardSwitch) (map[uint][]networkModels.SwitchUsage, error) {
	ids := make([]uint, 0, len(switches))
	var names []string
	for _, sw := range switches {
		ids = append(ids, sw.ID)
		names = append(names, standardSwitchUsageInterfaces(sw)...)
	}
	usage, err := s.switchUsage("standard", ids)
	if err != nil {
		return nil, err
	}
	external, err := s.interfaceUsage(names...)
	if err != nil {
		return nil, fmt.Errorf("check standard switch %w", err)
	}
	for _, sw := range switches {
		for _, name := range standardSwitchUsageInterfaces(sw) {
			usage[sw.ID] = append(usage[sw.ID], external[name]...)
		}
	}
	return usage, nil
}

func standardSwitchUsageInterfaces(sw networkModels.StandardSwitch) []string {
	names := []string{sw.BridgeName}
	if host := standardSwitchHostInterfaceName(sw); host != "" && host != sw.BridgeName {
		names = append(names, host)
	}
	return names
}

func (s *Service) interfaceExternalUsage(name string) (string, error) {
	usage, err := s.interfaceUsage(name)
	if err != nil || len(usage[name]) == 0 {
		return "", err
	}
	return usage[name][0].Type, nil
}

func (s *Service) interfaceUsage(names ...string) (map[string][]networkModels.SwitchUsage, error) {
	usage := make(map[string][]networkModels.SwitchUsage, len(names))
	add := func(kind string, id uint, name string, matches func(string) bool) {
		for _, iface := range names {
			if matches(iface) {
				usage[iface] = append(usage[iface], networkModels.SwitchUsage{Type: kind, ID: id, Name: name})
			}
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.StaticRoute{}) {
		var routes []networkModels.StaticRoute
		if err := s.DB.Select("id", "name", "interface", "gateway_zone").Find(&routes).Error; err != nil {
			return nil, fmt.Errorf("static route usage: %w", err)
		}
		for _, route := range routes {
			add("static_route", route.ID, route.Name, func(name string) bool {
				return strings.TrimSpace(route.Interface) == name || strings.TrimSpace(route.GatewayZone) == name
			})
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.FirewallTrafficRule{}) {
		var rules []networkModels.FirewallTrafficRule
		if err := s.DB.Select("id", "name", "ingress_interfaces", "egress_interfaces", "source_raw", "dest_raw").Find(&rules).Error; err != nil {
			return nil, fmt.Errorf("firewall traffic usage: %w", err)
		}
		for _, rule := range rules {
			add("firewall", rule.ID, rule.Name, func(name string) bool {
				return interfaceListContains(rule.IngressInterfaces, name) || interfaceListContains(rule.EgressInterfaces, name) ||
					firewallDynamicAddressesReference(name, rule.SourceRaw, rule.DestRaw)
			})
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.FirewallNATRule{}) {
		var rules []networkModels.FirewallNATRule
		if err := s.DB.Select("id", "name", "ingress_interfaces", "egress_interfaces", "source_raw", "dest_raw", "translate_to_raw", "dnat_target_raw").Find(&rules).Error; err != nil {
			return nil, fmt.Errorf("firewall NAT usage: %w", err)
		}
		for _, rule := range rules {
			add("firewall", rule.ID, rule.Name, func(name string) bool {
				return interfaceListContains(rule.IngressInterfaces, name) || interfaceListContains(rule.EgressInterfaces, name) ||
					firewallDynamicAddressesReference(name, rule.SourceRaw, rule.DestRaw, rule.TranslateToRaw, rule.DNATTargetRaw)
			})
		}
	}

	if s.DB.Migrator().HasTable(&dynamicDNSModels.Entry{}) {
		var entries []dynamicDNSModels.Entry
		if err := s.DB.Select("id", "hostname", "source_type", "source_settings").Find(&entries).Error; err != nil {
			return nil, fmt.Errorf("dynamic DNS usage: %w", err)
		}
		for _, entry := range entries {
			add("dynamic_dns", entry.ID, entry.Hostname, func(name string) bool {
				return entry.SourceType == dynamicDNSModels.SourceTypeInterface && strings.TrimSpace(entry.SourceSettings["interface"]) == name
			})
		}
	}

	if s.DB.Migrator().HasTable(&mdnsModels.MdnsSettings{}) {
		var settings []mdnsModels.MdnsSettings
		if err := s.DB.Select("id", "interfaces").Find(&settings).Error; err != nil {
			return nil, fmt.Errorf("mDNS settings usage: %w", err)
		}
		for _, setting := range settings {
			add("mdns", setting.ID, "", func(name string) bool {
				return commaSeparatedInterfacesContain(setting.Interfaces, name)
			})
		}
	}
	if s.DB.Migrator().HasTable(&mdnsModels.MdnsRecord{}) {
		var records []mdnsModels.MdnsRecord
		if err := s.DB.Select("id", "name", "interfaces").Find(&records).Error; err != nil {
			return nil, fmt.Errorf("mDNS record usage: %w", err)
		}
		for _, record := range records {
			add("mdns", record.ID, record.Name, func(name string) bool {
				return commaSeparatedInterfacesContain(record.Interfaces, name)
			})
		}
	}

	if s.DB.Migrator().HasTable(&sambaModels.SambaSettings{}) {
		var settings []sambaModels.SambaSettings
		if err := s.DB.Select("id", "interfaces").Find(&settings).Error; err != nil {
			return nil, fmt.Errorf("Samba usage: %w", err)
		}
		for _, setting := range settings {
			add("samba", uint(setting.ID), "", func(name string) bool {
				return commaSeparatedInterfacesContain(setting.Interfaces, name)
			})
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.WireGuardServer{}) {
		var servers []networkModels.WireGuardServer
		if err := s.DB.Select("id", "masquerade_ipv4_interface", "masquerade_ipv6_interface").Find(&servers).Error; err != nil {
			return nil, fmt.Errorf("WireGuard usage: %w", err)
		}
		for _, server := range servers {
			add("wireguard", server.ID, "", func(name string) bool {
				return strings.TrimSpace(server.MasqueradeIPv4Interface) == name ||
					strings.TrimSpace(server.MasqueradeIPv6Interface) == name
			})
		}
	}

	return usage, nil
}
