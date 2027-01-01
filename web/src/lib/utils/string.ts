/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { sha256 as nobleSha256 } from '@noble/hashes/sha2.js';
import { customRandom, nanoid } from 'nanoid';
import isMACAddress from 'validator/lib/isMACAddress';
import isURL from 'validator/lib/isURL';
import { Mnemonic } from './vendor/mnemonic';
import { Address4, Address6 } from 'ip-address';

export function capitalizeFirstLetter(str: string, firstOnly: boolean = false): string {
	if (firstOnly) {
		return str.charAt(0).toLocaleUpperCase() + str.slice(1);
	}

	return str
		.split(' ')
		.map((word) => word.charAt(0).toLocaleUpperCase() + word.slice(1))
		.join(' ');
}

export function shortenString(str: string, maxLength: number): string {
	if (str.length <= maxLength) return str;
	return str.slice(0, maxLength) + '...';
}

export function generatePassword(): string {
	return new Mnemonic().toWords().slice(0, 6).join('-');
}

function seedRandom(seed: string): () => number {
	let h = 2166136261 >>> 0;
	for (let i = 0; i < seed.length; i++) {
		h ^= seed.charCodeAt(i);
		h = Math.imul(h, 16777619);
	}
	let state = h;

	return function () {
		state = (state * 1664525 + 1013904223) >>> 0;
		return (state >>> 0) / 4294967296;
	};
}

export function generateCHAPSecret(): string {
	return nanoid(16);
}

export function generateNanoId(seed?: string): string {
	if (seed) {
		const rng = seedRandom(seed);
		const customNanoId = customRandom('abcdefghijklmnopqrstuvwxyz', 10, (size) => {
			return new Uint8Array(size).map(() => 256 * rng());
		});

		return customNanoId();
	}

	return nanoid(10);
}

export function isValidSwitchName(name: string): boolean {
	const normalized = name.trim();
	return normalized.length > 0 && normalized.length <= 128 && /^[A-Za-z0-9_-]+$/.test(normalized);
}

export function isValidIPv4(ip: string, cidr = false): boolean {
	try {
		const parsed = new Address4(ip);
		if (!parsed.v4) return false;
		const hasCidr = parsed.parsedSubnet !== '';

		if (cidr) {
			return hasCidr && parsed.subnetMask >= 0 && parsed.subnetMask <= 32;
		}

		return !hasCidr;
	} catch {
		return false;
	}
}

export function isValidIPv6(ip: string, cidr = false): boolean {
	try {
		const parsed = new Address6(ip);
		const hasCidr = parsed.parsedSubnet !== '';
		return cidr ? hasCidr : !hasCidr;
	} catch {
		return false;
	}
}

export function isValidUnmappedIPv6(ip: string): boolean {
	if (ip.includes('%')) return false;
	try {
		const parsed = new Address6(ip);
		return parsed.parsedSubnet === '' && !parsed.isMapped4();
	} catch {
		return false;
	}
}

export function normalizeNodeIP(value: string): string | null {
	let ip = value.trim();
	if (ip.startsWith('[')) {
		if (!ip.endsWith(']') || !ip.includes(':')) return null;
		ip = ip.slice(1, -1);
	}
	if (isValidIPv4(ip)) {
		const address = new Address4(ip);
		return address.isMulticast() || address.correctForm() === '0.0.0.0' ? null : ip;
	}
	if (ip.includes('%') || !isValidIPv6(ip)) return null;
	const address = new Address6(ip);
	if (address.isUnspecified() || address.isMulticast()) return null;
	return address.isInSubnet(new Address6('fe80::/10')) ? null : ip;
}

export function nodeIPFamily(ip: string): 4 | 6 {
	return isValidIPv4(ip) || new Address6(ip).isMapped4() ? 4 : 6;
}

export function isLinkLocalIPv6(ip: string): boolean {
	try {
		const parsed = new Address6(ip);
		if (parsed.parsedSubnet !== '') return false;
		return parsed.isLinkLocal();
	} catch {
		return false;
	}
}

