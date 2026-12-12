/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getDetails } from '$lib/api/cluster/cluster';
import { isAPIResponse } from '$lib/utils/http';

export const cluster = $state({ known: false, enabled: false });

let pending: Promise<void> | null = null;

export function loadCluster(): Promise<void> {
	pending ??= getDetails()
		.then((details) => {
			if (isAPIResponse(details)) return;
			cluster.enabled = details.cluster.enabled;
			cluster.known = true;
		})
		.catch(() => undefined)
		.finally(() => {
			pending = null;
		});
	return pending;
}
