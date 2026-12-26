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
import type { ActiveDirectory, KerberosKeytab, KerberosRealm } from '$lib/types/directory-services';
import { formatDirectoryServiceError } from '$lib/utils/directory-services';
import { getAPIErrorText } from '$lib/utils/http';

const memory = new Map<string, unknown>();

export function recall<T>(page: string, hostname: string): T | null {
	return (memory.get(`${page}:${hostname}`) as T | undefined) ?? null;
}

export function remember<T>(page: string, hostname: string, value: T) {
	memory.set(`${page}:${hostname}`, value);
}

export function adHref(hostname: string): string {
	return `/${hostname}/directory-services/active-directory`;
}

export function nfsHref(hostname: string): string {
	return `/${hostname}/storage/nfs/settings`;
}

const PREFIX =
	/^(?:(?:invalid_directory_service_config|directory_service_(?:entry_not_found|entry_in_use|operation_in_progress|unavailable)):\s*)+/;

export function rawError(response: APIResponse): string {
	return getAPIErrorText(response).trim().replace(PREFIX, '');
}

export function readable(response: APIResponse): string {
	return formatDirectoryServiceError(getAPIErrorText(response));
}

export function lines(text: string): string[] {
	return text
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

const NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$/;
const HOST = /^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$/;

export function realmProblem(value: string, realms: KerberosRealm[], id: number | null): string {
	const realm = value.trim().toUpperCase();
	if (!realm) return 'Required';
	if (!NAME.test(realm)) return 'Letters, digits, dots, dashes and underscores';
	if (realms.some((entry) => entry.id !== id && entry.realm.toUpperCase() === realm)) {
		return 'There’s already a realm by this name';
	}
	return '';
}

function ipv6(host: string): boolean {
	try {
		new URL(`http://[${host}]/`);
		return true;
	} catch {
		return false;
	}
}

function validServer(value: string): boolean {
	let host = value;
	if (value.includes(':')) {
		const match = /^(?:\[([^\]]+)\]|([^:[\]]+)):([+-]?\d+)$/.exec(value);
		if (!match) return false;
		host = match[1] ?? match[2];
		const port = Number(match[3]);
		if (port < 1 || port > 65535) return false;
	}
	return HOST.test(host) || ipv6(host);
}

export function serversProblem(text: string): string {
	const list = lines(text);
	if (list.length > 32) return 'Up to 32 servers';
	const bad = list.find((server) => !validServer(server));
	return bad ? `${bad} isn’t a valid server` : '';
}

export type Use = { label: string; note: string; nfs?: boolean };

export function realmUse(realm: KerberosRealm, ad: ActiveDirectory | null): Use | null {
	return ad?.realmId === realm.id ? { label: 'Active Directory', note: '' } : null;
}

export const MACHINE_KEYTAB = 'AD_MACHINE_ACCOUNT';

export function keytabUse(
	keytab: KerberosKeytab,
	ad: ActiveDirectory | null,
	nfsPrincipal: string
): Use | null {
	if (keytab.managed) return { label: 'Active Directory', note: 'Machine Account' };
	if (ad?.keytabId === keytab.id) return { label: 'Active Directory', note: 'Join Sign-In' };
	if (nfsPrincipal && keytab.principals.includes(nfsPrincipal)) {
		return { label: 'NFS', note: 'Service Principal', nfs: true };
	}
	return null;
}

export function nfsNeeds(
	keytab: KerberosKeytab,
	keytabs: KerberosKeytab[],
	nfsPrincipal: string
): boolean {
	return (
		Boolean(nfsPrincipal) &&
		keytab.principals.includes(nfsPrincipal) &&
		!keytabs.some((other) => other.id !== keytab.id && other.principals.includes(nfsPrincipal))
	);
}

export function keytabNameProblem(
	value: string,
	keytabs: KerberosKeytab[],
	id: number | null
): string {
	const name = value.trim();
	if (!name) return 'Required';
	if (name.length > 120) return 'Up to 120 characters';
	if (name === MACHINE_KEYTAB) return 'Reserved for Active Directory';
	if (keytabs.some((keytab) => keytab.id !== id && keytab.name === name)) {
		return 'There’s already a keytab by this name';
	}
	return '';
}

export const KEYTAB_LIMIT = 1024 * 1024;

export function keytabFileProblem(data: Uint8Array): string {
	if (data.length > KEYTAB_LIMIT) return 'Up to 1 MiB';
	if (data.length < 2 || data[0] !== 5 || data[1] !== 2) return 'Not a keytab file';
	return '';
}

export function encode(data: Uint8Array): string {
	const chunks: string[] = [];
	for (let start = 0; start < data.length; start += 32768) {
		chunks.push(String.fromCharCode(...data.subarray(start, start + 32768)));
	}
	return btoa(chunks.join(''));
}

