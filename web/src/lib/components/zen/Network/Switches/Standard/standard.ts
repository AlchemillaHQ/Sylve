/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { StandardSwitchAddressSource, StandardSwitchConfig } from '$lib/api/network/switch';
import type { APIResponse } from '$lib/types/common';
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import {
	SLIRP_SWITCH_NAME,
	type StandardSwitch,
	type StandardSwitchRCConflict,
	type SwitchList,
	type VLANPortPolicy
} from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { normalizeHostAddress } from '$lib/utils/network/ifaceL3';
import { isValidVLANID, parseTaggedVLANs } from '$lib/utils/network/vlan';
import { isValidIPv4, isValidIPv6, isValidUnicastMACAddress } from '$lib/utils/string';
import { errorCode } from '../../../Shares/shared';
import {
	hostAddressProblem,
	interfaceAddresses,
	interfaceKind,
	interfaceLink,
	interfaceOwner,
	type Link,
	type Owners
} from '../../Interfaces/interfaces';
import { nameProblem, type Chip } from '../switches';

export type StandardData = {
	hostname: string;
	switches: SwitchList | APIResponse | null;
	interfaces: Iface[] | APIResponse;
	fresh: { switches: boolean; interfaces: boolean };
};

export type Context = {
	owners: Owners;
	objects: NetworkObject[];
	hostIP: string[];
	pendingHostIP: string[];
};

export type Family = 4 | 6;
export type Source = { objectId: number } | { cidr: string };
export type Gateway = { objectId: number } | { ip: string };
export type PolicyDraft = { mode: 'access' | 'trunk'; untagged: string; tagged: string };
export type VLANMode = 'none' | 'tag' | 'filter';
export type MACMode = 'auto' | 'port' | 'object';
export type Mode4 = 'none' | 'static' | 'dhcp';
export type Mode6 = 'off' | 'linklocal' | 'static' | 'slaac';

export function routable(mode: Mode4 | Mode6): boolean {
	return mode === 'static' || mode === 'dhcp' || mode === 'slaac';
}

export type Draft = {
	name: string;
	mtu: string;
	private: boolean;
	offloads: boolean;
	ports: string[];
	vlanMode: VLANMode;
	vlanTag: string;
	defaultAccessVlan: string;
	hostVlan: string;
	policies: Record<string, PolicyDraft>;
	macMode: MACMode;
	macPort: string;
	macObject: number | null;
	ipv4: { mode: Mode4; addresses: Source[]; gateway: Gateway; defaultRoute: boolean };
	ipv6: { mode: Mode6; addresses: Source[]; gateway: Gateway; defaultRoute: boolean };
};

export type Field =
	| 'name'
	| 'mtu'
	| 'private'
	| 'mac'
	| 'ports'
	| 'vlanTag'
	| 'vlanMode'
	| 'defaultAccessVlan'
	| 'hostVlan'
	| 'policies'
	| 'ipv4Addresses'
	| 'ipv4Gateway'
	| 'ipv4Route'
	| 'ipv6Addresses'
	| 'ipv6Gateway'
	| 'ipv6Route';

export type Tab = 'general' | 'ports' | 'ipv4' | 'ipv6';

export const TAB_FIELDS: Record<Tab, Field[]> = {
	general: ['name', 'mtu', 'private', 'mac'],
	ports: ['ports', 'vlanMode', 'vlanTag', 'defaultAccessVlan', 'hostVlan', 'policies'],
	ipv4: ['ipv4Addresses', 'ipv4Gateway', 'ipv4Route'],
	ipv6: ['ipv6Addresses', 'ipv6Gateway', 'ipv6Route']
};

export type Item = {
	sw: StandardSwitch;
	bridge: Iface | null;
	ports: Chip[];
};

function familySources(sw: StandardSwitch, family: Family): Source[] {
	const rows = sw.addresses
		.filter((address) => address.family === family)
		.toSorted((a, b) => a.ordering - b.ordering || a.id - b.id);
	if (rows.length) {
		return rows.map((row) =>
			row.objectId !== null ? { objectId: row.objectId } : { cidr: row.cidr }
		);
	}
	const object = family === 4 ? sw.networkObj : sw.network6Obj;
	const manual = family === 4 ? sw.networkManual : sw.network6Manual;
	return object ? [{ objectId: object.id }] : manual ? [{ cidr: manual }] : [];
}