export function isDownloadURL(url: string): boolean {
	const cleanUrl = typeof url === 'string' ? url.trim() : '';

	const urlOpts = {
		protocols: ['http', 'https'],
		require_protocol: true,
		require_host: true,
		allow_query_components: true
	};

	if (!isURL(cleanUrl, urlOpts)) {
		return false;
	}

	try {
		const parsed = new URL(cleanUrl);
		const contentDisp = parsed.searchParams.get('response-content-disposition');

		if (contentDisp && contentDisp.toLowerCase().includes('attachment')) {
			return true;
		}

		const segments = parsed.pathname.split('/').filter(Boolean);
		const lastSegment = segments.pop();

		if (!lastSegment) return false;

		const filename = decodeURIComponent(lastSegment);

		if (/\.[a-z0-9]+$/i.test(filename)) {
			return true;
		}

		// Also accept signed/token-based download URLs (CDN presigned URLs, file sharing
		// services, etc.) where the path ends in a long opaque token with no file extension.
		if (lastSegment.length > 20 && /^[a-zA-Z0-9_-]+$/.test(lastSegment)) {
			return true;
		}

		return false;
	} catch {
		return false;
	}
}

export function isValidAbsPath(loc: string): boolean {
	return loc.length > 0 && loc.startsWith('/');
}

export function getPathParent(path: string): string {
	if (typeof path !== 'string' || !path.trim()) return '';
	const parts = path.split('/').filter(Boolean);
	parts.pop();
	return '/' + parts.join('/');
}

export function isValidVMName(name: string): boolean {
	const regex = /^[a-zA-Z0-9-_]+$/;
	return regex.test(name);
}

export function isValid9PTargetName(name: string): boolean {
	const regex = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
	return regex.test(name);
}

export function isValidMACAddress(mac: string): boolean {
	return isMACAddress(mac, { no_colons: false });
}

export function isValidUnicastMACAddress(mac: string): boolean {
	if (!isValidMACAddress(mac)) return false;
	const octets = mac.split(':').map((octet) => Number.parseInt(octet, 16));
	return (octets[0] & 1) === 0 && octets.some((octet) => octet !== 0);
}

export function isValidDUID(duid: string): boolean {
	if (typeof duid !== 'string') return false;

	const cleaned = duid.replace(/[:\s]/g, '').toLowerCase();
	if (cleaned.length < 4 || cleaned.length % 2 !== 0) return false;

	return /^[0-9a-f]+$/.test(cleaned);
}

export async function sha256(str: string, rounds: number = 1): Promise<string> {
	const encoder = new TextEncoder();
	let data = encoder.encode(str);

	for (let i = 0; i < rounds; i++) {
		data = nobleSha256(data);
	}

	const hashArray = Array.from(data);
	return hashArray.map((b) => b.toString(16).padStart(2, '0')).join('');
}

export function isReservedUsername(username: string): boolean {
	return ['root', 'admin', 'superuser'].includes(username.toLowerCase());
}

export function isValidUsername(username: string): boolean {
	if (isReservedUsername(username)) {
		return false;
	}

	const regex = /^[a-z_]([a-z0-9_-]{0,31}|[a-z0-9_-]{0,30}\$)$/;
	return regex.test(username);
}

// @wc-ignore
const EMAIL = new RegExp(
	String.raw`^(?:(?:(?:(?:[a-zA-Z]|\d|[!#\$%&'\*\+\-\/=\?\^_\x60{\|}~]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])+(?:\.([a-zA-Z]|\d|[!#\$%&'\*\+\-\/=\?\^_\x60{\|}~]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])+)*)|(?:(?:\x22)(?:(?:(?:(?:\x20|\x09)*(?:\x0d\x0a))?(?:\x20|\x09)+)?(?:(?:[\x01-\x08\x0b\x0c\x0e-\x1f\x7f]|\x21|[\x23-\x5b]|[\x5d-\x7e]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])|(?:(?:[\x01-\x09\x0b\x0c\x0d-\x7f]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}]))))*(?:(?:(?:\x20|\x09)*(?:\x0d\x0a))?(\x20|\x09)+)?(?:\x22))))@(?:(?:(?:[a-zA-Z]|\d|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])|(?:(?:[a-zA-Z]|\d|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])(?:[a-zA-Z]|\d|-|\.|~|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])*(?:[a-zA-Z]|\d|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])))\.)+(?:(?:[a-zA-Z]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])|(?:(?:[a-zA-Z]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])(?:[a-zA-Z]|\d|-|\.|~|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])*(?:[a-zA-Z]|[\u{00A0}-\u{D7FF}\u{F900}-\u{FDCF}\u{FDF0}-\u{FFEF}])))\.?$`,
	'u'
);

