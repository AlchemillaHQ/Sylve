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

export const RESET_CONNECTIONS_HELP =
	'Rule changes apply to new connections. PF keeps passing traffic for connections it already tracks, so open ones continue until they close. Resetting drops them all, and clients reconnect under the current rules.';

export const RESET_CONNECTIONS_WARNING =
	'Every open connection drops, including SSH sessions, VM, jail and container traffic, and this page. Anything the current rules block stays disconnected.';

export function resetConnectionsError(response: APIResponse): string {
	return response.error === 'firewall_not_enabled'
		? 'The firewall is off, so there are no connections to reset.'
		: 'The connections couldn’t be reset.';
}