function familyGateway(sw: StandardSwitch, family: Family): Gateway {
	const object = family === 4 ? sw.gatewayAddressObj : sw.gateway6AddressObj;
	if (object) return { objectId: object.id };
	return { ip: (family === 4 ? sw.gatewayManual : sw.gateway6Manual) ?? '' };
}

function formatVLANs(vlans: number[]): string {
	const ranges: string[] = [];
	for (let index = 0; index < vlans.length; index++) {
		const first = vlans[index];
		let last = first;
		while (vlans[index + 1] === last + 1) last = vlans[++index];
		ranges.push(first === last ? String(first) : `${first}-${last}`);
	}
	return ranges.join(',');
}

function policyDraft(policy: VLANPortPolicy, fallback: string): PolicyDraft {
	if (policy.mode === 'trunk') {
		return {
			mode: 'trunk',
			untagged: policy.untaggedVlan === undefined ? '' : String(policy.untaggedVlan),
			tagged: formatVLANs(policy.taggedVlans)
		};
	}
	return {
		mode: 'access',
		untagged: policy.untaggedVlan === undefined ? fallback : String(policy.untaggedVlan),
		tagged: ''
	};
}

export function newPolicy(defaultAccessVlan: string): PolicyDraft {
	return { mode: 'access', untagged: defaultAccessVlan, tagged: '' };
}

export function draftFrom(sw?: StandardSwitch): Draft {
	if (!sw) {
		return {
			name: '',
			mtu: '',
			private: false,
			offloads: true,
			ports: [],
			vlanMode: 'none',
			vlanTag: '',
			defaultAccessVlan: '',
			hostVlan: '',
			policies: {},
			macMode: 'auto',
			macPort: '',
			macObject: null,
			ipv4: { mode: 'none', addresses: [], gateway: { ip: '' }, defaultRoute: false },
			ipv6: { mode: 'linklocal', addresses: [], gateway: { ip: '' }, defaultRoute: false }
		};
	}
	const defaultAccessVlan = sw.defaultAccessVlan === null ? '' : String(sw.defaultAccessVlan);
	const addresses4 = familySources(sw, 4);
	const addresses6 = familySources(sw, 6);
	return {
		name: sw.name,
		mtu: String(sw.mtu || ''),
		private: sw.private,
		offloads: sw.disableBridgeOffloads,
		ports: sw.ports.map((port) => port.name),
		vlanMode: sw.vlanFiltering ? 'filter' : sw.vlan ? 'tag' : 'none',
		vlanTag: sw.vlan ? String(sw.vlan) : '',
		defaultAccessVlan,
		hostVlan: sw.hostVlan === null ? '' : String(sw.hostVlan),
		policies: Object.fromEntries(
			sw.vlanFiltering
				? sw.ports.map((port) => [port.name, policyDraft(port.vlanPolicy, defaultAccessVlan)])
				: []
		),
		macMode: sw.bridgeMacMode,
		macPort: sw.bridgeMacSourcePort,
		macObject: sw.bridgeMacObjectId,
		ipv4: {
			mode: sw.dhcp ? 'dhcp' : addresses4.length ? 'static' : 'none',
			addresses: addresses4,
			gateway: familyGateway(sw, 4),
			defaultRoute: sw.defaultRoute
		},
		ipv6: {
			mode: sw.disableIPv6
				? 'off'
				: sw.slaac
					? 'slaac'
					: addresses6.length
						? 'static'
						: 'linklocal',
			addresses: addresses6,
			gateway: familyGateway(sw, 6),
			defaultRoute: sw.defaultRoute6
		}
	};
}

export function hostLayer3(draft: Draft): boolean {
	return draft.vlanMode !== 'filter' || draft.hostVlan.trim() !== '';
}

function sources(list: Source[]): StandardSwitchAddressSource[] {
	return list.map((source) =>
		'objectId' in source ? { objectId: source.objectId } : { cidr: source.cidr.trim() }
	);
}

function gatewayFields(gateway: Gateway): [number, string] {
	return 'objectId' in gateway ? [gateway.objectId, ''] : [0, gateway.ip.trim()];
}

