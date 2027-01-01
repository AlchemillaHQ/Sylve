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
import { vmCode } from '../../../VMs/vms';
import { jailError } from '../../jails';

export type Field = 'startOrder' | 'timeout' | 'text' | 'meta' | 'env' | 'hooks' | 'allowed';
export type Problem = { field?: Field; message: string };

const PROBLEMS: Record<string, Problem> = {
	start_order_must_be_greater_than_or_equal_to_0: { field: 'startOrder', message: 'Use 0 or more' },
	exec_timeout_out_of_range: { field: 'timeout', message: 'Use 1 second or more' },
	reserved_jail_option_marker: {
		field: 'text',
		message: 'Remove the lines that look like Sylve’s own markers'
	},
	jail_network_option_not_allowed: {
		field: 'text',
		message: 'Set networking in the Network tab instead'
	},
	invalid_jail_allowed_options: { field: 'allowed', message: 'One of these isn’t supported' },
	invalid_jail_metadata: { message: 'Use one KEY=VALUE per line.' },
	invalid_lifecycle_hooks: { field: 'hooks', message: 'Check the hooks' },
	lifecycle_hook_script_required: {
		field: 'hooks',
		message: 'Write a script for each hook you turn on'
	},
	devfs_management_disabled: { message: 'Devfs management is off on this node.' },
	devfs_service_unavailable: { message: 'The devfs service isn’t available right now.' },
	jail_option_config_conflict: {
		message: 'Its jail.conf was changed outside Sylve. Check it before saving.'
	},
	jail_lifecycle_hook_conflict: {
		message: 'Its hook scripts were changed outside Sylve. Check them before saving.'
	},
	jail_config_not_found: { message: 'Its jail.conf is missing.' }
};

export function optionProblem(response: APIResponse, fallback: string): Problem {
	const data = response.data as { mountPoint?: unknown; suggested?: unknown } | null | undefined;
	if (
		vmCode(response) === 'fstab_mountpoint_outside_jail' &&
		typeof data?.mountPoint === 'string' &&
		typeof data?.suggested === 'string'
	) {
		return {
			field: 'text',
			message: `Mount points are host paths, so ${data.mountPoint} would be mounted on the host. For the jail’s ${data.mountPoint}, use ${data.suggested}.`
		};
	}
	return PROBLEMS[vmCode(response)] ?? { message: jailError(response, fallback) };
}

export function lines(value: string | null | undefined): string[] {
	return (value ?? '')
		.split('\n')
		.map((line) => line.trim())
		.filter((line) => line && !line.startsWith('#'));
}
