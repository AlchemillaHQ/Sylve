/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	containerSpecOf,
	type ContainerDetail,
	type ContainerSpec
} from '$lib/types/container/container';
import { createRequest, draftOf, initialDraft, type Draft, type Field } from '../Create/create';

export type Section =
	| 'image'
	| 'environment'
	| 'command'
	| 'network'
	| 'storage'
	| 'restart'
	| 'devfs'
	| 'advanced';

export const SECTIONS: Record<
	Section,
	{ title: string; icon: string; fields: Field[]; keys: (keyof ContainerSpec)[]; wide: boolean }
> = {
	image: {
		title: 'Edit Image',
		icon: 'icon-[lucide--layers]',
		fields: ['image'],
		keys: ['image', 'os', 'pullImage'],
		wide: false
	},
	environment: {
		title: 'Edit Environment',
		icon: 'icon-[lucide--variable]',
		fields: ['env'],
		keys: ['env'],
		wide: true
	},
	command: {
		title: 'Edit Command',
		icon: 'icon-[lucide--terminal]',
		fields: ['workDir', 'shmSize'],
		keys: ['command', 'entrypoint', 'workDir', 'user', 'shmSize'],
		wide: true
	},
	network: {
		title: 'Edit Network',
		icon: 'icon-[lucide--network]',
		fields: ['network', 'ip', 'hostname', 'ports'],
		keys: ['network', 'ip', 'hostname', 'ports'],
		wide: true
	},
	storage: {
		title: 'Edit Mounts',
		icon: 'icon-[lucide--hard-drive]',
		fields: ['mounts'],
		keys: ['mounts'],
		wide: true
	},
	restart: {
		title: 'Edit Restart and Stop',
		icon: 'icon-[lucide--rotate-ccw]',
		fields: ['restartRetries', 'stopTimeout'],
		keys: ['restart', 'restartRetries', 'stopTimeout'],
		wide: false
	},
	devfs: {
		title: 'Edit Devfs Rules',
		icon: 'icon-[lucide--hard-drive]',
		fields: ['devfsRuleset'],
		keys: ['devfsRuleset'],
		wide: true
	},
	advanced: {
		title: 'Edit Advanced',
		icon: 'icon-[lucide--shield-check]',
		fields: ['annotations', 'extraHosts'],
		keys: ['annotations', 'extraHosts'],
		wide: true
	}
};

export function draftFromContainer(container: ContainerDetail): Draft {
	return {
		...draftOf(
			{
				...containerSpecOf(container),
				title: container.title,
				description: container.description,
				cores: container.cores,
				memory: container.memory,
				webPort: container.webPort,
				webHttps: container.webHttps,
				catalogApp: container.catalogApp,
				stack: container.stack,
				stackTitle: container.stackTitle,
				service: container.service
			},
			initialDraft()
		),
		ocId: String(container.ocId),
		pool: container.pool,
		startAtBoot: container.startAtBoot,
		startOrder: String(container.startOrder)
	};
}

export function sectionSpec(
	container: ContainerDetail,
	draft: Draft,
	section: Section
): ContainerSpec {
	const next = createRequest(draft);
	const spec = containerSpecOf(container) as unknown as Record<string, unknown>;
	for (const key of SECTIONS[section].keys) spec[key] = next[key];
	return spec as unknown as ContainerSpec;
}

export function sectionChanged(
	container: ContainerDetail,
	spec: ContainerSpec,
	section: Section
): boolean {
	const before = sectionSpec(
		container,
		draftFromContainer(container),
		section
	) as unknown as Record<string, unknown>;
	const after = spec as unknown as Record<string, unknown>;
	return SECTIONS[section].keys.some(
		(key) => JSON.stringify(before[key] ?? null) !== JSON.stringify(after[key] ?? null)
	);
}
