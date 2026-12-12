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
import type { VMSnapshot } from '$lib/types/vm/snapshots';
import type { VM } from '$lib/types/vm/vm';
import type { SnapshotSummary } from '$lib/types/zfs/dataset';
import { requestError, vmCode } from '../../vms';

export type Field = 'name' | 'description';
export type Problem = { field?: Field; message: string };

export function rootsOf(vm: VM): string[] {
	const roots = new Set<string>();
	for (const storage of vm.storages) {
		if (storage.type !== 'zvol' && storage.type !== 'raw') continue;
		const pool = storage.pool || storage.dataset?.pool || storage.dataset?.name?.split('/')[0];
		if (pool) roots.add(`${pool}/sylve/virtual-machines/${vm.rid}`);
	}
	return [...roots].sort();
}

function created(snapshot: VMSnapshot): number {
	return new Date(snapshot.createdAt).getTime();
}

export function isNewer(candidate: VMSnapshot, than: VMSnapshot): boolean {
	const a = created(candidate);
	const b = created(than);
	return a > b || (a === b && candidate.id > than.id);
}

function within(dataset: string, roots: string[]): boolean {
	return roots.some((root) => dataset === root || dataset.startsWith(`${root}/`));
}

function parts(snapshot: VMSnapshot, zfs: SnapshotSummary[], fallback: string[]) {
	const roots = snapshot.rootDatasets.length ? snapshot.rootDatasets : fallback;
	return zfs.filter(
		(entry) => entry.snapshot === snapshot.snapshotName && within(entry.dataset, roots)
	);
}

export function sizeOf(
	snapshot: VMSnapshot,
	zfs: SnapshotSummary[],
	fallback: string[]
): number | null {
	const found = parts(snapshot, zfs, fallback);
	return found.length ? found.reduce((total, entry) => total + entry.used, 0) : null;
}

export type Loss = { snapshots: VMSnapshot[]; backups: number; others: number };

export function lossOf(
	target: VMSnapshot,
	all: VMSnapshot[],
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

const WARNINGS: [RegExp, string][] = [
	[/^(socket_|core_|global_core_|all pins)/, 'Some CPU pins couldn’t be restored.'],
	[/^pci_device_/, 'Some PCI devices weren’t restored.'],
	[/^(mac_object_|raw_mac_)/, 'Some network cards weren’t restored.'],
	[/^restored (disk|filesystem|storage)/, 'Some storage wasn’t restored.'],
	[
		/^(failed_to_start_vm_after|failed_to_get_vm_for_restart|vm_did_not_reach_running)/,
		'It couldn’t be started again.'
	],
	[/^failed_to_refresh_vm_json/, '']
];

export function warningText(warnings: string[]): string {
	const lines = new Set<string>();
	for (const warning of warnings) {
		const match = WARNINGS.find(([pattern]) => pattern.test(warning));
		const line = match ? match[1] : 'Some settings couldn’t be restored.';
		if (line) lines.add(line);
	}
	return [...lines].join(' ');
}

const BROKEN = 'Its saved settings are missing or damaged, so it can’t be rolled back.';
const MISMATCH = 'Its saved storage no longer matches this VM, so it can’t be rolled back.';

const PROBLEMS: Record<string, Problem> = {
	snapshot_name_required: { field: 'name', message: 'Required' },
	snapshot_name_too_long: { field: 'name', message: 'Max 128 characters' },
	snapshot_description_too_long: { field: 'description', message: 'Max 4096 bytes' },
	vm_snapshot_requires_zfs_storage: { message: 'It has no ZFS disks to snapshot.' },
	snapshot_not_found: { message: 'This snapshot no longer exists.' },
	vm_snapshot_dataset_missing: { message: 'Some of its ZFS snapshots are missing.' },
	vm_snapshot_root_dataset_not_found: { message: 'Some of its ZFS snapshots are missing.' },
	snapshot_vm_json_not_found: { message: BROKEN },
	invalid_snapshot_vm_json: { message: BROKEN },
	snapshot_vm_identity_mismatch: { message: BROKEN },
	restored_storage_dataset_missing: { message: MISMATCH },
	restored_storage_snapshot_missing: { message: MISMATCH },
	restored_storage_dataset_outside_vm_roots: { message: MISMATCH },
	restored_vm_storage_id_conflict: { message: MISMATCH },
	restored_vm_storage_dataset_in_use: { message: MISMATCH },
	invalid_restored_storage_id: { message: MISMATCH },
	invalid_restored_vm_storage_dataset_name: { message: MISMATCH },
	filesystem_dataset_mountpoint_not_usable: {
		message: 'A shared folder isn’t mounted where the VM can use it.'
	},
	replication_run_in_progress: { message: 'A replication run is in progress. Try again later.' },
	libvirt_connection_unavailable: { message: 'Libvirt isn’t reachable right now.' },
	failed_to_stop_vm_before_snapshot_rollback: { message: 'It couldn’t be stopped first.' },
	vm_failed_to_reach_shutoff_state: { message: 'It didn’t stop in time.' }
};

export function snapshotProblem(response: APIResponse, fallback: string): Problem {
	return PROBLEMS[vmCode(response)] ?? { message: requestError(response, fallback) };
}
