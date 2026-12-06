import type { APIResponse } from '$lib/types/common';
import { x25519 } from '@noble/curves/ed25519.js';

export const clientAddressesPlaceHolder = `10.210.0.2/32\nfdc7:8a97:6114::2/128`;

export interface WireGuardKeypair {
	privateKey: string;
	publicKey: string;
}

export function isValidWireGuardKey(key: string): boolean {
	if (!key) return false;
	try {
		return atob(key).length === 32;
	} catch {
		return false;
	}
}

function bytesToBase64(bytes: Uint8Array): string {
	let binary = '';
	for (let i = 0; i < bytes.length; i++) {
		binary += String.fromCharCode(bytes[i]);
	}
	return btoa(binary);
}

function randomBytes(length: number): Uint8Array {
	const bytes = new Uint8Array(length);
	crypto.getRandomValues(bytes);
	return bytes;
}

export async function generateKeypair(): Promise<WireGuardKeypair> {
	const privateKey = randomBytes(32);
	privateKey[0] &= 248;
	privateKey[31] = (privateKey[31] & 127) | 64;
	const publicKey = x25519.getPublicKey(privateKey);

	return {
		privateKey: bytesToBase64(privateKey),
		publicKey: bytesToBase64(publicKey)
	};
}

export function publicKeyFromPrivate(privateKey: string): string {
	if (!isValidWireGuardKey(privateKey)) return '';
	const bytes = Uint8Array.from(atob(privateKey), (char) => char.charCodeAt(0));
	return bytesToBase64(x25519.getPublicKey(bytes));
}

export function generatePresharedKey(): string {
	return bytesToBase64(randomBytes(32));
}

function ipv4ToInt(ip: string): number {
	return ip.split('.').reduce((acc, octet) => ((acc << 8) | parseInt(octet)) >>> 0, 0) >>> 0;
}

function intToIPv4(n: number): string {
	return [(n >>> 24) & 0xff, (n >>> 16) & 0xff, (n >>> 8) & 0xff, n & 0xff].join('.');
}

function expandIPv6(ip: string): string {
	if (ip.includes('::')) {
		const [left, right] = ip.split('::');
		const leftParts = left ? left.split(':') : [];
		const rightParts = right ? right.split(':') : [];
		const missing = 8 - leftParts.length - rightParts.length;
		const middle = Array(missing).fill('0000');
		return [...leftParts, ...middle, ...rightParts].map((p) => p.padStart(4, '0')).join(':');
	}
	return ip
		.split(':')
		.map((p) => p.padStart(4, '0'))
		.join(':');
}

function ipv6ToBigInt(ip: string): bigint {
	return BigInt('0x' + expandIPv6(ip).replace(/:/g, ''));
}

function bigIntToIPv6(n: bigint): string {
	const hex = n.toString(16).padStart(32, '0');
	const groups = (hex.match(/.{4}/g) as string[]).map((g) => parseInt(g, 16));

	// Find the longest run of consecutive zero groups for :: compression
	let bestStart = -1,
		bestLen = 0,
		curStart = -1,
		curLen = 0;
	for (let i = 0; i <= groups.length; i++) {
		if (i < groups.length && groups[i] === 0) {
			if (curStart === -1) {
				curStart = i;
				curLen = 0;
			}
			curLen++;
		} else {
			if (curLen > bestLen) {
				bestStart = curStart;
				bestLen = curLen;
			}
			curStart = -1;
			curLen = 0;
		}
	}

	if (bestLen < 2) {
		return groups.map((g) => g.toString(16)).join(':');
	}

	const before = groups
		.slice(0, bestStart)
		.map((g) => g.toString(16))
		.join(':');
	const after = groups
		.slice(bestStart + bestLen)
		.map((g) => g.toString(16))
		.join(':');
	return `${before}::${after}`;
}

import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';

// Returns the network CIDRs derived from the server's interface addresses.
// e.g. 10.10.0.1/24 → 10.10.0.0/24, fd00::1/64 → fd00::/64
export function getWireGuardSubnets(server: WireGuardServer): string[] {
	return server.addresses.map((addr) => {
		const [ip, prefixStr] = addr.split('/');
		const prefix = parseInt(prefixStr);
		if (ip.includes(':')) {
			const big = ipv6ToBigInt(ip);
			const hostBits = BigInt(128 - prefix);
			const mask = (1n << hostBits) - 1n;
			const network = big & ~mask;
			return `${bigIntToIPv6(network)}/${prefix}`;
		} else {
			const int = ipv4ToInt(ip);
			const shift = 32 - prefix;
			const mask = shift === 32 ? 0 : (0xffffffff << shift) >>> 0;
			const network = (int & mask) >>> 0;
			return `${intToIPv4(network)}/${prefix}`;
		}
	});
}

