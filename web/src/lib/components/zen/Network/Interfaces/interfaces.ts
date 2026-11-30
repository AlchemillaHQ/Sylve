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
import type { Jail } from '$lib/types/jail/jail';
import type { Iface } from '$lib/types/network/iface';
import type {
	HostInterfaceL3Entry,
	HostInterfaceL3List,
	HostInterfaceL3PendingEntry,
	HostInterfaceL3Target
} from '$lib/types/network/ifaceL3';
import type { SwitchList } from '$lib/types/network/switch';
import type { WireGuardClient } from '$lib/types/network/wireguard';
import type { VM } from '$lib/types/vm/vm';
import { getAPIErrorText } from '$lib/utils/http';
import { ipv4NetmaskToPrefix } from '$lib/utils/inet';
import { isMACNearOrEqual } from '$lib/utils/mac';
import { hostInterfaceL3Label, normalizeHostAddress } from '$lib/utils/network/ifaceL3';
import { Address4, Address6 } from 'ip-address';
import { linkSpeed } from '../../Dashboard/format';
import { errorCode } from '../../Shares/shared';

export type InterfacesData = {
	hostname: string;
	interfaces: Iface[] | APIResponse;
	fresh: boolean;
	l3: HostInterfaceL3List | APIResponse | null;
	pending: HostInterfaceL3PendingEntry[] | APIResponse;
};

export type Owners = {
	switches: SwitchList | null;
	vms: VM[];
	jails: Jail[];
	wireguard: WireGuardClient[];
};

export type Item = {
	name: string;
	iface: Iface | null;
	entry: HostInterfaceL3Entry | null;
	target: HostInterfaceL3Target | null;
	kind: Kind;
	owner: string;
	link: Link | null;
};

export type Group = 'physical' | 'switches' | 'guests' | 'vpn' | 'other';

export const GROUPS: { value: Group; label: string }[] = [
	{ value: 'physical', label: 'Physical & VLAN' },
	{ value: 'switches', label: 'Switches' },
	{ value: 'guests', label: 'Guests' },
	{ value: 'vpn', label: 'VPN' },
	{ value: 'other', label: 'Other' }
];

export type Kind = { label: string; icon: string; group: Group };

const KINDS = {
	physical: { label: 'Physical', icon: 'icon-[lucide--ethernet-port]', group: 'physical' },
	vlan: { label: 'VLAN', icon: 'icon-[lucide--tags]', group: 'physical' },
	lagg: { label: 'Aggregate', icon: 'icon-[lucide--combine]', group: 'physical' },
	switch: { label: 'Switch', icon: 'icon-[clarity--network-switch-line]', group: 'switches' },
	vm: { label: 'VM', icon: 'icon-[material-symbols--monitor-outline]', group: 'guests' },
	jail: { label: 'Jail', icon: 'icon-[hugeicons--prison]', group: 'guests' },
	wireguard: { label: 'WireGuard', icon: 'icon-[mdi--vpn]', group: 'vpn' },
	tailscale: { label: 'Tailscale', icon: 'icon-[mdi--vpn]', group: 'vpn' },
	loopback: { label: 'Loopback', icon: 'icon-[ic--baseline-loop]', group: 'other' },
	missing: { label: 'Missing', icon: 'icon-[lucide--circle-help]', group: 'other' },
	other: { label: 'Other', icon: 'icon-[lucide--network]', group: 'other' }
} satisfies Record<string, Kind>;

export function interfaceKind(iface: Iface): Kind {
	const groups = iface.groups ?? [];
	if (groups.includes('lo')) return KINDS.loopback;
	if (groups.includes('bridge')) return KINDS.switch;
	if (groups.includes('tap')) return KINDS.vm;
	if (groups.includes('epair')) return KINDS.jail;
	if (groups.includes('wg')) return KINDS.wireguard;
	if (groups.includes('tun') && iface.name.startsWith('tailscale')) return KINDS.tailscale;
	if (groups.includes('lagg')) return KINDS.lagg;
	if (iface.vlanParent) return KINDS.vlan;
	if (iface.driver) return KINDS.physical;
	return KINDS.other;
}

export const MISSING_KIND: Kind = KINDS.missing;

