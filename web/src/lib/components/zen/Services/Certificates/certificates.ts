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
import {
	CERTIFICATE_DOMAIN_MAX_LENGTH,
	CERTIFICATE_NAME_MAX_LENGTH,
	CERTIFICATE_PEM_MAX_BYTES,
	type Certificate,
	type CertificateType
} from '$lib/types/services/certificates';
import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';

export type Memory = { certificates: Certificate[]; entries: DynamicDNSEntry[] };

const memory = new Map<string, Memory>();

export function recallCertificates(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberCertificates(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export type Kind = Exclude<CertificateType, 'system-default'>;

export const KINDS: { value: Kind; label: string; icon: string; summary: string }[] = [
	{
		value: 'sylve-managed',
		label: 'Sylve.app',
		icon: 'icon-[lucide--cloud]',
		summary: 'A trusted certificate for your Sylve.app name, renewed automatically.'
	},
	{
		value: 'lets-encrypt',
		label: 'Let’s Encrypt',
		icon: 'icon-[lucide--lock-keyhole]',
		summary: 'A trusted certificate for your own domain. Needs port 443 open to the internet.'
	},
	{
		value: 'imported',
		label: 'Import',
		icon: 'icon-[lucide--file-key]',
		summary: 'Use a certificate and private key you already have.'
	},
	{
		value: 'self-signed',
		label: 'Self-Signed',
		icon: 'icon-[lucide--signature]',
		summary: 'Works without internet access, but browsers warn about it.'
	}
];

export function typeLabel(certificate: Certificate): string {
	switch (certificate.type) {
		case 'imported':
			return 'Imported';
		case 'self-signed':
			return 'Self-Signed';
		case 'lets-encrypt':
			return 'Let’s Encrypt';
		case 'sylve-managed':
			return 'Sylve.app';
		default:
			return 'Built In';
	}
}

export function typeNote(certificate: Certificate): string {
	if (certificate.type === 'lets-encrypt' && certificate.staging) return 'Staging · Not trusted';
	if (certificate.type === 'lets-encrypt' || certificate.type === 'sylve-managed') {
		return 'Renews automatically';
	}
	if (certificate.type === 'imported') return 'You renew it';
	return 'Not trusted by browsers';
}

export const ISSUING = new Set<Certificate['issuanceStatus']>([
	'submitting',
	'queued',
	'processing',
	'blocked'
]);

export function issuing(certificate: Certificate): boolean {
	return ISSUING.has(certificate.issuanceStatus);
}

export type Action = {
	id: string;
	label: string;
	icon: string;
	blocked: string;
	destructive?: boolean;
	run: () => void;
};

export type Tone = 'good' | 'warning' | 'danger' | 'busy' | 'muted';
export type Status = { tone: Tone; label: string; note: string };

const DAY = 86_400_000;

export function when(value: string | null | undefined, time = false): string {
	if (!value) return '';
	const date = new Date(value);
	if (Number.isNaN(date.getTime())) return value;
	return time
		? date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })
		: date.toLocaleDateString([], { dateStyle: 'medium' });
}

export function renewsFrom(certificate: Certificate): string {
	if (!certificate.notAfter) return '';
	const expires = new Date(certificate.notAfter).getTime();
	if (!Number.isFinite(expires)) return '';
	return new Date(expires - 30 * DAY).toISOString();
}

export function statusOf(certificate: Certificate, now: number): Status {
	const retry = certificate.issuanceRetryAt
		? `Next check ${when(certificate.issuanceRetryAt, true)}`
		: '';
	if (!certificate.ready) {
		switch (certificate.issuanceStatus) {
			case 'submitting':
			case 'queued':
			case 'processing':
				return { tone: 'busy', label: 'Issuing…', note: retry };
			case 'blocked':
				return { tone: 'warning', label: 'Waiting for Sylve.app', note: retry };
			case 'failed':
				return { tone: 'danger', label: 'Issuance Failed', note: certificate.issuanceError };
			default:
				return { tone: 'danger', label: 'Unavailable', note: certificate.issuanceError };
		}
	}
	if (certificate.issuanceOperation === 'renewal' && issuing(certificate)) {
		return { tone: 'busy', label: 'Renewing…', note: retry };
	}
	const starts = certificate.notBefore ? new Date(certificate.notBefore).getTime() : NaN;
	const expires = certificate.notAfter ? new Date(certificate.notAfter).getTime() : NaN;
	if (!Number.isFinite(starts) || !Number.isFinite(expires) || expires <= starts) {
		return { tone: 'danger', label: 'Invalid Dates', note: '' };
	}
	if (starts > now) {
		return { tone: 'danger', label: 'Not Valid Yet', note: `From ${when(certificate.notBefore)}` };
	}
	if (expires <= now) {
		return { tone: 'danger', label: 'Expired', note: when(certificate.notAfter) };
	}
	if (certificate.issuanceOperation === 'renewal' && certificate.issuanceStatus === 'failed') {
		return {
			tone: 'warning',
			label: 'Renewal Failed',
			note: certificate.issuanceError || `Expires ${when(certificate.notAfter)}`
		};
	}
	const days = Math.ceil((expires - now) / DAY);
	if (days <= 30) {
		return {
			tone: 'warning',
			label: days === 1 ? 'Expires Tomorrow' : `Expires in ${days} Days`,
			note: when(certificate.notAfter)
		};
	}
	return { tone: 'good', label: 'Valid', note: `Until ${when(certificate.notAfter)}` };
}

export function managedEntries(entries: DynamicDNSEntry[]): DynamicDNSEntry[] {
	return entries.filter((entry) => entry.provider === 'sylve' && entry.credentialConfigured);
}

