/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import {
	ValidateResultSchema,
	MigrationTaskResponseSchema,
	type ValidateResult,
	type MigrationTaskResponse
} from '$lib/types/migration';
import { apiRequest } from '$lib/utils/http';
import { z } from 'zod/v4';

// targetPools maps a source pool to the target pool that receives its datasets.
export async function migrateVM(
	rid: number,
	targetNodeUuid: string,
	targetPools: Record<string, string>,
	hostname?: string
): Promise<MigrationTaskResponse | APIResponse> {
	return await apiRequest(
		`/vm/${rid}/migrations`,
		MigrationTaskResponseSchema,
		'POST',
		{ targetNodeUuid, targetPools },
		{ hostname }
	);
}

export async function migrateJail(
	ctId: number,
	targetNodeUuid: string,
	targetPools: Record<string, string>,
	hostname?: string
): Promise<MigrationTaskResponse | APIResponse> {
	return await apiRequest(
		`/jail/${ctId}/migrations`,
		MigrationTaskResponseSchema,
		'POST',
		{ targetNodeUuid, targetPools },
		{ hostname }
	);
}

export async function migrateContainer(
	ocId: number,
	targetNodeUuid: string,
	targetPools: Record<string, string>,
	hostname?: string
): Promise<MigrationTaskResponse | APIResponse> {
	return await apiRequest(
		`/container/${ocId}/migrations`,
		MigrationTaskResponseSchema,
		'POST',
		{ targetNodeUuid, targetPools },
		{ hostname }
	);
}

export async function validateMigration(
	guestType: 'vm' | 'jail' | 'container',
	guestId: number,
	targetNodeUuid: string,
	targetPools: Record<string, string>,
	hostname?: string
): Promise<ValidateResult | APIResponse> {
	const params = new URLSearchParams({ guestType, guestId: String(guestId), targetNodeUuid });
	for (const [source, target] of Object.entries(targetPools)) {
		params.append(`targetPools[${source}]`, target);
	}
	return await apiRequest(
		`/tasks/migration/validate?${params.toString()}`,
		ValidateResultSchema,
		'GET',
		undefined,
		{ hostname }
	);
}

export async function cancelMigration(taskId: number, hostname?: string): Promise<APIResponse> {
	return await apiRequest(`/tasks/migration/${taskId}/cancel`, z.any(), 'POST', undefined, {
		hostname,
		raw: true
	});
}
