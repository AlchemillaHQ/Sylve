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
import type { Certificate } from '$lib/types/services/certificates';
import type { DynamicDNSEntry, DynamicDNSEntryInput } from '$lib/types/services/dynamic-dns';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';

export type Memory = { entries: DynamicDNSEntry[]; certificates: Certificate[] };

const memory = new Map<string, Memory>();

export function recallEntries(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberEntries(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export type Provider = DynamicDNSEntryInput['provider'];
export type RecordType = DynamicDNSEntryInput['recordType'];
export type SourceType = DynamicDNSEntryInput['sourceType'];

export const PROVIDERS: {
	value: Provider;
	label: string;
	icon: string;
	summary: string;
	credential: string;
	credentialHelp: string;
}[] = [
	{
		value: 'sylve',
		label: 'Sylve.app',
		icon: '',
		summary: 'A free name under sylve.app, kept up to date with its update token.',
		credential: 'Update Token',
		credentialHelp:
			'Each Sylve.app name has its own update token. You get it when you claim the name on sylve.app.'
	},
	{
		value: 'cloudflare',
		label: 'Cloudflare',
		icon: 'icon-[simple-icons--cloudflare]',
		summary: 'A name in a domain on Cloudflare, updated with an API token.',
		credential: 'API Token',
		credentialHelp: 'A Cloudflare API token that can edit DNS records in the domain’s zone.'
	},
	{
		value: 'cloudns',
		label: 'ClouDNS',
		icon: 'icon-[mdi--dns]',
		summary: 'A name in a domain on ClouDNS, updated with an API user.',
		credential: 'API Password',
		credentialHelp: 'The password of the ClouDNS API user, from API & Resellers in ClouDNS.'
	},
	{
		value: 'namecheap',
		label: 'Namecheap',
		icon: 'icon-[simple-icons--namecheap]',
		summary: 'A name in a domain on Namecheap, using its Dynamic DNS password. IPv4 only.',
		credential: 'Dynamic DNS Password',
		credentialHelp: 'The domain’s Dynamic DNS password, from Advanced DNS in Namecheap.'
	}
];

export function providerOf(value: string) {
	return PROVIDERS.find((provider) => provider.value === value);
}

export function providerLabel(value: string): string {
	return providerOf(value)?.label ?? value;
}

export const RECORDS: { value: RecordType; label: string }[] = [
	{ value: 'A', label: 'IPv4' },
	{ value: 'AAAA', label: 'IPv6' },
	{ value: 'BOTH', label: 'Both' }
];

export function recordLabel(value: string): string {
	return value === 'BOTH' ? 'IPv4 + IPv6' : value === 'AAAA' ? 'IPv6' : 'IPv4';
}

export const SOURCES: { value: SourceType; label: string }[] = [
	{ value: 'stun', label: 'Public (STUN)' },
	{ value: 'interface', label: 'Interface' },
	{ value: 'manual', label: 'Fixed' }
];

export function sourceLabel(entry: DynamicDNSEntry): { label: string; detail: string } {
	if (entry.sourceType === 'interface') {
		return { label: 'Interface', detail: entry.sourceSettings.interface ?? '' };
	}
	if (entry.sourceType === 'manual') {
		return {
			label: 'Fixed',
			detail: [entry.sourceSettings.ipv4, entry.sourceSettings.ipv6].filter(Boolean).join(', ')
		};
	}
	return { label: 'Public (STUN)', detail: entry.sourceSettings.server ?? '' };
}

export type Tone = 'good' | 'warning' | 'danger' | 'busy' | 'muted';
export type Status = { tone: Tone; label: string; note: string };

export function when(value: string | null | undefined): string {
	if (!value) return '';
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value;
	return date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

function retryNote(entry: DynamicDNSEntry): string {
	if (!entry.nextRetryAt) return '';
	const attempts = entry.consecutiveFailures
		? ` after ${entry.consecutiveFailures} failed ${entry.consecutiveFailures === 1 ? 'try' : 'tries'}`
		: '';
	return `Trying again ${when(entry.nextRetryAt)}${attempts}`;
}

export function statusOf(entry: DynamicDNSEntry): Status {
	if (!entry.enabled) {
		return entry.lastStatus === 'error'
			? { tone: 'danger', label: 'Stopped', note: entry.lastError }
			: { tone: 'muted', label: 'Off', note: '' };
	}
	switch (entry.lastStatus) {
		case 'success':
			return {
				tone: 'good',
				label: 'Up to Date',
				note: entry.lastSyncAt ? `Checked ${when(entry.lastSyncAt)}` : ''
			};
		case 'partial':
			return {
				tone: 'warning',
				label: 'Partly Updated',
				note: entry.ipv4Error || entry.ipv6Error || entry.lastError || retryNote(entry)
			};
		case 'pending':
			return {
				tone: 'busy',
				label: 'Publishing…',
				note: retryNote(entry) || entry.lastError
			};
		case 'error':
			return { tone: 'danger', label: 'Failed', note: entry.lastError || retryNote(entry) };
		default:
			return { tone: 'muted', label: 'Not Checked Yet', note: '' };
	}
}

export function usersOf(entry: DynamicDNSEntry, certificates: Certificate[]): Certificate[] {
	return certificates.filter((certificate) => certificate.dynamicDnsEntryId === entry.id);
}

export type Form = {
	provider: Provider | '';
	hostname: string;
	token: string;
	domain: string;
	authId: string;
	recordType: RecordType;
	sourceType: SourceType;
	stunServer: string;
	interfaceName: string;
	ipv4: string;
	ipv6: string;
	interval: string;
	enabled: boolean;
};

export type Field =
	| 'provider'
	| 'hostname'
	| 'token'
	| 'domain'
	| 'authId'
	| 'stunServer'
	| 'interfaceName'
	| 'ipv4'
	| 'ipv6'
	| 'interval';

export function formOf(entry: DynamicDNSEntry | null): Form {
	if (!entry) {
		return {
			provider: 'sylve',
			hostname: '',
			token: '',
			domain: '',
			authId: '',
			recordType: 'A',
			sourceType: 'stun',
			stunServer: '',
			interfaceName: '',
			ipv4: '',
			ipv6: '',
			interval: '10',
			enabled: true
		};
	}
	return {
		provider: entry.provider as Provider,
		hostname: entry.hostname,
		token: '',
		domain: entry.providerSettings.domain ?? '',
		authId: entry.providerSettings.authId ?? '',
		recordType: entry.recordType,
		sourceType: entry.sourceType,
		stunServer:
			entry.sourceSettings.server === 'stun.l.google.com:19302'
				? ''
				: (entry.sourceSettings.server ?? ''),
		interfaceName: entry.sourceSettings.interface ?? '',
		ipv4: entry.sourceSettings.ipv4 ?? '',
		ipv6: entry.sourceSettings.ipv6 ?? '',
		interval: String(entry.intervalMinutes),
		enabled: entry.enabled
	};
}

const LABEL = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;

export function cleanHost(value: string): string {
	return value.trim().toLowerCase().replace(/\.$/, '');
}

function hostProblem(value: string): string {
	const host = cleanHost(value);
	if (!host) return 'Required';
	if (host.length > 253) return 'At most 253 characters';
	if (isValidIPv4(host) || isValidIPv6(host)) return 'A name, not an address';
	const labels = host.split('.');
	if (labels.length < 2) return 'A full name, like home.example.com';
	return labels.every((label) => LABEL.test(label)) ? '' : 'A name, like home.example.com';
}

export function problems(
	form: Form,
	entries: DynamicDNSEntry[],
	editing: DynamicDNSEntry | null
): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	if (!form.provider) issues.provider = 'Required';
	const host = hostProblem(form.hostname);
	if (host) issues.hostname = host;
	else if (
		entries.some(
			(entry) =>
				entry.id !== editing?.id &&
				entry.provider === form.provider &&
				entry.hostname === cleanHost(form.hostname) &&
				(entry.recordType === 'BOTH' ||
					form.recordType === 'BOTH' ||
					entry.recordType === form.recordType)
		)
	) {
		issues.hostname = 'Another entry already updates it';
	}
	if (!form.token.trim() && (!editing || editing.provider !== form.provider)) {
		issues.token = 'Required';
	}
	if (form.provider === 'namecheap') {
		const domain = cleanHost(form.domain);
		if (!domain) issues.domain = 'Required';
		else if (hostProblem(domain)) issues.domain = 'A domain, like example.com';
		else if (
			!host &&
			cleanHost(form.hostname) !== domain &&
			!cleanHost(form.hostname).endsWith(`.${domain}`)
		) {
			issues.hostname = `A name in ${domain}`;
		}
	}
	if (form.provider === 'cloudns') {
		const id = form.authId.trim();
		if (!id) issues.authId = 'Required';
		else if (!/^[0-9]+$/.test(id) || /^0+$/.test(id)) issues.authId = 'Digits only';
	}
	const interval = form.interval.trim();
	if (!interval) issues.interval = 'Required';
	else if (!/^\d+$/.test(interval) || Number(interval) < 1 || Number(interval) > 1440) {
		issues.interval = 'From 1 to 1440 minutes';
	}
	if (form.sourceType === 'interface' && !form.interfaceName) issues.interfaceName = 'Required';
	if (form.sourceType === 'stun' && /\s/.test(form.stunServer.trim())) {
		issues.stunServer = 'A host and port, like stun.example.com:3478';
	}
	if (form.sourceType === 'manual') {
		const ipv4 = form.ipv4.trim();
		const ipv6 = form.ipv6.trim();
		const wantsIPv4 = form.recordType !== 'AAAA';
		const wantsIPv6 = form.recordType !== 'A';
		if (wantsIPv4 && ipv4 && !isValidIPv4(ipv4)) issues.ipv4 = 'An IPv4 address';
		if (wantsIPv6 && ipv6 && !isValidIPv6(ipv6)) issues.ipv6 = 'An IPv6 address';
		if (form.recordType === 'A' && !ipv4) issues.ipv4 = 'Required';
		if (form.recordType === 'AAAA' && !ipv6) issues.ipv6 = 'Required';
		if (form.recordType === 'BOTH' && !ipv4 && !ipv6) {
			issues.ipv4 = 'Enter at least one address';
			issues.ipv6 = 'Enter at least one address';
		}
	}
	return issues;
}

export function inputOf(form: Form, editing: DynamicDNSEntry | null): DynamicDNSEntryInput {
	const provider = form.provider as Provider;
	const same = editing?.provider === provider ? editing.providerSettings : {};
	const providerSettings: Record<string, string> =
		provider === 'namecheap'
			? { domain: cleanHost(form.domain) }
			: provider === 'cloudns'
				? { ...same, authId: form.authId.trim() }
				: { ...same };
	const recordType = provider === 'namecheap' ? 'A' : form.recordType;
	const sourceSettings: Record<string, string> =
		form.sourceType === 'interface'
			? { interface: form.interfaceName }
			: form.sourceType === 'manual'
				? {
						ipv4: recordType === 'AAAA' ? '' : form.ipv4.trim(),
						ipv6: recordType === 'A' ? '' : form.ipv6.trim()
					}
				: { server: form.stunServer.trim() };
	return {
		enabled: form.enabled,
		provider,
		providerSettings,
		...(form.token.trim() ? { token: form.token.trim() } : {}),
		hostname: cleanHost(form.hostname),
		recordType,
		intervalMinutes: Number(form.interval.trim()),
		sourceType: form.sourceType,
		sourceSettings
	};
}

export function inputOfEntry(entry: DynamicDNSEntry, enabled: boolean): DynamicDNSEntryInput {
	return {
		enabled,
		provider: entry.provider as Provider,
		providerSettings: { ...entry.providerSettings },
		hostname: entry.hostname,
		recordType: entry.recordType,
		intervalMinutes: entry.intervalMinutes,
		sourceType: entry.sourceType,
		sourceSettings: { ...entry.sourceSettings }
	};
}

function sentence(text: string): string {
	const trimmed = text.trim();
	return trimmed ? trimmed.charAt(0).toUpperCase() + trimmed.slice(1) : '';
}

export function serverProblem(
	response: APIResponse,
	form: Form
): { field: Field | null; message: string; detail: string } {
	const text = getAPIErrorText(response).trim();
	const detail = text.replace(/^[^:]*:\s*/, '');
	const lower = text.toLowerCase();
	const provider = providerLabel(form.provider);
	if (lower.includes('conflicts with an existing entry')) {
		return { field: 'hostname', message: 'Another entry already updates it', detail: '' };
	}
	if (lower.includes('managed certificate')) {
		return { field: null, message: sentence(detail), detail: '' };
	}
	if (lower.includes('hostname')) {
		if (lower.includes('provider validation failed')) {
			return {
				field: null,
				message: `${provider} didn’t accept it.`,
				detail: sentence(detail.replace(/^provider validation failed:\s*/i, ''))
			};
		}
		return { field: 'hostname', message: sentence(detail), detail: '' };
	}
	if (lower.includes('credential is required')) {
		return { field: 'token', message: 'Required', detail: '' };
	}
	if (lower.includes('network interface')) {
		return { field: 'interfaceName', message: sentence(detail), detail: '' };
	}
	if (lower.includes('manual ipv4'))
		return { field: 'ipv4', message: 'An IPv4 address', detail: '' };
	if (lower.includes('manual ipv6'))
		return { field: 'ipv6', message: 'An IPv6 address', detail: '' };
	if (lower.includes('update interval')) {
		return { field: 'interval', message: 'From 1 to 1440 minutes', detail: '' };
	}
	if (lower.includes('stun')) return { field: 'stunServer', message: sentence(detail), detail: '' };
	if (lower.includes('provider validation failed')) {
		return {
			field: null,
			message: lower.includes('unavailable')
				? `Sylve couldn’t reach ${provider} to check the details.`
				: `${provider} didn’t accept the details.`,
			detail: sentence(detail.replace(/^.*provider validation failed:\s*/i, ''))
		};
	}
	return { field: null, message: 'The entry couldn’t be saved.', detail: sentence(text) };
}

export function actionError(
	response: APIResponse | null,
	fallback: string
): { error: string; detail: string } {
	if (!response) return { error: 'Sylve couldn’t be reached.', detail: '' };
	const text = getAPIErrorText(response).trim();
	return { error: fallback, detail: sentence(text.replace(/^[^:]*:\s*/, '')) };
}
