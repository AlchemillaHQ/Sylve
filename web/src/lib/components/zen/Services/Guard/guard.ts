/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getGuardBans, getGuardProtections, getGuardSettings } from '$lib/api/services/guard';
import { canReadHost } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import type {
	GuardBan,
	GuardBanRequest,
	GuardProtection,
	GuardProtectionName,
	GuardProtectionRequest,
	GuardScope,
	GuardSettings,
	GuardSettingsRequest
} from '$lib/types/services/guard';
import { asResult, getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { tick } from 'svelte';
import { errorCode } from '../../Shares/shared';

export const FIELD_CLEARANCE =
	'[&_button]:scroll-mb-32 [&_input]:scroll-mb-32 [&_textarea]:scroll-mb-32';

export function revealFocused(form: HTMLElement | undefined) {
	void tick().then(() => {
		const active = document.activeElement;
		if (form && active instanceof HTMLElement && form.contains(active)) {
			active.scrollIntoView({ block: 'nearest' });
		}
	});
}

export type GuardData = {
	hostname: string;
	settings: GuardSettings | APIResponse;
	protections: GuardProtection[] | APIResponse;
	bans: GuardBan[] | APIResponse | null;
};

const DENIED: APIResponse = { status: 'error', message: 'denied', error: 'permission_denied' };

export async function loadGuard(
	node: string,
	withBans: boolean
): Promise<GuardData & { denied: boolean }> {
	if (!(await canReadHost(node))) {
		return { denied: true, hostname: node, settings: DENIED, protections: DENIED, bans: null };
	}
	const options = { hostname: node };
	const [settings, protections, bans] = await Promise.all([
		asResult(getGuardSettings(options)),
		asResult(getGuardProtections(options)),
		withBans ? asResult(getGuardBans(options)) : null
	]);
	return { denied: false, hostname: node, settings, protections, bans };
}

export const PROTECTIONS: {
	name: GuardProtectionName;
	label: string;
	watches: string;
	icon: string;
}[] = [
	{
		name: 'sylve',
		label: 'Sylve Sign-Ins',
		watches: 'Sylve sign-ins',
		icon: 'icon-[mdi--account-lock-outline]'
	},
	{ name: 'ssh', label: 'SSH', watches: 'SSH logins', icon: 'icon-[mdi--console]' }
];

export function protectionLabel(name: string): string {
	return PROTECTIONS.find((entry) => entry.name === name)?.label ?? name;
}

export function protectionIcon(name: string): string {
	return PROTECTIONS.find((entry) => entry.name === name)?.icon ?? 'icon-[mdi--shield-outline]';
}

const REASONS: Record<string, string> = {
	user_not_found: 'Unknown user',
	password_mismatch: 'Wrong password',
	credentials_rejected: 'Wrong password',
	invalid_user: 'Unknown user',
	failed_password: 'Wrong password',
	failed_keyboard_interactive: 'Wrong password',
	max_auth_tries: 'Too many attempts in one connection',
	manual: 'Added by hand'
};

export function reasonText(code: string): string {
	return REASONS[code] ?? code;
}

export function ordinal(value: number): string {
	const tens = value % 100;
	if (tens >= 11 && tens <= 13) return `${value}th`;
	const suffix = ['th', 'st', 'nd', 'rd'][value % 10] ?? 'th';
	return `${value}${suffix}`;
}

export function expiryText(expiresAt: string | null, now: number): string {
	if (!expiresAt) return 'Until Removed';
	const seconds = Math.floor((Date.parse(expiresAt) - now) / 1000);
	if (!Number.isFinite(seconds)) return expiresAt;
	if (seconds <= 0) return 'Lifting Now';
	const minutes = Math.ceil(seconds / 60);
	if (minutes < 60) return `In ${minutes} min`;
	const hours = Math.ceil(seconds / 3600);
	if (hours < 24) return `In ${hours} h`;
	return `In ${Math.ceil(seconds / 86400)} d`;
}

export function portsLabel(ports: number[]): string {
	if (!ports.length) return 'Only the Protected Ports';
	const list = ports.map(String);
	const text = list.length === 1 ? list[0] : `${list.slice(0, -1).join(', ')} and ${list.at(-1)}`;
	return `Only Port${list.length === 1 ? '' : 's'} ${text}`;
}

const PROBLEMS: Record<string, string> = {
	auth_log_missing: 'Guard reads SSH logins from /var/log/auth.log, but it doesn’t exist.',
	auth_log_unreadable: 'Guard reads SSH logins from /var/log/auth.log, but Sylve can’t read it.'
};

export function problemText(code: string): string {
	return PROBLEMS[code] ?? code;
}

export type Unit = 's' | 'm' | 'h' | 'd';
export type Duration = { amount: string; unit: Unit };

const UNIT_SECONDS: Record<Unit, number> = { s: 1, m: 60, h: 3600, d: 86400 };
export const UNIT_LABEL: Record<Unit, string> = {
	s: 'Seconds',
	m: 'Minutes',
	h: 'Hours',
	d: 'Days'
};

export function units(current: Unit): Unit[] {
	return current === 's' ? ['s', 'm', 'h', 'd'] : ['m', 'h', 'd'];
}

function durationOf(seconds: number): Duration {
	for (const unit of ['d', 'h', 'm'] as const) {
		if (seconds > 0 && seconds % UNIT_SECONDS[unit] === 0) {
			return { amount: String(seconds / UNIT_SECONDS[unit]), unit };
		}
	}
	return { amount: String(seconds), unit: 's' };
}

export function durationText(value: number): string {
	const { amount, unit } = durationOf(value);
	const name = { s: 'second', m: 'minute', h: 'hour', d: 'day' }[unit];
	return `${amount} ${name}${amount === '1' ? '' : 's'}`;
}

function seconds(duration: Duration): number | null {
	const amount = duration.amount.trim();
	if (!/^\d+$/.test(amount)) return null;
	return Number(amount) * UNIT_SECONDS[duration.unit];
}

const MINUTE = 60;
const DAY = 86400;
const YEAR = 365 * DAY;

export type ProtectionDraft = {
	enabled: boolean;
	maxFailures: string;
	findTime: Duration;
	banTime: Duration;
	escalate: boolean;
	maxBanTime: Duration;
	scope: GuardScope;
};

export type ProtectionField =
	| 'enabled'
	| 'maxFailures'
	| 'findTime'
	| 'banTime'
	| 'maxBanTime'
	| 'scope';

export function protectionDraft(protection: GuardProtection): ProtectionDraft {
	return {
		enabled: protection.enabled,
		maxFailures: String(protection.maxFailures),
		findTime: durationOf(protection.findTime),
		banTime: durationOf(protection.banTime),
		escalate: protection.escalate,
		maxBanTime: durationOf(protection.maxBanTime),
		scope: protection.scope
	};
}

export function protectionRequest(draft: ProtectionDraft): GuardProtectionRequest {
	const ban = seconds(draft.banTime) ?? 0;
	const longest = seconds(draft.maxBanTime) ?? 0;
	return {
		enabled: draft.enabled,
		maxFailures: Number(draft.maxFailures.trim()),
		findTime: seconds(draft.findTime) ?? 0,
		banTime: ban,
		escalate: draft.escalate,
		maxBanTime: draft.escalate ? longest : Math.min(YEAR, Math.max(longest, ban)),
		scope: draft.scope
	};
}

function rangeIssue(duration: Duration, min: number, max: number, text: string): string {
	if (!duration.amount.trim()) return 'Required';
	const value = seconds(duration);
	return value === null || value < min || value > max ? text : '';
}

export function protectionProblems(
	draft: ProtectionDraft
): Partial<Record<ProtectionField, string>> {
	const failures = draft.maxFailures.trim();
	const ban = seconds(draft.banTime);
	const longest = seconds(draft.maxBanTime);
	return {
		maxFailures: !failures
			? 'Required'
			: !/^\d+$/.test(failures) || Number(failures) < 1 || Number(failures) > 100
				? 'Use 1–100'
				: '',
		findTime: rangeIssue(draft.findTime, MINUTE, DAY, 'Use 1 minute to 1 day'),
		banTime: rangeIssue(draft.banTime, MINUTE, YEAR, 'Use 1 minute to 365 days'),
		maxBanTime: !draft.escalate
			? ''
			: !draft.maxBanTime.amount.trim()
				? 'Required'
				: longest === null
					? 'Use a whole number'
					: longest > YEAR
						? 'Use at most 365 days'
						: ban !== null && longest < ban
							? 'Use at least the ban time'
							: ''
	};
}

export type SettingsDraft = { neverBan: string; ipv6Prefix: string };
export type SettingsField = 'neverBan' | 'ipv6Prefix';

export function settingsDraft(settings: GuardSettings): SettingsDraft {
	return { neverBan: settings.neverBan.join('\n'), ipv6Prefix: String(settings.ipv6Prefix) };
}

export function neverBanEntries(value: string): string[] {
	return [...new Set(value.split(/[\s,]+/).filter(Boolean))];
}

export function settingsRequest(draft: SettingsDraft): GuardSettingsRequest {
	return {
		neverBan: neverBanEntries(draft.neverBan),
		ipv6Prefix: Number(draft.ipv6Prefix.trim())
	};
}

export function isAddressOrNetwork(value: string): boolean {
	return (
		isValidIPv4(value) || isValidIPv4(value, true) || isValidIPv6(value) || isValidIPv6(value, true)
	);
}

export function settingsProblems(draft: SettingsDraft): Partial<Record<SettingsField, string>> {
	const invalid = neverBanEntries(draft.neverBan).find((entry) => !isAddressOrNetwork(entry));
	const prefix = draft.ipv6Prefix.trim();
	return {
		neverBan: invalid ? `${invalid} isn’t an address or network` : '',
		ipv6Prefix: !prefix
			? 'Required'
			: !/^\d+$/.test(prefix) || Number(prefix) < 32 || Number(prefix) > 128
				? 'Use 32–128'
				: ''
	};
}

export const BAN_DURATIONS: { value: string; label: string }[] = [
	{ value: '3600', label: '1 Hour' },
	{ value: String(DAY), label: '1 Day' },
	{ value: String(7 * DAY), label: '1 Week' },
	{ value: String(30 * DAY), label: '30 Days' },
	{ value: '0', label: 'Until Removed' }
];

export type BanDraft = { protection: GuardProtectionName; address: string; duration: string };
export type BanField = 'protection' | 'address' | 'duration';

export function banRequest(draft: BanDraft): GuardBanRequest {
	return {
		protection: draft.protection,
		address: draft.address.trim(),
		duration: Number(draft.duration)
	};
}

export function banProblems(draft: BanDraft): Partial<Record<BanField, string>> {
	const address = draft.address.trim();
	return {
		address: !address
			? 'Required'
			: isAddressOrNetwork(address)
				? ''
				: 'Use an address like 203.0.113.5 or a network like 203.0.113.0/24'
	};
}

export const SETTINGS_ERRORS: Record<string, { field: SettingsField; message: string }> = {
	guard_never_ban_invalid: { field: 'neverBan', message: 'One isn’t an address or network' },
	guard_ipv6_prefix_invalid: { field: 'ipv6Prefix', message: 'Use 32–128' }
};

export const PROTECTION_ERRORS: Record<string, { field: ProtectionField; message: string }> = {
	guard_max_failures_invalid: { field: 'maxFailures', message: 'Use 1–100' },
	guard_find_time_invalid: { field: 'findTime', message: 'Use 1 minute to 1 day' },
	guard_ban_time_invalid: { field: 'banTime', message: 'Use 1 minute to 365 days' },
	guard_max_ban_time_invalid: {
		field: 'maxBanTime',
		message: 'Use at least the ban time, up to 365 days'
	},
	guard_scope_invalid: { field: 'scope', message: 'Choose what to block' }
};

export const BAN_ERRORS: Record<string, { field: BanField; message: string }> = {
	guard_protection_not_found: { field: 'protection', message: 'Choose a protection' },
	guard_protection_disabled: {
		field: 'protection',
		message: 'Turn this protection on before banning addresses with it'
	},
	guard_address_invalid: { field: 'address', message: 'Use an address or network' },
	guard_duration_invalid: { field: 'duration', message: 'Choose how long' }
};

const EXEMPT: Record<string, (match: string) => string> = {
	guard_address_loopback: (match) => `Includes the loopback address ${match}`,
	guard_address_this_node: (match) => `Includes this node’s address ${match}`,
	guard_address_cluster_peer: (match) => `Includes cluster peer ${match}`,
	guard_address_never_banned: (match) => `Covered by ${match} on the never-ban list`,
	guard_address_trusted_proxy: (match) =>
		`Covered by trusted proxy ${match} in config.json, which is never banned from Sylve sign-ins`
};

export function exemptMessage(response: APIResponse): string {
	const describe = EXEMPT[guardCode(response)];
	if (!describe) return '';
	const match = (response.data as { match?: unknown } | null | undefined)?.match;
	return typeof match === 'string' && match ? describe(match) : 'This address is never banned';
}

export function broadProxiesText(proxies: string[]): string {
	if (!proxies.length) return '';
	const them = proxies.length === 1 ? 'it' : 'them';
	return `trustedProxies includes ${proxies.join(', ')}, so Guard can’t ban Sylve sign-ins from ${them}.`;
}

export const PROTECTION_NOT_FOUND = 'guard_protection_not_found';
export const BAN_NOT_FOUND = 'guard_ban_not_found';

const CODES = new Set([
	...Object.keys(SETTINGS_ERRORS),
	...Object.keys(PROTECTION_ERRORS),
	...Object.keys(BAN_ERRORS),
	...Object.keys(EXEMPT),
	BAN_NOT_FOUND,
	'invalid_ban_id'
]);

export function guardCode(response: Pick<APIResponse, 'message' | 'error'>): string {
	const message = response.message?.trim() ?? '';
	if (CODES.has(message)) return message;
	const error = errorCode(response);
	return CODES.has(error) ? error : message || error;
}

export function rejectedEntry(response: APIResponse, entries: string[]): string {
	const detail = getAPIErrorText(response, '');
	const entry = entries.find((candidate) => detail.includes(candidate));
	return entry ? `${entry} isn’t an address or network` : '';
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = guardCode(response);
	if (code === BAN_NOT_FOUND) return 'The ban was already lifted.';
	if (code === PROTECTION_NOT_FOUND) return 'This protection no longer exists.';
	const exempt = exemptMessage(response);
	if (exempt) return `${exempt}.`;
	const detail = SETTINGS_ERRORS[code] ?? PROTECTION_ERRORS[code] ?? BAN_ERRORS[code];
	if (detail) return `${detail.message}.`;
	return getAPIErrorText(response, fallback);
}
