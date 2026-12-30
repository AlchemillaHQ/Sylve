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
import type { CatalogPlan } from '$lib/types/container/catalog';
import type {
	ContainerCreateRequest,
	ContainerMount,
	ContainerNetwork,
	ContainerRestart
} from '$lib/types/container/container';
import { parseSizeInputToBytes } from '$lib/utils/bytes';
import { describeContainerError } from '$lib/utils/container/errors';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4 } from '$lib/utils/string';
import { exactSize } from '../../Jails/jails';

export type Step = 'basics' | 'image' | 'network' | 'storage' | 'resources' | 'advanced' | 'review';

export const STEPS: { id: Step; label: string }[] = [
	{ id: 'basics', label: 'Basics' },
	{ id: 'image', label: 'Image' },
	{ id: 'network', label: 'Network' },
	{ id: 'storage', label: 'Storage' },
	{ id: 'resources', label: 'Resources' },
	{ id: 'advanced', label: 'Advanced' },
	{ id: 'review', label: 'Review' }
];

export const MEMBER_STEPS = STEPS.filter((step) => step.id !== 'basics' && step.id !== 'review');

export type Field =
	| 'name'
	| 'title'
	| 'ocId'
	| 'pool'
	| 'image'
	| 'env'
	| 'network'
	| 'ip'
	| 'hostname'
	| 'ports'
	| 'mounts'
	| 'cores'
	| 'memory'
	| 'startOrder'
	| 'restartRetries'
	| 'stopTimeout'
	| 'workDir'
	| 'annotations'
	| 'extraHosts'
	| 'shmSize'
	| 'devfsRuleset';

export const FIELD_STEP: Record<Field, Step> = {
	name: 'basics',
	title: 'basics',
	ocId: 'basics',
	pool: 'basics',
	image: 'image',
	env: 'image',
	network: 'network',
	ip: 'network',
	hostname: 'network',
	ports: 'network',
	mounts: 'storage',
	cores: 'resources',
	memory: 'resources',
	startOrder: 'resources',
	restartRetries: 'resources',
	stopTimeout: 'resources',
	workDir: 'advanced',
	annotations: 'advanced',
	extraHosts: 'advanced',
	shmSize: 'advanced',
	devfsRuleset: 'advanced'
};

const MEMBER_FIELDS = new Set<Field>(['name', 'title', 'ocId', 'pool', 'startOrder', 'network']);

export type Suggestion = { label: string; target: string; volume: string; owner: string };

export type PortRow = {
	protocol: 'tcp' | 'udp';
	hostIp: string;
	hostPort: string;
	containerPort: string;
};
type EnvRow = { name: string; value: string };

export type Extra = {
	webPort: number;
	webHttps: boolean;
	catalogApp: string;
	stack: string;
	stackTitle: string;
	service: string;
	secrets: Record<string, string>;
};

export type Draft = {
	name: string;
	title: string;
	ocId: string;
	pool: string;
	description: string;
	image: string;
	os: '' | 'freebsd' | 'linux';
	pullImage: boolean;
	env: EnvRow[];
	network: string;
	ip: string;
	hostname: string;
	ports: PortRow[];
	mounts: ContainerMount[];
	limits: boolean;
	cores: string;
	memory: string;
	startAtBoot: boolean;
	startOrder: string;
	startAfterCreate: boolean;
	restart: ContainerRestart;
	restartRetries: string;
	stopTimeout: string;
	command: string;
	entrypoint: string;
	workDir: string;
	user: string;
	annotations: string;
	extraHosts: string;
	shmSize: string;
	devfsRuleset: string;
	extra: Extra;
};

export function initialDraft(): Draft {
	return {
		name: '',
		title: '',
		ocId: '',
		pool: '',
		description: '',
		image: '',
		os: '',
		pullImage: false,
		env: [],
		network: 'default',
		ip: '',
		hostname: '',
		ports: [],
		mounts: [],
		limits: false,
		cores: '',
		memory: '',
		startAtBoot: false,
		startOrder: '0',
		startAfterCreate: true,
		restart: 'no',
		restartRetries: '0',
		stopTimeout: '10',
		command: '',
		entrypoint: '',
		workDir: '',
		user: '',
		annotations: '',
		extraHosts: '',
		shmSize: '',
		devfsRuleset: '',
		extra: {
			webPort: 0,
			webHttps: false,
			catalogApp: '',
			stack: '',
			stackTitle: '',
			service: '',
			secrets: {}
		}
	};
}

