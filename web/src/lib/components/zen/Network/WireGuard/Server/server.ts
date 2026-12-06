/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type {
	WireGuardServerPeerRequest,
	WireGuardServerRequest
} from '$lib/api/network/wireguard';
import type { APIResponse } from '$lib/types/common';
import type { Iface } from '$lib/types/network/iface';
import type { SwitchList } from '$lib/types/network/switch';
import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';
import { getAPIErrorText } from '$lib/utils/http';
import { randomPrivateIPv4Range, randomPrivateIPv6Range } from '$lib/utils/inet';
import { generateNextClientIPs, isValidWireGuardKey } from '$lib/utils/network/wireguard';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { formatDistanceToNowStrict } from 'date-fns';
import { errorCode } from '../../../Shares/shared';

export type ServerData = {
	hostname: string;
	server: WireGuardServer | APIResponse;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: { interfaces: boolean; switches: boolean };
};

export const NOT_SET_UP = 'wireguard_server_not_initialized';
export const SERVICE_OFF = 'wireguard_service_disabled';

export function lines(value: string): string[] {
	return value
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

export function networkIssue(values: string[]): string {
	const bad = values.find((value) => !isValidIPv4(value, true) && !isValidIPv6(value, true));
	return bad ? `${bad} isn’t a network like 10.0.0.2/32` : '';
}

export function keyIssue(value: string): string {
	return value.trim() && !isValidWireGuardKey(value.trim()) ? 'It isn’t a WireGuard key' : '';
}

export type SettingsDraft = {
	port: string;
	mtu: string;
	addresses: string;
	privateKey: string;
	allowWireGuardPort: boolean;
	masqueradeIPv4Interface: string;
	masqueradeIPv6Interface: string;
};

export type SettingsField =
	| 'port'
	| 'mtu'
	| 'addresses'
	| 'privateKey'
	| 'masqueradeIPv4Interface'
	| 'masqueradeIPv6Interface';

export function settingsDraft(server?: WireGuardServer): SettingsDraft {
	return {
		port: String(server?.port ?? 51820),
		mtu: String(server?.mtu ?? 1420),
		addresses: server
			? server.addresses.join('\n')
			: `${randomPrivateIPv4Range()}\n${randomPrivateIPv6Range()}`,
		privateKey: '',
		allowWireGuardPort: server?.allowWireGuardPort ?? true,
		masqueradeIPv4Interface: server?.masqueradeIPv4Interface ?? '',
		masqueradeIPv6Interface: server?.masqueradeIPv6Interface ?? ''
	};
}

export function settingsRequest(draft: SettingsDraft): WireGuardServerRequest {
	const privateKey = draft.privateKey.trim();
	return {
		port: Number(draft.port),
		mtu: Number(draft.mtu),
		addresses: lines(draft.addresses),
		...(privateKey ? { privateKey } : {}),
		allowWireGuardPort: draft.allowWireGuardPort,
		masqueradeIPv4Interface: draft.masqueradeIPv4Interface,
		masqueradeIPv6Interface: draft.masqueradeIPv6Interface
	};
}

export function settingsProblems(draft: SettingsDraft): Partial<Record<SettingsField, string>> {
	const port = Number(draft.port);
	const mtu = Number(draft.mtu);
	const addresses = lines(draft.addresses);
	const hasIPv4 = addresses.some((value) => isValidIPv4(value, true));
	const hasIPv6 = addresses.some((value) => isValidIPv6(value, true));
	return {
		port: !draft.port.trim()
			? 'Required'
			: !Number.isInteger(port) || port < 1 || port > 65535
				? 'Use 1–65535'
				: '',
		mtu: !draft.mtu.trim()
			? 'Required'
			: !Number.isInteger(mtu) || mtu < 576 || mtu > 9000
				? 'Use 576–9000'
				: hasIPv6 && mtu < 1280
					? 'IPv6 needs at least 1280'
					: '',
		addresses: addresses.length === 0 ? 'Required' : networkIssue(addresses),
		privateKey: keyIssue(draft.privateKey),
		masqueradeIPv4Interface:
			draft.masqueradeIPv4Interface && !hasIPv4 ? 'Add an IPv4 address first' : '',
		masqueradeIPv6Interface:
			draft.masqueradeIPv6Interface && !hasIPv6 ? 'Add an IPv6 address first' : ''
	};
}

export const SETTINGS_ERRORS: Record<string, { field: SettingsField; message: string }> = {
	wireguard_invalid_port: { field: 'port', message: 'Use 1–65535' },
	wireguard_port_already_in_use: { field: 'port', message: 'Another program is using it' },
	wireguard_port_used_by_client: { field: 'port', message: 'A WireGuard client listens on it' },
	wireguard_invalid_mtu: { field: 'mtu', message: 'Use 576–9000' },
	wireguard_ipv6_mtu_too_small: { field: 'mtu', message: 'IPv6 needs at least 1280' },
	wireguard_addresses_required: { field: 'addresses', message: 'Required' },
	wireguard_invalid_address: { field: 'addresses', message: 'One of them isn’t a network' },
	wireguard_server_addresses_exclude_peers: {
		field: 'addresses',
		message: 'Some peers’ addresses don’t fit them'
	},
	wireguard_invalid_private_key: { field: 'privateKey', message: 'It isn’t a WireGuard key' },
	wireguard_masquerade_ipv4_requires_server_ipv4_cidr: {
		field: 'masqueradeIPv4Interface',
		message: 'Add an IPv4 address first'
	},
	wireguard_masquerade_ipv6_requires_server_ipv6_cidr: {
		field: 'masqueradeIPv6Interface',
		message: 'Add an IPv6 address first'
	}
};

export type PeerDraft = {
	name: string;
	enabled: boolean;
	persistentKeepalive: boolean;
	clientIPs: string;
	routableIPs: string;
	routeIPs: boolean;
	privateKey: string;
	preSharedKey: string;
};

export type PeerField = 'name' | 'clientIPs' | 'routableIPs' | 'privateKey' | 'preSharedKey';

export function peerDraft(server: WireGuardServer, peer?: WireGuardServerPeer): PeerDraft {
	return {
		name: peer?.name ?? '',
		enabled: peer?.enabled ?? true,
		persistentKeepalive: peer?.persistentKeepalive ?? false,
		clientIPs: (peer?.clientIPs ?? generateNextClientIPs(server)).join('\n'),
		routableIPs: (peer?.routableIPs ?? []).join('\n'),
		routeIPs: peer?.routeIPs ?? true,
		privateKey: peer?.privateKey ?? '',
		preSharedKey: peer?.preSharedKey ?? ''
	};
}

export function peerRequest(draft: PeerDraft): WireGuardServerPeerRequest {
	const privateKey = draft.privateKey.trim();
	return {
		name: draft.name.trim(),
		enabled: draft.enabled,
		persistentKeepalive: draft.persistentKeepalive,
		...(privateKey ? { privateKey } : {}),
		preSharedKey: draft.preSharedKey.trim(),
		clientIPs: lines(draft.clientIPs),
		routableIPs: lines(draft.routableIPs),
		routeIPs: draft.routeIPs
	};
}

export function peerProblems(
	draft: PeerDraft,
	peers: WireGuardServerPeer[],
	id?: number
): Partial<Record<PeerField, string>> {
	const name = draft.name.trim();
	const clientIPs = lines(draft.clientIPs);
	const routableIPs = lines(draft.routableIPs);
	return {
		name: !name
			? 'Required'
			: new TextEncoder().encode(name).length > 128
				? 'Use at most 128 bytes'
				: peers.some((peer) => peer.id !== id && peer.name.toLowerCase() === name.toLowerCase())
					? 'Another peer has this name'
					: '',
		clientIPs:
			clientIPs.length === 0
				? 'Required'
				: clientIPs.length > 256
					? 'Use at most 256'
					: networkIssue(clientIPs),
		routableIPs: routableIPs.length > 256 ? 'Use at most 256' : networkIssue(routableIPs),
		privateKey: keyIssue(draft.privateKey),
		preSharedKey: keyIssue(draft.preSharedKey)
	};
}

export const PEER_ERRORS: Record<string, { field: PeerField; message: string }> = {
	wireguard_peer_name_required: { field: 'name', message: 'Required' },
	wireguard_peer_name_too_long: { field: 'name', message: 'Use at most 128 bytes' },
	wireguard_peer_name_conflict: { field: 'name', message: 'Another peer has this name' },
	wireguard_peer_client_ips_required: { field: 'clientIPs', message: 'Required' },
	wireguard_peer_too_many_client_ips: { field: 'clientIPs', message: 'Use at most 256' },
	wireguard_peer_client_ip_outside_server_network: {
		field: 'clientIPs',
		message: 'Use addresses inside the server’s networks'
	},
	wireguard_peer_client_ip_includes_server_address: {
		field: 'clientIPs',
		message: 'One of them is the server’s own address'
	},
	wireguard_peer_client_ip_conflict: {
		field: 'clientIPs',
		message: 'Another peer already uses one of them'
	},
	wireguard_peer_client_ip_route_conflict: {
		field: 'clientIPs',
		message: 'Already routed elsewhere'
	},
	wireguard_peer_too_many_routable_ips: { field: 'routableIPs', message: 'Use at most 256' },
	wireguard_peer_routable_ip_route_conflict: {
		field: 'routableIPs',
		message: 'Already routed elsewhere'
	},
	wireguard_peer_allowed_ip_conflict: {
		field: 'routableIPs',
		message: 'Another peer already has one of these'
	},
	wireguard_invalid_peer_private_key: { field: 'privateKey', message: 'It isn’t a WireGuard key' },
	wireguard_peer_public_key_conflict: {
		field: 'privateKey',
		message: 'Another peer uses this key'
	},
	wireguard_invalid_peer_preshared_key: {
		field: 'preSharedKey',
		message: 'It isn’t a WireGuard key'
	}
};

const MESSAGES: Record<string, string> = {
	[SERVICE_OFF]: 'WireGuard is off on this node.',
	[NOT_SET_UP]: 'The server no longer exists.',
	wireguard_server_peer_not_found: 'The peer no longer exists.',
	wireguard_server_already_initialized: 'This node already has a server.',
	wireguard_invalid_masquerade_interface: 'That masquerade interface isn’t valid.',
	wireguard_masquerade_interface_cannot_be_server: 'The server can’t masquerade through itself.',
	wireguard_masquerade_interface_not_found: 'That masquerade interface no longer exists.',
	wireguard_filtered_standard_switch_l2_only:
		'That switch is layer 2 only; masquerade through its host VLAN.',
	wireguard_invalid_peer_cidr: 'One of the networks isn’t valid.',
	wireguard_peer_cidr_too_long: 'One of the networks is too long.'
};

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (MESSAGES[code]) return MESSAGES[code];
	if (/^[a-z0-9_]+$/.test(code)) return fallback;
	return getAPIErrorText(response, fallback);
}

