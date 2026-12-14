/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { updateActiveDirectory } from '$lib/api/directory-services';
import type {
	ActiveDirectory,
	ActiveDirectoryInput,
	ADStatus,
	IDMap,
	KerberosKeytab,
	KerberosRealm
} from '$lib/types/directory-services';
import { formatDirectoryServiceError } from '$lib/utils/directory-services';
import { APIRequestError, getAPIErrorText } from '$lib/utils/http';

export type Snapshot = {
	ad: ActiveDirectory;
	status: ADStatus;
	realms: KerberosRealm[];
	keytabs: KerberosKeytab[];
};

const memory = new Map<string, Snapshot>();

export function recallDirectory(hostname: string): Snapshot | null {
	return memory.get(hostname) ?? null;
}

export function rememberDirectory(hostname: string, value: Snapshot) {
	memory.set(hostname, value);
}

export type Tone = 'good' | 'warning' | 'danger' | 'busy' | 'muted';

export function stateOf(ad: ActiveDirectory, status: ADStatus): { tone: Tone; label: string } {
	if (status.recoveryPending) return { tone: 'danger', label: 'Restore Interrupted' };
	if (status.state === 'JOINING') return { tone: 'busy', label: 'Joining…' };
	if (status.state === 'LEAVING') return { tone: 'busy', label: 'Leaving…' };
	if (ad.membershipPending) return { tone: 'danger', label: 'Needs Attention' };
	if (!ad.joined) return { tone: 'muted', label: ad.domain ? 'Not Joined' : 'Not Set Up' };
	if (!ad.enabled) return { tone: 'muted', label: 'Joined · Off' };
	if (status.state === 'HEALTHY') return { tone: 'good', label: 'Connected' };
	if (status.state === 'FAULTED') return { tone: 'danger', label: 'Connection Failed' };
	return { tone: 'muted', label: 'Not Checked Yet' };
}

