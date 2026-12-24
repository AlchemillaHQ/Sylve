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
import type { JailNetwork } from '$lib/types/jail/jail';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import { vmCode } from '../../../VMs/vms';
import { jailError } from '../../jails';

export type Field =
	| 'name'
	| 'attach'
	| 'switch'
	| 'interface'
	| 'ipv4'
	| 'ipv4Gateway'
	| 'ipv6'
	| 'ipv6Gateway'
	| 'mac'
	| 'vlan'
	| 'gateway';

export type Problem = { field?: Field; message: string };

export function hostInterface(network: JailNetwork): boolean {
	return network.switchType === 'host_interface';
}

export function attachmentLabel(network: JailNetwork): string {
	if (hostInterface(network)) return network.hostInterface || 'Host Interface';
	return network.standardSwitch?.name ?? network.manualSwitch?.name ?? 'Missing Switch';
}

export function attachmentKind(network: JailNetwork): string {
	if (hostInterface(network)) return 'Host interface';
	return network.switchType === 'manual' ? 'Manual switch' : 'Standard switch';
}

function entry(object: NetworkObject | null | undefined): string {
	return object?.entries?.[0]?.value ?? '';
}

export type Address = { mode: 'auto' | 'static' | 'off'; label: string; detail: string };

export function addressOf(network: JailNetwork, family: 4 | 6): Address {
	if (family === 4 ? network.dhcp : network.slaac) {
		return { mode: 'auto', label: family === 4 ? 'DHCP' : 'SLAAC', detail: '' };
	}
	const object = family === 4 ? network.ipv4Obj : network.ipv6Obj;
	const gateway = family === 4 ? network.ipv4GwObj : network.ipv6GwObj;
	if (!object && family === 6 && network.ipv6LinkLocal) {
		return { mode: 'auto', label: 'Link-Local', detail: '' };
	}
	if (!object) return { mode: 'off', label: 'None', detail: '' };
	return {
		mode: 'static',
		label: entry(object) || object.name,
		detail: gateway ? `via ${entry(gateway) || gateway.name}` : ''
	};
}

export function macOf(network: JailNetwork): { name: string; address: string } {
	return { name: network.macObj?.name ?? '', address: entry(network.macObj) };
}

export function filters(network: JailNetwork, switches: SwitchList | null): boolean {
	if (hostInterface(network)) return false;
	const list = network.switchType === 'manual' ? switches?.manual : switches?.standard;
	return Boolean(list?.find((entry) => entry.id === network.switchId)?.vlanFiltering);
}

export function vlanText(network: JailNetwork): string {
	const policy = network.vlanPolicy;
	if (policy?.mode === 'access') return `Access ${policy.untaggedVlan ?? '—'}`;
	if (policy?.mode === 'trunk') {
		const tagged = (policy.taggedVlans ?? []).join(', ');
		const native = policy.untaggedVlan === undefined ? '' : `, untagged ${policy.untaggedVlan}`;
		return `Trunk ${tagged}${native}`;
	}
	return '';
}

export const HOST_INTERFACE_REASONS: Record<string, string> = {
	host_interface_switch_port: 'A switch port',
	host_interface_bridge_member: 'In a bridge',
	host_interface_lagg_member: 'In a lagg',
	host_interface_vlan_parent: 'Has VLAN interfaces',
	host_interface_host_ip_configured: 'The host configures it',
	host_interface_has_addresses: 'Has addresses',
	host_interface_in_use_by_static_route: 'Used by a static route',
	host_interface_in_use_by_firewall: 'Used by firewall rules',
	host_interface_in_use_by_dynamic_dns: 'Used by dynamic DNS',
	host_interface_in_use_by_mdns: 'Used by mDNS',
	host_interface_in_use_by_samba: 'Used by Samba',
	host_interface_in_use_by_wireguard: 'Used by WireGuard'
};

export const HIDDEN_HOST_INTERFACE_REASONS = [
	'host_interface_unsupported_type',
	'host_interface_invalid_name'
];

