/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { browser } from '$app/environment';
import { page } from '$app/state';
import { storage } from '$lib';
import { useSafeGoto } from '$lib/hooks/navigation.svelte';
import { sleep } from '$lib/utils';

const mobile = browser && window.matchMedia('(max-width: 767px), (pointer: coarse)').matches;

export const zenRoutes = [
	'/',
	'/[node]',
	'/[node]/summary',
	'/[node]/notes',
	'/[node]/terminal',
	'/[node]/storage/disks',
	'/[node]/storage/zfs/dashboard',
	'/[node]/storage/zfs/pools',
	'/[node]/storage/zfs/datasets/fs',
	'/[node]/storage/zfs/datasets/volumes',
	'/[node]/storage/zfs/datasets/snapshots',
	'/[node]/storage/explorer',
	'/[node]/storage/samba/shares',
	'/[node]/storage/samba/settings',
	'/[node]/storage/samba/audit-logs',
	'/[node]/storage/nfs/shares',
	'/[node]/storage/nfs/settings',
	'/[node]/storage/iscsi/targets',
	'/[node]/storage/iscsi/initiators',
	'/[node]/storage/iscsi/settings',
	'/[node]/network/objects',
	'/[node]/network/interfaces',
	'/[node]/network/switches/manual',
	'/[node]/network/switches/standard',
	'/[node]/network/routes',
	'/[node]/network/firewall/traffic',
	'/[node]/network/firewall/nat',
	'/[node]/network/firewall/advanced',
	'/[node]/network/firewall/logs',
	'/[node]/network/vpn/wireguard/server',
	'/[node]/network/vpn/wireguard/clients',
	'/[node]/network/dhcp/ranges',
	'/[node]/network/dhcp/leases',
	'/[node]/network/dhcp/config',
	'/[node]/network/mdns/records',
	'/[node]/network/mdns/settings',
	'/[node]/network/global-config',
	'/[node]/vm',
	'/[node]/vm/templates',
	'/[node]/jail',
	'/[node]/jail/templates',
	'/[node]/jail/[ctid]',
	'/[node]/jail/[ctid]/summary',
	'/[node]/jail/[ctid]/console',
	'/[node]/jail/[ctid]/hardware',
	'/[node]/jail/[ctid]/network',
	'/[node]/jail/[ctid]/options',
	'/[node]/jail/[ctid]/snapshots',
	'/[node]/jail/[ctid]/backups',
	'/[node]/jail/[ctid]/permissions',
	'/[node]/jail/[ctid]/packages',
	'/[node]/container',
	'/[node]/container/[ocid]',
	'/[node]/container/[ocid]/summary',
	'/[node]/container/[ocid]/console',
	'/[node]/container/[ocid]/hardware',
	'/[node]/container/[ocid]/network',
	'/[node]/container/[ocid]/storage',
	'/[node]/container/[ocid]/options',
	'/[node]/container/[ocid]/permissions',
	'/[node]/containers/images',
	'/[node]/containers/networks',
	'/[node]/containers/registries',
	'/[node]/services/certificates',
	'/[node]/services/dynamic-dns',
	'/[node]/directory-services/active-directory',
	'/[node]/directory-services/kerberos/realms',
	'/[node]/directory-services/kerberos/keytabs',
	'/[node]/directory-services/kerberos/settings',
	'/[node]/system/services',
	'/[node]/authentication/users/pam',
	'/[node]/authentication/groups',
	'/[node]/system/notifications/transports',
	'/[node]/system/notifications/rules',
	'/[node]/system/updates/packages',
	'/[node]/system/updates/sylve',
	'/[node]/system/updates/audit',
	'/[node]/system/updates/history',
	'/[node]/system/tunables',
	'/[node]/system/device-passthrough',
	'/[node]/utilities/downloader',
	'/[node]/utilities/cloud-init',
	'/[node]/vm/[rid]',
	'/[node]/vm/[rid]/summary',
	'/[node]/vm/[rid]/console',
	'/[node]/vm/[rid]/hardware',
	'/[node]/vm/[rid]/storage',
	'/[node]/vm/[rid]/network',
	'/[node]/vm/[rid]/snapshots',
	'/[node]/vm/[rid]/backups',
	'/[node]/vm/[rid]/options',
	'/[node]/vm/[rid]/permissions',
	'/datacenter/summary',
	'/datacenter/notes',
	'/datacenter/cluster',
	'/datacenter/backups/targets',
	'/datacenter/backups/jobs',
	'/datacenter/backups/events',
	'/datacenter/permissions/users',
	'/datacenter/permissions/groups',
	'/datacenter/permissions/grants',
	'/datacenter/permissions/roles',
	'/datacenter/permissions/realms',
	'/datacenter/replication/policies',
	'/datacenter/replication/events'
];

export const ui = {
	get zen() {
		return (storage.interface ?? (mobile ? 'zen' : 'classic')) === 'zen';
	}
};

export const alerts = $state({ count: 0, open: false });
export const entering = $state({ zen: false });

export function homePath(): string {
	return ui.zen ? `/${storage.localHostname || storage.hostname}/summary` : '/datacenter/summary';
}

export async function setInterface(value: 'zen' | 'classic') {
	if (value === 'classic') {
		storage.interface = value;
		return;
	}

	entering.zen = true;
	await sleep(350);
	storage.interface = value;
	if (page.route.id && !zenRoutes.includes(page.route.id)) await useSafeGoto(homePath());
	await sleep(1400);
	entering.zen = false;
}