function portPolicy(policy: PolicyDraft): VLANPortPolicy {
	const untagged = policy.untagged.trim();
	if (policy.mode === 'access') {
		return { mode: 'access', untaggedVlan: Number(untagged), taggedVlans: [] };
	}
	return {
		mode: 'trunk',
		...(untagged ? { untaggedVlan: Number(untagged) } : {}),
		taggedVlans: parseTaggedVLANs(policy.tagged) ?? []
	};
}

export function payload(draft: Draft): StandardSwitchConfig {
	const l3 = hostLayer3(draft);
	const static4 = l3 && draft.ipv4.mode === 'static';
	const static6 = l3 && draft.ipv6.mode === 'static';
	const [gateway4, gateway4Manual] = static4 ? gatewayFields(draft.ipv4.gateway) : [0, ''];
	const [gateway6, gateway6Manual] = static6 ? gatewayFields(draft.ipv6.gateway) : [0, ''];
	const filter = draft.vlanMode === 'filter';
	const vlanNumber = (value: string) => (value.trim() ? Number(value.trim()) : null);
	return {
		mtu: Number(draft.mtu.trim()) || 1500,
		vlan: draft.vlanMode === 'tag' ? Number(draft.vlanTag.trim()) : 0,
		addresses4: static4 ? sources(draft.ipv4.addresses) : [],
		addresses6: static6 ? sources(draft.ipv6.addresses) : [],
		gateway4,
		gateway4Manual,
		gateway6,
		gateway6Manual,
		private: draft.private,
		ports: [...draft.ports],
		...(draft.macMode === 'port'
			? { bridgeMac: { mode: 'port', port: draft.macPort } }
			: draft.macMode === 'object' && draft.macObject !== null
				? { bridgeMac: { mode: 'object', macObjectId: draft.macObject } }
				: {}),
		disableIPv6: !l3 || draft.ipv6.mode === 'off',
		slaac: l3 && draft.ipv6.mode === 'slaac',
		dhcp: l3 && draft.ipv4.mode === 'dhcp',
		defaultRoute: l3 && routable(draft.ipv4.mode) && draft.ipv4.defaultRoute,
		defaultRoute6: l3 && routable(draft.ipv6.mode) && draft.ipv6.defaultRoute,
		disableBridgeOffloads: draft.offloads,
		vlanConfig: {
			vlanFiltering: filter,
			defaultAccessVlan: filter ? vlanNumber(draft.defaultAccessVlan) : null,
			hostVlan: filter ? vlanNumber(draft.hostVlan) : null,
			portPolicies: filter
				? Object.fromEntries(draft.ports.map((port) => [port, portPolicy(draft.policies[port])]))
				: {}
		}
	};
}

export function addressObjects(objects: NetworkObject[], family: Family): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === 'Network' &&
			Boolean(object.entries?.length) &&
			(object.entries ?? []).every((entry) => !cidrProblem(entry.value, family))
	);
}

export function gatewayObjects(objects: NetworkObject[], family: Family): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === 'Host' &&
			object.entries?.length === 1 &&
			(family === 4 ? isValidIPv4 : isValidIPv6)(object.entries[0].value)
	);
}

export function macObjects(objects: NetworkObject[]): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === 'Mac' &&
			object.entries?.length === 1 &&
			isValidUnicastMACAddress(object.entries[0].value.replaceAll('-', ':'))
	);
}

export function cidrProblem(value: string, family: Family): string {
	const issue = hostAddressProblem(value);
	if (issue) return issue;
	const normalized = normalizeHostAddress(value);
	if (normalized && (normalized.family === 'inet') !== (family === 4)) {
		return family === 4 ? 'Use an IPv4 address here' : 'Use an IPv6 address here';
	}
	return '';
}

function gatewayProblem(gateway: Gateway, family: Family): string {
	if ('objectId' in gateway) return '';
	const ip = gateway.ip.trim();
	if (!ip) return '';
	if (family === 4 ? !isValidIPv4(ip) : !isValidIPv6(ip)) {
		return family === 4 ? 'It isn’t an IPv4 address' : 'It isn’t an IPv6 address';
	}
	return '';
}

function vlanProblem(value: string, required: boolean): string {
	const trimmed = value.trim();
	if (!trimmed) return required ? 'Required' : '';
	return /^\d+$/.test(trimmed) && isValidVLANID(Number(trimmed)) ? '' : 'Use 1 to 4094';
}

