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
import type { NetworkObject } from '$lib/types/network/object';
import { SLIRP_SWITCH_NAME, type SwitchList } from '$lib/types/network/switch';
import type { VMNetwork } from '$lib/types/vm/vm';
import { requestError, vmCode } from '../../vms';
import type { Choice } from '../Storage/storage';
import type { GuestAddress } from '../summary';

export type Field = 'switch' | 'emulation' | 'mac';
export type Problem = { field?: Field; message: string };
export type Emulation = 'virtio' | 'e1000';

export const EMULATIONS: Record<Emulation, string> = {
	virtio: 'VirtIO',
	e1000: 'Intel E1000'
};

export function emulationLabel(value: string): string {
	return EMULATIONS[value as Emulation] ?? value;
}

export function switchOf(nic: VMNetwork): string {
	if (nic.switchType === 'slirp') return SLIRP_SWITCH_NAME;
	return nic.standardSwitch?.name ?? nic.manualSwitch?.name ?? '';
}

export function switchLabel(nic: VMNetwork): string {
	if (nic.switchType === 'slirp') return 'User Mode (SLIRP)';
	return switchOf(nic) || 'Missing Switch';
}

export function switchKind(nic: VMNetwork): string {
	if (nic.switchType === 'slirp') return 'Outbound access only';
	return nic.switchType === 'manual' ? 'Manual switch' : 'Standard switch';
}

export type VLAN = { filtering: boolean; access: number | null };

export function vlanOf(nic: VMNetwork, switches: SwitchList | null): VLAN {
	const list =
		nic.switchType === 'standard'
			? switches?.standard
			: nic.switchType === 'manual'
				? switches?.manual
				: undefined;
	const found = list?.find((entry) => entry.id === nic.switchId);
	return {
		filtering: Boolean(found?.vlanFiltering),
		access: found?.vlanFiltering ? (found.defaultAccessVlan ?? null) : null
	};
}

export function macOf(nic: VMNetwork): { name: string; address: string } {
	return {
		name: nic.macObj?.name ?? '',
		address: nic.macObj?.entries?.[0]?.value || nic.mac || ''
	};
}

export function addressesOf(nic: VMNetwork, guest: GuestAddress[]): string[] | null {
	const mac = macOf(nic).address.toLowerCase();
	const entry = mac ? guest.find((candidate) => candidate.mac === mac) : undefined;
	return entry ? [...entry.ips, ...entry.local] : null;
}

export function freeMacs(objects: NetworkObject[], except: number | null): Choice[] {
	return objects
		.filter(
			(object) =>
				object.type === 'Mac' &&
				object.entries?.length === 1 &&
				object.id !== except &&
				object.usedBy.every((usage) => usage.type === 'dhcp')
		)
		.sort((a, b) => a.name.localeCompare(b.name))
		.map((object) => ({
			value: String(object.id),
			label: object.name,
			detail: object.entries?.[0]?.value ?? ''
		}));
}

export function deletableMac(
	nic: VMNetwork,
	objects: NetworkObject[],
	vmID: number
): NetworkObject | null {
	if (!nic.macId) return null;
	const object = objects.find((entry) => entry.id === nic.macId);
	if (!object) return null;
	const others = object.usedBy.filter((usage) => !(usage.type === 'vm' && usage.id === vmID));
	return others.length === 0 ? object : null;
}

const PROBLEMS: Record<string, Problem> = {
	invalid_switch_name: { field: 'switch', message: 'Required' },
	switch_not_found: { field: 'switch', message: 'It isn’t on this node' },
	filtered_switch_vm_default_access_vlan_required: {
		field: 'switch',
		message: 'It filters VLANs and has no default access VLAN'
	},
	filtered_switch_qinq_unsupported: { field: 'switch', message: 'VMs can’t use its VLAN setup' },
	invalid_manual_switch_default_pvid: {
		field: 'switch',
		message: 'Its VLAN state doesn’t match its settings'
	},
	filtered_switch_runtime_mismatch: {
		field: 'switch',
		message: 'Its VLAN state doesn’t match its settings'
	},
	unfiltered_switch_runtime_vlan_mode_mismatch: {
		field: 'switch',
		message: 'Its VLAN state doesn’t match its settings'
	},
	failed_to_inspect_manual_switch_vlan_state: {
		message: 'Sylve couldn’t read the switch’s VLAN state.'
	},
	unfiltered_switch_runtime_inspection_failed: {
		message: 'Sylve couldn’t read the switch’s VLAN state.'
	},
	invalid_emulation_type: { field: 'emulation', message: 'Not supported' },
	mac_object_not_found: { field: 'mac', message: 'It no longer exists' },
	invalid_mac_object_type: { field: 'mac', message: 'It isn’t a MAC object' },
	mac_object_has_no_entries: { field: 'mac', message: 'It has no address' },
	mac_object_has_multiple_entries: { field: 'mac', message: 'It has more than one address' },
	invalid_mac_address: { field: 'mac', message: 'Its address isn’t valid' },
	mac_object_already_in_use: { field: 'mac', message: 'Another guest uses it' },
	mac_address_already_in_use: { field: 'mac', message: 'Another guest uses it' },
	network_mac_address_missing: { field: 'mac', message: 'It has no address' },
	network_not_found: { message: 'This network card no longer exists.' }
};

export function nicProblem(response: APIResponse, fallback: string): Problem {
	return PROBLEMS[vmCode(response)] ?? { message: requestError(response, fallback) };
}
