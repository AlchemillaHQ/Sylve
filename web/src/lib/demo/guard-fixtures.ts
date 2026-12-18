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
	GuardBan,
	GuardProtection,
	GuardProtectionName,
	GuardSettings
} from '$lib/types/services/guard';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { Address4, Address6 } from 'ip-address';

type DemoGuardResponse<T = unknown> = {
	status: number;
	data: T;
	headers: Record<string, string>;
	ok: boolean;
};

type State = {
	settings: GuardSettings;
	protections: GuardProtection[];
	bans: GuardBan[];
};

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const YEAR = 365 * 86400;
const states = new Map<string, State>();

function at(offset: number): string {
	return new Date(Date.now() + offset).toISOString();
}

function ban(
	id: number,
	protection: GuardProtectionName,
	address: string,
	reason: string,
	options: { failures: number; offences?: number; since: number; lasts: number | null }
): GuardBan {
	const bannedAt = at(-options.since);
	return {
		id,
		protection,
		address,
		reason,
		failures: options.failures,
		offences: options.offences ?? 1,
		manual: reason === 'manual',
		bannedAt,
		expiresAt: options.lasts === null ? null : at(options.lasts - options.since),
		createdAt: bannedAt,
		updatedAt: bannedAt
	};
}

function stateFor(hostname: string): State {
	let state = states.get(hostname);
	if (!state) {
		const defaults = {
			maxFailures: 5,
			findTime: 600,
			banTime: 3600,
			escalate: true,
			maxBanTime: 604800,
			scope: 'ports' as const,
			activeBans: 0,
			problem: ''
		};
		state = {
			settings: {
				id: 1,
				neverBan: ['10.30.0.0/24'],
				ipv6Prefix: 64,
				running: true,
				error: '',
				broadTrustedProxies: []
			},
			protections: [
				{
					...defaults,
					name: 'sylve',
					enabled: true,
					ports: [8181],
					lastFailureAt: at(-4 * MINUTE)
				},
				{
					...defaults,
					name: 'ssh',
					enabled: true,
					ports: [22],
					lastFailureAt: at(-9 * MINUTE)
				}
			],
			bans: [
				ban(1, 'sylve', '203.0.113.45', 'password_mismatch', {
					failures: 5,
					since: 12 * MINUTE,
					lasts: HOUR
				}),
				ban(2, 'ssh', '198.51.100.23', 'invalid_user', {
					failures: 5,
					offences: 3,
					since: 2 * HOUR,
					lasts: 4 * HOUR
				}),
				ban(3, 'ssh', '2001:db8:4f2a:91::/64', 'failed_password', {
					failures: 6,
					since: 30 * MINUTE,
					lasts: HOUR
				}),
				ban(4, 'sylve', '192.0.2.77', 'manual', { failures: 0, since: 3 * HOUR, lasts: null })
			]
		};
		states.set(hostname, state);
	}
	return state;
}

function respond<T>(data: unknown, message: string, status = 200): DemoGuardResponse<T> {
	return {
		status,
		data: { status: 'success', message, error: '', data } as T,
		headers: { 'content-type': 'application/json' },
		ok: true
	};
}

function reject<T>(
	code: string,
	detail: string,
	status = 400,
	data: unknown = null
): DemoGuardResponse<T> {
	return {
		status,
		data: { status: 'error', message: code, error: detail, data } as T,
		headers: { 'content-type': 'application/json' },
		ok: false
	};
}

function isAddressOrNetwork(value: string): boolean {
	return (
		isValidIPv4(value) || isValidIPv4(value, true) || isValidIPv6(value) || isValidIPv6(value, true)
	);
}

function covers(network: string, address: string): boolean {
	if (network === address) return true;
	try {
		if (isValidIPv4(network, true) && isValidIPv4(address.split('/')[0])) {
			return new Address4(address.split('/')[0]).isInSubnet(new Address4(network));
		}
		if (isValidIPv6(network, true) && isValidIPv6(address.split('/')[0])) {
			return new Address6(address.split('/')[0]).isInSubnet(new Address6(network));
		}
	} catch {
		return false;
	}
	return false;
}

function active(state: State): GuardBan[] {
	const now = Date.now();
	state.bans = state.bans.filter((entry) => !entry.expiresAt || Date.parse(entry.expiresAt) > now);
	const enabled = new Set(
		state.protections.filter((entry) => entry.enabled).map((entry) => entry.name)
	);
	return state.bans
		.filter((entry) => enabled.has(entry.protection as GuardProtectionName))
		.sort((a, b) => Date.parse(b.bannedAt) - Date.parse(a.bannedAt));
}

function integer(value: unknown): number | null {
	return typeof value === 'number' && Number.isSafeInteger(value) ? value : null;
}