function guestUsing<T extends { name: string; networks?: unknown }>(
	guests: T[],
	iface: Iface,
	ignoreFirstByte: boolean
): T | undefined {
	return guests.find((guest) =>
		(guest.networks as { macObj?: { entries?: { value: string }[] | null } | null }[] | undefined)
			?.flatMap((network) => network.macObj?.entries ?? [])
			.some(
				(entry) =>
					isMACNearOrEqual(entry.value, iface.ether, ignoreFirstByte) ||
					isMACNearOrEqual(entry.value, iface.hwaddr, ignoreFirstByte)
			)
	);
}

export function interfaceOwner(iface: Iface, kind: Kind, owners: Owners): string {
	if (kind === KINDS.switch) {
		const standard = owners.switches?.standard?.find((sw) => sw.bridgeName === iface.name);
		const manual = owners.switches?.manual?.find((sw) => sw.bridge === iface.name);
		return standard?.name || manual?.name || iface.description;
	}
	if (kind === KINDS.wireguard) {
		if (iface.name === 'wgs0') return 'Server';
		const client = /^wgc(\d+)$/.exec(iface.name);
		const found = client && owners.wireguard.find((entry) => entry.id === Number(client[1]));
		return found ? found.name : '';
	}
	if (kind === KINDS.vm) return guestUsing(owners.vms, iface, true)?.name ?? '';
	if (kind === KINDS.jail) return guestUsing(owners.jails, iface, false)?.name ?? '';
	return iface.description;
}

export type Link = { label: string; tone: 'good' | 'muted' | 'warning'; speed: string };

export function interfaceLink(iface: Iface): Link {
	const flags = iface.flags.desc ?? [];
	if (!flags.includes('UP')) return { label: 'Down', tone: 'muted', speed: '' };
	if (iface.media) {
		if (iface.media.status !== 'active') {
			return { label: 'No Carrier', tone: 'warning', speed: '' };
		}
		const mbps = iface.media.speedMbps;
		const speed = mbps
			? mbps >= 1000
				? `${mbps / 1000} Gbps`
				: `${mbps} Mbps`
			: linkSpeed(iface.media.subtype);
		return { label: 'Connected', tone: 'good', speed };
	}
	return { label: 'Up', tone: 'good', speed: '' };
}

type Address = { ip: string; cidr: string; family: 'IPv4' | 'IPv6'; flags: string[] };

export function interfaceAddresses(iface: Iface): Address[] {
	const ipv4 = (iface.ipv4 ?? []).map((address): Address => {
		const prefix = ipv4NetmaskToPrefix(address.netmask);
		return {
			ip: address.ip,
			cidr: prefix === null ? address.ip : `${address.ip}/${prefix}`,
			family: 'IPv4',
			flags: []
		};
	});
	const ipv6 = (iface.ipv6 ?? []).map(
		(address): Address => ({
			ip: address.ip,
			cidr: `${address.ip}/${address.prefixLength}`,
			family: 'IPv6',
			flags: [
				address.autoConf ? 'Autoconfigured' : '',
				address.tentative ? 'Tentative' : '',
				address.duplicated ? 'Duplicate' : '',
				address.deprecated ? 'Deprecated' : '',
				address.detached ? 'Detached' : ''
			].filter(Boolean)
		})
	);
	return [...ipv4, ...ipv6].sort(
		(left, right) =>
			Number(left.ip.toLowerCase().startsWith('fe80:')) -
			Number(right.ip.toLowerCase().startsWith('fe80:'))
	);
}

export function addressKey(value: string): string | null {
	const normalized = normalizeHostAddress(value.split('/')[0]);
	return normalized && `${normalized.family}|${normalized.host}`;
}

export function remainingMs(operation: HostInterfaceL3PendingEntry): number {
	return operation.expiresInMs || Math.max(0, Date.parse(operation.deadline) - Date.now()) || 0;
}

export function addressOwners(
	interfaces: Iface[],
	rows: HostInterfaceL3Entry[],
	except: string
): Map<string, string> {
	const owners = new Map<string, string>();
	const record = (value: string, owner: string) => {
		const key = addressKey(value);
		if (key && owner !== except) owners.set(key, owner);
	};
	for (const row of rows) {
		for (const address of row.addresses) record(address.address, row.interface);
	}
	for (const iface of interfaces) {
		for (const address of iface.ipv4 ?? []) record(address.ip, iface.name);
		for (const address of iface.ipv6 ?? []) record(address.ip, iface.name);
	}
	return owners;
}

