/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { WireGuardClientRequest } from '$lib/api/network/wireguard';
import type { APIResponse } from '$lib/types/common';
import type { WireGuardClient } from '$lib/types/network/wireguard';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidWireGuardKey, publicKeyFromPrivate } from '$lib/utils/network/wireguard';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { formatDistanceToNowStrict } from 'date-fns';
import { errorCode } from '../../../Shares/shared';
import { keyIssue, lines, networkIssue, SERVICE_OFF } from '../Server/server';

export type ClientsData = {
	hostname: string;
	clients: WireGuardClient[] | APIResponse;
};

export const NOT_FOUND = 'wireguard_client_not_found';

function hostIssue(value: string): string {
	const host = value.trim().replace(/^\[(.*)\]$/, '$1');
	if (!host) return 'Required';
	if (isValidIPv4(host) || isValidIPv6(host)) return '';
	const labels = host.replace(/\.$/, '').split('.');
	const valid = labels.every((label) =>
		/^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/.test(label)
	);
	if (!valid || /^\d+$/.test(labels[labels.length - 1])) return 'Use a host name or an IP address';
	return '';
}

function wholeNumber(value: string, min: number, max: number): number | null {
	const trimmed = value.trim();
	if (!/^\d+$/.test(trimmed)) return null;
	const number = Number(trimmed);
	return number >= min && number <= max ? number : null;
}

export type ClientDraft = {
	name: string;
	enabled: boolean;
	endpointHost: string;
	endpointPort: string;
	listenPort: string;
	privateKey: string;
	peerPublicKey: string;
	preSharedKey: string;
	allowedIPs: string;
	addresses: string;
	routeAllowedIPs: boolean;
	persistentKeepalive: boolean;
	mtu: string;
	metric: string;
	fib: string;
};

export type ClientField =
	| 'name'
	| 'endpointHost'
	| 'endpointPort'
	| 'listenPort'
	| 'privateKey'
	| 'peerPublicKey'
	| 'preSharedKey'
	| 'allowedIPs'
	| 'addresses'
	| 'mtu'
	| 'metric'
	| 'fib';

export function clientDraft(client?: WireGuardClient): ClientDraft {
	return {
		name: client?.name ?? '',
		enabled: client?.enabled ?? true,
		endpointHost: client?.endpointHost ?? '',
		endpointPort: String(client?.endpointPort ?? 51820),
		listenPort: client?.listenPort ? String(client.listenPort) : '',
		privateKey: client?.privateKey ?? '',
		peerPublicKey: client?.peerPublicKey ?? '',
		preSharedKey: client?.preSharedKey ?? '',
		allowedIPs: (client?.allowedIPs ?? []).join('\n'),
		addresses: (client?.addresses ?? []).join('\n'),
		routeAllowedIPs: client?.routeAllowedIPs ?? true,
		persistentKeepalive: client?.persistentKeepalive ?? true,
		mtu: String(client?.mtu ?? 1280),
		metric: String(client?.metric ?? 0),
		fib: String(client?.fib ?? 0)
	};
}

export function clientRequest(draft: ClientDraft): WireGuardClientRequest {
	return {
		name: draft.name.trim(),
		enabled: draft.enabled,
		endpointHost: draft.endpointHost.trim().replace(/^\[(.*)\]$/, '$1'),
		endpointPort: Number(draft.endpointPort),
		listenPort: Number(draft.listenPort || 0),
		privateKey: draft.privateKey.trim(),
		peerPublicKey: draft.peerPublicKey.trim(),
		preSharedKey: draft.preSharedKey.trim(),
		allowedIPs: lines(draft.allowedIPs),
		addresses: lines(draft.addresses),
		routeAllowedIPs: draft.routeAllowedIPs,
		persistentKeepalive: draft.persistentKeepalive,
		mtu: Number(draft.mtu),
		metric: Number(draft.metric),
		fib: Number(draft.fib)
	};
}

export function fullTunnels(allowedIPs: string[], routed: boolean): { v4: boolean; v6: boolean } {
	const everything = (cidr: string) => Number(cidr.split('/')[1]) === 0;
	return {
		v4: routed && allowedIPs.some((cidr) => isValidIPv4(cidr, true) && everything(cidr)),
		v6: routed && allowedIPs.some((cidr) => isValidIPv6(cidr, true) && everything(cidr))
	};
}

function sharesFullTunnelTable(
	draft: ClientDraft,
	clients: WireGuardClient[],
	id?: number
): boolean {
	const mine = fullTunnels(lines(draft.allowedIPs), draft.routeAllowedIPs);
	if (!draft.enabled || (!mine.v4 && !mine.v6)) return false;
	return clients.some((client) => {
		if (client.id === id || !client.enabled || String(client.fib) !== draft.fib.trim())
			return false;
		const theirs = fullTunnels(client.allowedIPs, client.routeAllowedIPs);
		return (mine.v4 && theirs.v4) || (mine.v6 && theirs.v6);
	});
}