export function checked(status: ADStatus): string {
	if (!status.checkedAt || status.checkedAt.startsWith('0001')) return '';
	const date = new Date(status.checkedAt);
	if (Number.isNaN(date.getTime())) return '';
	return date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

export const BACKENDS: { value: ActiveDirectory['idmapBackend']; label: string; help: string }[] = [
	{
		value: 'rid',
		label: 'RID',
		help: 'Works out each account’s Unix ID from its Windows ID. Needs nothing in the directory.'
	},
	{
		value: 'ad',
		label: 'AD Attributes',
		help: 'Uses the Unix IDs stored in the directory (RFC 2307 or SFU attributes).'
	},
	{
		value: 'autorid',
		label: 'AUTORID',
		help: 'Hands out ID ranges to domains as they appear, including trusted ones.'
	}
];

export const SCHEMAS = [
	{ value: 'rfc2307', label: 'RFC 2307' },
	{ value: 'sfu', label: 'SFU' },
	{ value: 'sfu20', label: 'SFU 2.0' }
];

export function backendLabel(value: string): string {
	return BACKENDS.find((backend) => backend.value === value)?.label ?? value.toUpperCase();
}

export function schemaLabel(value: string): string {
	return SCHEMAS.find((schema) => schema.value === value)?.label ?? value;
}

export function rangeLabel(low: number, high: number): string {
	return `${low.toLocaleString()} – ${high.toLocaleString()}`;
}

export function inputOf(ad: ActiveDirectory): ActiveDirectoryInput {
	return {
		domain: ad.domain,
		workgroup: ad.workgroup,
		computerName: ad.computerName,
		site: ad.site,
		computerOU: ad.computerOU,
		domainController: ad.domainController,
		realmId: ad.realmId,
		keytabId: ad.keytabId,
		kerberosPrincipal: ad.kerberosPrincipal,
		joinUsername: ad.keytabId ? '' : ad.joinUsername,
		allowTrustedDomains: ad.allowTrustedDomains,
		useDefaultDomain: ad.useDefaultDomain,
		disableCache: ad.disableCache,
		skipDNSRegistration: ad.skipDNSRegistration,
		idmapBackend: ad.idmapBackend,
		rangeLow: ad.rangeLow,
		rangeHigh: ad.rangeHigh,
		idmapSchema: ad.idmapSchema,
		trustedDomains: ad.trustedDomains.map((mapping) => ({ ...mapping }))
	};
}

export function errorOf(cause: unknown): string {
	if (cause instanceof APIRequestError)
		return formatDirectoryServiceError(getAPIErrorText(cause.response));
	return 'Sylve couldn’t be reached.';
}

export async function save(input: ActiveDirectoryInput, hostname: string): Promise<string> {
	try {
		const result = await updateActiveDirectory(input, { hostname });
		if (result.status === 'error') return formatDirectoryServiceError(getAPIErrorText(result));
		return '';
	} catch (cause) {
		return errorOf(cause);
	}
}

const NETBIOS = /^[A-Za-z0-9][A-Za-z0-9_-]{0,14}$/;
const HOST = /^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$/;
const SITE = /^[A-Za-z0-9][A-Za-z0-9_-]{0,252}$/;
const UNSAFE = /["[\]\r\n\0]/;

export function domainProblem(value: string): string {
	const domain = value.trim();
	if (!domain) return 'Required';
	return HOST.test(domain) && domain.includes('.') ? '' : 'A DNS domain, like ad.example.com';
}

export function netbiosProblem(value: string, required: boolean): string {
	const name = value.trim();
	if (!name) return required ? 'Required' : '';
	return NETBIOS.test(name) ? '' : 'Up to 15 letters, digits, hyphens or underscores';
}

export function hostProblem(value: string): string {
	const host = value.trim();
	if (!host) return '';
	return HOST.test(host) ? '' : 'A host name, like dc1.ad.example.com';
}

export function siteProblem(value: string): string {
	const site = value.trim();
	if (!site) return '';
	return SITE.test(site) ? '' : 'A site name without dots';
}

export function ouProblem(value: string): string {
	const ou = value.trim();
	if (ou.length > 512) return 'At most 512 characters';
	return UNSAFE.test(ou) ? 'No quotes, brackets or line breaks' : '';
}

export function usernameProblem(value: string): string {
	const name = value.trim();
	if (!name) return 'Required';
	if (name.length > 512 || /[%\\\r\n\0]/.test(name) || name.startsWith('-')) {
		return 'A username, like joinuser or joinuser@AD.EXAMPLE.COM';
	}
	return '';
}

export const RANGE_MIN = 1_000_000;
export const RANGE_MAX = 2_147_483_647;

export function rangeProblem(low: string, high: string, autorid = false): string {
	const from = Number(low);
	const to = Number(high);
	if (!low.trim() || !high.trim()) return 'Required';
	if (!Number.isInteger(from) || !Number.isInteger(to)) return 'Whole numbers';
	if (from < RANGE_MIN || to > RANGE_MAX) return 'Between 1,000,000 and 2,147,483,647';
	if (to <= from) return 'The end must be above the start';
	if (autorid && to - from + 1 < 200_000) return 'At least 200,000 IDs for AUTORID';
	return '';
}

export function overlapping(
	mappings: { domain: string; rangeLow: number; rangeHigh: number }[]
): string {
	for (let i = 0; i < mappings.length; i++) {
		for (let j = 0; j < i; j++) {
			if (
				mappings[i].rangeLow <= mappings[j].rangeHigh &&
				mappings[j].rangeLow <= mappings[i].rangeHigh
			) {
				return `${mappings[i].domain || 'A mapping'} overlaps ${mappings[j].domain || 'another'}`;
			}
		}
	}
	return '';
}

export function membershipAction(ad: ActiveDirectory): {
	kind: 'join' | 'leave';
	label: string;
	icon: string;
} {
	switch (ad.membershipPending) {
		case 'join':
			return { kind: 'join', label: 'Retry Join', icon: 'icon-[lucide--rotate-cw]' };
		case 'leave':
			return { kind: 'leave', label: 'Retry Leave', icon: 'icon-[lucide--rotate-cw]' };
		case 'leave-cleanup':
			return { kind: 'leave', label: 'Finish Leaving', icon: 'icon-[lucide--rotate-cw]' };
	}
	return ad.joined
		? { kind: 'leave', label: 'Leave Domain', icon: 'icon-[lucide--log-out]' }
		: { kind: 'join', label: 'Join Domain', icon: 'icon-[lucide--log-in]' };
}

export function signInLabel(ad: ActiveDirectory): { label: string; detail: string } {
	if (ad.keytabId) return { label: 'Keytab', detail: ad.kerberosPrincipal };
	return { label: 'Password', detail: ad.joinUsername };
}

export type Mapping = IDMap;