export type EndpointChoice = { value: string; label: string; detail: string };

export function hostPort(host: string, port: number): string {
	return host.includes(':') && !host.startsWith('[') ? `[${host}]:${port}` : `${host}:${port}`;
}

export function interfaceEndpoints(
	interfaces: Iface[],
	labels: Map<string, string>,
	port: number,
	preferred: string[]
): EndpointChoice[] {
	const labelOf = (iface: Iface) => labels.get(iface.name) ?? (iface.description || iface.name);
	const rank = (iface: Iface) => (preferred.includes(iface.name) ? 0 : 1);
	return interfaces
		.filter(
			(iface) =>
				!iface.name.startsWith('lo') && iface.name !== 'wgs0' && !/^wgc\d+$/.test(iface.name)
		)
		.sort(
			(a, b) =>
				rank(a) - rank(b) || labelOf(a).localeCompare(labelOf(b), undefined, { numeric: true })
		)
		.flatMap((iface) => {
			const label = labelOf(iface);
			const detail = label === iface.name ? '' : iface.name;
			const ips = [
				...(iface.ipv4 ?? [])
					.filter((address) => !/^(127|169\.254)\./.test(address.ip))
					.map((address) => address.ip),
				...(iface.ipv6 ?? [])
					.filter(
						(address) =>
							!/^(::1$|fe[89ab])/i.test(address.ip) &&
							!address.deprecated &&
							!address.detached &&
							!address.tentative &&
							!address.duplicated
					)
					.map((address) => address.ip)
			];
			return ips.map((ip) => ({ value: hostPort(ip, port), label, detail }));
		});
}

export function peerStatus(peer: WireGuardServerPeer): {
	label: string;
	tone: 'good' | 'idle' | 'off';
} {
	if (!peer.enabled) return { label: 'Disabled', tone: 'off' };
	const at = Date.parse(peer.lastHandshake);
	if (Number.isNaN(at) || at <= 0) return { label: 'Never Connected', tone: 'idle' };
	if (Date.now() - at < 180_000) return { label: 'Connected', tone: 'good' };
	return { label: `Seen ${formatDistanceToNowStrict(at)} ago`, tone: 'idle' };
}