export function isValidEmail(email: string): boolean {
	return EMAIL.test(email) && !email.endsWith('.');
}

export function addTrackersToMagnet(uri: string): string {
	try {
		const parsed = new URL(uri);
		const knownTrackers = [
			'udp://tracker.opentrackr.org:1337/announce',
			'udp://open.demonii.com:1337/announce',
			'udp://tracker.torrent.eu.org:451/announce',
			'udp://explodie.org:6969/announce',
			'udp://open.stealth.si:80/announce',
			'udp://tracker.moeking.me:6969/announce',
			'udp://tracker1.bt.moack.co.kr:80/announce',
			'udp://tracker.bitsearch.to:1337/announce',
			'udp://tracker-udp.gbitt.info:80/announce',
			'udp://new-line.net:6969/announce'
		];

		const existing = new Set(parsed.searchParams.getAll('tr'));
		parsed.search += knownTrackers
			.filter((tracker) => !existing.has(tracker))
			.map((tracker) => `&tr=${encodeURIComponent(tracker)}`)
			.join('');
		return parsed.toString();
	} catch (e) {
		console.error('Invalid magnet URI:', e);
	}

	return uri;
}

export function isValidFileName(name: string): boolean {
	if (!name || name.trim().length === 0) return false;
	if (name.length > 255) return false;

	const invalidChars = /[\\/:*?"<>|]/;
	return !invalidChars.test(name);
}

export function generateUnicastMAC() {
	const mac = new Uint8Array(6);
	crypto.getRandomValues(mac);

	mac[0] = (mac[0] | 0x02) & 0xfe;

	return Array.from(mac)
		.map((b) => b.toString(16).padStart(2, '0'))
		.join(':');
}

export function isBoolean(value: unknown): boolean {
	return (
		typeof value === 'boolean' ||
		(typeof value === 'string' && (value === 'true' || value === 'false'))
	);
}

export function isValidPortNumber(port: number | string): boolean {
	if (typeof port === 'string') {
		const parsed = parseInt(port, 10);
		return !isNaN(parsed) && isValidPortNumber(parsed);
	}

	return port > 0 && port < 65536;
}

export function toHex(input: string): string {
	return Array.from(new TextEncoder().encode(input))
		.map((b) => b.toString(16).padStart(2, '0'))
		.join('');
}

export function isValidDHCPDomain(domain: string): boolean {
	const normalized = domain.trim();
	if (normalized === '') return true;
	if (normalized.length > 253) return false;

	const labelRegex = /^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/;
	return normalized.split('.').every((label) => labelRegex.test(label));
}

function ipToNumber(ip: string): number {
	return ip.split('.').reduce((acc, o) => acc * 256 + Number(o), 0) >>> 0;
}

export function isValidIPv4Range(startIP: string, endIP: string, subnet: string): boolean {
	if (!isValidIPv4(startIP) || !isValidIPv4(endIP) || !isValidIPv4(subnet)) {
		return false;
	}

	const start = ipToNumber(startIP);
	const end = ipToNumber(endIP);
	const subnetNum = ipToNumber(subnet);

	if (start >= end) {
		return false;
	}

	if ((start & 0xff) === 0 || (end & 0xff) === 255) {
		return false;
	}

	if ((start & subnetNum) !== start || (end & subnetNum) !== end) {
		return false;
	}

	return true;
}

function ipv6ToBigInt(ip: string): bigint | null {
	// Expand compressed IPv6 like "fd00::1" to 8 groups, then pack to BigInt
	const lower = ip.toLowerCase();

	// Split around "::"
	const parts = lower.split('::');
	if (parts.length > 2) return null;

	const left = parts[0] ? parts[0].split(':') : [];
	const right = parts.length === 2 && parts[1] ? parts[1].split(':') : [];

	// Validate hextets
	const isValidHextet = (h: string) => /^[0-9a-f]{1,4}$/.test(h);
	if (!left.every(isValidHextet) || !right.every(isValidHextet)) return null;

	// Pad missing groups if "::" present
	const missing = 8 - (left.length + right.length);
	if (missing < 0) return null;

	const full = parts.length === 2 ? [...left, ...Array(missing).fill('0'), ...right] : left;

	if (full.length !== 8) return null;

	// Build BigInt
	let val = 0n;
	for (const h of full) {
		val = (val << 16n) + BigInt(parseInt(h, 16));
	}
	return val;
}

function maskFromPrefix(prefix: number): bigint | null {
	if (prefix < 0 || prefix > 128) return null;
	const p = BigInt(prefix);
	// mask = ((1<<p) - 1) << (128 - p)
	return ((1n << p) - 1n) << (128n - p);
}

export function isValidIPv6Range(startIP: string, endIP: string, subnetCidr: string): boolean {
	const m = subnetCidr.split('/');
	if (m.length !== 2) return false;

	const netStr = m[0];
	const prefix = Number(m[1]);
	if (!Number.isInteger(prefix) || prefix < 0 || prefix > 128) return false;

	const start = ipv6ToBigInt(startIP);
	const end = ipv6ToBigInt(endIP);
	const net = ipv6ToBigInt(netStr);
	const mask = maskFromPrefix(prefix);

	if (start === null || end === null || net === null || mask === null) return false;
	if (start > end) return false;
	if ((net & ~mask) !== 0n) return false;

	const startNet = start & mask;
	const endNet = end & mask;
	if (startNet !== net || endNet !== net) return false;

	return true;
}

export function secondsToDnsmasq(seconds: number, turnInfiniteToZero: boolean = false): string {
	if (seconds === Infinity || seconds <= 0) {
		if (turnInfiniteToZero) {
			return '0';
		}

		return 'Infinite';
	}

	if (seconds % 86400 === 0) return `${seconds / 86400}d`;
	if (seconds % 3600 === 0) return `${seconds / 3600}h`;
	if (seconds % 60 === 0) return `${seconds / 60}m`;

	return `${seconds}`;
}

export function dnsmasqToSeconds(value: string): number {
	if (value === '0') {
		return 0;
	}

	const val = value.trim().toLowerCase();

	if (val === 'infinite') return 0;

	const match = val.match(/^(\d+)([smhd]?)$/);
	if (!match) throw new Error(`Invalid dnsmasq time format: ${value}`);

	const num = parseInt(match[1], 10);
	const unit = match[2] || 's';

	switch (unit) {
		case 's':
			return num;
		case 'm':
			return num * 60;
		case 'h':
			return num * 3600;
		case 'd':
			return num * 86400;
		default:
			throw new Error(`Unknown unit: ${unit}`);
	}
}

export function validateDnsmasqHostname(hostname: string): boolean {
	const regex = /^(?!.*(--|__))(?![-_])[a-zA-Z0-9-_]{1,63}(?<![-_])$/;
	return regex.test(hostname);
}

export function escapeHTML(str: string): string {
	if (!str) return '';
	return str
		.replace(/&/g, '&amp;')
		.replace(/"/g, '&quot;')
		.replace(/'/g, '&#39;')
		.replace(/</g, '&lt;')
		.replace(/>/g, '&gt;');
}

export function stringToTextDownload(content: string, filename: string) {
	const blob = new Blob([content], { type: 'text/plain' });
	const link = document.createElement('a');
	link.href = URL.createObjectURL(blob);
	link.download = filename;

	link.click();
	URL.revokeObjectURL(link.href);
}
