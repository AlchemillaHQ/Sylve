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
import type { ActiveDirectory } from '$lib/types/directory-services';
import type { AvailableService, BasicSettings } from '$lib/types/system/settings';
import type { Zpool } from '$lib/types/zfs/pool';
import { getAPIErrorText } from '$lib/utils/http';

export type Memory = {
	settings: BasicSettings;
	pools: Zpool[] | null;
	ad: ActiveDirectory | null;
};

const memory = new Map<string, Memory>();

export function recallServices(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberServices(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export type Group = 'guests' | 'network' | 'sharing';

export const GROUPS: { id: Group; title: string; icon: string }[] = [
	{ id: 'guests', title: 'Guests', icon: 'icon-[lucide--boxes]' },
	{ id: 'network', title: 'Networking', icon: 'icon-[mdi--network]' },
	{ id: 'sharing', title: 'Sharing', icon: 'icon-[mdi--folder-network]' }
];

export type Info = {
	key: AvailableService;
	group: Group;
	label: string;
	icon: string;
	description: string;
	link?: { label: string; path: string };
	restart?: boolean;
	off: string;
	on?: string;
};

export const SERVICES: Info[] = [
	{
		key: 'virtualization',
		group: 'guests',
		label: 'Virtualization',
		icon: 'icon-[material-symbols--monitor-outline]',
		description: 'Run bhyve virtual machines.',
		link: { label: 'Virtual Machines', path: 'vm' },
		restart: true,
		off: 'Virtual machines won’t start once Sylve restarts.'
	},
	{
		key: 'jails',
		group: 'guests',
		label: 'Jails',
		icon: 'icon-[hugeicons--prison]',
		description: 'Run FreeBSD jails.',
		link: { label: 'Jails', path: 'jail' },
		restart: true,
		off: 'Jails won’t start once Sylve restarts.'
	},
	{
		key: 'containers',
		group: 'guests',
		label: 'Containers',
		icon: 'icon-[lucide--container]',
		description: 'Run OCI containers with Podman. Needs the Firewall.',
		link: { label: 'Containers', path: 'container' },
		off: 'Containers turn off now. Delete every container first.'
	},
	{
		key: 'firewall',
		group: 'network',
		label: 'Firewall',
		icon: 'icon-[mdi--firewall]',
		description: 'Filter and forward traffic with pf.',
		link: { label: 'Firewall Rules', path: 'network/firewall/traffic' },
		off: 'pf stops filtering traffic now, including NAT for guests.',
		on: 'pf starts filtering traffic with your rules now. A wrong rule can cut off access to Sylve.'
	},
	{
		key: 'wireguard',
		group: 'network',
		label: 'WireGuard',
		icon: 'icon-[simple-icons--wireguard]',
		description: 'Run WireGuard VPN servers and clients.',
		link: { label: 'WireGuard', path: 'network/vpn/wireguard/server' },
		off: 'Every WireGuard tunnel on this node goes down now.'
	},
	{
		key: 'dhcp-server',
		group: 'network',
		label: 'DHCP Server',
		icon: 'icon-[solar--server-path-bold]',
		description: 'Hand out addresses and DNS with dnsmasq.',
		link: { label: 'DHCP Ranges', path: 'network/dhcp/ranges' },
		off: 'Guests stop getting addresses and DNS from this node now.',
		on: 'This node starts answering DHCP on its ranges now. Another DHCP server on those networks will clash with it.'
	},
	{
		key: 'wol-server',
		group: 'network',
		label: 'WoL Server',
		icon: 'icon-[mdi--power-plug-outline]',
		description: 'Start guests when a Wake-on-LAN packet arrives.',
		restart: true,
		off: 'Wake-on-LAN packets stop starting guests once Sylve restarts.'
	},
	{
		key: 'mdns',
		group: 'network',
		label: 'mDNS Discovery',
		icon: 'icon-[mdi--broadcast]',
		description: 'Announce this node and its shares with Bonjour.',
		link: { label: 'mDNS Records', path: 'network/mdns/records' },
		off: 'Bonjour announcements stop now, including Samba and Time Machine shares.'
	},
	{
		key: 'guard',
		group: 'network',
		label: 'Guard',
		icon: 'icon-[mdi--shield-lock-outline]',
		description: 'Ban addresses that keep failing to sign in to Sylve or SSH. Needs the Firewall.',
		link: { label: 'Guard', path: 'services/guard/bans' },
		off: 'Guard stops banning now and lifts current bans. Bans that haven’t expired come back if you turn it on again.'
	},
	{
		key: 'samba-server',
		group: 'sharing',
		label: 'Samba',
		icon: 'icon-[material-symbols--smb-share]',
		description: 'Share datasets with Windows and macOS over SMB.',
		link: { label: 'Samba Shares', path: 'storage/samba/shares' },
		off: 'Every SMB share on this node goes offline now.'
	},
	{
		key: 'nfs',
		group: 'sharing',
		label: 'NFS',
		icon: 'icon-[mdi--folder-network]',
		description: 'Share datasets over NFS.',
		link: { label: 'NFS Shares', path: 'storage/nfs/shares' },
		off: 'Every NFS share on this node goes offline now.'
	},
	{
		key: 'iscsi',
		group: 'sharing',
		label: 'iSCSI',
		icon: 'icon-[carbon--block-storage-alt]',
		description: 'Serve ZFS volumes as iSCSI targets.',
		link: { label: 'iSCSI Targets', path: 'storage/iscsi/targets' },
		off: 'Targets stop taking new logins now. Connected initiators stay connected.'
	}
];

export function blockOf(info: Info, settings: BasicSettings, ad: ActiveDirectory | null): string {
	const on = settings.services.includes(info.key);
	const firewallOn = settings.services.includes('firewall');
	if ((info.key === 'containers' || info.key === 'guard') && !on && !firewallOn) {
		return 'Turn on the Firewall first';
	}
	if (info.key === 'firewall' && on) {
		const dependents = [
			settings.services.includes('containers') && 'Containers',
			settings.services.includes('guard') && 'Guard'
		].filter(Boolean);
		if (dependents.length) return `${dependents.join(' and ')} need the Firewall`;
	}
	if (
		info.key === 'samba-server' &&
		on &&
		ad &&
		(ad.enabled || ad.joined || ad.membershipPending !== '')
	) {
		return 'Active Directory needs Samba';
	}
	return '';
}

export function serviceProblem(response: APIResponse, info: Info, enable: boolean): string {
	const text = getAPIErrorText(response);
	const missing = /containers_required_package_([a-z0-9-]+)_not_installed/.exec(text)?.[1];
	if (missing) return `Install ${missing} first.`;
	if (text.includes('container_firewall_required')) {
		return enable
			? 'Containers need the Firewall. Turn it on first.'
			: 'Containers need the Firewall.';
	}
	if (text.includes('containers_exist')) return 'Delete every container first.';
	if (text.includes('guard_firewall_required')) {
		return enable ? 'Guard needs the Firewall. Turn it on first.' : 'Guard needs the Firewall.';
	}
	if (text.includes('samba_required_by_active_directory')) {
		return 'Active Directory needs Samba while it’s on or joined.';
	}
	if (text.includes('directory_restore_pending')) {
		return 'Finish the interrupted directory services restore first.';
	}
	const verb = enable ? 'on' : 'off';
	if (text.includes('service_runtime_update_failed')) {
		return `${info.label} couldn’t be turned ${verb}. Sylve’s log has the details.`;
	}
	return `${info.label} couldn’t be turned ${verb}.`;
}

export type PoolTone = 'good' | 'warning' | 'danger';

export function poolTone(pool: Zpool): PoolTone {
	const state = pool.state.toUpperCase();
	if (state === 'ONLINE') return 'good';
	if (state === 'DEGRADED') return 'warning';
	return 'danger';
}

export function poolState(pool: Zpool): string {
	const state = pool.state.toUpperCase();
	if (state === 'UNAVAIL') return 'Unavailable';
	return state.charAt(0) + state.slice(1).toLowerCase();
}

const IN_USE: Record<string, string> = {
	pool_in_use_by_vm_storage: 'virtual machine disks are on it',
	pool_in_use_by_vm_dataset: 'virtual machine storage is on it',
	pool_in_use_by_jail_storage: 'jails are on it',
	pool_in_use_by_container: 'containers are on it',
	pool_in_use_by_periodic_snapshot: 'periodic snapshots use it',
	download_storage_in_use: 'the downloader is using it',
	nfs_storage_topology_in_use: 'NFS shares depend on it'
};

export function poolsProblem(response: APIResponse): string {
	const code = getAPIErrorText(response);
	const data = response.data as { resource?: string } | null | undefined;
	const pool = data?.resource ?? '';
	if (IN_USE[code]) {
		return pool
			? `Sylve can’t stop using ${pool}: ${IN_USE[code]}.`
			: `A pool is in use: ${IN_USE[code]}.`;
	}
	if (code === 'zfs_pool_not_found') return `${pool || 'A pool'} isn’t imported.`;
	if (code === 'pool_scrub_operation_conflict') {
		return 'A scrub is starting on one of these pools. Try again in a moment.';
	}
	if (code === 'pool_bootstrap_failed') {
		return `Sylve couldn’t set up its datasets on ${pool || 'a pool'}.`;
	}
	return 'The pools couldn’t be saved.';
}
