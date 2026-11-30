/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import type { Iface } from '$lib/types/network/iface';
import type { ManualSwitch, SwitchList, SwitchUsage } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { errorCode } from '../../../Shares/shared';
import { interfaceKind, interfaceOwner, type Owners } from '../../Interfaces/interfaces';

export type ManualData = {
	hostname: string;
	switches: SwitchList | APIResponse | null;
	interfaces: Iface[] | APIResponse;
	fresh: { switches: boolean; interfaces: boolean };
};

export type Member = { key: string; label: string; kind: string; icon: string };

export type Item = {
	sw: ManualSwitch;
	bridge: Iface | null;
	members: Member[];
};

export function bridgeMembers(
	bridge: Iface,
	interfaces: Map<string, Iface>,
	owners: Owners
): Member[] {
	return (bridge.bridgeMembers ?? []).map(({ name }) => {
		const iface = interfaces.get(name);
		if (!iface) return { key: name, label: name, kind: 'Interface', icon: 'icon-[lucide--cable]' };
		const kind = interfaceKind(iface);
		const owner = kind.group === 'guests' ? interfaceOwner(iface, kind, owners) : '';
		return { key: name, label: owner || name, kind: kind.label, icon: kind.icon };
	});
}

export function freeBridges(interfaces: Iface[], switches: SwitchList, keep = ''): string[] {
	const taken = new Set([
		...switches.standard.map((sw) => sw.bridgeName),
		...switches.manual.map((sw) => sw.bridge)
	]);
	taken.delete(keep);
	return interfaces
		.filter((iface) => iface.groups?.includes('bridge') && !taken.has(iface.name))
		.map((iface) => iface.name)
		.sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
}

const USAGE: Record<SwitchUsage['type'], { one: string; many: string; icon: string }> = {
	vm: { one: 'VM', many: 'VMs', icon: 'icon-[mdi--desktop-classic]' },
	jail: { one: 'jail', many: 'jails', icon: 'icon-[mdi--cube-outline]' },
	container_network: {
		one: 'container network',
		many: 'container networks',
		icon: 'icon-[mdi--docker]'
	},
	dhcp_config: { one: 'DHCP server', many: 'DHCP servers', icon: 'icon-[mdi--server-network]' },
	dhcp_range: { one: 'DHCP range', many: 'DHCP ranges', icon: 'icon-[memory--range]' }
};

function usageKind(usage: SwitchUsage): string {
	const noun = USAGE[usage.type].one;
	return noun.charAt(0).toUpperCase() + noun.slice(1);
}

export function usageName(usage: SwitchUsage): string {
	if (usage.type === 'dhcp_config') return 'DHCP Server';
	return usage.name.trim() || (usage.id ? `${usageKind(usage)} ${usage.id}` : 'Hidden');
}

export function usageChips(usages: SwitchUsage[]): Member[] {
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

export function inUseReason(sw: ManualSwitch): string {
	if (!sw.usedBy.length) return '';
	const counts = new Map<SwitchUsage['type'], number>();
	for (const usage of sw.usedBy) counts.set(usage.type, (counts.get(usage.type) ?? 0) + 1);
	return `It’s used by ${joinList(
		[...counts].map(([type, count]) =>
			count === 1 && type === 'dhcp_config'
				? 'the DHCP server'
				: `${count} ${count === 1 ? USAGE[type].one : USAGE[type].many}`
		)
	)}`;
}

export type VLANState = { label: string; detail: string; tone: 'good' | 'muted' | 'warning' };

const VLAN_ERRORS: Record<string, string> = {
	filtered_switch_qinq_unsupported: 'The bridge uses QinQ, which Sylve doesn’t support',
	invalid_manual_switch_default_pvid: 'The bridge’s default VLAN is out of range'
};

export function vlanState(item: Item): VLANState {
	const { sw } = item;
	if (!sw.vlanStateAvailable) {
		return {
			label: 'Unknown',
			detail:
				VLAN_ERRORS[sw.vlanStateError] ??
				(item.bridge
					? 'Sylve couldn’t read the bridge’s VLAN settings'
					: 'The bridge isn’t on this node'),
			tone: 'warning'
		};
	}
	if (!sw.vlanFiltering) return { label: 'Not Filtered', detail: '', tone: 'muted' };
	return {
		label: 'Filtered',
		detail: sw.defaultAccessVlan ? `Default VLAN ${sw.defaultAccessVlan}` : 'No default VLAN',
		tone: 'good'
	};
}

const RESERVED_NAME = 'SLIRP';

export function nameProblem(name: string, taken: string[]): string {
	const trimmed = name.trim();
	if (!trimmed) return 'Required';
	if (trimmed.length > 128) return 'Use at most 128 characters';
	if (!/^[A-Za-z0-9_-]+$/.test(trimmed)) return 'Use letters, numbers, - and _ only';
	if (trimmed.toUpperCase() === RESERVED_NAME) return `${RESERVED_NAME} is reserved`;
	if (taken.includes(trimmed)) return 'Another switch uses this name';
	return '';
}

export type Field = 'name' | 'bridge';

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_manual_switch_name: { field: 'name', message: 'Use letters, numbers, - and _ only' },
	reserved_manual_switch_name: { field: 'name', message: `${RESERVED_NAME} is reserved` },
	manual_switch_name_conflict: { field: 'name', message: 'Another switch uses this name' },
	invalid_manual_switch_bridge: { field: 'bridge', message: 'Choose a bridge' },
	manual_switch_bridge_conflict: { field: 'bridge', message: 'Another switch uses it' },
	manual_switch_bridge_not_found: { field: 'bridge', message: 'It isn’t on this node anymore' },
	manual_switch_interface_not_bridge: { field: 'bridge', message: 'It isn’t a bridge' }
};

export function fieldError(response: APIResponse): { field: Field; message: string } | null {
	return FIELD_ERRORS[errorCode(response)] ?? null;
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (code.startsWith('manual_switch_in_use_by_')) {
		return 'Something started using it, so it can’t change. Refresh to see what.';
	}
	return getAPIErrorText(response, fallback);
}