function unusableReason(cidr: string, family: 'inet' | 'inet6'): string {
	const regular = 'Use a regular host address';
	if (family === 'inet') {
		const address = new Address4(cidr);
		const [first] = address.toArray();
		const host = new Address4(address.addressMinusSuffix);
		if (host.bigInt() === 0n || first === 127 || (first >= 224 && first < 240)) return regular;
		if (host.isInSubnet(new Address4('169.254.0.0/16'))) return regular;
		if (address.subnetMask < 32 && host.bigInt() === address.startAddress().bigInt()) {
			return 'It’s the subnet’s own address';
		}
		if (address.subnetMask <= 30 && host.bigInt() === address.endAddress().bigInt()) {
			return 'It’s the subnet’s broadcast address';
		}
		return '';
	}
	const address = new Address6(cidr);
	const host = new Address6(cidr.split('/')[0]);
	if (host.bigInt() <= 1n || host.isMulticast() || host.isLinkLocal()) return regular;
	if (address.subnetMask < 128 && host.bigInt() === address.startAddress().bigInt()) {
		return 'It’s the subnet’s own address';
	}
	return '';
}

export function hostAddressProblem(value: string): string {
	const trimmed = value.trim();
	if (!trimmed) return '';
	if (/\s/.test(trimmed)) return 'Use CIDR form like 10.0.0.5/24';
	const [host, prefix, ...rest] = trimmed.split('/');
	if (rest.length || prefix === undefined || !/^(0|[1-9]\d{0,2})$/.test(prefix)) {
		return 'Use CIDR form like 10.0.0.5/24';
	}
	const normalized = normalizeHostAddress(host);
	if (!normalized) return 'It isn’t an IP address';
	if (normalized.family === 'inet' && host.includes(':'))
		return 'Write IPv4 addresses in plain form';
	const bits = Number(prefix);
	const max = normalized.family === 'inet' ? 32 : 128;
	if (bits > max) return `Use a prefix of at most ${max}`;
	return unusableReason(`${normalized.host}/${bits}`, normalized.family);
}

export type Field = 'addresses' | 'mtu' | 'metric' | 'ipv6Mode';

const FIELD_ERRORS: Record<string, [Field, string]> = {
	host_interface_l3_invalid_address: ['addresses', 'Use host addresses in CIDR form'],
	host_interface_l3_duplicate_address: ['addresses', 'An address is already in use'],
	host_interface_l3_address_in_dhcp_pool: ['addresses', 'An address is inside a DHCP range'],
	host_interface_l3_invalid_mtu: ['mtu', 'Use 68 to 65535'],
	host_interface_l3_mtu_below_ipv6_floor: ['mtu', 'Use at least 1280 while IPv6 is on'],
	host_interface_l3_child_mtu_above_parent: ['mtu', 'Use at most the parent interface’s MTU'],
	host_interface_l3_invalid_metric: ['metric', 'Use 0 to 255'],
	host_interface_l3_invalid_ipv6_mode: ['ipv6Mode', 'Choose a mode'],
	host_interface_l3_ipv6_address_with_disabled: [
		'ipv6Mode',
		'Remove the IPv6 addresses before turning IPv6 off'
	]
};

const REQUEST_ERRORS: Record<string, string> = {
	host_interface_l3_revision_mismatch:
		'The settings were changed elsewhere. Reopen them to see the latest.',
	host_interface_l3_pending_conflict: 'A change to this interface is waiting for confirmation.',
	host_interface_l3_apply_pending: 'A change to this interface is still being applied.',
	host_interface_l3_delete_pending: 'A removal is waiting for confirmation.',
	host_interface_l3_local_node_only: 'Host IP settings can only be changed on the node itself.',
	host_interface_l3_not_found: 'There are no Host IP settings for this interface.',
	host_interface_l3_confirmation_expired: 'The confirmation window ran out, so it was rolled back.',
	host_interface_l3_used_by_jail: 'A jail uses this interface directly.',
	host_interface_l3_operation_failed: 'It couldn’t be applied. The logs have details.'
};

export function fieldError(response: APIResponse): { field: Field; message: string } | null {
	const field = FIELD_ERRORS[errorCode(response)];
	return field ? { field: field[0], message: field[1] } : null;
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	const field = FIELD_ERRORS[code];
	if (field) return `${field[1]}.`;
	if (REQUEST_ERRORS[code]) return REQUEST_ERRORS[code];
	const label = hostInterfaceL3Label(code);
	if (code.startsWith('host_interface_l3_') && label !== code) return `${label}.`;
	return getAPIErrorText(response, fallback);
}