export function freeFIB(clients: WireGuardClient[], fibs: number, id?: number): number {
	const used = new Set(clients.filter((client) => client.id !== id).map((client) => client.fib));
	for (let fib = 1; fib < fibs; fib++) {
		if (!used.has(fib)) return fib;
	}
	return Math.min(1, fibs - 1);
}

export function clientProblems(
	draft: ClientDraft,
	clients: WireGuardClient[],
	fibs: number,
	id?: number
): Partial<Record<ClientField, string>> {
	const name = draft.name.trim();
	const allowedIPs = lines(draft.allowedIPs);
	const addresses = lines(draft.addresses);
	const listenPort = draft.listenPort.trim() ? wholeNumber(draft.listenPort, 0, 65535) : 0;
	const mtu = wholeNumber(draft.mtu, 576, 9000);
	const fib = wholeNumber(draft.fib, 0, Math.max(0, fibs - 1));
	const tunnels = fullTunnels(allowedIPs, draft.routeAllowedIPs);
	const ownPublicKey = isValidWireGuardKey(draft.privateKey.trim())
		? publicKeyFromPrivate(draft.privateKey.trim())
		: '';
	return {
		name: !name
			? 'Required'
			: new TextEncoder().encode(name).length > 128
				? 'Use at most 128 bytes'
				: clients.some((client) => client.id !== id && client.name === name)
					? 'Another client has this name'
					: '',
		endpointHost: hostIssue(draft.endpointHost),
		endpointPort: !draft.endpointPort.trim()
			? 'Required'
			: wholeNumber(draft.endpointPort, 1, 65535) === null
				? 'Use 1–65535'
				: '',
		listenPort:
			listenPort === null
				? 'Use 1–65535, or leave it empty'
				: listenPort &&
					  clients.some((client) => client.id !== id && client.listenPort === listenPort)
					? 'Another client listens on it'
					: '',
		privateKey: draft.privateKey.trim() ? keyIssue(draft.privateKey) : 'Required',
		peerPublicKey: !draft.peerPublicKey.trim()
			? 'Required'
			: keyIssue(draft.peerPublicKey) ||
				(draft.peerPublicKey.trim() === ownPublicKey ? 'It’s this client’s own key' : ''),
		preSharedKey: keyIssue(draft.preSharedKey),
		allowedIPs: allowedIPs.length === 0 ? 'Required' : networkIssue(allowedIPs),
		addresses: addresses.length === 0 ? 'Required' : networkIssue(addresses),
		mtu: !draft.mtu.trim()
			? 'Required'
			: mtu === null
				? 'Use 576–9000'
				: mtu < 1280 && addresses.some((cidr) => cidr.includes(':'))
					? 'IPv6 needs at least 1280'
					: '',
		metric: !draft.metric.trim()
			? 'Required'
			: wholeNumber(draft.metric, 0, 2 ** 31) === null
				? 'Use a whole number'
				: '',
		fib: !draft.fib.trim()
			? 'Required'
			: fib === null
				? `Use 0–${Math.max(0, fibs - 1)}`
				: (tunnels.v4 || tunnels.v6) && fib === 0
					? 'A full tunnel needs its own table'
					: sharesFullTunnelTable(draft, clients, id)
						? 'Another full tunnel uses this table'
						: ''
	};
}

export function parseConfig(text: string): Partial<ClientDraft> {
	const draft: Partial<ClientDraft> = {};
	let section = '';
	for (const raw of text.split('\n')) {
		const line = raw.trim();
		if (!line || line.startsWith('#') || line.startsWith(';')) continue;
		if (line.startsWith('[')) {
			section = line.toLowerCase();
			continue;
		}
		const index = line.indexOf('=');
		if (index < 0) continue;
		const key = line.slice(0, index).trim().toLowerCase();
		const value = line.slice(index + 1).trim();
		const list = value
			.split(',')
			.map((part) => part.trim())
			.filter(Boolean)
			.join('\n');
		if (section === '[interface]') {
			if (key === 'privatekey') draft.privateKey = value;
			if (key === 'address') draft.addresses = list;
			if (key === 'listenport') draft.listenPort = value;
			if (key === 'mtu') draft.mtu = value;
		} else if (section === '[peer]') {
			if (key === 'publickey') draft.peerPublicKey = value;
			if (key === 'presharedkey') draft.preSharedKey = value;
			if (key === 'allowedips') draft.allowedIPs = list;
			if (key === 'persistentkeepalive')
				draft.persistentKeepalive = value !== '0' && value !== 'off';
			if (key === 'endpoint') {
				const colon = value.lastIndexOf(':');
				if (colon > 0) {
					draft.endpointHost = value.slice(0, colon).replace(/^\[(.*)\]$/, '$1');
					draft.endpointPort = value.slice(colon + 1);
				}
			}
		}
	}
	return draft;
}

