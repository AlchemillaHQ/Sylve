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
import type { ContainerListItem, RegistryCredential } from '$lib/types/container/container';
import { describeContainerError } from '$lib/utils/container/errors';
import { getAPIErrorText } from '$lib/utils/http';

export type Memory = { logins: RegistryCredential[]; containers: ContainerListItem[] };

const memory = new Map<string, Memory>();

export function recallLogins(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberLogins(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

const DOCKER_HUB = ['docker.io', 'index.docker.io', 'registry-1.docker.io'];

const NAMES: Record<string, string> = {
	'docker.io': 'Docker Hub',
	'ghcr.io': 'GitHub',
	'quay.io': 'Quay',
	'registry.gitlab.com': 'GitLab',
	'gcr.io': 'Google',
	'public.ecr.aws': 'Amazon ECR Public',
	'mcr.microsoft.com': 'Microsoft'
};

export function hostOf(registry: string): string {
	const host = registry.trim().toLowerCase();
	return DOCKER_HUB.includes(host) ? 'docker.io' : host;
}

export function registryOf(image: string): string {
	const slash = image.indexOf('/');
	const first = slash < 0 ? '' : image.slice(0, slash);
	if (first && (first.includes('.') || first.includes(':') || first === 'localhost')) {
		return hostOf(first);
	}
	return 'docker.io';
}

export function friendlyName(registry: string): string {
	return NAMES[hostOf(registry)] ?? '';
}

export function pullersOf(
	login: RegistryCredential,
	containers: ContainerListItem[]
): ContainerListItem[] {
	const host = hostOf(login.registry);
	return containers.filter((container) => registryOf(container.image) === host);
}

export type Form = { registry: string; username: string; password: string };
export type Field = keyof Form;

const HOST = /^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:\d{1,5})?$/;

export function problems(
	form: Form,
	logins: RegistryCredential[],
	editing: boolean
): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const registry = form.registry.trim();
	if (!registry) issues.registry = 'Required';
	else if (!HOST.test(registry)) {
		issues.registry = registry.includes('/')
			? `Just the host, like ${registry.replace(/^[a-z]+:\/\//i, '').split('/')[0] || 'ghcr.io'}`
			: 'A host name, like ghcr.io';
	} else if (!editing && logins.some((login) => hostOf(login.registry) === hostOf(registry))) {
		issues.registry = 'There’s already a login for it. Edit that one.';
	}
	if (!form.username.trim()) issues.username = 'Required';
	if (!form.password) issues.password = 'Required';
	return issues;
}

export type Problem =
	| { kind: 'field'; field: Field; message: string }
	| { kind: 'unchecked'; message: string; detail: string }
	| { kind: 'general'; message: string; detail: string };

export function serverProblem(response: APIResponse, registry: string): Problem {
	const text = getAPIErrorText(response).trim();
	const colon = text.indexOf(':');
	const code = colon < 0 ? text : text.slice(0, colon);
	const detail = colon < 0 ? '' : text.slice(colon + 1).trim();
	switch (code) {
		case 'registry_login_refused':
			return { kind: 'field', field: 'password', message: 'Refused by the registry' };
		case 'registry_unreachable':
			return { kind: 'unchecked', message: `Sylve couldn’t reach ${registry}.`, detail };
		case 'registry_check_unavailable':
			return { kind: 'unchecked', message: 'Sylve couldn’t check the login.', detail };
	}
	const general = describeContainerError(response);
	return { kind: 'general', message: general.title, detail: general.detail };
}
