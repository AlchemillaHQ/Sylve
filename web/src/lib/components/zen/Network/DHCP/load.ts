/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getDHCPConfig, getDHCPRanges, getLeases } from '$lib/api/network/dhcp';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { IfaceSchema } from '$lib/types/network/iface';
import { SwitchListSchema } from '$lib/types/network/switch';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { DHCPData } from './dhcp';

type Part = 'config' | 'ranges' | 'leases';

export async function loadDHCP(
	node: string,
	parts: Part[]
): Promise<DHCPData & { zen: true; denied: boolean }> {
	const fresh = { config: false, ranges: false, leases: false, interfaces: false, switches: false };
	if (!(await canReadHost(node))) {
		return {
			zen: true,
			denied: true,
			hostname: node,
			config: null,
			ranges: null,
			leases: null,
			interfaces: [],
			switches: null,
			fresh
		};
	}
	for (const part of parts) fresh[part] = true;
	const options = { hostname: node };
	const [config, ranges, leases, interfaces, switches] = await Promise.all([
		parts.includes('config') ? getDHCPConfig(options) : null,
		parts.includes('ranges') ? getDHCPRanges(options) : null,
		parts.includes('leases') ? getLeases(options) : null,
		cachedFetch(
			'network-interfaces',
			() => {
				fresh.interfaces = true;
				return getInterfaces(options);
			},
			SEVEN_DAYS,
			false,
			node,
			IfaceSchema.array()
		),
		cachedFetch(
			'network-switches',
			() => {
				fresh.switches = true;
				return getSwitches(node);
			},
			SEVEN_DAYS,
			false,
			node,
			SwitchListSchema
		)
	]);
	return {
		zen: true,
		denied: false,
		hostname: node,
		config,
		ranges,
		leases,
		interfaces,
		switches,
		fresh
	};
}