export const CLIENT_ERRORS: Record<string, { field: ClientField; message: string }> = {
	wireguard_client_name_required: { field: 'name', message: 'Required' },
	wireguard_client_name_too_long: { field: 'name', message: 'Use at most 128 bytes' },
	wireguard_client_name_conflict: { field: 'name', message: 'Another client has this name' },
	wireguard_endpoint_host_required: { field: 'endpointHost', message: 'Required' },
	invalid_wireguard_endpoint_host: {
		field: 'endpointHost',
		message: 'Use a host name or an IP address'
	},
	wireguard_endpoint_host_too_long: { field: 'endpointHost', message: 'It’s too long' },
	wireguard_client_endpoint_unresolved: {
		field: 'endpointHost',
		message: 'It doesn’t resolve to an address'
	},
	wireguard_endpoint_port_invalid: { field: 'endpointPort', message: 'Use 1–65535' },
	invalid_wireguard_listen_port: { field: 'listenPort', message: 'Use 1–65535' },
	wireguard_client_listen_port_used_by_server: {
		field: 'listenPort',
		message: 'The WireGuard server listens on it'
	},
	wireguard_client_listen_port_conflict: {
		field: 'listenPort',
		message: 'Another client listens on it'
	},
	wireguard_client_listen_port_in_use: {
		field: 'listenPort',
		message: 'Another program is using it'
	},
	wireguard_client_private_key_required: { field: 'privateKey', message: 'Required' },
	invalid_wireguard_private_key: { field: 'privateKey', message: 'It isn’t a WireGuard key' },
	wireguard_peer_public_key_required: { field: 'peerPublicKey', message: 'Required' },
	invalid_wireguard_peer_public_key: {
		field: 'peerPublicKey',
		message: 'It isn’t a WireGuard key'
	},
	wireguard_client_peer_key_is_own: {
		field: 'peerPublicKey',
		message: 'It’s this client’s own key'
	},
	invalid_wireguard_psk: { field: 'preSharedKey', message: 'It isn’t a WireGuard key' },
	wireguard_allowed_ips_required: { field: 'allowedIPs', message: 'Required' },
	wireguard_client_too_many_allowed_ips: { field: 'allowedIPs', message: 'Use at most 256' },
	wireguard_client_route_conflict: { field: 'allowedIPs', message: 'Already routed elsewhere' },
	wireguard_addresses_required: { field: 'addresses', message: 'Required' },
	wireguard_client_too_many_addresses: { field: 'addresses', message: 'Use at most 256' },
	invalid_wireguard_mtu: { field: 'mtu', message: 'Use 576–9000' },
	wireguard_ipv6_mtu_too_small: { field: 'mtu', message: 'IPv6 needs at least 1280' },
	invalid_wireguard_fib: { field: 'fib', message: 'This node doesn’t have that table' },
	wireguard_client_full_tunnel_requires_fib: {
		field: 'fib',
		message: 'A full tunnel needs its own table'
	},
	wireguard_client_full_tunnel_fib_conflict: {
		field: 'fib',
		message: 'Another full tunnel uses this table'
	}
};

const MESSAGES: Record<string, string> = {
	[SERVICE_OFF]: 'WireGuard is off on this node.',
	[NOT_FOUND]: 'The client no longer exists.',
	invalid_wireguard_cidr: 'One of the networks isn’t valid.',
	wireguard_client_cidr_too_long: 'One of the networks is too long.'
};

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (MESSAGES[code]) return MESSAGES[code];
	if (CLIENT_ERRORS[code]) return `${CLIENT_ERRORS[code].message}.`;
	if (code.startsWith('wireguard_client_in_use_by_'))
		return 'Something on this node still uses it.';
	if (/^[a-z0-9_]+$/.test(code)) return fallback;
	return getAPIErrorText(response, fallback);
}

export function clientStatus(client: WireGuardClient): {
	label: string;
	tone: 'good' | 'idle' | 'bad' | 'off';
} {
	if (!client.enabled) return { label: 'Disabled', tone: 'off' };
	if (client.runtimeState === 'missing' || client.runtimeState === 'error') {
		return { label: 'Down', tone: 'bad' };
	}
	const at = Date.parse(client.lastHandshake);
	if (Number.isNaN(at) || at <= 0) return { label: 'Never Connected', tone: 'idle' };
	if (Date.now() - at < 180_000) return { label: 'Connected', tone: 'good' };
	return { label: `Seen ${formatDistanceToNowStrict(at)} ago`, tone: 'idle' };
}
