/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Need } from '$lib/stores/permissions.svelte';
import type { NavigationItem } from './navigation';

export function isDatacenterScope(pathname: string): boolean {
	return pathname === '/datacenter' || pathname.startsWith('/datacenter/');
}

export function getNodeNavigation(
	node: string,
	hostPath: string,
	explorer: boolean,
	samba: boolean,
	nfs: boolean,
	iscsi: boolean,
	dhcp: boolean,
	mdns: boolean,
	guard: boolean
): NavigationItem[] {
	const host: Need = ['Sys.Audit', hostPath];
	const modify: Need = ['Sys.Modify', hostPath];
	const audit: Need = ['Sys.Audit', '/'];
	return [
		{
			id: 'summary',
			label: 'Summary',
			icon: 'icon-[lucide--layout-dashboard]',
			href: `/${node}/summary`
		},
		{
			id: 'storage',
			label: 'Storage',
			icon: 'icon-[mdi--storage]',
			need: host,
			children: [
				{
					id: 'storage-dashboard',
					label: 'Dashboard',
					icon: 'icon-[mdi--monitor-dashboard]',
					href: `/${node}/storage/zfs/dashboard`
				},
				{
					id: 'storage-disks',
					label: 'Disks',
					icon: 'icon-[mdi--harddisk]',
					href: `/${node}/storage/disks`
				},
				{
					id: 'storage-pools',
					label: 'Pools',
					icon: 'icon-[bi--hdd-stack-fill]',
					href: `/${node}/storage/zfs/pools`
				},
				{
					id: 'storage-filesystems',
					label: 'File Systems',
					icon: 'icon-[eos-icons--file-system]',
					href: `/${node}/storage/zfs/datasets/fs`
				},
				{
					id: 'storage-volumes',
					label: 'Volumes',
					icon: 'icon-[carbon--volume-block-storage]',
					href: `/${node}/storage/zfs/datasets/volumes`
				},
				{
					id: 'storage-snapshots',
					label: 'Snapshots',
					icon: 'icon-[carbon--ibm-cloud-vpc-block-storage-snapshots]',
					href: `/${node}/storage/zfs/datasets/snapshots`
				},
				...(explorer
					? [
							{
								id: 'storage-explorer',
								label: 'Explorer',
								icon: 'icon-[bxs--folder-open]',
								href: `/${node}/storage/explorer`
							}
						]
					: [])
			]
		},
		{
			id: 'shares',
			label: 'Shares',
			icon: 'icon-[mdi--folder-network]',
			need: host,
			children: [
				...(samba
					? [
							{
								id: 'shares-samba',
								label: 'Samba',
								icon: 'icon-[material-symbols--smb-share]',
								children: [
									{
										id: 'shares-samba-shares',
										label: 'Shares',
										icon: 'icon-[mdi--folder-network]',
										href: `/${node}/storage/samba/shares`
									},
									{
										id: 'shares-samba-audit-log',
										label: 'Audit Log',
										icon: 'icon-[mdi--text-box-search-outline]',
										href: `/${node}/storage/samba/audit-logs`
									},
									{
										id: 'shares-samba-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/storage/samba/settings`
									}
								]
							}
						]
					: []),
				...(nfs
					? [
							{
								id: 'shares-nfs',
								label: 'NFS',
								icon: 'icon-[mdi--folder-network]',
								children: [
									{
										id: 'shares-nfs-shares',
										label: 'Shares',
										icon: 'icon-[mdi--folder-network]',
										href: `/${node}/storage/nfs/shares`
									},
									{
										id: 'shares-nfs-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/storage/nfs/settings`
									}
								]
							}
						]
					: []),
				...(iscsi
					? [
							{
								id: 'shares-iscsi',
								label: 'iSCSI',
								icon: 'icon-[carbon--block-storage-alt]',
								children: [
									{
										id: 'shares-iscsi-targets',
										label: 'Targets',
										icon: 'icon-[mdi--server]',
										href: `/${node}/storage/iscsi/targets`
									},
									{
										id: 'shares-iscsi-initiators',
										label: 'Initiators',
										icon: 'icon-[mdi--server-network]',
										href: `/${node}/storage/iscsi/initiators`
									},
									{
										id: 'shares-iscsi-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/storage/iscsi/settings`,
										need: modify
									}
								]
							}
						]
					: [])
			]
		},
		{
			id: 'network',
			label: 'Network',
			icon: 'icon-[mdi--network]',
			need: host,
			children: [
				{
					id: 'network-objects',
					label: 'Objects',
					icon: 'icon-[clarity--objects-solid]',
					href: `/${node}/network/objects`
				},
				{
					id: 'network-interfaces',
					label: 'Interfaces',
					icon: 'icon-[carbon--network-interface]',
					href: `/${node}/network/interfaces`
				},
				{
					id: 'network-switches',
					label: 'Switches',
					icon: 'icon-[clarity--network-switch-line]',
					children: [
						{
							id: 'network-switches-manual',
							label: 'Manual',
							icon: 'icon-[streamline-sharp--router-wifi-network-solid]',
							href: `/${node}/network/switches/manual`
						},
						{
							id: 'network-switches-standard',
							label: 'Standard',
							icon: 'icon-[mdi--router-network]',
							href: `/${node}/network/switches/standard`
						}
					]
				},
				{
					id: 'network-routes',
					label: 'Routes',
					icon: 'icon-[mdi--routes]',
					href: `/${node}/network/routes`
				},
				{
					id: 'network-firewall',
					label: 'Firewall',
					icon: 'icon-[mdi--firewall]',
					children: [
						{
							id: 'network-firewall-traffic',
							label: 'Traffic Rules',
							icon: 'icon-[mdi--transit-connection-horizontal]',
							href: `/${node}/network/firewall/traffic`
						},
						{
							id: 'network-firewall-nat',
							label: 'NAT Rules',
							icon: 'icon-[mdi--swap-horizontal-bold]',
							href: `/${node}/network/firewall/nat`
						},
						{
							id: 'network-firewall-advanced',
							label: 'Advanced',
							icon: 'icon-[mdi--cog-outline]',
							href: `/${node}/network/firewall/advanced`
						},
						{
							id: 'network-firewall-logs',
							label: 'Logs',
							icon: 'icon-[mdi--text-box-search-outline]',
							href: `/${node}/network/firewall/logs`
						}
					]
				},
				...(dhcp
					? [
							{
								id: 'network-dhcp',
								label: 'DHCP & DNS',
								icon: 'icon-[solar--server-path-bold]',
								children: [
									{
										id: 'network-dhcp-ranges',
										label: 'Ranges',
										icon: 'icon-[memory--range]',
										href: `/${node}/network/dhcp/ranges`
									},
									{
										id: 'network-dhcp-leases',
										label: 'Leases',
										icon: 'icon-[mdi--clipboard-list]',
										href: `/${node}/network/dhcp/leases`
									},
									{
										id: 'network-dhcp-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/network/dhcp/config`
									}
								]
							}
						]
					: []),
				{
					id: 'network-vpn',
					label: 'VPN',
					icon: 'icon-[mdi--vpn]',
					defaultOpen: true,
					children: [
						{
							id: 'network-wireguard',
							label: 'WireGuard',
							icon: 'icon-[simple-icons--wireguard]',
							defaultOpen: true,
							children: [
								{
									id: 'network-wireguard-servers',
									label: 'Server',
									icon: 'icon-[mdi--dns]',
									href: `/${node}/network/vpn/wireguard/server`
								},
								{
									id: 'network-wireguard-clients',
									label: 'Clients',
									icon: 'icon-[mdi--account]',
									href: `/${node}/network/vpn/wireguard/clients`
								}
							]
						}
					]
				},
				...(mdns
					? [
							{
								id: 'network-mdns',
								label: 'mDNS',
								icon: 'icon-[mdi--broadcast]',
								children: [
									{
										id: 'network-mdns-records',
										label: 'Records',
										icon: 'icon-[mdi--format-list-bulleted]',
										href: `/${node}/network/mdns/records`
									},
									{
										id: 'network-mdns-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/network/mdns/settings`
									}
								]
							}
						]
					: []),
				{
					id: 'network-settings',
					label: 'Global Configuration',
					icon: 'icon-[mdi--cog-outline]',
					href: `/${node}/network/global-config`
				}
			]
		},
		{
			id: 'vms',
			label: 'Virtual Machines',
			icon: 'icon-[material-symbols--monitor-outline]',
			children: [
				{
					id: 'vms-instances',
					label: 'Instances',
					icon: 'icon-[material-symbols--monitor-outline]',
					href: `/${node}/vm`
				},
				{
					id: 'vms-templates',
					label: 'Templates',
					icon: 'icon-[mdi--monitor-shimmer]',
					href: `/${node}/vm/templates`,
					need: ['Guest.Audit', '/vm']
				}
			]
		},
		{
			id: 'jails',
			label: 'Jails',
			icon: 'icon-[hugeicons--prison]',
			children: [
				{
					id: 'jails-instances',
					label: 'Instances',
					icon: 'icon-[hugeicons--prison]',
					href: `/${node}/jail`
				},
				{
					id: 'jails-templates',
					label: 'Templates',
					icon: 'icon-[lucide--layout-template]',
					href: `/${node}/jail/templates`,
					need: ['Guest.Audit', '/jail']
				}
			]
		},
		{
			id: 'containers',
			label: 'Containers',
			icon: 'icon-[lucide--container]',
			children: [
				{
					id: 'containers-instances',
					label: 'Instances',
					icon: 'icon-[lucide--container]',
					href: `/${node}/container`
				},
				{
					id: 'containers-images',
					label: 'Images',
					icon: 'icon-[lucide--layers]',
					href: `/${node}/containers/images`,
					need: host
				},
				{
					id: 'containers-networks',
					label: 'Networks',
					icon: 'icon-[lucide--network]',
					href: `/${node}/containers/networks`,
					need: host
				},
				{
					id: 'containers-registries',
					label: 'Registries',
					icon: 'icon-[lucide--key-round]',
					href: `/${node}/containers/registries`,
					need: host
				}
			]
		},
		{
			id: 'services',
			label: 'Services',
			icon: 'icon-[material-symbols--design-services-outline-rounded]',
			need: host,
			children: [
				{
					id: 'services-certificates',
					label: 'Certificates',
					icon: 'icon-[lucide--shield-check]',
					href: `/${node}/services/certificates`,
					need: host
				},
				{
					id: 'services-dynamic-dns',
					label: 'Dynamic DNS',
					icon: 'icon-[lucide--globe]',
					href: `/${node}/services/dynamic-dns`,
					need: host
				},
				...(guard
					? [
							{
								id: 'services-guard',
								label: 'Guard',
								icon: 'icon-[mdi--shield-lock-outline]',
								need: host,
								children: [
									{
										id: 'services-guard-bans',
										label: 'Bans',
										icon: 'icon-[mdi--cancel]',
										href: `/${node}/services/guard/bans`
									},
									{
										id: 'services-guard-settings',
										label: 'Settings',
										icon: 'icon-[mdi--cog-outline]',
										href: `/${node}/services/guard/settings`
									}
								]
							}
						]
					: [])
			]
		},
		{
			id: 'directory',
			label: 'Directory Services',
			icon: 'icon-[carbon--directory-domain]',
			need: host,
			children: [
				{
					id: 'directory-ad',
					label: 'Active Directory',
					icon: 'icon-[mdi--server-network]',
					href: `/${node}/directory-services/active-directory`,
					need: host
				},
				{
					id: 'directory-kerberos',
					label: 'Kerberos',
					icon: 'icon-[mdi--key-chain]',
					children: [
						{
							id: 'directory-kerberos-realms',
							label: 'Realms',
							icon: 'icon-[mdi--earth]',
							href: `/${node}/directory-services/kerberos/realms`,
							need: host
						},
						{
							id: 'directory-kerberos-keytabs',
							label: 'Keytabs',
							icon: 'icon-[mdi--key-chain]',
							href: `/${node}/directory-services/kerberos/keytabs`,
							need: host
						},
						{
							id: 'directory-kerberos-settings',
							label: 'Settings',
							icon: 'icon-[mdi--cog-outline]',
							href: `/${node}/directory-services/kerberos/settings`,
							need: host
						}
					]
				}
			]
		},
		{
			id: 'system',
			label: 'System',
			icon: 'icon-[mdi--desktop-classic]',
			need: host,
			children: [
				{
					id: 'system-services',
					label: 'Services',
					icon: 'icon-[material-symbols--design-services-outline-rounded]',
					href: `/${node}/system/services`,
					need: host
				},
				{
					id: 'system-authentication',
					label: 'Authentication',
					icon: 'icon-[mdi--shield-key]',
					need: ['User.Modify', '/access'],
					children: [
						{
							id: 'system-auth-users',
							label: 'Users',
							icon: 'icon-[mdi--account]',
							href: `/${node}/authentication/users/pam`,
							need: host
						},
						{
							id: 'system-auth-groups',
							label: 'Unix Groups',
							icon: 'icon-[mdi--account-group]',
							href: `/${node}/authentication/groups`,
							need: host
						}
					]
				},
				{
					id: 'system-notifications',
					label: 'Notifications',
					icon: 'icon-[mdi--bell-ring-outline]',
					need: audit,
					children: [
						{
							id: 'system-transports',
							label: 'Transports',
							icon: 'icon-[mdi--swap-horizontal-bold]',
							href: `/${node}/system/notifications/transports`,
							need: audit
						},
						{
							id: 'system-notification-rules',
							label: 'Rules',
							icon: 'icon-[mdi--format-list-checks]',
							href: `/${node}/system/notifications/rules`,
							need: audit
						}
					]
				},
				{
					id: 'system-updates',
					label: 'Updates',
					icon: 'icon-[mdi--update]',
					need: host,
					children: [
						{
							id: 'system-update-packages',
							label: 'Packages',
							icon: 'icon-[mdi--package-variant]',
							href: `/${node}/system/updates/packages`,
							need: host
						},
						{
							id: 'system-update-sylve',
							label: 'Sylve',
							icon: 'sylve',
							href: `/${node}/system/updates/sylve`,
							need: host
						},
						{
							id: 'system-update-audit',
							label: 'Audit',
							icon: 'icon-[mdi--shield-search]',
							href: `/${node}/system/updates/audit`,
							need: host
						},
						{
							id: 'system-update-history',
							label: 'History',
							icon: 'icon-[mdi--history]',
							href: `/${node}/system/updates/history`,
							need: host
						}
					]
				},
				{
					id: 'system-power',
					label: 'Power',
					icon: 'icon-[mdi--power]',
					href: `/${node}/system/power`,
					need: host
				},
				{
					id: 'system-tunables',
					label: 'Tunables',
					icon: 'icon-[mdi--tune-variant]',
					href: `/${node}/system/tunables`,
					need: host
				},
				{
					id: 'system-passthrough',
					label: 'PCI Passthrough',
					icon: 'icon-[eos-icons--hardware-circuit]',
					href: `/${node}/system/device-passthrough`,
					need: host
				}
			]
		},
		{
			id: 'tools',
			label: 'Tools',
			icon: 'icon-[mdi--tools]',
			children: [
				{
					id: 'notes',
					label: 'Notes',
					icon: 'icon-[lucide--sticky-note]',
					href: `/${node}/notes`,
					need: host
				},
				{
					id: 'terminal',
					label: 'Terminal',
					icon: 'icon-[lucide--terminal]',
					href: `/${node}/terminal`,
					need: ['Sys.Console', hostPath]
				},
				{
					id: 'tools-downloader',
					label: 'Downloader',
					icon: 'icon-[material-symbols--download]',
					href: `/${node}/utilities/downloader`,
					need: audit
				},
				{
					id: 'tools-cloud-init',
					label: 'Cloud Init Templates',
					icon: 'icon-[mdi--cloud-upload-outline]',
					href: `/${node}/utilities/cloud-init`,
					need: audit
				}
			]
		}
	];
}

