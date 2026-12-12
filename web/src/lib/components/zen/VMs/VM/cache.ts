/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { QGAInfo, VM, VMStat } from '$lib/types/vm/vm';

export type Range = 'minutely' | 'hourly' | 'daily';
export type Snapshot = { step: Range; points: VMStat[]; at: number };
export type SummaryMemory = {
	range: Range;
	snapshots: Partial<Record<Range, Snapshot>>;
	agent: QGAInfo | null;
	agentSilent: boolean;
};

const vms = new Map<string, VM>();
const summaries = new Map<string, SummaryMemory>();

function key(hostname: string, rid: number): string {
	return `${hostname}\u0000${rid}`;
}

export function rememberVM(hostname: string, vm: VM) {
	vms.set(key(hostname, vm.rid), vm);
}

export function rememberVMs(hostname: string, list: VM[]) {
	const prefix = `${hostname}\u0000`;
	const present = new Set(list.map((vm) => key(hostname, vm.rid)));
	for (const entry of vms.keys()) {
		if (entry.startsWith(prefix) && !present.has(entry)) {
			vms.delete(entry);
			summaries.delete(entry);
		}
	}
	for (const vm of list) rememberVM(hostname, vm);
}

export function recallVM(hostname: string, rid: number): VM | null {
	return vms.get(key(hostname, rid)) ?? null;
}

export function forgetVM(hostname: string, rid: number) {
	vms.delete(key(hostname, rid));
	summaries.delete(key(hostname, rid));
}

export function summaryMemory(hostname: string, rid: number): SummaryMemory {
	let memory = summaries.get(key(hostname, rid));
	if (!memory) {
		memory = { range: 'minutely', snapshots: {}, agent: null, agentSilent: false };
		summaries.set(key(hostname, rid), memory);
	}
	return memory;
}