export function policyProblem(policy: PolicyDraft): string {
	if (policy.mode === 'access') return vlanProblem(policy.untagged, true);
	const native = vlanProblem(policy.untagged, false);
	if (native) return `Native VLAN: ${native}`;
	const tagged = parseTaggedVLANs(policy.tagged);
	if (tagged === null) return 'Tagged VLANs: use IDs or ranges like 20,30-32';
	if (!tagged.length) return 'Add at least one tagged VLAN';
	if (policy.untagged.trim() && tagged.includes(Number(policy.untagged.trim()))) {
		return 'The native VLAN can’t also be tagged';
	}
	return '';
}

export type Limits = {
	taken: string[];
	routeOwner4: string;
	routeOwner6: string;
	portMAC: (port: string) => string;
};

export function problems(draft: Draft, editing: boolean, limits: Limits): Record<Field, string> {
	const l3 = hostLayer3(draft);
	const mtu = draft.mtu.trim();
	const filter = draft.vlanMode === 'filter';
	const family = (family: Family) => {
		const state = family === 4 ? draft.ipv4 : draft.ipv6;
		const active = l3 && state.mode === 'static';
		const owner = family === 4 ? limits.routeOwner4 : limits.routeOwner6;
		const routed = l3 && state.defaultRoute && routable(state.mode);
		const addresses = active
			? state.addresses.length
				? (state.addresses
						.map((source) => ('cidr' in source ? cidrProblem(source.cidr, family) : ''))
						.find(Boolean) ?? '')
				: 'Add at least one address'
			: '';
		const gateway = active ? gatewayProblem(state.gateway, family) : '';
		const hasGateway = 'objectId' in state.gateway || state.gateway.ip.trim() !== '';
		const route = !routed
			? ''
			: owner
				? `${owner} already has the IPv${family} default route`
				: state.mode === 'static' && !hasGateway
					? 'Needs a gateway'
					: '';
		return { addresses, gateway, route };
	};
	const v4 = family(4);
	const v6 = family(6);
	let mac = '';
	if (draft.macMode === 'port') {
		if (!draft.macPort) mac = 'Choose a port';
		else if (!draft.ports.includes(draft.macPort)) mac = 'Choose one of the switch’s ports';
		else if (!isValidUnicastMACAddress(limits.portMAC(draft.macPort))) {
			mac = 'That port has no usable MAC address';
		}
	} else if (draft.macMode === 'object' && draft.macObject === null) {
		mac = 'Choose a MAC object';
	}
	return {
		name: editing ? '' : nameProblem(draft.name, limits.taken),
		mtu:
			mtu && !(/^\d+$/.test(mtu) && Number(mtu) >= 68 && Number(mtu) <= 65535)
				? 'Use 68 to 65535'
				: '',
		private: '',
		mac,
		ports: '',
		vlanMode: '',
		vlanTag: draft.vlanMode === 'tag' ? vlanProblem(draft.vlanTag, true) : '',
		defaultAccessVlan: filter ? vlanProblem(draft.defaultAccessVlan, false) : '',
		hostVlan: filter ? vlanProblem(draft.hostVlan, false) : '',
		policies: filter
			? (draft.ports
					.map((port) => {
						const issue = policyProblem(draft.policies[port]);
						return issue && `${port}: ${issue}`;
					})
					.find(Boolean) ?? '')
			: '',
		ipv4Addresses: v4.addresses,
		ipv4Gateway: v4.gateway,
		ipv4Route: v4.route,
		ipv6Addresses: v6.addresses,
		ipv6Gateway: v6.gateway,
		ipv6Route: v6.route
	};
}

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_standard_switch_name: { field: 'name', message: 'Use letters, numbers, - and _ only' },
	reserved_standard_switch_name: { field: 'name', message: `${SLIRP_SWITCH_NAME} is reserved` },
	standard_switch_name_conflict: { field: 'name', message: 'Another switch uses this name' },
	standard_switch_bridge_conflict: { field: 'name', message: 'Its bridge name is already taken' },
	standard_switch_name_or_bridge_conflict: {
		field: 'name',
		message: 'Another switch uses this name'
	},
	invalid_standard_switch_mtu: { field: 'mtu', message: 'Use 68 to 65535' },
	standard_switch_private_change_requires_stopped_vms: {
		field: 'private',
		message: 'Stop the VMs on it first'
	},
	invalid_standard_switch_vlan: { field: 'vlanTag', message: 'Use 1 to 4094' },
	standard_switch_vlan_interface_conflict: {
		field: 'vlanTag',
		message: 'A port already has a VLAN interface with this tag'
	},
	standard_switch_vlan_filtering_change_requires_no_attached_workloads: {
		field: 'vlanMode',
		message: 'Detach its VMs and jails first'
	},
	standard_switch_too_many_ports: { field: 'ports', message: 'Use at most 256 ports' },
	invalid_standard_switch_port: { field: 'ports', message: 'A port name isn’t valid' },
	duplicate_standard_switch_port: { field: 'ports', message: 'A port is listed twice' },
	standard_switch_port_conflict: { field: 'ports', message: 'A port is in another switch' },
	standard_switch_cannot_use_own_bridge: {
		field: 'ports',
		message: 'The switch’s own bridge can’t be a port'
	},
	standard_switch_port_used_by_jail: { field: 'ports', message: 'A jail uses a port directly' },
	standard_switch_port_not_found: { field: 'ports', message: 'A port isn’t on this node' },
	standard_switch_host_vlan_cannot_be_port: {
		field: 'ports',
		message: 'A switch’s host VLAN can’t be a port'
	},
	standard_switch_port_is_wireguard: {
		field: 'ports',
		message: 'A WireGuard interface can’t be a port'
	},
	standard_switch_port_has_host_ip: {
		field: 'ports',
		message: 'A port has a Host IP; remove it on the Interfaces page first'
	},
	standard_switch_member_vlan_conflict: {
		field: 'ports',
		message: 'A port has VLAN settings Sylve didn’t make'
	},
	standard_switch_invalid_default_access_vlan: {
		field: 'defaultAccessVlan',
		message: 'Use 1 to 4094'
	},
	standard_switch_default_access_vlan_change_requires_stopped_vms: {
		field: 'defaultAccessVlan',
		message: 'Stop the VMs on it first'
	},
	standard_switch_default_access_vlan_member_conflict: {
		field: 'defaultAccessVlan',
		message: 'Members Sylve doesn’t manage are on the bridge'
	},
	standard_switch_invalid_host_vlan: { field: 'hostVlan', message: 'Use 1 to 4094' },
	standard_switch_host_vlan_required: { field: 'hostVlan', message: 'Needed for host addresses' },
	standard_switch_host_vlan_interface_conflict: {
		field: 'hostVlan',
		message: 'An interface with this VLAN already exists'
	},
	standard_switch_invalid_vlan_policy: { field: 'policies', message: 'A port’s mode isn’t valid' },
	standard_switch_access_vlan_required: {
		field: 'policies',
		message: 'An access port needs a VLAN'
	},
	standard_switch_access_tagged_vlan_conflict: {
		field: 'policies',
		message: 'An access port can’t have tagged VLANs'
	},
	standard_switch_trunk_tagged_vlan_required: {
		field: 'policies',
		message: 'A trunk port needs a tagged VLAN'
	},
	standard_switch_native_tagged_vlan_overlap: {
		field: 'policies',
		message: 'A native VLAN is also tagged'
	},
	standard_switch_invalid_vlan_id: { field: 'policies', message: 'VLAN IDs are 1 to 4094' },
	standard_switch_too_many_tagged_vlans: { field: 'policies', message: 'Too many tagged VLANs' },
	standard_switch_mac_port_required: { field: 'mac', message: 'Choose a port' },
	standard_switch_mac_port_not_selected: {
		field: 'mac',
		message: 'Choose one of the switch’s ports'
	},
	standard_switch_mac_port_not_found: { field: 'mac', message: 'That port isn’t on this node' },
	invalid_standard_switch_mac_address: {
		field: 'mac',
		message: 'That port has no usable MAC address'
	},
	invalid_standard_switch_mac_object: {
		field: 'mac',
		message: 'The object must hold one unicast MAC address'
	},
	invalid_standard_switch_network4_object: {
		field: 'ipv4Addresses',
		message: 'An object holds something other than IPv4 host addresses'
	},
	invalid_standard_switch_network4_manual: {
		field: 'ipv4Addresses',
		message: 'An address isn’t valid'
	},
	invalid_standard_switch_gateway4_object: {
		field: 'ipv4Gateway',
		message: 'The object must hold one IPv4 address'
	},
	invalid_standard_switch_gateway4_manual: {
		field: 'ipv4Gateway',
		message: 'It isn’t an IPv4 address'
	},
	standard_switch_ipv4_gateway_requires_network: {
		field: 'ipv4Gateway',
		message: 'Add an address first'
	},
	standard_switch_default_route_requires_ipv4_gateway: {
		field: 'ipv4Route',
		message: 'Needs a gateway'
	},
	standard_switch_default_route_conflict: {
		field: 'ipv4Route',
		message: 'Another switch has the IPv4 default route'
	},
	invalid_standard_switch_network6_object: {
		field: 'ipv6Addresses',
		message: 'An object holds something other than IPv6 host addresses'
	},
	invalid_standard_switch_network6_manual: {
		field: 'ipv6Addresses',
		message: 'An address isn’t valid'
	},
	invalid_standard_switch_gateway6_object: {
		field: 'ipv6Gateway',
		message: 'The object must hold one IPv6 address'
	},
	invalid_standard_switch_gateway6_manual: {
		field: 'ipv6Gateway',
		message: 'It isn’t an IPv6 address'
	},
	standard_switch_ipv6_gateway_requires_network: {
		field: 'ipv6Gateway',
		message: 'Add an address first'
	},
	standard_switch_default_route6_requires_ipv6_gateway: {
		field: 'ipv6Route',
		message: 'Needs a gateway'
	},
	standard_switch_ipv6_default_route_requires_ipv6: {
		field: 'ipv6Route',
		message: 'Needs IPv6'
	},
	standard_switch_default_route6_conflict: {
		field: 'ipv6Route',
		message: 'Another switch has the IPv6 default route'
	}
};