export const LIB_KEYS = [
	'default_realm',
	'dns_lookup_realm',
	'dns_lookup_kdc',
	'dns_canonicalize_hostname',
	'rdns',
	'ticket_lifetime',
	'renew_lifetime',
	'forwardable',
	'proxiable',
	'clockskew',
	'canonicalize',
	'noaddresses',
	'no-addresses',
	'allow_weak_crypto',
	'default_tkt_enctypes',
	'default_tgs_enctypes',
	'permitted_enctypes',
	'udp_preference_limit',
	'kdc_timeout',
	'max_retries',
	'ccache_type',
	'verify_ap_req_nofail',
	'kdc_timesync'
];

export const APP_KEYS = [
	'forwardable',
	'proxiable',
	'no-addresses',
	'noaddresses',
	'ticket_lifetime',
	'renew_lifetime',
	'encrypt',
	'forward',
	'renewable',
	'validate',
	'addressless'
];

const ENCTYPES = [
	'aes256-cts-hmac-sha1-96',
	'aes128-cts-hmac-sha1-96',
	'aes256-cts-hmac-sha384-192',
	'aes128-cts-hmac-sha256-128',
	'arcfour-hmac-md5',
	'arcfour-hmac',
	'rc4-hmac',
	'des3-cbc-sha1',
	'aes256-cts',
	'aes128-cts',
	'DEFAULT'
];

const DURATION = /^(?:[0-9]+|(?:[0-9]+[wdhms])+|[0-9]+:[0-5][0-9]:[0-5][0-9])$/;

function validValue(key: string, value: string): boolean {
	switch (key) {
		case 'default_realm':
			return NAME.test(value);
		case 'ticket_lifetime':
		case 'renew_lifetime':
			return value.length <= 32 && DURATION.test(value);
		case 'clockskew':
		case 'udp_preference_limit':
		case 'kdc_timeout':
		case 'max_retries':
		case 'ccache_type':
		case 'kdc_timesync': {
			if (!/^\d+$/.test(value)) return false;
			const number = Number(value);
			if (key === 'ccache_type') return number >= 1 && number <= 4;
			if (key === 'kdc_timesync') return number <= 1;
			return number <= 2147483647;
		}
		case 'default_tkt_enctypes':
		case 'default_tgs_enctypes':
		case 'permitted_enctypes': {
			const types = value.split(/\s+/).filter(Boolean);
			return types.length > 0 && types.every((type) => ENCTYPES.includes(type));
		}
		default:
			return (
				['true', 'false', 'yes', 'no'].includes(value.toLowerCase()) ||
				(key === 'dns_canonicalize_hostname' && value === 'fallback')
			);
	}
}

export function defaultsProblem(text: string, app: boolean): string {
	if (text.length > 65536) return 'Up to 64 KiB';
	if (text.includes('\0')) return 'Remove the null characters';
	if (/[[\]]/.test(text)) return 'Leave out section headers like [libdefaults]';
	const allowed = app ? APP_KEYS : LIB_KEYS;
	const rows = text.split('\n');
	let depth = 0;
	for (const [index, row] of rows.entries()) {
		const line = row.trim();
		const at = `Line ${index + 1}: `;
		if (!line || line.startsWith('#') || line.startsWith(';')) continue;
		if (line === '}') {
			depth--;
			if (depth < 0) return `${at}} has no matching {`;
			continue;
		}
		const equals = line.indexOf('=');
		const key = equals < 0 ? '' : line.slice(0, equals).trim();
		const value = equals < 0 ? '' : line.slice(equals + 1).trim();
		if (equals < 0 || !NAME.test(key) || !value) return `${at}Use key = value`;
		if (/[#;]/.test(value)) return `${at}Put comments on their own line`;
		if (value === '{') {
			depth++;
			if (!app) return `${at}Blocks only work in application defaults`;
			if (depth > 2) return `${at}Blocks go two levels deep at most`;
			continue;
		}
		if (/[{}\\]/.test(value) || /\p{Cc}/u.test(value) || key.startsWith('include')) {
			return `${at}${key} has characters that aren’t allowed`;
		}
		if (!allowed.includes(key)) return `${at}${key} isn’t supported`;
		if (!validValue(key, value)) return `${at}${key} has an invalid value`;
	}
	return depth === 0 ? '' : 'A { has no matching }';
}

const GENERATED: [string, string][] = [
	['dns_lookup_kdc', 'true'],
	['dns_lookup_realm', 'false'],
	['rdns', 'false'],
	['forwardable', 'true'],
	['ticket_lifetime', '24h'],
	['renew_lifetime', '7d']
];

export type Effective = { key: string; value: string; custom: boolean };

export function effectiveDefaults(text: string, domain: string): Effective[] {
	const custom: Effective[] = [];
	for (const row of text.split('\n')) {
		const line = row.trim();
		const equals = line.indexOf('=');
		if (!line || line.startsWith('#') || line.startsWith(';') || equals < 0) continue;
		custom.push({
			key: line.slice(0, equals).trim(),
			value: line
				.slice(equals + 1)
				.split(/[#;]/)[0]
				.trim(),
			custom: true
		});
	}
	const generated = domain ? [...GENERATED, ['default_realm', domain]] : GENERATED;
	const rows = generated.map(
		([key, value]) => custom.find((entry) => entry.key === key) ?? { key, value, custom: false }
	);
	for (const entry of custom) if (!rows.includes(entry)) rows.push(entry);
	return rows;
}
