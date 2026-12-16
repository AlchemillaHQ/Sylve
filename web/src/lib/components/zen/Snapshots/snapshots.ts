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
import type { SnapshotSummary } from '$lib/types/zfs/dataset';
import type { Snippet } from 'svelte';

export type Snapshot = {
	id: number;
	name: string;
	description: string;
	snapshotName: string;
	createdAt: string;
	roots: string[];
	origin?: string;
};

export type Field = 'name' | 'description';
export type Problem = { field?: Field; message: string };

export type SnapshotGuest = {
	readonly hostname: string;
	readonly subject: string;
	readonly name: string | null;
	readonly running: boolean;
	readonly roots: string[];
	readonly contents: string;
	readonly storage: string;
	readonly takeNote: string;
	readonly notice?: string;
	readonly takeLabel?: string;
	readonly rollbackNote?: string;
	readonly deleteNote?: string;
	readonly blocks: { take: string; rollback: string; remove: string };
	list(signal: AbortSignal): Promise<Snapshot[] | APIResponse>;
	take(name: string, description: string): Promise<unknown>;
	rollback(id: number): Promise<{ warnings: string[] } | APIResponse>;
	remove(id: number): Promise<APIResponse>;
	problem(response: APIResponse, fallback: string): Problem;
	warnings(list: string[]): string;
	setToolbar(toolbar: Snippet): () => void;
	onRefresh(listener: () => unknown): () => void;
	refresh(): void;
};

function created(snapshot: Snapshot): number {
	return new Date(snapshot.createdAt).getTime();
}

export function isNewer(candidate: Snapshot, than: Snapshot): boolean {
	const a = created(candidate);
	const b = created(than);
	return a > b || (a === b && candidate.id > than.id);
}

function within(dataset: string, roots: string[]): boolean {
	return roots.some((root) => dataset === root || dataset.startsWith(`${root}/`));
}

function parts(snapshot: Snapshot, zfs: SnapshotSummary[], fallback: string[]) {
	const roots = snapshot.roots.length ? snapshot.roots : fallback;
	return zfs.filter(
		(entry) => entry.snapshot === snapshot.snapshotName && within(entry.dataset, roots)
	);
}

export function sizeOf(
	snapshot: Snapshot,
	zfs: SnapshotSummary[],
	fallback: string[]
): number | null {
	const found = parts(snapshot, zfs, fallback);
	return found.length ? found.reduce((total, entry) => total + entry.used, 0) : null;
}

export type Loss = { snapshots: Snapshot[]; backups: number; others: number };

export function lossOf(
	target: Snapshot,
	all: Snapshot[],
	zfs: SnapshotSummary[] | null,
	fallback: string[]
): Loss {
	const snapshots = all
		.filter((entry) => isNewer(entry, target))
		.sort((a, b) => (isNewer(a, b) ? -1 : 1));
	if (!zfs) return { snapshots, backups: 0, others: 0 };
	const recorded = new Set([target, ...snapshots].map((entry) => entry.snapshotName));
	const marks = new Map(
		parts(target, zfs, fallback).map((entry) => [entry.dataset, entry] as const)
	);
	const names = new Set<string>();
	for (const entry of zfs) {
		const mark = marks.get(entry.dataset);
		if (!mark || recorded.has(entry.snapshot)) continue;
		const later =
			mark.createTxg > 0 && entry.createTxg > 0
				? entry.createTxg > mark.createTxg
				: entry.createdAt.getTime() > mark.createdAt.getTime();
		if (later) names.add(entry.snapshot);
	}
	const backups = [...names].filter((name) => name.startsWith('bk_')).length;
	return { snapshots, backups, others: names.size - backups };
}