export function fieldError(response: APIResponse): { field: Field; message: string } | null {
	return FIELD_ERRORS[errorCode(response)] ?? null;
}

const REQUEST_ERRORS: Record<string, string> = {
	standard_switch_too_many_addresses: 'A switch can have at most 64 addresses per family.',
	standard_switch_address_prefix_conflict:
		'The same address is listed with two different prefix lengths.',
	standard_switch_runtime_address_conflict:
		'The bridge on the host has addresses Sylve didn’t set. Remove them on the host first.',
	standard_switch_runtime_member_conflict:
		'The bridge has members Sylve doesn’t manage. Remove them on the host first.',
	standard_switch_runtime_vlan_mode_conflict:
		'A bridge for this name already exists on the host with different VLAN settings.',
	standard_switch_runtime_vlan_conflict:
		'A bridge for this name already exists on the host with different VLAN settings.'
};

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (code.startsWith('standard_switch_in_use_by_')) {
		return 'Something uses its host interface, which this change would replace. Refresh to see what.';
	}
	return REQUEST_ERRORS[code] ?? getAPIErrorText(response, fallback);
}

export function rcConflictText(conflict: StandardSwitchRCConflict): string {
	const where = conflict.member || conflict.port || '';
	switch (conflict.code) {
		case 'standard_switch_member_rc_l3_conflict': {
			const kinds = [
				conflict.dhcp && 'DHCP',
				conflict.slaac && 'SLAAC',
				conflict.staticIPv4 && 'a static IPv4 address',
				conflict.staticIPv6 && 'a static IPv6 address',
				(conflict.aliasesIPv4 || conflict.aliasesIPv6) && 'aliases'
			].filter(Boolean);
			return `${where}: rc.conf gives it ${kinds.join(', ') || 'addresses'}`;
		}
		case 'standard_switch_member_bridge_ownership_conflict':
			return `${where}: it’s also on ${conflict.conflictingBridge || 'another bridge'}`;
		case 'standard_switch_member_rc_inspection_unavailable':
			return `${where}: its rc.conf settings couldn’t be checked`;
		default:
			return 'Other bridges on the host couldn’t be checked';
	}
}