export type Pool = { name: string; free: number; blocked: string };

export type Context = {
	names: Set<string>;
	ids: Set<number>;
	pools: Pool[];
	networks: ContainerNetwork[];
	hostAdmin: boolean;
	logicalCores: number;
};

export const RESTARTS: { value: ContainerRestart; label: string }[] = [
	{ value: 'no', label: 'Never' },
	{ value: 'on-failure', label: 'On Failure' },
	{ value: 'always', label: 'Always' },
	{ value: 'unless-stopped', label: 'Unless Stopped' }
];

export const OS_OPTIONS: { value: Draft['os']; label: string }[] = [
	{ value: '', label: 'Auto' },
	{ value: 'freebsd', label: 'FreeBSD' },
	{ value: 'linux', label: 'Linux' }
];

const NAME = /^[A-Za-z0-9][A-Za-z0-9-]{0,62}$/;
const ENV = /^[A-Za-z_][A-Za-z0-9_]*$/;
const VOLUME = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$/;
const ANNOTATION = /^[A-Za-z0-9][A-Za-z0-9._/-]*$/;
const HOST = /^[A-Za-z0-9][A-Za-z0-9.-]*$/;
const SIZE = /^[0-9]+[KkMmGg]?[Bb]?$/;

export function lines(text: string): string[] {
	return text
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

export function whole(value: string, min: number, max: number): number | null {
	const text = value.trim();
	if (!/^\d+$/.test(text)) return null;
	const number = Number(text);
	return number >= min && number <= max ? number : null;
}

function isIP(value: string): boolean {
	return isValidIPv4(value) || /^[0-9a-fA-F:]+$/.test(value);
}

function networkOf(draft: Draft, context: Context): ContainerNetwork | undefined {
	return context.networks.find((network) => network.name === draft.network);
}

function canPublish(draft: Draft, context: Context): boolean {
	return draft.network !== 'host' && !networkOf(draft, context)?.switchId;
}

function inSubnet(ip: string, subnet: string): boolean {
	const [base, bits] = subnet.split('/');
	const prefix = Number(bits);
	if (!isValidIPv4(base) || !Number.isInteger(prefix)) return true;
	const number = (address: string) =>
		address.split('.').reduce((total, part) => total * 256 + Number(part), 0);
	const size = 2 ** (32 - prefix);
	return Math.floor(number(ip) / size) === Math.floor(number(base) / size);
}

function hostMount(mount: ContainerMount): boolean {
	return mount.type === 'path' || (mount.type === 'dataset' && !mount.source.startsWith('./'));
}

function portProblem(draft: Draft, context: Context): string {
	const seen = new Set<string>();
	for (const port of draft.ports) {
		const host = whole(port.hostPort, 1, 65535);
		const inside = whole(port.containerPort, 1, 65535);
		if (host === null || inside === null) return 'Ports are numbers from 1 to 65535';
		if (port.hostIp.trim() && !isIP(port.hostIp.trim())) return 'A host address isn’t valid';
		const key = `${host}/${port.protocol}`;
		if (seen.has(key)) return `Host port ${key} is used twice`;
		seen.add(key);
		if (host < 1024 && !context.hostAdmin) {
			return 'Only node admins can publish host ports below 1024';
		}
	}
	return '';
}

function mountProblem(draft: Draft, context: Context): string {
	const targets = new Set<string>();
	for (const mount of draft.mounts) {
		const target = mount.target.trim();
		if (!target.startsWith('/') || target === '/') {
			return 'Every mount needs an absolute path in the container';
		}
		if (targets.has(target)) return `Two mounts use ${target}`;
		targets.add(target);
		const source = mount.source.trim();
		if (mount.type === 'volume' && !VOLUME.test(source)) {
			return 'Volume names use letters, digits, dots, dashes and underscores';
		}
		if (mount.type === 'dataset' && !source) return 'Choose a dataset for every dataset mount';
		if (mount.type === 'path' && !source.startsWith('/')) {
			return 'Host directories need an absolute path';
		}
		if (hostMount(mount) && !context.hostAdmin) {
			return 'Only node admins can mount host directories or datasets';
		}
	}
	return '';
}

function envProblem(draft: Draft): string {
	const seen = new Set<string>();
	for (const entry of draft.env) {
		const name = entry.name.trim();
		if (!name) {
			if (entry.value) return 'Every value needs a name';
			continue;
		}
		if (!ENV.test(name)) return `${name} isn’t a valid name`;
		if (seen.has(name)) return `${name} is set twice`;
		seen.add(name);
	}
	return '';
}

function annotationsOf(text: string): Record<string, string> {
	return Object.fromEntries(
		lines(text).map((line) => {
			const index = line.indexOf('=');
			return index < 0 ? [line, ''] : [line.slice(0, index).trim(), line.slice(index + 1).trim()];
		})
	);
}

export function problems(
	draft: Draft,
	context: Context,
	member = false
): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const name = draft.name.trim();
	if (!name) issues.name = 'Required';
	else if (!NAME.test(name))
		issues.name = 'Letters, digits and hyphens, starting with a letter or digit';
	else if (context.names.has(name.toLowerCase())) issues.name = 'Another container has this name';
	if ([...draft.title.trim()].length > 63) issues.title = 'At most 63 characters';
	const id = whole(draft.ocId, 1, 9999);
	if (!draft.ocId.trim()) issues.ocId = 'Required';
	else if (id === null) issues.ocId = 'A number from 1 to 9999';
	else if (context.ids.has(id)) issues.ocId = 'Already in use';
	const pool = context.pools.find((entry) => entry.name === draft.pool);
	if (!draft.pool) issues.pool = 'Required';
	else if (pool?.blocked) issues.pool = pool.blocked;

	const image = draft.image.trim();
	if (!image) issues.image = 'Required';
	else if (/\s/.test(image)) issues.image = 'Image names have no spaces';
	const env = envProblem(draft);
	if (env) issues.env = env;

	if (draft.network === 'host' && !context.hostAdmin) {
		issues.network = 'Only node admins can use the host network';
	} else if (
		draft.network !== 'host' &&
		draft.network !== 'default' &&
		!networkOf(draft, context)
	) {
		issues.network = 'This network no longer exists';
	}
	const ip = draft.ip.trim();
	const network = networkOf(draft, context);
	if (ip && draft.network !== 'host') {
		if (!isValidIPv4(ip)) issues.ip = 'An IPv4 address';
		else if (network && (!inSubnet(ip, network.subnet) || ip === network.gateway)) {
			issues.ip = `An unused address in ${network.subnet}`;
		}
	}
	const hostname = draft.hostname.trim();
	if (hostname && !NAME.test(hostname)) issues.hostname = 'Letters, digits and hyphens';
	if (canPublish(draft, context)) {
		const ports = portProblem(draft, context);
		if (ports) issues.ports = ports;
	}
	const mounts = mountProblem(draft, context);
	if (mounts) issues.mounts = mounts;

	if (draft.limits) {
		const max = context.logicalCores || 1024;
		const cores = whole(draft.cores, 0, max);
		if (draft.cores.trim() && cores === null) {
			issues.cores = context.logicalCores
				? `A number from 0 to ${context.logicalCores}`
				: 'A whole number';
		}
		if (draft.memory.trim() && !parseSizeInputToBytes(draft.memory)) {
			issues.memory = 'A size like 512 MiB or 2 GiB';
		}
	}
	if (whole(draft.startOrder || '0', 0, 1_000_000) === null) issues.startOrder = 'A whole number';
	if (draft.restart === 'on-failure' && whole(draft.restartRetries || '0', 0, 1_000_000) === null) {
		issues.restartRetries = 'A whole number';
	}
	if (whole(draft.stopTimeout || '10', 0, 86_400) === null)
		issues.stopTimeout = 'Seconds, up to a day';

	const workDir = draft.workDir.trim();
	if (workDir && !workDir.startsWith('/')) issues.workDir = 'An absolute path';
	const annotations = lines(draft.annotations);
	if (annotations.length && !context.hostAdmin) {
		issues.annotations = 'Only node admins can set jail permissions';
	} else if (annotations.some((line) => !ANNOTATION.test(line.split('=')[0].trim()))) {
		issues.annotations = 'One name=value per line';
	}
	if (
		lines(draft.extraHosts).some((line) => {
			const index = line.indexOf(':');
			return index < 1 || !HOST.test(line.slice(0, index)) || !isIP(line.slice(index + 1));
		})
	) {
		issues.extraHosts = 'One name:address per line';
	}
	const shm = draft.shmSize.trim();
	if (shm && !SIZE.test(shm)) issues.shmSize = 'A size like 64m or 1g';
	const devfs = draft.devfsRuleset.trim();
	if (devfs && !context.hostAdmin) {
		issues.devfsRuleset = 'Only node admins can set custom devfs rules';
	} else if (
		devfs.split('\n').some((line) => {
			const trimmed = line.trim();
			return trimmed.startsWith('[') && trimmed.endsWith(']');
		})
	) {
		issues.devfsRuleset = 'Devfs rules cannot define ruleset headers';
	}

	if (member) {
		for (const field of MEMBER_FIELDS) delete issues[field];
	}
	return issues;
}

