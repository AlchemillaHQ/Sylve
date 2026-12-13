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

export function explain(text: string, table: Record<string, string>, fallback: string): string {
	const lower = text.toLowerCase();
	return Object.entries(table).find(([code]) => lower.includes(code))?.[1] ?? fallback;
}

export function joined(response: Pick<APIResponse, 'message' | 'error'>): string {
	const error = Array.isArray(response.error) ? response.error.join(' ') : response.error || '';
	return `${response.message ?? ''} ${error}`;
}
