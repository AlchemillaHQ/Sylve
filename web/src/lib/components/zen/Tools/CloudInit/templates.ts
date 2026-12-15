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
	CloudInitTemplateYAMLProblemSchema,
	type CloudInitTemplate,
	type CloudInitTemplateYAMLProblem
} from '$lib/types/utilities/cloud-init';

export type Network = 'DHCP' | 'Static' | 'Custom';

export type Mode =
	| { kind: 'new' }
	| { kind: 'edit'; template: CloudInitTemplate }
	| { kind: 'copy'; template: CloudInitTemplate };

export type Row = {
	template: CloudInitTemplate;
	hostname: string;
	users: string[];
	network: Network;
	address: string;
	updated: number;
};

export const BLANK = 'blank';

export const EXAMPLES = [
	{ value: BLANK, label: 'Blank' },
	{ value: 'Simple', label: 'Simple' },
	{ value: 'FreeBSD Network Config', label: 'FreeBSD With Static IP' },
	{ value: 'Debian Network Config', label: 'Debian With Static IP' },
	{ value: 'Docker', label: 'Docker Host' }
];

export const PLACEHOLDERS = {
	name: 'Debian Web Server',
	user: [
		'#cloud-config',
		'users:',
		'  - name: admin',
		'    sudo: ALL=(ALL) NOPASSWD:ALL',
		'    ssh_authorized_keys:',
		'      - ssh-ed25519 AAAAC3Nza… you@laptop',
		'packages:',
		'  - curl',
		'  - qemu-guest-agent'
	].join('\n'),
	meta: ['instance-id: web-01', 'local-hostname: web-01'].join('\n'),
	networkConfig: [
		'# Leave empty for DHCP, or set an address:',
		'version: 2',
		'ethernets:',
		'  eth0:',
		'    addresses: [192.168.1.20/24]',
		'    gateway4: 192.168.1.1',
		'    nameservers: {addresses: [1.1.1.1]}'
	].join('\n')
};

function scalar(value: string): string {
	return value
		.replace(/\s+#.*$/, '')
		.trim()
		.replace(/^(['"])(.*)\1$/, '$2')
		.trim();
}

export function hostnameOf(template: CloudInitTemplate): string {
	const meta = template.meta.match(/^\s*local-hostname:\s*(.+?)\s*$/m);
	if (meta) return scalar(meta[1]);
	const user = template.user.match(/^(?:hostname|fqdn):\s*(.+?)\s*$/m);
	return user ? scalar(user[1]) : '';
}

export function usersOf(template: CloudInitTemplate): string[] {
	const found: string[] = [];
	const inline = template.user.match(/^users:\s*\[(.*)\]\s*$/m);
	if (inline) {
		if (/(^|[[,\s])default\s*(,|$)/.test(inline[1])) found.push('default');
		for (const match of inline[1].matchAll(/name:\s*['"]?([^,'"}\s]+)/g)) found.push(match[1]);
	}
	const lines = template.user.split('\n');
	const start = lines.findIndex((line) => /^users:\s*$/.test(line));
	for (const line of start < 0 ? [] : lines.slice(start + 1)) {
		if (/^[^\s#-]/.test(line)) break;
		const named = line.match(/^\s*(?:-\s*)?name:\s*(.+?)\s*$/);
		if (named) found.push(scalar(named[1]));
		else if (/^\s*-\s*default\s*$/.test(line)) found.push('default');
	}
	return [...new Set(found.filter(Boolean))];
}

export function networkOf(template: CloudInitTemplate): { mode: Network; address: string } {
	const text = template.networkConfig;
	if (!text.trim()) return { mode: 'DHCP', address: '' };
	const address =
		text.match(/^\s*-\s*['"]?([0-9a-fA-F.:]+\/\d{1,3})/m) ??
		text.match(/addresses:\s*\[\s*['"]?([0-9a-fA-F.:]+\/\d{1,3})/);
	if (address) return { mode: 'Static', address: address[1] };
	if (/dhcp[46]:\s*(true|yes|on)\b/i.test(text)) return { mode: 'DHCP', address: '' };
	return { mode: 'Custom', address: '' };
}

function timeOf(value: string): number {
	const time = new Date(value).getTime();
	return Number.isNaN(time) ? 0 : time;
}

export function buildRows(templates: CloudInitTemplate[]): Row[] {
	return templates.map((template) => {
		const network = networkOf(template);
		return {
			template,
			hostname: hostnameOf(template),
			users: usersOf(template),
			network: network.mode,
			address: network.address,
			updated: timeOf(template.updatedAt)
		};
	});
}

export function searchText(row: Row): string {
	return [row.template.name, row.hostname, ...row.users, row.network, row.address]
		.join(' ')
		.toLocaleLowerCase();
}

function sameName(a: string, b: string): boolean {
	return a.trim().toLocaleLowerCase() === b.trim().toLocaleLowerCase();
}

export function nameIssue(name: string, templates: CloudInitTemplate[], id: number | null): string {
	const value = name.trim();
	if (!value) return 'Required';
	if ([...value].length > 255) return 'Use at most 255 characters';
	if (templates.some((template) => template.id !== id && sameName(template.name, value))) {
		return 'Another template has this name';
	}
	return '';
}

export function uniqueName(name: string, templates: CloudInitTemplate[]): string {
	const base = [...name.trim()].slice(0, 248).join('');
	const taken = (candidate: string) =>
		templates.some((template) => sameName(template.name, candidate));
	if (!taken(base)) return base;
	for (let number = 2; ; number += 1) {
		const candidate = `${base} ${number}`;
		if (!taken(candidate)) return candidate;
	}
}

export function copyName(name: string, templates: CloudInitTemplate[]): string {
	return uniqueName(`Copy of ${name.trim()}`, templates);
}

export function yamlProblem(response: APIResponse): CloudInitTemplateYAMLProblem | null {
	const parsed = CloudInitTemplateYAMLProblemSchema.safeParse(response.data);
	return parsed.success ? parsed.data : null;
}

function codesOf(response: Pick<APIResponse, 'error' | 'message'>): string[] {
	const errors = Array.isArray(response.error) ? response.error : [response.error ?? ''];
	return [...errors, response.message ?? ''].map((code) => code.trim()).filter(Boolean);
}

export function hasCode(response: Pick<APIResponse, 'error' | 'message'>, code: string): boolean {
	return codesOf(response).includes(code);
}

const REASONS: Record<string, string> = {
	cloud_init_template_name_conflict: 'Another template has this name.',
	cloud_init_template_not_found: 'This template isn’t there anymore.',
	invalid_cloud_init_template: 'Fill in the name, user data and meta data.',
	invalid_template_id: 'This template isn’t valid.',
	request_too_large: 'The template is too large to save.',
	invalid_request: 'Something in the template isn’t valid.',
	forbidden: 'You don’t have permission to do this.'
};

export function templateReason(
	response: Pick<APIResponse, 'error' | 'message'>,
	fallback: string
): string {
	for (const code of codesOf(response)) {
		if (REASONS[code]) return REASONS[code];
	}
	return fallback;
}
