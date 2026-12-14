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
	ContainerDetail,
	ContainerImageInfo,
	ContainerListItem,
	ContainerStat
} from '$lib/types/container/container';
import type { Range } from '../../VMs/VM/cache';

export type Snapshot = { step: Range; points: ContainerStat[]; at: number };
export type SummaryMemory = {
	range: Range;
	snapshots: Partial<Record<Range, Snapshot>>;
	image: { runtimeId: string; info: ContainerImageInfo } | null;
};
export type Remembered = { container: ContainerDetail; pending: string };

const containers = new Map<string, Remembered>();
const summaries = new Map<string, SummaryMemory>();

function key(hostname: string, ocId: number): string {
	return `${hostname}\u0000${ocId}`;
}

export function rememberContainer(hostname: string, container: ContainerDetail, pending: string) {
	containers.set(key(hostname, container.ocId), { container, pending });
}

export function rememberContainers(hostname: string, list: ContainerListItem[]) {
	const prefix = `${hostname}\u0000`;
	const present = new Set(list.map((item) => key(hostname, item.ocId)));
	for (const entry of containers.keys()) {
		if (entry.startsWith(prefix) && !present.has(entry)) {
			containers.delete(entry);
			summaries.delete(entry);
		}
	}
	for (const { state, ...item } of list) {
		const known = containers.get(key(hostname, item.ocId));
		const running = state === 'running';
		if (known && (known.container.runtime?.state === 'running') === running) {
			containers.set(key(hostname, item.ocId), {
				container: { ...known.container, ...item },
				pending: known.pending
			});
			continue;
		}
		containers.set(key(hostname, item.ocId), {
			container: {
				...item,
				runtime: running
					? { state: 'running', startedAt: '', finishedAt: '', ips: [], macs: [] }
					: null,
				cpuUsage: 0,
				memoryUsage: 0
			},
			pending: known?.pending ?? ''
		});
	}
}

export function recallContainer(hostname: string, ocId: number): Remembered | null {
	return containers.get(key(hostname, ocId)) ?? null;
}

export function forgetContainer(hostname: string, ocId: number) {
	containers.delete(key(hostname, ocId));
	summaries.delete(key(hostname, ocId));
}

export function summaryMemory(hostname: string, ocId: number): SummaryMemory {
	let memory = summaries.get(key(hostname, ocId));
	if (!memory) {
		memory = { range: 'minutely', snapshots: {}, image: null };
		summaries.set(key(hostname, ocId), memory);
	}
	return memory;
}
