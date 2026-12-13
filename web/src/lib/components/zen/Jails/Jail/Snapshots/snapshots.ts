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
import type { Jail } from '$lib/types/jail/jail';
import type { JailSnapshot } from '$lib/types/jail/snapshots';
import type { Problem, Snapshot } from '../../../Snapshots/snapshots';
import { vmCode } from '../../../VMs/vms';
import { jailError, rootPool } from '../../jails';

export function fromJail(snapshot: JailSnapshot): Snapshot {
	return { ...snapshot, roots: snapshot.rootDataset ? [snapshot.rootDataset] : [] };
}

export function rootsOf(jail: Jail): string[] {
	const pool = rootPool(jail);
	return pool ? [`${pool}/sylve/jails/${jail.ctId}`] : [];
}

const WARNINGS: [RegExp, string][] = [
	[
		/^(failed_to_start_jail_after|jail_did_not_reach_active_state_after)/,
		'It couldn’t be started again.'
	],
	[/^(jail_start_reported_error_but_active_state_was_restored|failed_to_refresh_jail_json)/, '']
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
const MISMATCH = 'Its saved storage no longer matches this jail, so it can’t be rolled back.';

const PROBLEMS: Record<string, Problem> = {
	snapshot_name_required: { field: 'name', message: 'Required' },
	snapshot_name_too_long: { field: 'name', message: 'Max 128 characters' },
	snapshot_description_too_long: { field: 'description', message: 'Max 4096 bytes' },
	snapshot_not_found: { message: 'This snapshot no longer exists.' },
	invalid_snapshot_name: { message: BROKEN },
	snapshot_jail_json_not_found: { message: BROKEN },
	invalid_snapshot_jail_json: { message: BROKEN },
	failed_to_read_snapshot_jail_json: { message: BROKEN },
	snapshot_jail_identity_mismatch: { message: BROKEN },
	jail_snapshot_root_dataset_mismatch: { message: MISMATCH },
	restored_jail_base_storage_not_found: { message: MISMATCH },
	jail_base_storage_not_found: { message: 'Its root dataset is missing.' },
	jail_base_storage_dataset_missing: { message: 'Its root dataset is missing.' },
	jail_snapshot_mountpoint_unusable: {
		message: 'Its root dataset isn’t mounted where Sylve expects.'
	},
	replication_run_in_progress: { message: 'A replication run is in progress. Try again later.' }
};

export function snapshotProblem(response: APIResponse, fallback: string): Problem {
	return PROBLEMS[vmCode(response)] ?? { message: jailError(response, fallback) };
}
