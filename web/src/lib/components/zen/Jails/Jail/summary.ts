/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Jail, JailGuestInfo } from '$lib/types/jail/jail';
import type { GuestAddress } from '../../VMs/VM/summary';
import { networkLabels } from '../jails';

const LINK_LOCAL = /^fe80:/i;
const LOOPBACK = /^(127\.|::1\/)/;

export function jailAddresses(info: JailGuestInfo, jail: Jail): GuestAddress[] {
	const labels = networkLabels(jail);
	const networks = new Map(
		jail.networks.map((entry, index) => [
			(entry.macObj?.entries?.[0]?.value ?? '').toLowerCase(),
			labels[index] ?? ''
		])
	);
	const shared = info.networkMode === 'shared' ? 'Host Network' : '';
	return info.interfaces
		.map((entry) => {
			const mac = entry.hardwareAddress.toLowerCase();
			const all = [...entry.ipAddresses]
				.sort((a, b) => a.type.localeCompare(b.type))
				.map((ip) => `${ip.address}/${ip.prefix}`);
			return {
				name: entry.name || 'Unnamed',
				network: (mac && networks.get(mac)) || shared,
				mac,
				ips: all.filter((ip) => !LINK_LOCAL.test(ip)),
				local: all.filter((ip) => LINK_LOCAL.test(ip)),
				loopback:
					/^lo\d*$/i.test(entry.name) || (all.length > 0 && all.every((ip) => LOOPBACK.test(ip)))
			};
		})
		.filter((entry) => !entry.loopback && entry.ips.length + entry.local.length > 0)
		.sort((a, b) => Number(!a.network) - Number(!b.network))
		.map(({ name, network, mac, ips, local }) => ({ name, network, mac, ips, local }));
}

export function traffic(info: JailGuestInfo): { received: number; sent: number } | null {
	if (info.networkMode !== 'vnet') return null;
	const counted = info.interfaces.filter(
		(entry) => entry.statistics && !/^lo\d*$/i.test(entry.name)
	);
	if (!counted.length) return null;
	return counted.reduce(
		(sum, entry) => ({
			received: sum.received + (entry.statistics?.rxBytes ?? 0),
			sent: sum.sent + (entry.statistics?.txBytes ?? 0)
		}),
		{ received: 0, sent: 0 }
	);
}
