/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { SLIRP_SWITCH_NAME, type SwitchUsage } from '$lib/types/network/switch';

export type Chip = { key: string; label: string; kind: string; icon: string };

const USAGE: Record<
	SwitchUsage['type'],
	{ one: string; many: string; icon: string; label?: string; phrase?: string }
> = {
	vm: { one: 'VM', many: 'VMs', icon: 'icon-[mdi--desktop-classic]' },
	jail: { one: 'jail', many: 'jails', icon: 'icon-[mdi--cube-outline]' },
	container_network: {
		one: 'container network',
		many: 'container networks',
		icon: 'icon-[mdi--docker]'
	},
	dhcp_config: {
		one: 'DHCP server',
		many: 'DHCP servers',
		icon: 'icon-[mdi--server-network]',
		label: 'DHCP Server',
		phrase: 'the DHCP server'
	},
	dhcp_range: { one: 'DHCP range', many: 'DHCP ranges', icon: 'icon-[memory--range]' },
	static_route: { one: 'static route', many: 'static routes', icon: 'icon-[mdi--routes]' },
	firewall: { one: 'firewall rule', many: 'firewall rules', icon: 'icon-[mdi--firewall]' },
	dynamic_dns: { one: 'Dynamic DNS entry', many: 'Dynamic DNS entries', icon: 'icon-[mdi--dns]' },
	mdns: { one: 'mDNS entry', many: 'mDNS entries', icon: 'icon-[mdi--broadcast]', label: 'mDNS' },
	samba: {
		one: 'Samba setting',
		many: 'Samba settings',
		icon: 'icon-[material-symbols--smb-share]',
		label: 'Samba',
		phrase: 'Samba'
	},
	wireguard: {
		one: 'WireGuard server',
		many: 'WireGuard servers',
		icon: 'icon-[simple-icons--wireguard]',
		label: 'WireGuard Server',
		phrase: 'the WireGuard server'
	}
};

function usageKind(usage: SwitchUsage): string {
	const noun = USAGE[usage.type].one;
	return noun.charAt(0).toUpperCase() + noun.slice(1);
}

export function usageName(usage: SwitchUsage): string {
	const name = usage.name.trim();
	if (name) return name;
	return USAGE[usage.type].label ?? (usage.id ? `${usageKind(usage)} ${usage.id}` : 'Hidden');
}

export function usageChips(usages: SwitchUsage[]): Chip[] {
	return usages.map((usage, index) => ({
		key: `${usage.type}-${usage.id}-${index}`,
		icon: USAGE[usage.type].icon,
		kind: usageKind(usage),
		label: usageName(usage)
	}));
}

function joinList(parts: string[]): string {
	if (parts.length < 2) return parts.join('');
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

export function inUseReason(usedBy: SwitchUsage[]): string {
	if (!usedBy.length) return '';
	const counts = new Map<SwitchUsage['type'], number>();
	for (const usage of usedBy) counts.set(usage.type, (counts.get(usage.type) ?? 0) + 1);
	return `It’s used by ${joinList(
		[...counts].map(([type, count]) => {
			const noun = USAGE[type];
			if (noun.phrase && count === 1) return noun.phrase;
			return `${count} ${count === 1 ? noun.one : noun.many}`;
		})
	)}`;
}

export function nameProblem(name: string, taken: string[]): string {
	const trimmed = name.trim();
	if (!trimmed) return 'Required';
	if (trimmed.length > 128) return 'Use at most 128 characters';
	if (!/^[A-Za-z0-9_-]+$/.test(trimmed)) return 'Use letters, numbers, - and _ only';
	if (trimmed.toUpperCase() === SLIRP_SWITCH_NAME) return `${SLIRP_SWITCH_NAME} is reserved`;
	if (taken.includes(trimmed)) return 'Another switch uses this name';
	return '';
}