export function handleDemoGuardRequest<T = unknown>(
	config: { data?: unknown },
	path: string,
	method: string,
	hostname: string
): DemoGuardResponse<T> | null {
	if (path !== '/guard' && !path.startsWith('/guard/')) return null;
	const state = stateFor(hostname);
	const body =
		typeof config.data === 'object' && config.data !== null
			? (config.data as Record<string, unknown>)
			: {};

	if (path === '/guard/config' && method === 'GET') {
		return respond(state.settings, 'guard_settings');
	}
	if (path === '/guard/config' && method === 'PUT') {
		const entries = Array.isArray(body.neverBan)
			? body.neverBan.filter((entry): entry is string => typeof entry === 'string')
			: [];
		const invalid = entries.find((entry) => !isAddressOrNetwork(entry.trim()));
		if (invalid !== undefined) {
			return reject('guard_never_ban_invalid', `${invalid} is not an address or network`);
		}
		const prefix = integer(body.ipv6Prefix);
		if (prefix === null || prefix < 32 || prefix > 128) {
			return reject('guard_ipv6_prefix_invalid', 'IPv6 prefix must be 32-128');
		}
		state.settings = {
			...state.settings,
			neverBan: entries.map((entry) => entry.trim()),
			ipv6Prefix: prefix
		};
		return respond(null, 'guard_settings_updated');
	}

	if (path === '/guard/protections' && method === 'GET') {
		const bans = active(state);
		return respond(
			state.protections.map((protection) => ({
				...protection,
				activeBans: bans.filter((entry) => entry.protection === protection.name).length
			})),
			'guard_protections'
		);
	}
	const protectionMatch = path.match(/^\/guard\/protections\/([^/]+)$/);
	if (protectionMatch && method === 'PUT') {
		const protection = state.protections.find((entry) => entry.name === protectionMatch[1]);
		if (!protection) return reject('guard_protection_not_found', 'protection not found', 404);
		const maxFailures = integer(body.maxFailures);
		const findTime = integer(body.findTime);
		const banTime = integer(body.banTime);
		const maxBanTime = integer(body.maxBanTime);
		const enabled = body.enabled === true;
		if (maxFailures === null || maxFailures < 1 || maxFailures > 100) {
			return reject('guard_max_failures_invalid', 'max failures must be 1-100');
		}
		if (findTime === null || findTime < 60 || findTime > 86400) {
			return reject('guard_find_time_invalid', 'find time must be 60-86400 seconds');
		}
		if (banTime === null || banTime < 60 || banTime > YEAR) {
			return reject('guard_ban_time_invalid', 'ban time must be 60 seconds to 365 days');
		}
		if (maxBanTime === null || maxBanTime < banTime || maxBanTime > YEAR) {
			return reject('guard_max_ban_time_invalid', 'max ban time must be ban time to 365 days');
		}
		if (body.scope !== 'ports' && body.scope !== 'all') {
			return reject('guard_scope_invalid', 'scope must be ports or all');
		}
		Object.assign(protection, {
			enabled,
			maxFailures,
			findTime,
			banTime,
			escalate: body.escalate === true,
			maxBanTime,
			scope: body.scope
		});
		return respond(null, 'guard_protection_updated');
	}

	if (path === '/guard/bans' && method === 'GET') {
		return respond(active(state), 'guard_bans');
	}
	if (path === '/guard/bans' && method === 'POST') {
		const protection = state.protections.find((entry) => entry.name === body.protection);
		if (!protection) return reject('guard_protection_not_found', 'protection not found');
		if (!protection.enabled) {
			return reject('guard_protection_disabled', `${protection.name} protection is off`, 409);
		}
		const address = typeof body.address === 'string' ? body.address.trim() : '';
		if (!isAddressOrNetwork(address)) {
			return reject('guard_address_invalid', `${address} is not an address or network`);
		}
		const duration = integer(body.duration);
		if (duration === null || duration < 0 || duration > YEAR) {
			return reject('guard_duration_invalid', 'duration must be 0 to 365 days');
		}
		const loopback = ['127.0.0.0/8', '::1/128'].find((network) => covers(network, address));
		if (loopback) {
			return reject('guard_address_loopback', `${address} overlaps ${loopback} (loopback)`, 409, {
				match: loopback
			});
		}
		const listed = state.settings.neverBan.find((network) => covers(network, address));
		if (listed) {
			return reject(
				'guard_address_never_banned',
				`${address} overlaps ${listed} (never-ban list)`,
				409,
				{ match: listed }
			);
		}
		const now = new Date().toISOString();
		const existing = state.bans.find(
			(entry) => entry.protection === protection.name && entry.address === address
		);
		const next: GuardBan = {
			id: existing?.id ?? Math.max(0, ...state.bans.map((entry) => entry.id)) + 1,
			protection: protection.name,
			address,
			reason: 'manual',
			failures: 0,
			offences: (existing?.offences ?? 0) + 1,
			manual: true,
			bannedAt: now,
			expiresAt: duration === 0 ? null : at(duration * 1000),
			createdAt: existing?.createdAt ?? now,
			updatedAt: now
		};
		state.bans = [...state.bans.filter((entry) => entry !== existing), next];
		return respond(next, 'guard_ban_created', 201);
	}
	const banMatch = path.match(/^\/guard\/bans\/([^/]+)$/);
	if (banMatch && method === 'DELETE') {
		const id = Number(banMatch[1]);
		if (!Number.isSafeInteger(id) || id <= 0) {
			return reject('invalid_ban_id', 'ban ID must be a positive integer');
		}
		const index = state.bans.findIndex((entry) => entry.id === id);
		if (index < 0) return reject('guard_ban_not_found', 'ban not found', 404);
		state.bans.splice(index, 1);
		return respond(null, 'guard_ban_deleted');
	}

	return reject('not_found', 'not found', 404);
}
