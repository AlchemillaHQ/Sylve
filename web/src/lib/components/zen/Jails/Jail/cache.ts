/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { JailGuestInfo, JailStat } from '$lib/types/jail/jail';
import type { Range } from '../../VMs/VM/cache';

export type Snapshot = { step: Range; points: JailStat[]; at: number };
export type SummaryMemory = {
	range: Range;
	snapshots: Partial<Record<Range, Snapshot>>;
	guest: JailGuestInfo | null;
};

const summaries = new Map<string, SummaryMemory>();

export function summaryMemory(hostname: string, ctId: number): SummaryMemory {
	const key = `${hostname}\u0000${ctId}`;
	let memory = summaries.get(key);
	if (!memory) {
		memory = { range: 'minutely', snapshots: {}, guest: null };
		summaries.set(key, memory);
	}
	return memory;
}

export function forgetSummary(hostname: string, ctId: number) {
	summaries.delete(`${hostname}\u0000${ctId}`);
}