export function portChips(
	sw: StandardSwitch,
	interfaces: Map<string, Iface>,
	owners: Owners
): Chip[] {
	return sw.ports.map((port) => {
		const iface = interfaces.get(port.name);
		const kind = iface ? interfaceKind(iface) : null;
		const policy = sw.vlanFiltering
			? port.vlanPolicy.mode === 'access'
				? ` · Access ${port.vlanPolicy.untaggedVlan ?? ''}`
				: port.vlanPolicy.mode === 'trunk'
					? ` · Trunk ${formatVLANs(port.vlanPolicy.taggedVlans)}`
					: ''
			: sw.vlan
				? `.${sw.vlan}`
				: '';
		const owner =
			iface && kind && kind.group === 'guests' ? interfaceOwner(iface, kind, owners) : '';
		return {
			key: port.name,
			label: `${owner || port.name}${policy}`,
			kind: kind?.label ?? 'Missing interface',
			icon: kind?.icon ?? 'icon-[lucide--circle-help]'
		};
	});
}

export function switchObjects(sw: StandardSwitch): NetworkObject[] {
	return [
		...sw.addresses.flatMap((address) => (address.object ? [address.object] : [])),
		sw.networkObj,
		sw.network6Obj,
		sw.gatewayAddressObj,
		sw.gateway6AddressObj,
		sw.bridgeMacObject
	].filter((object): object is NetworkObject => Boolean(object));
}

