/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getLifecycleTask } from '$lib/api/task/lifecycle';
import type { APIResponse } from '$lib/types/common';
import {
	ContainerBackupSourcesSchema,
	ContainerSnapshotSchema,
	ContainerTaskSchema,
	type ContainerBackupSources,
	type ContainerSnapshot,
	type ContainerTask
} from '$lib/types/container/container';
import { isLifecycleTaskActive } from '$lib/types/task/lifecycle';
import {
	apiRequest,
	getAPIErrorText,
	isAPIResponse,
	type NodeAPIRequestOptions
} from '$lib/utils/http';
import { z } from 'zod/v4';

export const NOT_STARTED_AFTER_ROLLBACK = 'container_not_started_after_rollback';

export function snapshotErrorCode(response: APIResponse): string {
	return getAPIErrorText(response, '').split(':')[0].trim();
}

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

export async function finishedTask(
	request: Promise<ContainerTask | APIResponse>,
	hostname: string
): Promise<APIResponse | null> {
	const accepted = await request;
	if (isAPIResponse(accepted)) return accepted;
	for (;;) {
		const task = await getLifecycleTask(accepted.taskId, hostname);
		if (isAPIResponse(task)) return task;
		if (!isLifecycleTaskActive(task)) {
			if (task.status === 'success') return null;
			const error = task.error || task.message || 'failed';
			return { status: 'error', message: error, error };
		}
		await pause(1000);
	}
}

export async function listContainerSnapshots(
	ocId: number,
	options: NodeAPIRequestOptions = {}
): Promise<ContainerSnapshot[] | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/snapshots`,
		z.array(ContainerSnapshotSchema),
		'GET',
		undefined,
		{ ...options, preserveErrors: true }
	);
}

export async function getContainerBackupSources(
	ocId: number,
	options: NodeAPIRequestOptions = {}
): Promise<ContainerBackupSources | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/backup-sources`,
		ContainerBackupSourcesSchema,
		'GET',
		undefined,
		{ ...options, preserveErrors: true }
	);
}

export async function createContainerSnapshot(
	ocId: number,
	name: string,
	description: string,
	options: NodeAPIRequestOptions = {}
): Promise<ContainerTask | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/snapshots`,
		ContainerTaskSchema,
		'POST',
		{ name, description },
		{ ...options, preserveErrors: true }
	);
}

export async function rollbackContainerSnapshot(
	ocId: number,
	snapshotId: number,
	options: NodeAPIRequestOptions = {}
): Promise<ContainerTask | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/snapshots/${snapshotId}/rollback`,
		ContainerTaskSchema,
		'POST',
		{},
		{ ...options, preserveErrors: true }
	);
}

export async function deleteContainerSnapshot(
	ocId: number,
	snapshotId: number,
	options: NodeAPIRequestOptions = {}
): Promise<ContainerTask | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/snapshots/${snapshotId}`,
		ContainerTaskSchema,
		'DELETE',
		undefined,
		{ ...options, preserveErrors: true }
	);
}
