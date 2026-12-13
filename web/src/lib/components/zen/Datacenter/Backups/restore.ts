/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { BackupJob, BackupTargetDatasetInfo } from '$lib/types/cluster/backups';
import type { APIResponse } from '$lib/types/common';
import { pickRepresentativeDataset } from '$lib/utils/zfs';
import { jobError } from './Jobs/jobs';
import { errorText } from './shared';
import { rootIssue } from './Targets/targets';

export type Kind = 'dataset' | 'vm' | 'jail';

export type Group = {
	dataset: string;
	kind: Kind;
	guest: number;
	count: number | null;
	encrypted: boolean;
	jobId: number;
	label: string;
	icon: string;
};

const ICONS: Record<Kind, string> = {
	dataset: 'icon-[eos-icons--file-system]',
	vm: 'icon-[material-symbols--monitor-outline]',
	jail: 'icon-[hugeicons--prison]'
};

const ORDER: Record<Kind, number> = { dataset: 0, vm: 1, jail: 2 };

export function jobIdOf(base: string): number {
	const label = base.match(/(?:^|\/)(job-[0-9]+|j-[0-9a-z]+)(?:\/|$)/i)?.[1]?.toLowerCase() ?? '';
	const id = label.startsWith('j-')
		? Number.parseInt(label.slice(2), 36)
		: label.startsWith('job-')
			? Number.parseInt(label.slice(4), 10)
			: 0;
	return Number.isSafeInteger(id) && id > 0 ? id : 0;
}

export function groups(datasets: BackupTargetDatasetInfo[], jobs: BackupJob[]): Group[] {
	const byBase = new Map<string, BackupTargetDatasetInfo[]>();
	for (const item of datasets) {
		const key = item.baseSuffix || item.suffix || item.name;
		byBase.set(key, [...(byBase.get(key) ?? []), item]);
	}
	const out: Group[] = [];
	for (const [base, items] of byBase) {
		const representative = pickRepresentativeDataset(items);
		if (!representative) continue;
		const kind: Kind = items.some((item) => item.kind === 'jail')
			? 'jail'
			: items.some((item) => item.kind === 'vm')
				? 'vm'
				: 'dataset';
		const guest =
			kind === 'jail'
				? (items.find((item) => item.jailCtId)?.jailCtId ?? 0)
				: kind === 'vm'
					? (items.find((item) => item.vmRid)?.vmRid ?? 0)
					: 0;
		const jobId = jobIdOf(base);
		const job = jobs.find((entry) => entry.id === jobId);
		const known = items.every((item) => item.snapshotCountKnown);
		const count =
			kind === 'vm'
				? Math.max(0, ...items.map((item) => item.snapshotCount))
				: items.reduce((sum, item) => sum + item.snapshotCount, 0);
		const friendly = job?.friendlySrc.trim() ?? '';
		const label =
			kind === 'dataset'
				? job?.sourceDataset ||
					friendly ||
					base.replace(/\/(?:job-[0-9]+|j-[0-9a-z]+)(?:\/.*)?$/i, '')
				: friendly && !friendly.includes('/') && friendly !== String(guest)
					? friendly
					: kind === 'vm'
						? 'VM'
						: 'Jail';
		out.push({
			dataset: representative.name,
			kind,
			guest,
			count: known && count > 0 ? count : null,
			encrypted: items.some((item) => item.encrypted),
			jobId,
			label,
			icon: ICONS[kind]
		});
	}
	return out.sort((a, b) => ORDER[a.kind] - ORDER[b.kind] || a.label.localeCompare(b.label));
}

export function sourcePool(dataset: string): string {
	return (
		dataset.match(/(?:^|\/)([^/]+)\/sylve\/(?:jails|virtual-machines)\/\d+(?:$|\/)/)?.[1] ?? ''
	);
}

export function destinationIssue(raw: string): string {
	const issue = rootIssue(raw);
	if (issue) return issue;
	const parts = raw.trim().split('/');
	if (parts.length < 2) return 'Use pool/name, not a whole pool';
	return parts[1] === 'sylve' ? `${parts[0]}/sylve is managed by Sylve` : '';
}

export function guestIssue(raw: string, used: Map<number, string>): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (!/^\d+$/.test(value)) return 'Use a whole number';
	const id = Number(value);
	if (id < 1 || id > 9999) return 'Use 1 to 9999';
	const owner = used.get(id);
	return owner ? `In use on ${owner}` : '';
}

const REASONS: [RegExp, string][] = [
	[
		/restore_guest_destination_conflict|guest_id_already_in_use|guest_identity_inventory_conflict|restore_destination_guest_dataset_exists/,
		'That ID or its datasets are already in use. Pick another ID or remove the old guest first.'
	],
	[/guest_identity_inventory_unavailable/, 'The cluster can’t check guest IDs right now'],
	[
		/guest_identity_inventory_scan_failed|restore_destination_dataset_check_failed/,
		'Sylve couldn’t check the destination safely'
	],
	[
		/restore_destination_sylve_managed/,
		'Datasets under pool/sylve are managed by Sylve. Pick another destination.'
	],
	[/restore_guest_destination_invalid/, 'The ID or pool isn’t valid for this restore'],
	[
		/restore_destination_already_running|restore_destination_reserved/,
		'A restore to this destination is already queued or running'
	],
	[/restore_reservation_unavailable/, 'Sylve couldn’t reserve the destination. Try again shortly.'],
	[/restore_vm_legacy_snapshot_unsupported/, 'This backup point is too old to restore a VM safely'],
	[
		/remote_dataset_outside_backup_root|remote_dataset_invalid|remote_dataset_required/,
		'That backup isn’t on this target anymore. Reload the list.'
	]
];

export function restoreError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const raw = errorText(response).toLowerCase();
	for (const [pattern, message] of REASONS) if (pattern.test(raw)) return message;
	return jobError(response, fallback);
}

export function guestOwners(
	members: { id: string; guestIDs?: number[] | null }[],
	nodes: { hostname: string; guestIDs?: number[] | null }[],
	nameOf: (id: string) => string
): Map<number, string> {
	const owners = new Map<number, string>();
	for (const member of members) {
		for (const guest of member.guestIDs ?? []) owners.set(guest, nameOf(member.id));
	}
	for (const node of nodes) {
		for (const guest of node.guestIDs ?? []) owners.set(guest, node.hostname);
	}
	return owners;
}