export function domainSuggestions(entries: DynamicDNSEntry[]): string[] {
	return [
		...new Set(
			entries
				.filter((entry) => entry.enabled)
				.map((entry) => entry.hostname.trim().toLowerCase().replace(/\.$/, ''))
				.filter(Boolean)
		)
	].sort();
}

export type Form = {
	kind: Kind | '';
	name: string;
	domain: string;
	entry: string;
	staging: boolean;
	certificate: string;
	privateKey: string;
	validateDomain: boolean;
};

export type Field = 'kind' | 'name' | 'domain' | 'entry' | 'certificate' | 'privateKey';

const LABEL = /^[a-z0-9_][a-z0-9_-]{0,62}$/;

export function cleanDomain(value: string): string {
	return value.trim().toLowerCase().replace(/\.$/, '');
}

function domainProblem(domain: string, kind: Kind | ''): string {
	if (!domain) return 'Required';
	if (domain.length > CERTIFICATE_DOMAIN_MAX_LENGTH) return 'At most 253 characters';
	const wildcard = domain.startsWith('*.');
	const bare = wildcard ? domain.slice(2) : domain;
	const ip = isValidIPv4(bare) || isValidIPv6(bare);
	if (kind === 'lets-encrypt' && (wildcard || ip)) return 'A host name, without a wildcard';
	if (wildcard && ip) return 'Wildcards need a host name';
	if (ip) return '';
	return bare.split('.').every((label) => LABEL.test(label))
		? ''
		: 'A host name, like sylve.example.com';
}

export function problems(
	form: Form,
	certificates: Certificate[],
	editing: Certificate | null,
	entries: DynamicDNSEntry[]
): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const kind = editing ? (editing.type as Kind) : form.kind;
	if (!kind) issues.kind = 'Required';
	const name = form.name.trim();
	if (!name) issues.name = 'Required';
	else if (name.length > CERTIFICATE_NAME_MAX_LENGTH) issues.name = 'At most 128 characters';
	else if (
		certificates.some((certificate) => certificate.name === name && certificate.id !== editing?.id)
	) {
		issues.name = 'Another certificate has this name';
	}
	if (kind === 'sylve-managed') {
		if (!editing && !managedEntries(entries).some((entry) => String(entry.id) === form.entry)) {
			issues.entry = 'Required';
		}
	} else if (kind) {
		const domain = domainProblem(cleanDomain(form.domain), kind);
		if (domain) issues.domain = domain;
	}
	if (kind === 'imported') {
		const certificate = form.certificate.trim();
		const key = form.privateKey.trim();
		if (!editing || certificate || key) {
			if (!certificate)
				issues.certificate = editing ? 'Add it with the new private key' : 'Required';
			else if (!certificate.includes('-----BEGIN CERTIFICATE-----')) {
				issues.certificate = 'A PEM certificate';
			}
			if (!key) issues.privateKey = editing ? 'Add it with the new certificate' : 'Required';
			else if (!/-----BEGIN [A-Z ]*PRIVATE KEY-----/.test(key))
				issues.privateKey = 'A PEM private key';
		}
		const encoder = new TextEncoder();
		if (encoder.encode(certificate).byteLength > CERTIFICATE_PEM_MAX_BYTES) {
			issues.certificate = 'At most 1 MiB';
		}
		if (encoder.encode(key).byteLength > CERTIFICATE_PEM_MAX_BYTES) {
			issues.privateKey = 'At most 1 MiB';
		}
	}
	return issues;
}

export function serverProblem(
	response: APIResponse,
	kind: Kind
): { field: Field | null; message: string; detail: string } {
	const text = getAPIErrorText(response).trim();
	const detail = text.replace(/^[^:]*:\s*/, '');
	const lower = text.toLowerCase();
	if (lower.includes('already exists')) {
		return { field: 'name', message: 'Another certificate has this name', detail: '' };
	}
	if (lower.includes('name is required') || lower.includes('name must not exceed')) {
		return { field: 'name', message: 'Required', detail: '' };
	}
	if (lower.includes('dynamic dns')) {
		return {
			field: 'entry',
			message: detail.charAt(0).toUpperCase() + detail.slice(1),
			detail: ''
		};
	}
	if (lower.includes('do not form a valid pair')) {
		return { field: 'privateKey', message: 'Doesn’t match the certificate', detail: '' };
	}
	if (lower.includes('private key pem')) {
		return { field: 'privateKey', message: 'Not a usable private key', detail };
	}
	if (
		lower.includes('does not match') ||
		lower.includes('domain is') ||
		lower.includes('wildcard') ||
		lower.includes('requires a non-wildcard')
	) {
		return {
			field: 'domain',
			message: lower.includes('does not match')
				? 'The certificate isn’t for this domain'
				: 'Not a usable domain',
			detail: ''
		};
	}
	if (
		kind === 'imported' &&
		(lower.includes('certificate pem') ||
			lower.includes('parse certificate') ||
			lower.includes('expired') ||
			lower.includes('not valid before') ||
			lower.includes('server authentication'))
	) {
		return { field: 'certificate', message: 'Not a usable certificate', detail };
	}
	if (lower.startsWith('certificate issuance failed')) {
		return {
			field: null,
			message:
				kind === 'lets-encrypt'
					? 'Let’s Encrypt couldn’t issue the certificate.'
					: 'The certificate couldn’t be issued.',
			detail
		};
	}
	return {
		field: null,
		message: 'The certificate couldn’t be saved.',
		detail: text
	};
}

export function actionError(
	response: APIResponse | null,
	fallback: string
): { error: string; detail: string } {
	if (!response) return { error: 'Sylve couldn’t be reached.', detail: '' };
	const text = getAPIErrorText(response).trim();
	const detail = text.replace(/^[^:]*:\s*/, '');
	return { error: fallback, detail: detail.charAt(0).toUpperCase() + detail.slice(1) };
}