export function hasStepProblems(step: Step, issues: Partial<Record<Field, string>>): boolean {
	return (Object.keys(issues) as Field[]).some((field) => FIELD_STEP[field] === step);
}

export function createRequest(draft: Draft): ContainerCreateRequest {
	const memory = draft.limits && draft.memory.trim() ? parseSizeInputToBytes(draft.memory) : 0;
	const publish = draft.network !== 'host';
	return {
		ocId: Number(draft.ocId),
		name: draft.name.trim(),
		title: draft.title.trim(),
		description: draft.description.trim(),
		pool: draft.pool,
		cores: draft.limits ? Number(draft.cores || 0) : 0,
		memory: memory ?? 0,
		startAtBoot: draft.startAtBoot,
		startOrder: Number(draft.startOrder || 0),
		startAfterCreate: draft.startAfterCreate,
		image: draft.image.trim(),
		os: draft.os,
		command: lines(draft.command),
		entrypoint: lines(draft.entrypoint),
		workDir: draft.workDir.trim(),
		user: draft.user.trim(),
		hostname: publish ? draft.hostname.trim() : '',
		env: draft.env
			.filter((entry) => entry.name.trim())
			.map((entry) => ({ name: entry.name.trim(), value: entry.value })),
		network: draft.network,
		ip: publish ? draft.ip.trim() : '',
		ports: publish
			? draft.ports.map((port) => ({
					protocol: port.protocol,
					hostIp: port.hostIp.trim() || undefined,
					hostPort: Number(port.hostPort),
					containerPort: Number(port.containerPort)
				}))
			: [],
		mounts: draft.mounts.map((mount) => ({
			...mount,
			source: mount.source.trim(),
			target: mount.target.trim()
		})),
		restart: draft.restart,
		restartRetries: draft.restart === 'on-failure' ? Number(draft.restartRetries || 0) : 0,
		stopTimeout: Number(draft.stopTimeout || 10),
		annotations: annotationsOf(draft.annotations),
		extraHosts: lines(draft.extraHosts),
		shmSize: draft.shmSize.trim(),
		devfsRuleset: draft.devfsRuleset.trim(),
		pullImage: draft.pullImage,
		webPort: draft.extra.webPort,
		webHttps: draft.extra.webHttps,
		catalogApp: draft.extra.catalogApp,
		stack: draft.extra.stack || undefined,
		stackTitle: draft.extra.stackTitle || undefined,
		service: draft.extra.service || undefined,
		secrets: Object.keys(draft.extra.secrets).length ? draft.extra.secrets : undefined
	};
}