export type FamilySummary = { main: string; extra: string[]; detail: string };

export function familySummary(
	sw: StandardSwitch,
	family: Family,
	live: Iface | null,
	objects: Map<number, NetworkObject>
): FamilySummary | null {
	const filteredL2 = sw.vlanFiltering && sw.hostVlan === null;
	if (filteredL2) return null;
	const route = (family === 4 ? sw.defaultRoute : sw.defaultRoute6) ? 'Default route' : '';
	const preloaded = new Map(switchObjects(sw).map((object) => [object.id, object]));
	const entries = (id: number) =>
		((objects.get(id) ?? preloaded.get(id))?.entries ?? []).map((entry) => entry.value);
	const gateway = familyGateway(sw, family);
	const via = 'objectId' in gateway ? (entries(gateway.objectId)[0] ?? '') : gateway.ip;
	const detail = [via && `via ${via}`, route].filter(Boolean).join(' · ');
	const liveAddresses = live
		? interfaceAddresses(live)
				.filter(
					(address) =>
						address.family === (family === 4 ? 'IPv4' : 'IPv6') && !address.ip.startsWith('fe80:')
				)
				.map((address) => address.cidr)
		: [];
	if (family === 4 && sw.dhcp) {
		return { main: 'DHCP', extra: liveAddresses, detail: route };
	}
	if (family === 6 && sw.disableIPv6) return { main: 'Off', extra: [], detail: '' };
	if (family === 6 && sw.slaac) return { main: 'SLAAC', extra: liveAddresses, detail: route };
	const values = familySources(sw, family).flatMap((source) =>
		'objectId' in source ? entries(source.objectId) : [source.cidr]
	);
	if (!values.length) {
		return family === 6 ? { main: 'Link-local only', extra: [], detail: '' } : null;
	}
	return { main: values[0], extra: values.slice(1), detail };
}

type VLANSummary = { label: string; detail: string };

export function vlanSummary(sw: StandardSwitch): VLANSummary {
	if (sw.vlanFiltering) {
		return {
			label: 'Filtered',
			detail: [
				sw.hostVlan === null ? 'Layer 2 only' : `Host VLAN ${sw.hostVlan}`,
				sw.defaultAccessVlan === null ? 'Guests refused' : `Guests on VLAN ${sw.defaultAccessVlan}`
			].join(' · ')
		};
	}
	if (sw.vlan) return { label: `Tagged ${sw.vlan}`, detail: 'Ports join as VLAN interfaces' };
	return { label: 'Not Filtered', detail: '' };
}

export function switchConnection(
	sw: StandardSwitch,
	interfaces: Map<string, Iface>,
	host: string
): string {
	return connectedThrough([sw.bridgeName, hostInterfaceName(sw)].filter(Boolean), interfaces, host);
}

export function hostInterfaceName(sw: StandardSwitch): string {
	if (!sw.vlanFiltering) return sw.bridgeName;
	return sw.hostVlan === null ? '' : `${sw.bridgeName}.${sw.hostVlan}`;
}

function liveIPs(iface: Iface | undefined): string[] {
	if (!iface) return [];
	return [
		...(iface.ipv4 ?? []).map((address) => address.ip),
		...(iface.ipv6 ?? []).map((address) => address.ip)
	];
}

