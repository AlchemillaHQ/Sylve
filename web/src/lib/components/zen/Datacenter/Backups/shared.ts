/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { SnapshotInfo } from '$lib/types/cluster/backups';
import type { APIResponse } from '$lib/types/common';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export type Outcome = { error: string; detail?: string };

export type Tone = 'good' | 'warning' | 'danger' | 'muted';

export type Seeds = { targets: unknown; jobs: unknown; cluster: unknown; nodes: unknown };

function cached(key: string): Promise<unknown> {
	return cachedFetch<unknown>(key, async () => null, SEVEN_DAYS, true).catch(() => null);
}

export async function backupSeeds(): Promise<Seeds> {
	const [targets, jobs, cluster, nodes] = await Promise.all([
		cached('backup-targets'),
		cached('backup-jobs'),
		cached('cluster-info'),
		cached('cluster-nodes')
	]);
	return { targets, jobs, cluster, nodes };
}

export function errorText(response: Pick<APIResponse, 'message' | 'error'>): string {
	const error = Array.isArray(response.error) ? response.error.join(', ') : response.error || '';
	return `${response.message ?? ''} ${error}`.trim();
}

export function technicalDetail(response: Pick<APIResponse, 'message' | 'error'>): string {
	const error = Array.isArray(response.error) ? response.error.join(', ') : response.error || '';
	return error.trim() && error.trim() !== response.message ? error.trim() : '';
}

export function failure(
	response: Pick<APIResponse, 'message' | 'error'> | null,
	explain: (response: Pick<APIResponse, 'message' | 'error'>, fallback: string) => string,
	fallback: string
): Outcome {
	return response
		? { error: explain(response, fallback), detail: technicalDetail(response) }
		: { error: fallback };
}

export function pointDate(point: SnapshotInfo): string {
	const date = new Date(point.creation);
	return Number.isNaN(date.getTime())
		? point.creation
		: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}