export function draftOf(request: Partial<ContainerCreateRequest>, base: Draft): Draft {
	const memory = request.memory ?? 0;
	return {
		...base,
		name: request.name ?? base.name,
		title: request.title ?? base.title,
		description: request.description ?? base.description,
		image: request.image ?? base.image,
		os: request.os ?? base.os,
		pullImage: request.pullImage ?? false,
		env: (request.env ?? []).map((entry) => ({ ...entry })),
		network: request.network || base.network,
		ip: request.ip ?? '',
		hostname: request.hostname ?? '',
		ports: (request.ports ?? []).map((port) => ({
			protocol: port.protocol,
			hostIp: port.hostIp ?? '',
			hostPort: String(port.hostPort),
			containerPort: String(port.containerPort)
		})),
		mounts: (request.mounts ?? []).map((mount) => ({ ...mount })),
		limits: Boolean(request.cores || memory),
		cores: request.cores ? String(request.cores) : '',
		memory: memory ? exactSize(memory) : '',
		startAfterCreate: request.startAfterCreate ?? base.startAfterCreate,
		restart: request.restart ?? base.restart,
		restartRetries: String(request.restartRetries ?? 0),
		stopTimeout: String(request.stopTimeout || 10),
		command: (request.command ?? []).join('\n'),
		entrypoint: (request.entrypoint ?? []).join('\n'),
		workDir: request.workDir ?? '',
		user: request.user ?? '',
		annotations: Object.entries(request.annotations ?? {})
			.map(([key, value]) => `${key}=${value}`)
			.join('\n'),
		extraHosts: (request.extraHosts ?? []).join('\n'),
		shmSize: request.shmSize ?? '',
		devfsRuleset: request.devfsRuleset ?? '',
		extra: {
			webPort: request.webPort ?? 0,
			webHttps: request.webHttps ?? false,
			catalogApp: request.catalogApp ?? '',
			stack: request.stack ?? '',
			stackTitle: request.stackTitle ?? '',
			service: request.service ?? '',
			secrets: { ...(request.secrets ?? {}) }
		}
	};
}