export function generatePeerConfig(
	server: WireGuardServer,
	peer: WireGuardServerPeer,
	dns: string[],
	endpoint: string,
	allowedIPs: string[],
	persistentKeepalive: boolean = false
): string {
	const lines: string[] = [
		'[Interface]',
		`PrivateKey = ${peer.privateKey}`,
		`Address = ${peer.clientIPs.join(', ')}`
	];

	if (dns.length > 0) {
		lines.push(`DNS = ${dns.join(', ')}`);
	}

	lines.push('', '[Peer]', `PublicKey = ${server.publicKey}`);

	if (peer.preSharedKey) {
		lines.push(`PresharedKey = ${peer.preSharedKey}`);
	}

	if (endpoint) {
		lines.push(`Endpoint = ${endpoint}`);
	}

	lines.push(`AllowedIPs = ${allowedIPs.join(', ') || '0.0.0.0/0, ::/0'}`);

	if (persistentKeepalive) {
		lines.push('PersistentKeepalive = 25');
	}

	return lines.join('\n');
}

export function generateNextClientIPs(server: WireGuardServer): string[] {
	const usedIPv4 = new Set<number>();
	const usedIPv6 = new Set<string>();

	for (const peer of server.peers) {
		for (const clientIP of peer.clientIPs) {
			const [ip] = clientIP.split('/');
			if (ip.includes(':')) {
				try {
					usedIPv6.add(ipv6ToBigInt(ip).toString());
				} catch {
					/* skip */
				}
			} else {
				usedIPv4.add(ipv4ToInt(ip));
			}
		}
	}

	const result: string[] = [];

	for (const addr of server.addresses) {
		const [ip, prefixStr] = addr.split('/');
		const prefix = parseInt(prefixStr);

		if (ip.includes(':')) {
			const serverBig = ipv6ToBigInt(ip);
			usedIPv6.add(serverBig.toString());
			const hostBits = BigInt(128 - prefix);
			const mask = (1n << hostBits) - 1n;
			const network = serverBig & ~mask;
			let candidate = network + 1n;
			const max = network | mask;
			while (candidate < max) {
				if (!usedIPv6.has(candidate.toString())) {
					result.push(`${bigIntToIPv6(candidate)}/128`);
					break;
				}
				candidate++;
			}
		} else {
			const serverInt = ipv4ToInt(ip);
			usedIPv4.add(serverInt);
			const shift = 32 - prefix;
			const mask = shift === 32 ? 0 : (0xffffffff << shift) >>> 0;
			const network = (serverInt & mask) >>> 0;
			const broadcast = (network | (~mask >>> 0)) >>> 0;
			let candidate = (network + 1) >>> 0;
			while (candidate < broadcast) {
				if (!usedIPv4.has(candidate)) {
					result.push(`${intToIPv4(candidate)}/32`);
					break;
				}
				candidate = (candidate + 1) >>> 0;
			}
		}
	}

	return result;
}

const errorMessages: Record<string, string> = {
	wireguard_port_used_by_client: 'A WireGuard client already listens on that port.',
	wireguard_server_addresses_exclude_peers:
		'Some peers’ addresses don’t fit the new server addresses.',
	wireguard_peer_name_conflict: 'Another peer already has that name.',
	wireguard_peer_client_ip_conflict: 'Another peer already uses one of those addresses.',
	wireguard_peer_client_ip_outside_server_network:
		'Peer addresses must be inside the server’s networks.',
	wireguard_peer_client_ip_includes_server_address:
		'Peer addresses can’t include the server’s own address.',
	wireguard_peer_client_ip_route_conflict:
		'Another interface already routes one of the peer’s addresses.',
	wireguard_peer_routable_ip_route_conflict:
		'Another interface already routes one of the peer’s routed networks.',
	wireguard_client_route_conflict: 'Another interface already routes one of the allowed IPs.',
	wireguard_client_listen_port_used_by_server: 'The WireGuard server already listens on that port.',
	wireguard_client_listen_port_conflict: 'Another WireGuard client already listens on that port.'
};

export function wireGuardErrorText(response: APIResponse, fallback: string): string {
	const code = typeof response.error === 'string' ? response.error.trim() : '';
	return errorMessages[code] ?? (response.message || fallback);
}
