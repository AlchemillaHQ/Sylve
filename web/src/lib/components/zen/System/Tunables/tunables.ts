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

export const SORT_FIELDS: Record<string, string> = {
	name: 'name',
	value: 'value',
	type: 'type',
	status: 'writable'
};

const SIGNED = /^-?(0x[0-9a-f]+|\d+)$/i;
const UNSIGNED = /^(0x[0-9a-f]+|\d+)$/i;
const RANGES: Record<string, [bigint, bigint]> = {
	int8: [-128n, 127n],
	uint8: [0n, 255n],
	int16: [-32768n, 32767n],
	uint16: [0n, 65535n]
};

export function isNumeric(type: string): boolean {
	return /^u?(int|long)(8|16|32|64)?$/.test(type);
}

export function valueProblem(type: string, value: string): string {
	const text = value.trim();
	if (!isNumeric(type)) return '';
	if (!text) return 'Required';
	const unsigned = type.startsWith('u');
	if (!(unsigned ? UNSIGNED : SIGNED).test(text)) {
		return unsigned ? 'Use a whole number of 0 or more' : 'Use a whole number';
	}
	const range = RANGES[type];
	if (range) {
		const number = text.startsWith('-') ? -BigInt(text.slice(1)) : BigInt(text);
		if (number < range[0] || number > range[1]) return `Use ${range[0]} to ${range[1]}`;
	}
	return '';
}

const REASONS: Record<string, string> = {
	tunable_name_required: 'The tunable name is missing.',
	tunable_not_found: 'This tunable no longer exists.',
	tunable_not_configured: 'Sylve no longer manages this tunable.',
	tunable_not_writable: 'This tunable is read-only.',
	invalid_tunable_value: 'FreeBSD rejected this value.',
	tunable_lookup_failed: 'Sylve couldn’t read the tunables.',
	tunable_runtime_read_failed: 'Sylve couldn’t read the current value.',
	tunable_persistence_failed: 'The value couldn’t be saved, so nothing changed.',
	list_tunables_failed: 'Sylve couldn’t read the tunables.'
};

export function errorCode(response: APIResponse): string {
	const error = Array.isArray(response.error) ? response.error[0] : response.error;
	return error || response.message || '';
}

export function tunableReason(response: APIResponse, fallback: string): string {
	return REASONS[errorCode(response)] ?? fallback;
}