export function getDatacenterNavigation(clustered: boolean): NavigationItem[] {
	const audit: Need = ['Sys.Audit', '/'];
	const access: Need = ['Sys.Audit', '/access'];
	return [
		{
			id: 'dc-summary',
			label: 'Summary',
			icon: 'icon-[lucide--layout-dashboard]',
			href: '/datacenter/summary'
		},
		{
			id: 'dc-notes',
			label: 'Notes',
			icon: 'icon-[lucide--sticky-note]',
			href: '/datacenter/notes',
			need: audit
		},
		{
			id: 'dc-cluster',
			label: 'Cluster',
			icon: 'icon-[carbon--assembly-cluster]',
			href: '/datacenter/cluster',
			need: audit
		},
		{
			id: 'dc-backups',
			label: 'Backups',
			icon: 'icon-[mdi--backup-restore]',
			need: audit,
			children: [
				{
					id: 'dc-backup-targets',
					label: 'Targets',
					icon: 'icon-[mdi--server-network]',
					href: '/datacenter/backups/targets',
					need: audit
				},
				{
					id: 'dc-backup-jobs',
					label: 'Jobs',
					icon: 'icon-[mdi--calendar-sync]',
					href: '/datacenter/backups/jobs',
					need: audit
				},
				{
					id: 'dc-backup-events',
					label: 'Events',
					icon: 'icon-[mdi--history]',
					href: '/datacenter/backups/events',
					need: audit
				}
			]
		},
		{
			id: 'dc-permissions',
			label: 'Permissions',
			icon: 'icon-[mdi--shield-account]',
			children: [
				{
					id: 'dc-permissions-users',
					label: 'Users',
					icon: 'icon-[mdi--account]',
					href: '/datacenter/permissions/users',
					need: ['User.Modify', '/access']
				},
				{
					id: 'dc-permissions-groups',
					label: 'Groups',
					icon: 'icon-[mdi--account-multiple]',
					href: '/datacenter/permissions/groups',
					need: access
				},
				{
					id: 'dc-permissions-grants',
					label: 'Grants',
					icon: 'icon-[mdi--account-key]',
					href: '/datacenter/permissions/grants',
					need: access
				},
				{
					id: 'dc-permissions-roles',
					label: 'Roles',
					icon: 'icon-[mdi--card-account-details-outline]',
					href: '/datacenter/permissions/roles',
					need: access
				},
				{
					id: 'dc-permissions-realms',
					label: 'Realms',
					icon: 'icon-[mdi--login-variant]',
					href: '/datacenter/permissions/realms',
					need: access
				}
			]
		},
		...(clustered
			? [
					{
						id: 'dc-replication',
						label: 'Replication',
						icon: 'icon-[carbon--ibm-data-replication]',
						need: audit,
						children: [
							{
								id: 'dc-replication-policies',
								label: 'Policies',
								icon: 'icon-[mdi--clipboard-list-outline]',
								href: '/datacenter/replication/policies',
								need: audit
							},
							{
								id: 'dc-replication-events',
								label: 'Events',
								icon: 'icon-[mdi--history]',
								href: '/datacenter/replication/events',
								need: audit
							}
						]
					}
				]
			: [])
	];
}
