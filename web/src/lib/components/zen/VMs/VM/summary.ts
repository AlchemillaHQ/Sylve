/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { QGAInfo, VM } from '$lib/types/vm/vm';
import { networkLabels } from '../vms';

export type GuestAddress = {
	name: string;
	network: string;
	mac: string;
	ips: string[];
	local: string[];
};

const LINK_LOCAL = /^fe80:/i;
const LOOPBACK = /^(127\.|::1\/)/;

export function guestAddresses(agent: QGAInfo, vm: VM): GuestAddress[] {
	const labels = networkLabels(vm);
	const networks = new Map(
		vm.networks.map((entry, index) => [
			(entry.macObj?.entries?.[0]?.value || entry.mac || '').toLowerCase(),
			labels[index]?.label ?? ''
		])
	);
	return (agent.interfaces ?? [])
		.map((entry) => {
			const mac = (entry['hardware-address'] ?? '').toLowerCase();
			const all = [...(entry['ip-addresses'] ?? [])]
				.sort((a, b) => a['ip-address-type'].localeCompare(b['ip-address-type']))
				.map((ip) => `${ip['ip-address']}/${ip.prefix}`);
			return {
				name: entry.name || 'Unnamed',
				network: (mac && networks.get(mac)) || '',
				mac,
				ips: all.filter((ip) => !LINK_LOCAL.test(ip)),
				local: all.filter((ip) => LINK_LOCAL.test(ip)),
				loopback:
					/^lo\d*$/i.test(entry.name ?? '') ||
					(all.length > 0 && all.every((ip) => LOOPBACK.test(ip)))
			};
		})
		.filter((entry) => !entry.loopback && entry.ips.length + entry.local.length > 0)
		.sort((a, b) => Number(!a.network) - Number(!b.network))
		.map(({ name, network, mac, ips, local }) => ({ name, network, mac, ips, local }));
}