export function uniqueName(name: string, taken: Set<string>): string {
	if (!taken.has(name.toLowerCase())) return name;
	for (let copy = 2; ; copy++) {
		const next = `${name.slice(0, 60)}-${copy}`;
		if (!taken.has(next.toLowerCase())) return next;
	}
}

export type StackPlan = { stack: string; title: string; members: ContainerCreateRequest[] };

function blankRequest(): ContainerCreateRequest {
	return createRequest(initialDraft());
}

export function stackPlanOf(plan: CatalogPlan): StackPlan {
	return {
		stack: plan.stack,
		title: plan.containers.find((member) => member.stackTitle)?.stackTitle || plan.stack,
		members: plan.containers.map((member) => ({
			...blankRequest(),
			...member,
			pool: '',
			ocId: 0
		}))
	};
}

const FIELD_OF: [RegExp, Field][] = [
	[/^container_name_already_in_use|^invalid_container_name/, 'name'],
	[
		/^container_id_already_in_use|^invalid_container_id|^guest_id_already_in_use|^invalid_guest_id/,
		'ocId'
	],
	[/^pool_not_usable/, 'pool'],
	[/^invalid_image|^invalid_os/, 'image'],
	[/^invalid_env_name/, 'env'],
	[/^invalid_hostname/, 'hostname'],
	[/^invalid_ip|^invalid_address_outside_subnet/, 'ip'],
	[/^host_network_cannot_use_ip_or_ports|^container_network_not_found/, 'network'],
	[/^switch_network_cannot_publish_ports|^invalid_port|^duplicate_host_port/, 'ports'],
	[/^invalid_mount|^invalid_volume|^dataset_not_found/, 'mounts'],
	[/^invalid_cores|^container_limits_require_racct/, 'cores'],
	[/^invalid_memory/, 'memory'],
	[/^start_order/, 'startOrder'],
	[/^invalid_work_dir/, 'workDir'],
	[/^invalid_annotation/, 'annotations'],
	[/^invalid_extra_host/, 'extraHosts'],
	[/^invalid_shm_size/, 'shmSize'],
	[/^invalid_devfs_ruleset|^devfs_management_disabled|^devfs_service_unavailable/, 'devfsRuleset']
];

export function createError(response: string | APIResponse): {
	field?: Field;
	message: string;
	detail: string;
} {
	const code = (typeof response === 'string' ? response : getAPIErrorText(response)).trim();
	const problem = describeContainerError(response);
	const field = FIELD_OF.find(([pattern]) => pattern.test(code))?.[1];
	return { field, message: problem.title, detail: problem.detail };
}