function connectedThrough(names: string[], interfaces: Map<string, Iface>, host: string): string {
	const target = host.replace(/^\[|\]$/g, '').toLowerCase();
	if (!target) return '';
	for (const name of names) {
		if (liveIPs(interfaces.get(name)).some((ip) => ip.toLowerCase() === target)) return name;
	}
	return '';
}

type PortChoice = {
	name: string;
	label: string;
	detail: string;
	icon: string;
	link: Link | null;
	addresses: string[];
	blocked: string;
	warning: string;
};

export function portChoices(options: {
	interfaces: Iface[];
	switches: SwitchList;
	context: Context;
	current?: StandardSwitch;
	selected: string[];
	draftVLAN: number;
	host: string;
}): PortChoice[] {
	const { interfaces, switches, context, current, selected, draftVLAN, host } = options;
	const byName = new Map(interfaces.map((iface) => [iface.name, iface]));
	const otherPorts = new Map<string, { name: string; vlan: number }[]>();
	for (const sw of switches.standard) {
		if (sw.id === current?.id) continue;
		for (const port of sw.ports) {
			const list = otherPorts.get(port.name) ?? [];
			list.push({ name: sw.name, vlan: sw.vlanFiltering ? 0 : sw.vlan });
			otherPorts.set(port.name, list);
		}
	}
	const bridgeOwners = new Map<string, string>();
	for (const sw of switches.manual) {
		for (const member of byName.get(sw.bridge)?.bridgeMembers ?? []) {
			bridgeOwners.set(member.name, `manual switch ${sw.name}`);
		}
	}
	for (const iface of interfaces) {
		if (!iface.groups?.includes('bridge') || iface.name === current?.bridgeName) continue;
		const owner = switches.standard.find((sw) => sw.bridgeName === iface.name);
		for (const member of iface.bridgeMembers ?? []) {
			if (bridgeOwners.has(member.name)) continue;
			bridgeOwners.set(member.name, owner ? `switch ${owner.name}` : `bridge ${iface.name}`);
		}
	}
	const jailClaims = new Map<string, string>();
	for (const jail of context.owners.jails) {
		for (const network of jail.networks ?? []) {
			if (network.switchType === 'host_interface' && network.hostInterface) {
				jailClaims.set(network.hostInterface, jail.name);
			}
		}
	}
	const hostIP = new Set(context.hostIP);
	const hostIPParents = new Set(
		context.hostIP.map((name) => byName.get(name)?.vlanParent ?? '').filter(Boolean)
	);
	const pending = new Set(context.pendingHostIP);

	const names = new Set(selected);
	for (const iface of interfaces) {
		const groups = iface.groups ?? [];
		if (groups.includes('svm-host-vlan') || groups.includes('svm-vlan')) continue;
		if (interfaceKind(iface).group === 'physical') names.add(iface.name);
	}

	return [...names]
		.sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
		.map((name): PortChoice => {
			const iface = byName.get(name);
			const kind = iface ? interfaceKind(iface) : null;
			const owners = otherPorts.get(name) ?? [];
			const clash = owners.find((owner) => !draftVLAN || !owner.vlan || owner.vlan === draftVLAN);
			const own = current?.ports.some((port) => port.name === name) ?? false;
			const blocked = !iface
				? 'It isn’t on this node'
				: clash
					? `It’s in switch ${clash.name}`
					: bridgeOwners.has(name) && !own
						? `It’s on ${bridgeOwners.get(name)}, and an interface can only be on one bridge`
						: jailClaims.has(name)
							? `Jail ${jailClaims.get(name)} uses it directly`
							: hostIP.has(name) || hostIPParents.has(name)
								? 'It has a Host IP. Remove it on the Interfaces page first.'
								: pending.has(name)
									? 'A Host IP change on it is waiting for confirmation'
									: '';
			const addresses = iface
				? interfaceAddresses(iface)
						.filter((address) => !address.ip.startsWith('fe80:'))
						.map((address) => address.cidr)
				: [];
			const warning =
				connectedThrough([name], byName, host) && !own
					? 'You’re connected to Sylve through it'
					: '';
			return {
				name,
				label: iface?.description || iface?.model || kind?.label || '',
				detail: kind?.label ?? 'Missing',
				icon: kind?.icon ?? 'icon-[lucide--circle-help]',
				link: iface ? interfaceLink(iface) : null,
				addresses: own ? [] : addresses,
				blocked,
				warning
			};
		});
}
