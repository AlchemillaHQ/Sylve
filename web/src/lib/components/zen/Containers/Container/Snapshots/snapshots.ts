/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { NOT_STARTED_AFTER_ROLLBACK, snapshotErrorCode } from '$lib/api/container/snapshots';
import type { APIResponse } from '$lib/types/common';
import type { ContainerSnapshot } from '$lib/types/container/container';
import { describeContainerError } from '$lib/utils/container/errors';
import type { Problem, Snapshot } from '../../../Snapshots/snapshots';

export function fromContainer(snapshot: ContainerSnapshot): Snapshot {
	return {
		id: snapshot.id,
		name: snapshot.name,
		description: snapshot.description,
		snapshotName: snapshot.snapshotName,
		createdAt: snapshot.createdAt,
		roots: snapshot.datasets
	};
}

export function warningText(warnings: string[]): string {
	return warnings.some((warning) => warning.startsWith(NOT_STARTED_AFTER_ROLLBACK))
		? 'It couldn’t be started again.'
		: '';
}

const FIELDS: Record<string, Problem> = {
	snapshot_name_required: { field: 'name', message: 'Required' },
	snapshot_name_too_long: { field: 'name', message: 'Max 128 characters' },
	snapshot_description_too_long: { field: 'description', message: 'Max 4096 bytes' }
};

export function snapshotProblem(response: APIResponse, fallback: string): Problem {
	const field = FIELDS[snapshotErrorCode(response)];
	if (field) return field;
	const { title, detail } = describeContainerError(response);
	return { message: [title || fallback, detail].filter(Boolean).join('. ') };
}