const PROBLEMS: Record<string, Problem> = {
	network_name_required: { field: 'name', message: 'Required' },
	invalid_network_name: { field: 'name', message: 'Use at most 128 characters' },
	jail_network_name_exists: { field: 'name', message: 'Another network on this jail has it' },
	switch_name_required: { field: 'switch', message: 'Required' },
	switch_not_found: { field: 'switch', message: 'It isn’t on this node' },
	filtered_switch_qinq_unsupported: { field: 'switch', message: 'Jails can’t use its VLAN setup' },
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
	filtered_switch_vlan_policy_required: { field: 'vlan', message: 'Required on this switch' },
	invalid_vlan_policy: { field: 'vlan', message: 'Check the VLAN numbers' },
	vlan_policy_requires_filtered_switch: {
		field: 'vlan',
		message: 'This switch doesn’t filter VLANs'
	},
	host_interface_not_found: { field: 'interface', message: 'It isn’t on this node' },
	host_interface_used_by_jail: { field: 'interface', message: 'Another jail uses it' },
	invalid_host_interface_name: { field: 'interface', message: 'It can’t be given to a jail' },
	host_interface_invalid_name: { field: 'interface', message: 'It can’t be given to a jail' },
	host_interface_unsupported_type: { field: 'interface', message: 'It can’t be given to a jail' },
	invalid_mac: { field: 'mac', message: 'Use a MAC address' },
	invalid_ip4_cidr_not_assignable: {
		field: 'ipv4',
		message: 'Use a host address with its prefix length'
	},
	invalid_ip6_cidr_not_assignable: {
		field: 'ipv6',
		message: 'Use a host address with its prefix length'
	},
	invalid_ipv4_gateway: { field: 'ipv4Gateway', message: 'Use an IPv4 address' },
	invalid_ipv6_gateway: { field: 'ipv6Gateway', message: 'Use an IPv6 address' },
	network_object_not_found: { message: 'One of the chosen objects no longer exists.' },
	network_object_already_used: { message: 'One of the chosen objects is already in use.' },
	network_object_type_mismatch: { message: 'One of the chosen objects is the wrong type.' },
	network_object_requires_single_entry: {
		message: 'One of the chosen objects has more than one value.'
	},
	jail_default_gateway_exists: {
		field: 'gateway',
		message: 'Another network is the default route'
	},
	default_gateway_requires_gateway: {
		field: 'gateway',
		message: 'Set a gateway, or use DHCP or SLAAC'
	},
	cannot_set_dhcp_slaac_and_default_gateway_together: {
		field: 'gateway',
		message: 'Not with both DHCP and SLAAC'
	},
	cannot_set_dhcp_or_slaac_when_linux_jail: {
		message: 'Linux jails can’t use DHCP or SLAAC.'
	},
	jail_network_change_requires_inactive: { message: 'Stop the jail first.' },
	jail_network_switch_mtu_mismatch: {
		field: 'switch',
		message: 'Its MTU differs from the current switch. Stop the jail to use it'
	},
	jail_network_switch_runtime_unavailable: {
		field: 'switch',
		message: 'It isn’t available right now'
	},
	jail_network_current_switch_unavailable: {
		message: 'Its current switch isn’t available. Stop the jail to change this network.'
	},
	jail_network_runtime_interface_missing: {
		message: 'This network isn’t connected right now. Stop the jail to change it.'
	},
	jail_network_switch_move_failed: {
		message: 'The jail couldn’t be moved, so it stays on its current switch.'
	},
	jail_network_switch_rollback_failed: {
		message:
			'The move failed and the jail couldn’t be put back on its switch. Restart the jail to reconnect this network.'
	},
	cannot_add_network_when_inheriting_network: {
		message: 'It shares the host network. Stop sharing it first.'
	},
	cannot_edit_network_when_inheriting_network: {
		message: 'It shares the host network. Stop sharing it first.'
	},
	jail_network_attachment_type_change_unsupported: {
		message: 'A network can’t move between a switch and a host interface.'
	},
	legacy_filtered_jail_network_attachment_unsupported: {
		message: 'This network was set up by an older Sylve. Remove it and add it again.'
	},
	network_not_found: { message: 'This network no longer exists.' }
};

export function networkProblem(response: APIResponse, fallback: string): Problem {
	const code = vmCode(response);
	if (PROBLEMS[code]) return PROBLEMS[code];
	if (HOST_INTERFACE_REASONS[code])
		return { field: 'interface', message: HOST_INTERFACE_REASONS[code] };
	return { message: jailError(response, fallback) };
}
