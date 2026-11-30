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
import { SLIRP_SWITCH_NAME, type ManualSwitch, type SwitchList } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { errorCode } from '../../../Shares/shared';
import { interfaceKind, interfaceOwner, type Owners } from '../../Interfaces/interfaces';
import type { Chip } from '../switches';

export type ManualData = {
	hostname: string;
	switches: SwitchList | APIResponse | null;
	interfaces: Iface[] | APIResponse;
	fresh: { switches: boolean; interfaces: boolean };
};

export type Member = Chip;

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

export type Field = 'name' | 'bridge';

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_manual_switch_name: { field: 'name', message: 'Use letters, numbers, - and _ only' },
	reserved_manual_switch_name: { field: 'name', message: `${SLIRP_SWITCH_NAME} is reserved` },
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
