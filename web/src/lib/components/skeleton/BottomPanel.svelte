<script lang="ts">
	import { storage } from '$lib';
	import { listBackupJobsResult, listBackupTargetsResult } from '$lib/api/cluster/backups';
	import { getNodes } from '$lib/api/cluster/cluster';
	import { getSimpleContainers } from '$lib/api/container/container';
	import { getAuditRecords } from '$lib/api/info/audit';
	import { getSimpleJails, getSimpleJailTemplates } from '$lib/api/jail/jail';
	import { getSimpleVMs, getSimpleVMTemplates } from '$lib/api/vm/vm';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import AuditDetailModal from '$lib/components/custom/Dialog/AuditDetailModal.svelte';
	import * as Table from '$lib/components/ui/table/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import { reload } from '$lib/stores/api.svelte';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import { containerTitle, type SimpleContainer } from '$lib/types/container/container';
	import type { AuditRecord } from '$lib/types/info/audit';
	import type { SimpleJail, SimpleJailTemplate } from '$lib/types/jail/jail';
	import type { SimpleVmTemplate } from '$lib/types/vm/vm';
	import { updateCache } from '$lib/utils/http';
	import { convertDbTime } from '$lib/utils/time';
	import { resource, useInterval, watch } from 'runed';
	import { SvelteSet } from 'svelte/reactivity';
	import { fade } from 'svelte/transition';

	interface Props {
		clustered?: boolean;
	}

	type AuditDetailSection = 'request' | 'response';
	type ResolvedAuditRecord = AuditRecord & { resolvedAction: string };

	let { clustered = false }: Props = $props();

	let selectedHostname = $state(storage.hostname || '');
	const effectiveHostname = $derived(selectedHostname || storage.hostname || '');

	const clusterNodes = resource(
		() => `cluster-nodes-for-audit-${clustered ? 'clustered' : 'single'}`,
		async () => {
			if (!clustered) {
				return [];
			}

			return await getNodes();
		},
		{
			initialValue: [] as ClusterNode[]
		}
	);

	const hostnameOptions = $derived.by(() => {
		const names = new SvelteSet<string>();

		if (storage.hostname) {
			names.add(storage.hostname);
		}

		for (const node of clusterNodes.current) {
			if (node.hostname) {
				names.add(node.hostname);
			}
		}

		return Array.from(names)
			.sort((a, b) => a.localeCompare(b))
			.map((hostname) => ({
				value: hostname,
				label: hostname
			}));
	});

	const auditRecords = resource(
		() => `audit-record-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getAuditRecords(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		}
	);

	const simpleVmList = resource(
		() => `simple-vm-list-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getSimpleVMs(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		}
	);

	const simpleJails = resource(
		() => `simple-jail-list-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getSimpleJails(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		},
		{
			initialValue: [] as SimpleJail[]
		}
	);

	const containerList = resource(
		() => `container-list-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getSimpleContainers(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		},
		{
			initialValue: [] as SimpleContainer[]
		}
	);

	const simpleJailTemplates = resource(
		() => `simple-jail-template-list-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getSimpleJailTemplates(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		},
		{
			initialValue: [] as SimpleJailTemplate[]
		}
	);

	const simpleVMTemplates = resource(
		() => `simple-vm-template-list-${effectiveHostname || 'default'}`,
		async (key) => {
			const results = await getSimpleVMTemplates(effectiveHostname || undefined);
			updateCache(key, results);
			return results;
		},
		{
			initialValue: [] as SimpleVmTemplate[]
		}
	);

	const backupAuditIds = $derived(
		[
			...new Set(
				(auditRecords.current || []).flatMap(
					(record) =>
						record.action?.path?.match(/^\/api\/cluster\/backups\/(?:targets|jobs)\/(\d+)/)?.[1] ??
						[]
				)
			)
		]
			.sort()
			.join(',')
	);

	const backupNames = resource(
		() => `backup-audit-names-${backupAuditIds}`,
		async () => {
			if (!backupAuditIds) return new Map<string, string>();
			const [targets, jobs] = await Promise.all([
				listBackupTargetsResult(),
				listBackupJobsResult()
			]);
			return new Map([
				...(Array.isArray(targets) ? targets : []).map((t) => [`targets:${t.id}`, t.name] as const),
				...(Array.isArray(jobs) ? jobs : []).map((j) => [`jobs:${j.id}`, j.name] as const)
			]);
		},
		{ initialValue: new Map<string, string>() }
	);

	useInterval(() => 2000, {
		callback: () => {
			if (!storage.visible) return;
			if (auditRecords.current?.some((r) => r.status === 'pending')) {
				auditRecords.refetch();
			}
		}
	});

	watch(
		() => reload.auditLog,
		(value) => {
			if (value) {
				const requestedHostname = reload.auditLogHostname;
				if (requestedHostname && requestedHostname !== effectiveHostname) {
					reload.auditLogHostname = null;
					reload.auditLog = false;
					return;
				}
				auditRecords.refetch().then(() => {
					reload.auditLogHostname = null;
					reload.auditLog = false;
				});
			}
		}
	);

	watch(
		() => storage.hostname,
		(hostname) => {
			if (hostname && (!clustered || !selectedHostname)) {
				selectedHostname = hostname;
			}
		}
	);

	const pathToActionMap: Record<string, string> = $derived({
		'/api/auth/passkeys/login/begin': 'Login - Passkey - Begin',
		'/api/auth/passkeys/login/finish': 'Login - Passkey - Finish',
		'/api/auth/passkeys/register/begin': 'Passkey - Register - Begin',
		'/api/auth/passkeys/register/finish': 'Passkey - Register - Finish',
		'/api/auth/oidc/callback': 'Login - OpenID',
		'/api/auth/oidc': 'Login - OpenID - Start',
		'/api/auth/login/2fa': 'Login - Two-Factor',
		'/api/auth/login': 'Login',
		'/api/auth/2fa/enroll/begin': 'Two-Factor - Setup',
		'/api/auth/2fa/enroll/finish': 'Two-Factor - Enable',
		'/api/auth/2fa/recovery-codes': 'Two-Factor - New Recovery Codes',
		'/api/auth/2fa/disable': 'Two-Factor - Disable',
		'/api/info/notes': 'Notes',
		'/api/mdns/config': 'mDNS Config',
		'/api/mdns/records': 'mDNS Record',
		'/api/guard/config': 'Guard Settings',
		'/api/guard/protections': 'Guard Protection',
		'/api/guard/bans': 'Guard Ban',
		'/api/network/switch/standard': 'Standard Switch',
		'/api/network/switch': 'Network Switches',
		'/api/vnc': 'VNC',
		'/api/info/terminal': 'Host Terminal - Session',
		'/api/network/object': 'Network Object',
		'/api/network/dhcp/config': 'DHCP Config',
		'/api/network/dhcp/range': 'DHCP Range',
		'/api/network/dhcp/lease': 'DHCP Lease',
		'/api/network/global-config': 'Global Configuration',
		'/api/network/interface/l3': 'Host IP',
		'/api/network/interface/l3/pending': 'Host IP - Pending',
		'/api/system/file-explorer/delete': 'File Explorer - Delete',
		'/api/system/file-explorer/copy-or-move-batch': 'File Explorer - Batch Copy/Move',
		'/api/system/file-explorer/rename': 'File Explorer - Rename',
		'/api/system/file-explorer/permissions': 'File Explorer - Permissions',
		'/api/system/file-explorer/upload': 'File Explorer - Upload',
		'/api/system/file-explorer': 'File Explorer',
		'/api/system/ppt-devices/prepare': 'PCI Passthrough - Prepare',
		'/api/system/ppt-devices/import': 'PCI Passthrough - Import',
		'/api/system/ppt-devices': 'PCI Passthrough',
		'/api/system/tunables': 'System Tunable',
		'/api/system/updates/monitoring': 'Host Update Monitoring',
		'/api/system/updates/sylve/channel': 'Sylve Release Channel',
		'/api/zfs/datasets/filesystem': 'ZFS Filesystem',
		'/api/zfs/datasets/volume': 'ZFS Volume',
		'/api/samba/shares': 'Samba Share',
		'/api/nfs/shares': 'NFS Share Configuration',
		'/api/nfs/config': 'NFS Settings - Edit',
		'/api/nfs/apply': 'NFS - Apply',
		'/api/auth/groups': 'Auth Group',
		'/api/auth/users/import': 'Auth User - Import',
		'/api/auth/users/pam': 'Auth User - PAM',
		'/api/auth/users': 'Auth User',
		'/api/samba/config': 'Samba Config - Edit',
		'/api/directory-services/active-directory': 'Active Directory',
		'/api/directory-services/active-directory/status': 'Active Directory - View Status',
		'/api/directory-services/active-directory/check': 'Active Directory - Check Connection',
		'/api/directory-services/active-directory/discover': 'Active Directory - Discover Domain',
		'/api/directory-services/active-directory/join': 'Active Directory - Join Domain',
		'/api/directory-services/active-directory/leave': 'Active Directory - Leave Domain',
		'/api/directory-services/active-directory/enabled': 'Active Directory - Update State',
		'/api/directory-services/principals': 'Active Directory - Search Principals',
		'/api/directory-services/kerberos/realms': 'Kerberos Realm',
		'/api/directory-services/kerberos/realms/discover': 'Kerberos Realm - Discover Servers',
		'/api/directory-services/kerberos/keytabs': 'Kerberos Keytab',
		'/api/directory-services/kerberos/settings': 'Kerberos Settings',
		'/api/directory-services/recovery': 'Directory Services Recovery',
		'/api/directory-services/recovery/export': 'Directory Services Recovery - Export Backup',
		'/api/directory-services/recovery/restore': 'Directory Services Recovery - Restore State',
		'/api/directory-services/recovery/rollback': 'Directory Services Recovery - Roll Back Restore',
		'/api/zfs/datasets/snapshot/periodic': 'ZFS Periodic Snapshot',
		'/api/zfs/datasets/snapshot': 'ZFS Snapshot',
		'/api/vm/start': 'VM - Start',
		'/api/vm/stop': 'VM - Stop',
		'/api/vm/shutdown': 'VM - Shutdown',
		'/api/vm/reboot': 'VM - Reboot',
		'/api/vm/description': 'VM - Update Description',
		'/api/vm/name': 'VM - Update Name',
		'/api/vm/console': 'VM Console - Session',
		'/api/vm/templates/convert': 'VM Template - Convert',
		'/api/vm/templates/create': 'VM Template - Create',
		'/api/vm/templates': 'VM Template',
		'/api/utilities/downloader-uploads': 'Downloader - Upload',
		'/api/utilities/downloads/signed-url': 'Downloader - Create Signed URL',
		'/api/utilities/downloads/bulk-delete': 'Downloader - Bulk Delete',
		'/api/utilities/downloads': 'Downloader',
		'/api/vm/storage/detach': 'VM Storage - Detach',
		'/api/vm/storage/attach': 'VM Storage - Attach',
		'/api/vm/network/detach': 'VM Network - Detach',
		'/api/vm/network/attach': 'VM Network - Attach',
		'/api/vm/snapshots/rollback': 'VM Snapshot - Rollback',
		'/api/vm/snapshots': 'VM Snapshot',
		'/api/vm/storage/update': 'VM Storage - Update',
		'/api/vm/network/update': 'VM Network - Update',
		'/api/vm/hardware/cpu': 'VM Hardware - CPU',
		'/api/vm/hardware/ram': 'VM Hardware - RAM',
		'/api/vm/hardware/vnc': 'VM Hardware - VNC',
		'/api/vm/hardware/ppt': 'VM Hardware - Passthrough',
		'/api/vm/options/wol': 'VM Options - Wake-on-LAN',
		'/api/vm/options/boot-order': 'VM Options - Boot Order',
		'/api/vm/options/clock': 'VM Options - Clock',
		'/api/vm/options/serial-console': 'VM Options - Serial Console',
		'/api/vm/options/shutdown-wait-time': 'VM Options - Shutdown Wait Time',
		'/api/vm/options/cloud-init': 'VM Options - Cloud-Init',
		'/api/vm/options/boot-rom': 'VM Options - Boot ROM',
		'/api/vm/options/extra-bhyve-options': 'VM Options - Extra Bhyve',
		'/api/vm/options/ignore-umsrs': 'VM Options - Ignore Unimplemented MSRs',
		'/api/vm/options/qemu-guest-agent': 'VM Options - QEMU Guest Agent',
		'/api/vm/options/tpm': 'VM Options - TPM',
		'/api/vm/migrate': 'VM - Migrate',
		'/api/vm': 'VM',
		'/api/network/switch/manual': 'Manual Switch',
		'/api/zfs/pools': 'ZFS Pool',
		'/api/zfs/pools/:id/scrub': 'ZFS Pool - Scrub',
		'/api/zfs/pools/:id/replace-device': 'ZFS Pool - Replace Device',
		'/api/jail/bootstraps': 'Jail Bootstrap',
		'/api/jail': 'Jail',
		'/api/container/networks': 'Container Network',
		'/api/container/images': 'Container Image',
		'/api/container/registry-credentials': 'Container Registry',
		'/api/container/catalog': 'Container Catalog',
		'/api/container': 'Container',
		'/api/utilities/cloud-init/templates': 'Cloud Init Template',
		'/api/system/basic-settings/pools': 'Basic Settings - ZFS Pools',
		'/api/network/firewall/traffic/counters': 'Firewall Traffic Counters',
		'/api/network/firewall/traffic/reorder': 'Firewall Traffic Rule - Reorder',
		'/api/network/firewall/traffic': 'Firewall Traffic Rule',
		'/api/network/firewall/nat/counters': 'Firewall NAT Counters',
		'/api/network/firewall/nat/reorder': 'Firewall NAT Rule - Reorder',
		'/api/network/firewall/nat': 'Firewall NAT Rule',
		'/api/network/firewall/advanced': 'Firewall - Advanced Rules',
		'/api/network/route': 'Static Route',
		'/api/network/wireguard/server/peer': 'WireGuard Peer',
		'/api/network/wireguard/server': 'WireGuard Server',
		'/api/network/wireguard/clients': 'WireGuard - Client',
		'/api/cluster/notes/bulk-delete': 'DC Notes - Bulk Delete',
		'/api/cluster/notes': 'DC Notes',
		'/api/cluster/reset-node': 'Cluster - Reset Node',
		'/api/cluster/backups/targets/:id/validate': 'DC Backup Target - Validate',
		'/api/cluster/backups/targets/:id/restore': 'DC Backup Target - Restore',
		'/api/cluster/backups/targets': 'DC Backup Target',
		'/api/cluster/backups/jobs/:id/run': 'DC Backup Job - Run',
		'/api/cluster/backups/jobs/:id/restore': 'DC Backup Job - Restore',
		'/api/cluster/backups/jobs': 'DC Backup Job',
		'/api/cluster/replication/policies/:id/run': 'DC Replication Policy - Run',
		'/api/cluster/replication/policies/:id/failover': 'DC Replication Policy - Failover',
		'/api/cluster/replication/policies': 'DC Replication Policy',
		'/api/cluster/join': 'Cluster - Join',
		'/api/cluster/accept-join': 'Cluster - Accept Join',
		'/api/cluster/join-key': 'Cluster - Generate Join Key',
		'/api/cluster': 'Cluster',
		'/api/iscsi/targets/:id/portals/:id': 'iSCSI Target - Remove Portal',
		'/api/iscsi/targets/:id/portals': 'iSCSI Target - Add Portal',
		'/api/iscsi/targets/:id/luns/:id': 'iSCSI Target - Remove LUN',
		'/api/iscsi/targets/:id/luns': 'iSCSI Target - Add LUN',
		'/api/iscsi/targets': 'iSCSI Target',
		'/api/iscsi/initiators/:id/connect': 'iSCSI Initiator - Connect',
		'/api/iscsi/initiators': 'iSCSI Initiator',
		'/api/iscsi': 'iSCSI',
		'/api/notifications/transports/:id/test': 'Notification Transport - Test',
		'/api/notifications/transports': 'Notification Transport',
		'/api/notifications/rules/bulk-delete': 'Notification Rule - Bulk Delete',
		'/api/notifications/rules/bulk-update': 'Notification Rule - Bulk Update',
		'/api/notifications/rules/test': 'Notification Rule - Test',
		'/api/notifications/rules': 'Notification Rule',
		'/api/notifications/dismiss-all': 'Notification - Dismiss All',
		'/api/notifications/:id/dismiss': 'Notification - Dismiss',
		'/api/notifications': 'Notification',
		'/api/basic/system/reboot': 'System - Reboot',
		'/api/basic/initialize': 'System - Initialize',
		'/api/tasks/migration/:id/cancel': 'Migration - Cancel',
		'/api/basic': 'Basic Settings',
		'/api/health': 'Health Check'
	});

	const methodPathToActionMap: Record<string, Record<string, string>> = {
		DELETE: {
			'/api/cluster/reset-node': 'Cluster - Leave Cluster',
			'/api/cluster/reset-node/force': 'Cluster - Force Local Reset',
			'/api/auth/users/:id/2fa': 'Two-Factor - Reset',
			'/api/vm/templates/:id': 'VM Template - Delete',
			'/api/jail/templates/:id': 'Jail Template - Delete',
			'/api/vm/:id/snapshots/:id': 'VM Snapshot - Delete',
			'/api/vm/:id/storage/:id': 'VM Storage - Delete',
			'/api/vm/:id/networks/:id': 'VM Network - Detach',
			'/api/vm/:id/registration': 'VM - Purge Registration',
			'/api/vm/:id': 'VM - Delete',
			'/api/jail/:id': 'Jail - Delete',
			'/api/jail/:id/networks/:id': 'Jail Network - Delete',
			'/api/container/networks/:id': 'Container Network - Delete',
			'/api/container/registry-credentials/:id': 'Container Registry - Delete',
			'/api/info/notes': 'Notes - Bulk Delete',
			'/api/system/file-explorer/upload': 'File Explorer - Upload Revert',
			'/api/system/ppt-devices/:id': 'PCI Passthrough - Disable',
			'/api/zfs/datasets': 'ZFS Dataset - Delete',
			'/api/network/object': 'Network Object - Bulk Delete',
			'/api/network/object/:id': 'Network Object - Delete',
			'/api/network/route/:id': 'Static Route - Delete',
			'/api/network/switch/manual/:id': 'Manual Switch - Delete',
			'/api/network/switch/standard/:id': 'Standard Switch - Delete',
			'/api/network/interface/:interface/l3': 'Host IP - Remove',
			'/api/network/dhcp/range/:id': 'DHCP Range - Delete',
			'/api/dynamic-dns/entries/:id': 'Dynamic DNS Entry - Delete',
			'/api/certificates/:id': 'TLS Certificate - Delete',
			'/api/certificates/:id/activate': 'TLS Certificate - Cancel Pending Activation',
			'/api/disk/:device/partition-table': 'Disk - Clear Partition Table',
			'/api/disk/partitions/:partition': 'Disk - Delete Partition',
			'/api/disk/smart/self-test/schedules/:id': 'Disk - S.M.A.R.T. Self-Test Schedule - Delete',
			'/api/zfs/pools/scrub/schedules/:id': 'ZFS Pool - Scrub Schedule - Delete',
			'/api/network/firewall/traffic/:id': 'Firewall Traffic Rule - Delete',
			'/api/network/firewall/traffic': 'Firewall Traffic Rule - Bulk Delete',
			'/api/network/firewall/nat/:id': 'Firewall NAT Rule - Delete',
			'/api/network/firewall/nat': 'Firewall NAT Rule - Bulk Delete',
			'/api/network/wireguard/server/peer/:id': 'WireGuard Peer - Delete',
			'/api/network/wireguard/server': 'WireGuard Server - Deinitialize',
			'/api/network/wireguard/clients/:id': 'WireGuard Client - Delete',
			'/api/network/dhcp/lease/dynamic': 'DHCP Lease - Delete Dynamic',
			'/api/network/dhcp/lease/:id': 'DHCP Lease - Delete Static'
		},
		POST: {
			'/api/auth/users/:id/2fa/enroll/begin': 'Two-Factor - Setup for User',
			'/api/auth/users/:id/2fa/enroll/finish': 'Two-Factor - Enable for User',
			'/api/auth/users/:id/2fa/recovery-codes': 'Two-Factor - New Recovery Codes for User',
			'/api/auth/users/:id/2fa/unlock': 'Sign-In - Unlock User',
			'/api/cluster/remove-node': 'Cluster - Remove Node',
			'/api/cluster/remove-node/force': 'Cluster - Force Remove Node',
			'/api/auth/login': 'Login',
			'/api/auth/logout': 'Logout',
			'/api/vm': 'VM - Create',
			'/api/jail': 'Jail - Create',
			'/api/jail/:id/networks': 'Jail Network - Create',
			'/api/jail/:id/packages/audit': 'Jail Packages - Audit',
			'/api/jail/:id/packages/check-updates': 'Jail Packages - Check Updates',
			'/api/jail/:id/packages/upgrade/preview': 'Jail Packages - Upgrade Preview',
			'/api/jail/:id/packages/upgrade': 'Jail Packages - Upgrade',
			'/api/system/updates/actions/check': 'Host Updates - Check',
			'/api/system/updates/actions/audit': 'Host Updates - Audit',
			'/api/system/updates/actions/packages-preview': 'Host Updates - Package Preview',
			'/api/system/updates/actions/packages-apply': 'Host Updates - Install Packages',
			'/api/system/updates/actions/sylve-preview': 'Host Updates - Sylve Preview',
			'/api/system/updates/actions/sylve-apply': 'Host Updates - Install Sylve',
			'/api/system/power/operations': 'Host Power - Reboot, Shut Down or Maintenance',
			'/api/system/power/operations/:id/force-stop': 'Host Power - Force Stop Guests',
			'/api/system/power/operations/:id/cancel': 'Host Power - Cancel',
			'/api/system/power/operations/:id/resume': 'Host Power - Decide After Failure',
			'/api/system/power/operations/:id/start-guests': 'Host Power - Start Guests',
			'/api/system/power/maintenance/enter': 'Host Power - Enter Maintenance',
			'/api/system/power/maintenance/exit': 'Host Power - Exit Maintenance',
			'/api/vm/:id/storage/from-image': 'VM Storage - Create From Image',
			'/api/vm/:id/storage': 'VM Storage - Attach',
			'/api/vm/:id/networks': 'VM Network - Attach',
			'/api/vm/:id/snapshots': 'VM Snapshot - Create',
			'/api/vm/:id/snapshots/:id/rollback': 'VM Snapshot - Rollback',
			'/api/vm/:id/templates': 'VM Template - Capture',
			'/api/vm/templates/:id/vms': 'VM Template - Instantiate',
			'/api/jail/:id/templates': 'Jail Template - Capture',
			'/api/jail/templates/:id/jails': 'Jail Template - Instantiate',
			'/api/vm/:id/actions/start': 'VM - Start',
			'/api/vm/:id/actions/stop': 'VM - Stop',
			'/api/vm/:id/actions/shutdown': 'VM - Shutdown',
			'/api/vm/:id/actions/reboot': 'VM - Reboot',
			'/api/vm/:id/migrations': 'VM - Migrate',
			'/api/jail/:id/actions/start': 'Jail - Start',
			'/api/jail/:id/actions/stop': 'Jail - Stop',
			'/api/jail/:id/actions/restart': 'Jail - Restart',
			'/api/jail/:id/migrations': 'Jail - Migrate',
			'/api/container/networks': 'Container Network - Create',
			'/api/system/ppt-devices': 'PCI Passthrough - Enable',
			'/api/zfs/datasets/snapshot/:id/rollback': 'ZFS Snapshot - Rollback',
			'/api/zfs/datasets/volume/:id/flash': 'ZFS Volume - Flash',
			'/api/network/object': 'Network Object - Create',
			'/api/network/route': 'Static Route - Create',
			'/api/network/switch/manual': 'Manual Switch - Create',
			'/api/network/switch/standard': 'Standard Switch - Create',
			'/api/network/interface/:interface/l3/reapply': 'Host IP - Reapply',
			'/api/network/host-ip/pending/:id/confirm': 'Host IP - Confirm',
			'/api/network/host-ip/pending/:id/revert': 'Host IP - Revert',
			'/api/directory-services/kerberos/keytabs': 'Kerberos Keytab - Upload',
			'/api/network/dhcp/range': 'DHCP Range - Create',
			'/api/dynamic-dns/entries': 'Dynamic DNS Entry - Create',
			'/api/dynamic-dns/entries/:id/sync': 'Dynamic DNS Entry - Sync',
			'/api/certificates': 'TLS Certificate - Create',
			'/api/certificates/:id/activate': 'TLS Certificate - Schedule Activation',
			'/api/certificates/:id/renew': 'TLS Certificate - Renew',
			'/api/certificates/:id/retry': 'TLS Certificate - Retry Issuance',
			'/api/disk/:device/partition-table': 'Disk - Initialize GPT',
			'/api/disk/:device/partitions': 'Disk - Create Partitions',
			'/api/disk/smart/self-test': 'Disk - S.M.A.R.T. Self-Test - Start',
			'/api/disk/smart/self-test/abort': 'Disk - S.M.A.R.T. Self-Test - Abort',
			'/api/disk/smart/self-test/schedules': 'Disk - S.M.A.R.T. Self-Test Schedule - Create',
			'/api/zfs/pools/scrub/schedules': 'ZFS Pool - Scrub Schedule - Create',
			'/api/network/firewall/traffic': 'Firewall Traffic Rule - Create',
			'/api/network/firewall/nat': 'Firewall NAT Rule - Create',
			'/api/network/wireguard/server/peer': 'WireGuard Peer - Create',
			'/api/network/wireguard/server': 'WireGuard Server - Initialize',
			'/api/network/wireguard/clients': 'WireGuard Client - Create',
			'/api/network/dhcp/lease': 'DHCP Lease - Create'
		},
		PUT: {
			'/api/jail/:id/network/inheritance': 'Jail Network - Update Inheritance',
			'/api/jail/:id/hardware/ram': 'Jail Hardware - RAM',
			'/api/jail/:id/hardware/cpu': 'Jail Hardware - CPU',
			'/api/jail/:id/hardware/resource-limits': 'Jail Hardware - Resource Limits',
			'/api/jail/:id/options/wol': 'Jail Options - Wake-on-LAN',
			'/api/container/registry-credentials': 'Container Registry - Save',
			'/api/jail/:id/options/boot-order': 'Jail Options - Boot Order',
			'/api/jail/:id/options/execution-timeout': 'Jail Options - Execution Timeout',
			'/api/jail/:id/options/fstab': 'Jail Options - FSTab',
			'/api/jail/:id/options/resolv-conf': 'Jail Options - Resolv.conf',
			'/api/jail/:id/options/devfs-rules': 'Jail Options - DevFS Rules',
			'/api/jail/:id/options/additional-options': 'Jail Options - Additional',
			'/api/jail/:id/options/allowed-options': 'Jail Options - Allowed',
			'/api/jail/:id/options/metadata': 'Jail Options - Metadata',
			'/api/jail/:id/options/lifecycle-hooks': 'Jail Options - Lifecycle Hooks',
			'/api/network/object/:id': 'Network Object - Update',
			'/api/network/route/:id': 'Static Route - Update',
			'/api/network/switch/standard/:id': 'Standard Switch - Update',
			'/api/network/interface/:interface/l3': 'Host IP - Save',
			'/api/network/dhcp/config': 'DHCP Config - Update',
			'/api/network/dhcp/range/:id': 'DHCP Range - Update',
			'/api/dynamic-dns/entries/:id': 'Dynamic DNS Entry - Update',
			'/api/disk/smart/self-test/schedules/:id': 'Disk - S.M.A.R.T. Self-Test Schedule - Update',
			'/api/zfs/pools/scrub/schedules/:id': 'ZFS Pool - Scrub Schedule - Update',
			'/api/network/firewall/traffic/:id': 'Firewall Traffic Rule - Update',
			'/api/network/firewall/traffic/reorder': 'Firewall Traffic Rule - Reorder',
			'/api/network/firewall/nat/:id': 'Firewall NAT Rule - Update',
			'/api/network/firewall/nat/reorder': 'Firewall NAT Rule - Reorder',
			'/api/network/firewall/advanced': 'Firewall Advanced Rules - Update',
			'/api/network/wireguard/server/peer/:id': 'WireGuard Peer - Update',
			'/api/network/wireguard/server': 'WireGuard Server - Update',
			'/api/network/wireguard/clients/:id': 'WireGuard Client - Update',
			'/api/network/dhcp/lease/:id': 'DHCP Lease - Update'
		},
		PATCH: {
			'/api/vm/:id/storage/:id': 'VM Storage - Update',
			'/api/vm/:id/networks/:id': 'VM Network - Update',
			'/api/vm/:id/description': 'VM - Update Description',
			'/api/vm/:id/name': 'VM - Update Name',
			'/api/jail/:id/description': 'Jail - Update Description',
			'/api/jail/:id/name': 'Jail - Update Name',
			'/api/jail/:id/networks/:id': 'Jail Network - Update',
			'/api/certificates/:id': 'TLS Certificate - Update',
			'/api/network/wireguard/server/peer/:id': 'WireGuard Peer - Update State',
			'/api/network/wireguard/server': 'WireGuard Server - Update State',
			'/api/network/wireguard/clients/:id': 'WireGuard Client - Update State'
		},
		GET: {
			'/api/certificates/:id/archive': 'TLS Certificate - Download',
			'/api/disk/smart/self-test': 'Disk - S.M.A.R.T. Self-Test - View',
			'/api/disk/smart/self-test/schedules': 'Disk - S.M.A.R.T. Self-Test Schedule - View',
			'/api/zfs/pools/scrub/schedules': 'ZFS Pool - Scrub Schedule - View',
			'/api/zfs/pools/:id/scrub/runs': 'ZFS Pool - Scrub History - View'
		}
	};

	const basicSettingsServiceLabels = new Map([
		['dhcp-server', 'DHCP Server'],
		['wol-server', 'WoL Server'],
		['samba-server', 'Samba Server'],
		['jails', 'Jails'],
		['virtualization', 'Virtualization'],
		['firewall', 'Firewall'],
		['wireguard', 'WireGuard'],
		['iscsi', 'iSCSI'],
		['nfs', 'NFS'],
		['mdns', 'mDNS'],
		['guard', 'Guard'],
		['containers', 'Containers']
	]);

	const sortedPathToActionEntries = $derived.by(() =>
		Object.entries(pathToActionMap).sort(([a], [b]) => b.length - a.length)
	);

	let vmNameById = $derived.by(() => {
		return new Map((simpleVmList.current || []).map((vm) => [vm.rid, vm.name]));
	});

	function vmIdentityLabel(rid: number, requestName?: unknown): string {
		const bodyName = typeof requestName === 'string' ? requestName.trim() : '';
		const name = bodyName || vmNameById.get(rid) || '';
		return name ? `${name} (RID ${rid})` : `RID ${rid}`;
	}

	type VMSnapshotAuditTarget = {
		rid: number;
		snapshotId?: number;
		action: 'Create' | 'View' | 'Rollback' | 'Delete';
	};

	function vmSnapshotAuditTarget(path: string, method: string): VMSnapshotAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let match = path.match(/^\/api\/vm\/(\d+)\/snapshots$/);
		if (match) {
			const rid = Number(match[1]);
			if (upperMethod === 'POST') return { rid, action: 'Create' };
			if (upperMethod === 'GET') return { rid, action: 'View' };
		}

		match = path.match(/^\/api\/vm\/(\d+)\/snapshots\/(\d+)\/rollback$/);
		if (match && upperMethod === 'POST') {
			return { rid: Number(match[1]), snapshotId: Number(match[2]), action: 'Rollback' };
		}

		match = path.match(/^\/api\/vm\/(\d+)\/snapshots\/(\d+)$/);
		if (match && upperMethod === 'DELETE') {
			return { rid: Number(match[1]), snapshotId: Number(match[2]), action: 'Delete' };
		}

		// Retain identity extraction for audit records written before the route
		// hierarchy was corrected.
		match = path.match(/^\/api\/vm\/snapshots\/rollback\/(\d+)\/(\d+)$/);
		if (match && upperMethod === 'POST') {
			return { rid: Number(match[1]), snapshotId: Number(match[2]), action: 'Rollback' };
		}

		match = path.match(/^\/api\/vm\/snapshots\/(\d+)\/(\d+)$/);
		if (match && upperMethod === 'DELETE') {
			return { rid: Number(match[1]), snapshotId: Number(match[2]), action: 'Delete' };
		}

		match = path.match(/^\/api\/vm\/snapshots\/(\d+)$/);
		if (match) {
			const rid = Number(match[1]);
			if (upperMethod === 'POST') return { rid, action: 'Create' };
			if (upperMethod === 'GET') return { rid, action: 'View' };
		}

		return null;
	}

	type VMStorageAuditTarget = {
		rid?: number;
		storageId?: number;
		action: 'Attach' | 'Update' | 'Connect' | 'Disconnect' | 'Delete' | 'Detach';
	};

	function vmStorageAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | null | undefined
	): VMStorageAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let match = path.match(/^\/api\/vm\/(\d+)\/storage(?:\/from-image)?$/);
		if (match && upperMethod === 'POST') {
			return { rid: Number(match[1]), action: 'Attach' };
		}

		match = path.match(/^\/api\/vm\/(\d+)\/storage\/(\d+)$/);
		if (match && (upperMethod === 'PATCH' || upperMethod === 'DELETE')) {
			let action: VMStorageAuditTarget['action'] = 'Update';
			if (upperMethod === 'DELETE') {
				action = 'Delete';
			} else {
				const bodyKeys = Object.keys(body || {});
				if (typeof body?.enable === 'boolean' && bodyKeys.length === 1) {
					action = body.enable ? 'Connect' : 'Disconnect';
				}
			}
			return {
				rid: Number(match[1]),
				storageId: Number(match[2]),
				action
			};
		}

		// Preserve useful identity for records written before storage routes were nested.
		if (path === '/api/vm/storage/attach' && upperMethod === 'POST') {
			const rid = Number(body?.rid);
			return {
				...(Number.isSafeInteger(rid) && rid > 0 ? { rid } : {}),
				action: 'Attach'
			};
		}
		if (path === '/api/vm/storage/detach' && upperMethod === 'POST') {
			const rid = Number(body?.rid);
			const storageId = Number(body?.storageId);
			return {
				...(Number.isSafeInteger(rid) && rid > 0 ? { rid } : {}),
				...(Number.isSafeInteger(storageId) && storageId > 0 ? { storageId } : {}),
				action: 'Detach'
			};
		}
		if (path === '/api/vm/storage/update' && upperMethod === 'PUT') {
			const storageId = Number(body?.id);
			return {
				...(Number.isSafeInteger(storageId) && storageId > 0 ? { storageId } : {}),
				action: 'Update'
			};
		}

		return null;
	}

	type VMNetworkAuditTarget = {
		rid?: number;
		networkId?: number;
		action: 'Attach' | 'Update' | 'Detach';
	};

	function vmNetworkAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | null | undefined
	): VMNetworkAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let match = path.match(/^\/api\/vm\/(\d+)\/networks$/);
		if (match && upperMethod === 'POST') {
			return { rid: Number(match[1]), action: 'Attach' };
		}

		match = path.match(/^\/api\/vm\/(\d+)\/networks\/(\d+)$/);
		if (match && (upperMethod === 'PATCH' || upperMethod === 'DELETE')) {
			return {
				rid: Number(match[1]),
				networkId: Number(match[2]),
				action: upperMethod === 'PATCH' ? 'Update' : 'Detach'
			};
		}

		// Preserve identity for audit records written before network routes were nested.
		if (path === '/api/vm/network/attach' && upperMethod === 'POST') {
			const rid = Number(body?.rid);
			return {
				...(Number.isSafeInteger(rid) && rid > 0 ? { rid } : {}),
				action: 'Attach'
			};
		}
		if (path === '/api/vm/network/detach' && upperMethod === 'POST') {
			const rid = Number(body?.rid);
			const networkId = Number(body?.networkId);
			return {
				...(Number.isSafeInteger(rid) && rid > 0 ? { rid } : {}),
				...(Number.isSafeInteger(networkId) && networkId > 0 ? { networkId } : {}),
				action: 'Detach'
			};
		}
		if (path === '/api/vm/network/update' && upperMethod === 'PUT') {
			const rid = Number(body?.rid);
			const networkId = Number(body?.networkId);
			return {
				...(Number.isSafeInteger(rid) && rid > 0 ? { rid } : {}),
				...(Number.isSafeInteger(networkId) && networkId > 0 ? { networkId } : {}),
				action: 'Update'
			};
		}

		return null;
	}

	type VMHardwareAuditTarget = {
		rid: number;
		component: 'CPU' | 'RAM' | 'VNC' | 'Passthrough';
	};

	type VMOptionAuditTarget = {
		rid: number;
		option: string;
	};

	const vmOptionLabels = new Map([
		['wol', 'Wake-on-LAN'],
		['boot-order', 'Boot Order'],
		['clock', 'Clock'],
		['serial-console', 'Serial Console'],
		['shutdown-wait-time', 'Shutdown Wait Time'],
		['cloud-init', 'Cloud-Init'],
		['boot-rom', 'Boot ROM'],
		['extra-bhyve-options', 'Extra Bhyve'],
		['ignore-umsrs', 'Ignore Unimplemented MSRs'],
		['qemu-guest-agent', 'QEMU Guest Agent'],
		['tpm', 'TPM']
	]);

	function vmOptionAuditTarget(path: string, method: string): VMOptionAuditTarget | null {
		if (method.toUpperCase() !== 'PUT') return null;

		let match = path.match(/^\/api\/vm\/(\d+)\/options\/([^/]+)$/);
		let ridSegment = match?.[1];
		let optionSegment = match?.[2];
		if (!match) {
			// Preserve VM identity for records written before option routes were nested under the RID.
			match = path.match(/^\/api\/vm\/options\/([^/]+)\/(\d+)$/);
			optionSegment = match?.[1];
			ridSegment = match?.[2];
		}

		if (!ridSegment || !optionSegment) return null;
		const rid = Number(ridSegment);
		const option = vmOptionLabels.get(optionSegment);
		return Number.isSafeInteger(rid) && rid > 0 && option ? { rid, option } : null;
	}

	function vmConsoleAuditRID(path: string, query: string): number | null {
		const currentMatch = path.match(/^\/api\/vm\/(\d+)\/console$/);
		if (currentMatch) {
			const rid = Number(currentMatch[1]);
			return Number.isSafeInteger(rid) && rid > 0 ? rid : null;
		}

		if (path !== '/api/vm/console') return null;
		const rid = Number(new URLSearchParams(query).get('rid'));
		return Number.isSafeInteger(rid) && rid > 0 ? rid : null;
	}

	function jailConsoleAuditCTID(path: string): number | null {
		const match = path.match(/^\/api\/jail\/(\d+)\/console$/);
		if (!match) return null;
		const ctId = Number(match[1]);
		return Number.isSafeInteger(ctId) && ctId > 0 ? ctId : null;
	}

	function vmHardwareComponentLabel(component: string): VMHardwareAuditTarget['component'] | null {
		switch (component) {
			case 'cpu':
				return 'CPU';
			case 'ram':
				return 'RAM';
			case 'vnc':
				return 'VNC';
			case 'pci-devices':
			case 'ppt':
				return 'Passthrough';
			default:
				return null;
		}
	}

	function vmHardwareAuditTarget(path: string, method: string): VMHardwareAuditTarget | null {
		if (method.toUpperCase() !== 'PUT') return null;

		let match = path.match(/^\/api\/vm\/(\d+)\/hardware\/(cpu|ram|vnc|pci-devices)$/);
		if (match) {
			const component = vmHardwareComponentLabel(match[2]);
			return component ? { rid: Number(match[1]), component } : null;
		}

		// Preserve VM identity for audit records written before hardware routes were nested.
		match = path.match(/^\/api\/vm\/hardware\/(cpu|ram|vnc|ppt)\/(\d+)$/);
		if (match) {
			const component = vmHardwareComponentLabel(match[1]);
			return component ? { rid: Number(match[2]), component } : null;
		}

		return null;
	}

	let jailNameByCtId = $derived.by(() => {
		return new Map((simpleJails.current || []).map((jail) => [jail.ctId, jail.name]));
	});

	function jailIdentityLabel(ctId: number, requestName?: unknown): string {
		const bodyName = typeof requestName === 'string' ? requestName.trim() : '';
		const name = bodyName || jailNameByCtId.get(ctId) || '';
		return name ? `${name} (CTID ${ctId})` : `CTID ${ctId}`;
	}

	let containerByOcId = $derived(
		new Map((containerList.current ?? []).map((container) => [container.ocId, container]))
	);

	function containerIdentityLabel(ocId: number): string {
		const container = containerByOcId.get(ocId);
		return container ? `${containerTitle(container)} (OCID ${ocId})` : `OCID ${ocId}`;
	}

	function containerActionLabel(path: string, method: string, response: unknown): string | null {
		const verb = method.toUpperCase();
		let match = path.match(
			/^\/api\/container\/(\d+)(?:\/(options|console|migrations)|\/actions\/(\w+))?$/
		);
		if (match) {
			const identity = containerIdentityLabel(Number(match[1]));
			if (match[3]) return `Container - ${toTitleCase(match[3])} - ${identity}`;
			if (match[2] === 'migrations') return `Container - Migrate - ${identity}`;
			if (match[2] === 'console') return `Container Console - Session - ${identity}`;
			if (match[2] === 'options') return `Container - Update Options - ${identity}`;
			if (verb === 'PUT') return `Container - Update - ${identity}`;
			if (verb === 'DELETE') return `Container - Delete - ${identity}`;
			return null;
		}
		match = path.match(/^\/api\/container\/(\d+)\/snapshots(?:\/\d+(\/rollback)?)?$/);
		if (match && verb !== 'GET') {
			const identity = containerIdentityLabel(Number(match[1]));
			if (match[2]) return `Container Snapshot - Rollback - ${identity}`;
			return `Container Snapshot - ${verb === 'DELETE' ? 'Delete' : 'Create'} - ${identity}`;
		}
		if (verb === 'POST' && (path === '/api/container' || path === '/api/container/stack')) {
			const result = auditObject(response);
			const ocId = Number(result?.guestId ?? auditObject(result?.data)?.ocId);
			if (path === '/api/container') {
				return ocId > 0
					? `Container - Create - ${containerIdentityLabel(ocId)}`
					: 'Container - Create';
			}
			const member = containerByOcId.get(ocId);
			const stack = member?.stackTitle || member?.stack;
			return `Container Stack - Create${stack ? ` - ${stack}` : ocId > 0 ? ` - OCID ${ocId}` : ''}`;
		}
		match = path.match(/^\/api\/container\/images\/([^/]+)\/(pull|prune|[^/]+)$/);
		if (match) {
			if (verb === 'POST' && match[2] === 'pull') return `Container Image - Pull - ${match[1]}`;
			if (verb === 'POST' && match[2] === 'prune') return `Container Image - Prune - ${match[1]}`;
			if (verb === 'DELETE') return `Container Image - Delete - ${match[1]}`;
			return null;
		}
		match = path.match(/^\/api\/container\/catalog\/([^/]+)\/([^/]+)\/render$/);
		return match ? `Container Catalog - Configure App - ${match[1]}/${match[2]}` : null;
	}

	type JailOptionAuditTarget = {
		ctId: number;
		option: string;
		enabled?: boolean;
	};

	const jailOptionLabels = new Map([
		['wol', 'Wake-on-LAN'],
		['boot-order', 'Boot Order'],
		['execution-timeout', 'Execution Timeout'],
		['fstab', 'FSTab'],
		['resolv-conf', 'Resolv.conf'],
		['devfs-rules', 'DevFS Rules'],
		['additional-options', 'Additional Options'],
		['allowed-options', 'Allowed Options'],
		['metadata', 'Metadata'],
		['lifecycle-hooks', 'Lifecycle Hooks']
	]);

	function jailOptionAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined
	): JailOptionAuditTarget | null {
		if (method.toUpperCase() !== 'PUT') return null;

		const match = path.match(/^\/api\/jail\/(\d+)\/options\/([^/]+)$/);
		if (!match) return null;
		const ctId = Number(match[1]);
		const optionSegment = match[2];
		const option = jailOptionLabels.get(optionSegment);
		if (!Number.isSafeInteger(ctId) || ctId <= 0 || !option) return null;
		return {
			ctId,
			option,
			...(optionSegment === 'wol' && typeof body?.enabled === 'boolean'
				? { enabled: body.enabled }
				: {})
		};
	}

	type JailHardwareAuditTarget = {
		ctId: number;
		component: 'RAM' | 'CPU' | 'Resource Limits';
		enabled?: boolean;
	};

	function jailHardwareAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined
	): JailHardwareAuditTarget | null {
		if (method.toUpperCase() !== 'PUT') return null;

		const match = path.match(/^\/api\/jail\/(\d+)\/hardware\/(ram|cpu|resource-limits)$/);
		if (!match) return null;
		const ctId = Number(match[1]);
		if (!Number.isSafeInteger(ctId) || ctId <= 0) return null;
		const component = match[2] === 'ram' ? 'RAM' : match[2] === 'cpu' ? 'CPU' : 'Resource Limits';
		return {
			ctId,
			component,
			...(component === 'Resource Limits' && typeof body?.enabled === 'boolean'
				? { enabled: body.enabled }
				: {})
		};
	}

	type JailSnapshotAuditTarget = {
		ctId: number;
		snapshotId?: number;
		action: 'Create' | 'Rollback' | 'Delete';
	};

	function jailSnapshotAuditTarget(path: string, method: string): JailSnapshotAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let match = path.match(/^\/api\/jail\/(\d+)\/snapshots$/);
		if (match && upperMethod === 'POST') {
			return { ctId: Number(match[1]), action: 'Create' };
		}

		match = path.match(/^\/api\/jail\/(\d+)\/snapshots\/(\d+)\/rollback$/);
		if (match && upperMethod === 'POST') {
			return { ctId: Number(match[1]), snapshotId: Number(match[2]), action: 'Rollback' };
		}

		match = path.match(/^\/api\/jail\/(\d+)\/snapshots\/(\d+)$/);
		if (match && upperMethod === 'DELETE') {
			return { ctId: Number(match[1]), snapshotId: Number(match[2]), action: 'Delete' };
		}

		return null;
	}

	type JailNetworkAuditTarget = {
		ctId: number;
		networkId?: number;
		action: 'Create' | 'Update' | 'Delete' | 'Update Inheritance';
	};

	function jailNetworkAuditTarget(path: string, method: string): JailNetworkAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let match = path.match(/^\/api\/jail\/(\d+)\/networks$/);
		if (match && upperMethod === 'POST') {
			return { ctId: Number(match[1]), action: 'Create' };
		}

		match = path.match(/^\/api\/jail\/(\d+)\/networks\/(\d+)$/);
		if (match && (upperMethod === 'PATCH' || upperMethod === 'DELETE')) {
			return {
				ctId: Number(match[1]),
				networkId: Number(match[2]),
				action: upperMethod === 'PATCH' ? 'Update' : 'Delete'
			};
		}

		match = path.match(/^\/api\/jail\/(\d+)\/network\/inheritance$/);
		if (match && upperMethod === 'PUT') {
			return { ctId: Number(match[1]), action: 'Update Inheritance' };
		}

		return null;
	}

	function bootstrapNameFromBody(body: Record<string, unknown> | undefined): string {
		const major = Number(body?.major);
		const minor = Number(body?.minor);
		const type = typeof body?.type === 'string' ? body.type.trim() : '';
		if (!Number.isSafeInteger(major) || major < 0 || !Number.isSafeInteger(minor) || minor < 0) {
			return '';
		}
		if (!type) return '';
		return `${major}-${minor}-${type.charAt(0).toUpperCase()}${type.slice(1)}`;
	}

	function bootstrapIdentityLabel(pool: unknown, name: unknown): string {
		const poolName = typeof pool === 'string' ? pool.trim() : '';
		const bootstrapName = typeof name === 'string' ? name.trim() : '';
		if (poolName && bootstrapName) return `${poolName}/${bootstrapName}`;
		return bootstrapName || poolName;
	}

	let templateNameById = $derived.by(() => {
		return new Map(
			(simpleJailTemplates.current || []).map((template) => [template.id, template.name])
		);
	});

	function jailTemplateIdentityLabel(templateId: number): string {
		const name = templateNameById.get(templateId);
		return name ? `${name} (Template ID ${templateId})` : `Template ID ${templateId}`;
	}

	let vmTemplateNameById = $derived.by(() => {
		return new Map(
			(simpleVMTemplates.current || []).map((template) => [template.id, template.name])
		);
	});

	function vmTemplateIdentityLabel(templateId: number): string {
		const name = vmTemplateNameById.get(templateId);
		return name ? `${name} (Template ID ${templateId})` : `Template ID ${templateId}`;
	}

	type DownloaderUploadAuditTarget = {
		action: 'Stage' | 'Complete' | 'Abort';
		uploadId?: string;
		downloadId?: number;
		name?: string;
		alreadyCompleted?: boolean;
	};

	function auditObject(value: unknown): Record<string, unknown> | undefined {
		if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
		return value as Record<string, unknown>;
	}

	function auditText(value: unknown): string {
		return typeof value === 'string' ? value.trim() : '';
	}

	function auditPositiveIDs(value: unknown): number[] {
		if (!Array.isArray(value)) return [];
		const ids: number[] = [];
		for (const item of value) {
			const id = Number(item);
			if (!Number.isSafeInteger(id) || id <= 0 || ids.includes(id)) continue;
			ids.push(id);
		}
		return ids;
	}

	function auditIDListLabel(ids: number[]): string {
		const visible = ids.slice(0, 6).join(', ');
		return ids.length > 6 ? `${visible}, +${ids.length - 6} more` : visible;
	}

	function downloaderUploadAuditTarget(
		path: string,
		method: string,
		responseValue: unknown
	): DownloaderUploadAuditTarget | null {
		const upperMethod = method.toUpperCase();
		const response = auditObject(responseValue);
		const data = auditObject(response?.data);

		if (upperMethod === 'POST' && path === '/api/utilities/downloader-uploads') {
			return {
				action: 'Stage',
				...(auditText(data?.uploadId) ? { uploadId: auditText(data?.uploadId) } : {}),
				...(auditText(data?.name) ? { name: auditText(data?.name) } : {})
			};
		}

		const completionMatch = path.match(/^\/api\/utilities\/downloader-uploads\/([^/]+)\/complete$/);
		if (upperMethod === 'POST' && completionMatch) {
			const downloadId = Number(data?.downloadId);
			return {
				action: 'Complete',
				uploadId: completionMatch[1],
				...(Number.isSafeInteger(downloadId) && downloadId > 0 ? { downloadId } : {})
			};
		}

		const abortMatch = path.match(/^\/api\/utilities\/downloader-uploads\/([^/]+)$/);
		if (upperMethod === 'DELETE' && abortMatch) {
			return {
				action: 'Abort',
				uploadId: abortMatch[1],
				alreadyCompleted: data?.status === 'completed'
			};
		}

		return null;
	}

	function downloaderUploadActionLabel(target: DownloaderUploadAuditTarget): string {
		let label = `Downloader Upload - ${target.action}`;
		if (target.name) label += ` - ${target.name}`;
		if (target.uploadId) label += ` - Upload ID ${target.uploadId}`;
		if (target.downloadId) label += ` - Download ID ${target.downloadId}`;
		if (target.alreadyCompleted) label += ' - Already Completed';
		return label;
	}

	type DownloaderAuditTarget = {
		action: 'Create' | 'Create Link' | 'Update' | 'Delete' | 'Bulk Delete';
		downloadId?: number;
		downloadIds?: number[];
		failedIds?: number[];
		name?: string;
		parentUUID?: string;
		downloadType?: string;
		category?: string;
	};

	function downloaderAuditTarget(
		path: string,
		method: string,
		bodyValue: unknown,
		responseValue: unknown
	): DownloaderAuditTarget | null {
		const upperMethod = method.toUpperCase();
		const body = auditObject(bodyValue);
		const response = auditObject(responseValue);
		const responseData = auditObject(response?.data);
		const deletedItems = Array.isArray(responseData?.deleted) ? responseData.deleted : [];
		const failedItems = Array.isArray(responseData?.failed) ? responseData.failed : [];

		if (upperMethod === 'POST' && path === '/api/utilities/downloads/signed-url') {
			return {
				action: 'Create Link',
				...(auditText(body?.name) ? { name: auditText(body?.name) } : {}),
				...(auditText(body?.parentUUID) ? { parentUUID: auditText(body?.parentUUID) } : {})
			};
		}

		if (upperMethod === 'POST' && path === '/api/utilities/downloads') {
			const responseID = Number(responseData?.id);
			return {
				action: 'Create',
				...(Number.isSafeInteger(responseID) && responseID > 0 ? { downloadId: responseID } : {}),
				...(auditText(body?.filename) ? { name: auditText(body?.filename) } : {}),
				...(auditText(body?.downloadType) ? { category: auditText(body?.downloadType) } : {})
			};
		}

		if (upperMethod === 'POST' && path === '/api/utilities/downloads/bulk-delete') {
			const deletedIds = auditPositiveIDs(deletedItems.map((item) => auditObject(item)?.id));
			const failedIds = auditPositiveIDs(failedItems.map((item) => auditObject(item)?.id));
			const requestedIds = auditPositiveIDs(body?.ids);
			return {
				action: 'Bulk Delete',
				downloadIds: deletedIds.length > 0 ? deletedIds : requestedIds,
				...(failedIds.length > 0 ? { failedIds } : {})
			};
		}

		const updateMatch = path.match(/^\/api\/utilities\/downloads\/(\d+)$/);
		if (upperMethod === 'PATCH' && updateMatch) {
			const pathID = Number(updateMatch[1]);
			return {
				action: 'Update',
				downloadId: pathID,
				...(auditText(responseData?.name) || auditText(body?.name)
					? { name: auditText(responseData?.name) || auditText(body?.name) }
					: {}),
				...(auditText(responseData?.type) ? { downloadType: auditText(responseData?.type) } : {}),
				...(auditText(responseData?.uType) || auditText(body?.uType)
					? { category: auditText(responseData?.uType) || auditText(body?.uType) }
					: {})
			};
		}

		if (upperMethod === 'DELETE' && updateMatch) {
			const pathID = Number(updateMatch[1]);
			const identity =
				deletedItems.map(auditObject).find((item) => Number(item?.id) === pathID) ||
				failedItems.map(auditObject).find((item) => Number(item?.id) === pathID);
			return {
				action: 'Delete',
				downloadId: pathID,
				...(auditText(identity?.name) ? { name: auditText(identity?.name) } : {}),
				...(auditText(identity?.type) ? { downloadType: auditText(identity?.type) } : {})
			};
		}

		return null;
	}

	function downloaderActionLabel(target: DownloaderAuditTarget): string {
		let label = `Downloader - ${target.action}`;
		if (target.name) label += ` - ${target.name}`;
		if (target.parentUUID) label += ` - Parent ${target.parentUUID}`;
		if (target.downloadId) label += ` - Download ID ${target.downloadId}`;
		if (target.downloadIds?.length)
			label += ` - Download IDs ${auditIDListLabel(target.downloadIds)}`;
		if (target.failedIds?.length) label += ` - Failed IDs ${auditIDListLabel(target.failedIds)}`;
		if (target.downloadType) label += ` - ${target.downloadType}`;
		if (target.category) label += ` - ${target.category}`;
		return label;
	}

	type CloudInitTemplateAuditTarget = {
		action: 'Create' | 'Replace' | 'Delete';
		templateId?: number;
		name?: string;
	};

	function cloudInitTemplateAuditTarget(
		path: string,
		method: string,
		bodyValue: unknown,
		responseValue: unknown
	): CloudInitTemplateAuditTarget | null {
		const basePath = '/api/utilities/cloud-init/templates';
		const upperMethod = method.toUpperCase();
		const memberMatch = path.match(/^\/api\/utilities\/cloud-init\/templates\/(\d+)$/);
		if (path !== basePath && !memberMatch) return null;

		const body = auditObject(bodyValue);
		const response = auditObject(responseValue);
		const responseData = auditObject(response?.data);
		const pathId = memberMatch ? Number(memberMatch[1]) : undefined;
		const responseId = Number(responseData?.id);
		const templateId =
			Number.isSafeInteger(responseId) && responseId > 0
				? responseId
				: Number.isSafeInteger(pathId) && Number(pathId) > 0
					? pathId
					: undefined;
		const name = auditText(responseData?.name) || auditText(body?.name) || undefined;

		if (upperMethod === 'POST' && path === basePath) {
			return { action: 'Create', ...(templateId ? { templateId } : {}), ...(name ? { name } : {}) };
		}
		if (upperMethod === 'PUT' && memberMatch) {
			return {
				action: 'Replace',
				...(templateId ? { templateId } : {}),
				...(name ? { name } : {})
			};
		}
		if (upperMethod === 'DELETE' && memberMatch) {
			return { action: 'Delete', ...(templateId ? { templateId } : {}), ...(name ? { name } : {}) };
		}
		return null;
	}

	function cloudInitTemplateActionLabel(target: CloudInitTemplateAuditTarget): string {
		let label = `Cloud-Init Template - ${target.action}`;
		if (target.name) label += ` - ${target.name}`;
		if (target.templateId) label += ` - Template ID ${target.templateId}`;
		return label;
	}

	type AuthUserAuditTarget = {
		action: 'Create' | 'Create PAM' | 'Import' | 'Update' | 'Delete';
		userId?: number;
		username?: string;
	};

	function authUserAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined,
		response: Record<string, unknown> | undefined
	): AuthUserAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let action: AuthUserAuditTarget['action'];
		let pathUserId: number | undefined;

		if (path === '/api/auth/users' && upperMethod === 'POST') {
			action = 'Create';
		} else if (path === '/api/auth/users/pam' && upperMethod === 'POST') {
			action = 'Create PAM';
		} else if (path === '/api/auth/users/import' && upperMethod === 'POST') {
			action = 'Import';
		} else {
			const match = path.match(/^\/api\/auth\/users\/(\d+)$/);
			if (!match || (upperMethod !== 'PUT' && upperMethod !== 'DELETE')) return null;
			action = upperMethod === 'PUT' ? 'Update' : 'Delete';
			const parsedID = Number(match[1]);
			if (Number.isSafeInteger(parsedID) && parsedID > 0) pathUserId = parsedID;
		}

		const responseData = auditObject(response?.data);
		const responseID = Number(responseData?.id);
		const bodyID = Number(body?.id);
		const userId =
			pathUserId ??
			(Number.isSafeInteger(responseID) && responseID > 0
				? responseID
				: Number.isSafeInteger(bodyID) && bodyID > 0
					? bodyID
					: undefined);
		const responseUsername =
			typeof responseData?.username === 'string' ? responseData.username.trim() : '';
		const bodyUsername = typeof body?.username === 'string' ? body.username.trim() : '';
		const username = responseUsername || bodyUsername || undefined;

		return { action, ...(userId ? { userId } : {}), ...(username ? { username } : {}) };
	}

	function authUserActionLabel(target: AuthUserAuditTarget): string {
		let label = `Auth User - ${target.action}`;
		if (target.username) label += ` - ${target.username}`;
		if (target.userId) {
			label += target.username ? ` (User ID ${target.userId})` : ` - User ID ${target.userId}`;
		}
		return label;
	}

	type AuthGroupAuditTarget = {
		action: 'Create' | 'Replace Members' | 'Delete';
		groupId?: number;
		name?: string;
	};

	function authGroupAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined,
		response: Record<string, unknown> | undefined
	): AuthGroupAuditTarget | null {
		const upperMethod = method.toUpperCase();
		let action: AuthGroupAuditTarget['action'];
		let pathGroupId: number | undefined;

		if (path === '/api/auth/groups' && upperMethod === 'POST') {
			action = 'Create';
		} else {
			const memberMatch = path.match(/^\/api\/auth\/groups\/(\d+)\/members$/);
			const groupMatch = path.match(/^\/api\/auth\/groups\/(\d+)$/);
			if (memberMatch && upperMethod === 'PUT') {
				action = 'Replace Members';
				const parsedID = Number(memberMatch[1]);
				if (Number.isSafeInteger(parsedID) && parsedID > 0) pathGroupId = parsedID;
			} else if (groupMatch && upperMethod === 'DELETE') {
				action = 'Delete';
				const parsedID = Number(groupMatch[1]);
				if (Number.isSafeInteger(parsedID) && parsedID > 0) pathGroupId = parsedID;
			} else {
				return null;
			}
		}

		const responseData = auditObject(response?.data);
		const responseID = Number(responseData?.id);
		const groupId =
			pathGroupId ?? (Number.isSafeInteger(responseID) && responseID > 0 ? responseID : undefined);
		const name = auditText(responseData?.name) || auditText(body?.name) || undefined;

		return { action, ...(groupId ? { groupId } : {}), ...(name ? { name } : {}) };
	}

	function authGroupActionLabel(target: AuthGroupAuditTarget): string {
		let label = `Auth Group - ${target.action}`;
		if (target.name) label += ` - ${target.name}`;
		if (target.groupId) {
			label += target.name ? ` (Group ID ${target.groupId})` : ` - Group ID ${target.groupId}`;
		}
		return label;
	}

	function permissionsActionLabel(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined
	): string | null {
		const upperMethod = method.toUpperCase();
		const named = path.match(/^\/api\/auth\/(roles|acl-groups|realms)\/([^/]+)$/);
		if (named && (upperMethod === 'PUT' || upperMethod === 'DELETE')) {
			const kinds: Record<string, string> = {
				roles: 'Permission Role',
				'acl-groups': 'Permission Group',
				realms: 'Realm'
			};
			return `${kinds[named[1]]} - ${upperMethod === 'PUT' ? 'Save' : 'Delete'} - ${named[2]}`;
		}
		if (path === '/api/auth/realms/discover' && upperMethod === 'POST') {
			return 'Realm - Discover';
		}
		const realmUser = path.match(/^\/api\/auth\/realms\/([^/]+)\/users$/);
		if (realmUser && upperMethod === 'POST') {
			return `Realm - Add User - ${realmUser[1]}`;
		}
		if (path !== '/api/auth/grants' || (upperMethod !== 'POST' && upperMethod !== 'DELETE')) {
			return null;
		}

		let label = `Permission Grant - ${upperMethod === 'POST' ? 'Set' : 'Delete'}`;
		const role = auditText(body?.role);
		const grantPath = auditText(body?.path);
		const subject = auditText(body?.subject);
		if (role && grantPath && subject) {
			const who = body?.subjectType === 'group' ? `group ${subject}` : subject;
			label += ` - ${role} on ${grantPath} for ${who}`;
		}
		return label;
	}

	type PasskeyAuditTarget = {
		action: 'Register - Begin' | 'Register - Finish' | 'Delete';
		userId?: number;
		credentialId?: string;
		label?: string;
	};

	function passkeyAuditTarget(
		path: string,
		method: string,
		body: Record<string, unknown> | undefined,
		response: Record<string, unknown> | undefined
	): PasskeyAuditTarget | null {
		if (method.toUpperCase() !== 'POST' && method.toUpperCase() !== 'DELETE') return null;

		const responseData = auditObject(response?.data);
		let action: PasskeyAuditTarget['action'];
		let pathUserId: number | undefined;
		let pathCredentialId = '';

		if (method.toUpperCase() === 'POST' && path === '/api/auth/passkeys/register/begin') {
			action = 'Register - Begin';
		} else if (method.toUpperCase() === 'POST' && path === '/api/auth/passkeys/register/finish') {
			action = 'Register - Finish';
		} else {
			const match = path.match(/^\/api\/auth\/users\/(\d+)\/passkeys\/([^/]+)$/);
			if (!match || method.toUpperCase() !== 'DELETE') return null;
			action = 'Delete';
			const parsedUserId = Number(match[1]);
			if (Number.isSafeInteger(parsedUserId) && parsedUserId > 0) pathUserId = parsedUserId;
			try {
				pathCredentialId = decodeURIComponent(match[2] || '').trim();
			} catch {
				pathCredentialId = (match[2] || '').trim();
			}
		}

		const responseUserId = Number(responseData?.userId);
		const bodyUserId = Number(body?.userId);
		const userId =
			pathUserId ??
			(Number.isSafeInteger(responseUserId) && responseUserId > 0
				? responseUserId
				: Number.isSafeInteger(bodyUserId) && bodyUserId > 0
					? bodyUserId
					: undefined);
		const credentialId = auditText(responseData?.credentialId) || pathCredentialId || undefined;
		const label = auditText(responseData?.label) || undefined;

		return {
			action,
			...(userId ? { userId } : {}),
			...(credentialId ? { credentialId } : {}),
			...(label ? { label } : {})
		};
	}

	function passkeyActionLabel(target: PasskeyAuditTarget): string {
		let label = `Passkey - ${target.action}`;
		if (target.label) label += ` - ${target.label}`;
		if (target.userId) label += ` - User ID ${target.userId}`;
		if (target.credentialId) label += ` - Credential ID ${target.credentialId}`;
		return label;
	}

	function hostInterfaceL3AuditTarget(
		path: string
	): { normalizedPath: string; identity: string } | null {
		const iface = path.match(/^\/api\/network\/interface\/([^/]+)\/l3(\/reapply)?$/);
		const pending = path.match(/^\/api\/network\/host-ip\/pending\/([^/]+)\/(confirm|revert)$/);
		const match = iface ?? pending;
		if (!match) return null;

		let identity = match[1];
		try {
			identity = decodeURIComponent(identity);
		} catch {
			// Keep malformed historical paths readable instead of breaking the audit panel.
		}
		return {
			normalizedPath: iface
				? `/api/network/interface/:interface/l3${match[2] ?? ''}`
				: `/api/network/host-ip/pending/:id/${match[2]}`,
			identity: iface ? identity : `Operation ID ${identity}`
		};
	}

	function backupActionIdentity(path: string, body: unknown): string | null {
		const match = path.match(
			/^\/api\/cluster\/backups\/(targets|jobs)(?:\/(\d+)(?:\/(?:validate|run|restore))?)?$/
		);
		if (!match) return null;
		const [, kind, id] = match;
		const name =
			auditText((body as { name?: unknown } | undefined)?.name) ||
			backupNames.current.get(`${kind}:${id}`);
		if (name) return name;
		if (!id) return null;
		return kind === 'targets' ? `Target ID ${id}` : `Job ID ${id}`;
	}

	function replicationActionIdentity(path: string): string | null {
		const match = path.match(/^\/api\/cluster\/replication\/policies\/(\d+)\/(?:run|failover)$/);
		return match ? `Policy ID ${match[1]}` : null;
	}

	function directoryEntryActionIdentity(path: string): string | null {
		const match = path.match(/^\/api\/directory-services\/kerberos\/(realms|keytabs)\/(\d+)$/);
		if (!match) return null;
		return match[1] === 'realms' ? `Realm ID ${match[2]}` : `Keytab ID ${match[2]}`;
	}

	function normalizeActionPath(path: string): string {
		const segments = path.split('/');
		if (segments[1] === 'api' && segments[2] === 'disk' && segments.length === 5) {
			if (segments[3] === 'partitions') {
				segments[4] = ':partition';
			} else if (segments[4] === 'partition-table' || segments[4] === 'partitions') {
				segments[3] = ':device';
			}
		}
		return segments.map((segment) => (/^\d+$/.test(segment) ? ':id' : segment)).join('/');
	}

	function itemIDFromActionPath(path: string, normalizedPath: string): number | string | undefined {
		if (!normalizedPath.endsWith('/:id')) return undefined;

		const segment = path.split('/').filter(Boolean).at(-1);
		if (!segment || !/^\d+$/.test(segment)) return undefined;

		const numericID = Number(segment);
		return Number.isSafeInteger(numericID) ? numericID : segment;
	}

	let records = $derived.by(() => {
		if (!auditRecords.current) return [];

		return auditRecords.current.map((record) => {
			const recordCopy = $state.snapshot(record);
			const path = recordCopy.action?.path || '';
			const method = recordCopy.action?.method || '';

			let resolvedAction = method;

			const hostInterfaceL3Target = hostInterfaceL3AuditTarget(path);
			const normalizedPath = hostInterfaceL3Target?.normalizedPath ?? normalizeActionPath(path);

			const methodPathAction = methodPathToActionMap[method.toUpperCase()]?.[normalizedPath];
			const matchedEntry = methodPathAction
				? undefined
				: sortedPathToActionEntries.find(([prefix]) => normalizedPath.startsWith(prefix));

			if (methodPathAction) {
				resolvedAction = methodPathAction;
			} else if (matchedEntry) {
				const label = matchedEntry[1];
				if (!label.includes('-')) {
					switch (method.toUpperCase()) {
						case 'GET':
							if (path.includes('vnc')) {
								const port = path.split('/').pop();
								const vm = simpleVmList.current?.find((vm) => vm.vncPort === Number(port));

								resolvedAction = `${label} - ${vm ? vm.name : 'Unknown VM'} (${port})`;
							} else {
								resolvedAction = `${label} - View`;
							}
							break;
						case 'POST':
							resolvedAction = `${label} - Create`;
							break;
						case 'PUT':
						case 'PATCH':
							resolvedAction = `${label} - Update`;
							break;
						case 'DELETE':
							resolvedAction = `${label} - Delete`;
							break;
						default:
							resolvedAction = label;
					}
				} else {
					resolvedAction = label;
				}
			}

			if (hostInterfaceL3Target && methodPathAction) {
				resolvedAction += ` - ${hostInterfaceL3Target.identity}`;
			}

			const backupIdentity = backupActionIdentity(path, recordCopy.action.body);
			if (backupIdentity && resolvedAction.startsWith('DC Backup ')) {
				resolvedAction += ` - ${backupIdentity}`;
			}

			const replicationIdentity = replicationActionIdentity(path);
			if (replicationIdentity && resolvedAction.startsWith('DC Replication Policy')) {
				resolvedAction += ` - ${replicationIdentity}`;
			}

			const directoryEntryIdentity = directoryEntryActionIdentity(path);
			if (directoryEntryIdentity) {
				resolvedAction += ` - ${directoryEntryIdentity}`;
			}

			const downloaderUploadTarget = downloaderUploadAuditTarget(
				path,
				method,
				recordCopy.action.response
			);
			if (downloaderUploadTarget) {
				resolvedAction = downloaderUploadActionLabel(downloaderUploadTarget);
			}
			const downloaderTarget = downloaderAuditTarget(
				path,
				method,
				recordCopy.action.body,
				recordCopy.action.response
			);
			if (downloaderTarget) {
				resolvedAction = downloaderActionLabel(downloaderTarget);
			}
			const cloudInitTarget = cloudInitTemplateAuditTarget(
				path,
				method,
				recordCopy.action.body,
				recordCopy.action.response
			);
			if (cloudInitTarget) {
				resolvedAction = cloudInitTemplateActionLabel(cloudInitTarget);
			}
			const containerAction = containerActionLabel(path, method, recordCopy.action.response);
			if (containerAction) {
				resolvedAction = containerAction;
			}

			if (
				method.toUpperCase() === 'POST' &&
				normalizedPath === '/api/system/file-explorer/copy-or-move-batch'
			) {
				const move = recordCopy.action.body?.move === true || recordCopy.action.body?.cut === true;
				resolvedAction = `File Explorer - Batch ${move ? 'Move' : 'Copy'}`;
			}

			if (method.toUpperCase() === 'DELETE' && recordCopy.action.body !== '[REDACTED]') {
				const itemID = itemIDFromActionPath(path, normalizedPath);
				if (itemID !== undefined) {
					recordCopy.action.body = { id: itemID };
				}
			}

			const authUserTarget = authUserAuditTarget(
				path,
				method,
				auditObject(recordCopy.action.body),
				auditObject(recordCopy.action.response)
			);
			if (authUserTarget) {
				resolvedAction = authUserActionLabel(authUserTarget);
				recordCopy.action.body = {
					...(auditObject(recordCopy.action.body) ?? {}),
					...(authUserTarget.userId ? { id: authUserTarget.userId } : {}),
					...(authUserTarget.username ? { username: authUserTarget.username } : {})
				};
			}

			const authGroupTarget = authGroupAuditTarget(
				path,
				method,
				auditObject(recordCopy.action.body),
				auditObject(recordCopy.action.response)
			);
			if (authGroupTarget) {
				resolvedAction = authGroupActionLabel(authGroupTarget);
				recordCopy.action.body = {
					...(auditObject(recordCopy.action.body) ?? {}),
					...(authGroupTarget.groupId ? { id: authGroupTarget.groupId } : {}),
					...(authGroupTarget.name ? { name: authGroupTarget.name } : {})
				};
			}

			const permissionsAction = permissionsActionLabel(
				path,
				method,
				auditObject(recordCopy.action.body)
			);
			if (permissionsAction) {
				resolvedAction = permissionsAction;
			}

			const passkeyTarget = passkeyAuditTarget(
				path,
				method,
				auditObject(recordCopy.action.body),
				auditObject(recordCopy.action.response)
			);
			if (passkeyTarget) {
				resolvedAction = passkeyActionLabel(passkeyTarget);
				const existingBody = auditObject(recordCopy.action.body);
				if (existingBody) {
					recordCopy.action.body = {
						...existingBody,
						...(passkeyTarget.userId ? { userId: passkeyTarget.userId } : {}),
						...(passkeyTarget.credentialId ? { credentialId: passkeyTarget.credentialId } : {}),
						...(passkeyTarget.label ? { label: passkeyTarget.label } : {})
					};
				}
			}

			if (method.toUpperCase() === 'PATCH') {
				const serviceStateMatch = path.match(/^\/api\/system\/basic-settings\/services\/([^/]+)$/);
				if (serviceStateMatch) {
					const service = serviceStateMatch[1] ?? 'Service';
					const label = basicSettingsServiceLabels.get(service) ?? service;
					if (recordCopy.action.body?.enabled === true) {
						resolvedAction = `${label} - Enable`;
					} else if (recordCopy.action.body?.enabled === false) {
						resolvedAction = `${label} - Disable`;
					} else {
						resolvedAction = `${label} - Update State`;
					}
				}
			}

			if (method.toUpperCase() === 'PATCH' && normalizedPath === '/api/network/wireguard/server') {
				if (recordCopy.action.body?.enabled === true) {
					resolvedAction = 'WireGuard Server - Enable';
				} else if (recordCopy.action.body?.enabled === false) {
					resolvedAction = 'WireGuard Server - Disable';
				}
			}

			if (
				method.toUpperCase() === 'PATCH' &&
				normalizedPath === '/api/network/wireguard/server/peer/:id'
			) {
				if (recordCopy.action.body?.enabled === true) {
					resolvedAction = 'WireGuard Peer - Enable';
				} else if (recordCopy.action.body?.enabled === false) {
					resolvedAction = 'WireGuard Peer - Disable';
				}
			}

			if (
				method.toUpperCase() === 'PATCH' &&
				normalizedPath === '/api/network/wireguard/clients/:id'
			) {
				if (recordCopy.action.body?.enabled === true) {
					resolvedAction = 'WireGuard Client - Enable';
				} else if (recordCopy.action.body?.enabled === false) {
					resolvedAction = 'WireGuard Client - Disable';
				}
			}

			if (resolvedAction === 'Login - Create') {
				resolvedAction = 'Login';
			}

			const vmSnapshotTarget = vmSnapshotAuditTarget(path, method);
			const vmStorageTarget = vmStorageAuditTarget(path, method, recordCopy.action.body);
			const vmNetworkTarget = vmNetworkAuditTarget(path, method, recordCopy.action.body);
			const vmOptionTarget = vmOptionAuditTarget(path, method);
			const vmHardwareTarget = vmHardwareAuditTarget(path, method);
			const vmConsoleRID = vmConsoleAuditRID(path, recordCopy.action?.query || '');
			const jailConsoleCTID = jailConsoleAuditCTID(path);
			const vmActionMatch = path.match(/^\/api\/vm\/(\d+)\/actions\/(start|stop|shutdown|reboot)$/);
			const vmMigrationMatch = path.match(/^\/api\/vm\/(\d+)\/migrations$/);
			const migrationCancellationMatch = path.match(/^\/api\/tasks\/migration\/(\d+)\/cancel$/);
			const vmTemplateCaptureMatch = path.match(/^\/api\/vm\/(\d+)\/templates$/);
			const vmTemplateInstantiationMatch = path.match(/^\/api\/vm\/templates\/(\d+)\/vms$/);
			const vmCoreMatch = path.match(/^\/api\/vm\/(\d+)(?:\/(description|name|registration))?$/);
			const jailSnapshotTarget = jailSnapshotAuditTarget(path, method);
			const jailNetworkTarget = jailNetworkAuditTarget(path, method);
			const jailOptionTarget = jailOptionAuditTarget(path, method, recordCopy.action.body);
			const jailHardwareTarget = jailHardwareAuditTarget(path, method, recordCopy.action.body);
			const jailActionMatch = path.match(/^\/api\/jail\/(\d+)\/actions\/(start|stop|restart)$/);
			const jailMigrationMatch = path.match(/^\/api\/jail\/(\d+)\/migrations$/);
			const jailTemplateCaptureMatch = path.match(/^\/api\/jail\/(\d+)\/templates$/);
			const jailTemplateInstantiationMatch = path.match(/^\/api\/jail\/templates\/(\d+)\/jails$/);
			const jailTemplateMemberMatch = path.match(/^\/api\/jail\/templates\/(\d+)$/);
			const jailBootstrapMemberMatch = path.match(/^\/api\/jail\/bootstraps\/([^/]+)$/);
			const jailCoreMatch = path.match(/^\/api\/jail\/(\d+)(?:\/(description|name))?$/);
			if (method.toUpperCase() === 'POST' && migrationCancellationMatch) {
				resolvedAction = `Migration - Cancel - Task ID ${migrationCancellationMatch[1]}`;
			}
			if (vmOptionTarget) {
				resolvedAction = `VM Options - ${vmOptionTarget.option} - ${vmIdentityLabel(vmOptionTarget.rid)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					...(recordCopy.action.body?.rid === undefined ? { rid: vmOptionTarget.rid } : {})
				};
			} else if (vmHardwareTarget) {
				resolvedAction = `VM Hardware - ${vmHardwareTarget.component} - ${vmIdentityLabel(vmHardwareTarget.rid)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					...(recordCopy.action.body?.rid === undefined ? { rid: vmHardwareTarget.rid } : {})
				};
			} else if (vmNetworkTarget) {
				const identity =
					vmNetworkTarget.rid !== undefined
						? vmIdentityLabel(vmNetworkTarget.rid)
						: vmNetworkTarget.networkId !== undefined
							? `Network ID ${vmNetworkTarget.networkId}`
							: 'Unknown VM';
				resolvedAction = `VM Network - ${vmNetworkTarget.action} - ${identity}`;
				if (vmNetworkTarget.networkId !== undefined && vmNetworkTarget.rid !== undefined) {
					resolvedAction += ` - Network ID ${vmNetworkTarget.networkId}`;
				}
				if (vmNetworkTarget.action === 'Attach') {
					const switchName = recordCopy.action.body?.switchName;
					if (typeof switchName === 'string' && switchName.trim()) {
						resolvedAction += ` - ${switchName.trim()}`;
					}
				}
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					...(vmNetworkTarget.rid !== undefined && recordCopy.action.body?.rid === undefined
						? { rid: vmNetworkTarget.rid }
						: {}),
					...(vmNetworkTarget.networkId !== undefined
						? { networkId: vmNetworkTarget.networkId }
						: {})
				};
			} else if (vmStorageTarget) {
				const identity =
					vmStorageTarget.rid !== undefined
						? vmIdentityLabel(vmStorageTarget.rid)
						: vmStorageTarget.storageId !== undefined
							? `Storage ID ${vmStorageTarget.storageId}`
							: 'Unknown VM';
				resolvedAction = `VM Storage - ${vmStorageTarget.action} - ${identity}`;
				if (vmStorageTarget.storageId !== undefined && vmStorageTarget.rid !== undefined) {
					resolvedAction += ` - Storage ID ${vmStorageTarget.storageId}`;
				}
				if (vmStorageTarget.action === 'Attach') {
					const storageName = recordCopy.action.body?.name;
					if (typeof storageName === 'string' && storageName.trim()) {
						resolvedAction += ` - ${storageName.trim()}`;
					}
				}
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					...(vmStorageTarget.rid !== undefined && recordCopy.action.body?.rid === undefined
						? { rid: vmStorageTarget.rid }
						: {}),
					...(vmStorageTarget.storageId !== undefined
						? { storageId: vmStorageTarget.storageId }
						: {})
				};
			} else if (vmSnapshotTarget) {
				const identity = vmIdentityLabel(vmSnapshotTarget.rid);
				const snapshotIdentity =
					vmSnapshotTarget.snapshotId !== undefined
						? ' - Snapshot ID ' + vmSnapshotTarget.snapshotId
						: '';
				resolvedAction =
					'VM Snapshot - ' + vmSnapshotTarget.action + ' - ' + identity + snapshotIdentity;

				if (vmSnapshotTarget.action === 'Create') {
					const snapshotName = recordCopy.action.body?.name;
					if (typeof snapshotName === 'string' && snapshotName.trim()) {
						resolvedAction += ' - ' + snapshotName.trim();
					}
				}
				if (vmSnapshotTarget.snapshotId !== undefined) {
					recordCopy.action.body = {
						...(recordCopy.action.body || {}),
						snapshotId: vmSnapshotTarget.snapshotId
					};
				}
			} else if (method.toUpperCase() === 'GET' && vmConsoleRID !== null) {
				resolvedAction = `VM Console - Session - ${vmIdentityLabel(vmConsoleRID)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					rid: vmConsoleRID
				};
			} else if (method.toUpperCase() === 'GET' && jailConsoleCTID !== null) {
				resolvedAction = `Jail Console - Session - ${jailIdentityLabel(jailConsoleCTID)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: jailConsoleCTID
				};
			} else if (method.toUpperCase() === 'POST' && path === '/api/vm') {
				const bodyRID = Number(recordCopy.action.body?.rid);
				const bodyName = recordCopy.action.body?.name;
				if (Number.isSafeInteger(bodyRID) && bodyRID > 0) {
					resolvedAction = `VM - Create - ${vmIdentityLabel(bodyRID, bodyName)}`;
				} else if (typeof bodyName === 'string' && bodyName.trim()) {
					resolvedAction = `VM - Create - ${bodyName.trim()}`;
				}
			} else if (method.toUpperCase() === 'POST' && vmActionMatch) {
				const actionRID = Number(vmActionMatch[1]);
				const action = toTitleCase(vmActionMatch[2] || 'Action');
				resolvedAction = `VM - ${action} - ${vmIdentityLabel(actionRID)}`;
			} else if (method.toUpperCase() === 'POST' && vmMigrationMatch) {
				const migrationRID = Number(vmMigrationMatch[1]);
				resolvedAction = `VM - Migrate - ${vmIdentityLabel(migrationRID)}`;
			} else if (method.toUpperCase() === 'POST' && vmTemplateCaptureMatch) {
				const sourceRID = Number(vmTemplateCaptureMatch[1]);
				resolvedAction = `VM Template - Capture - ${vmIdentityLabel(sourceRID)}`;
			} else if (method.toUpperCase() === 'POST' && vmTemplateInstantiationMatch) {
				const templateId = Number(vmTemplateInstantiationMatch[1]);
				resolvedAction = `VM Template - Instantiate - ${vmTemplateIdentityLabel(templateId)}`;
			} else if (vmCoreMatch) {
				const coreRID = Number(vmCoreMatch[1]);
				const coreResource = vmCoreMatch[2] || '';
				const identity = vmIdentityLabel(coreRID);
				if (method.toUpperCase() === 'DELETE') {
					const params = new URLSearchParams(recordCopy.action?.query || '');
					const forceDelete = params.get('force')?.toLowerCase() === 'true';
					const legacyPurge = params.get('purgeOnly')?.toLowerCase() === 'true';
					resolvedAction =
						coreResource === 'registration' || legacyPurge
							? `VM - Purge Registration - ${identity}`
							: forceDelete
								? `VM - Force Delete - ${identity}`
								: `VM - Delete - ${identity}`;
				} else if (method.toUpperCase() === 'PATCH' && coreResource === 'description') {
					resolvedAction = `VM - Update Description - ${identity}`;
				} else if (method.toUpperCase() === 'PATCH' && coreResource === 'name') {
					resolvedAction = `VM - Update Name - ${identity}`;
				}
			} else if (
				method.toUpperCase() === 'PUT' &&
				(path === '/api/vm/description' || path === '/api/vm/name')
			) {
				const bodyRID = Number(recordCopy.action.body?.rid);
				if (Number.isSafeInteger(bodyRID) && bodyRID > 0) {
					resolvedAction += ` - ${vmIdentityLabel(bodyRID)}`;
				}
			} else if (jailOptionTarget) {
				const stateLabel =
					typeof jailOptionTarget.enabled === 'boolean'
						? ` - ${jailOptionTarget.enabled ? 'Enable' : 'Disable'}`
						: '';
				resolvedAction = `Jail Options - ${jailOptionTarget.option}${stateLabel} - ${jailIdentityLabel(jailOptionTarget.ctId)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: jailOptionTarget.ctId
				};
			} else if (jailHardwareTarget) {
				const stateLabel =
					jailHardwareTarget.component === 'Resource Limits' &&
					typeof jailHardwareTarget.enabled === 'boolean'
						? ` - ${jailHardwareTarget.enabled ? 'Enable' : 'Disable'}`
						: '';
				resolvedAction = `Jail Hardware - ${jailHardwareTarget.component}${stateLabel} - ${jailIdentityLabel(jailHardwareTarget.ctId)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: jailHardwareTarget.ctId,
					...(typeof jailHardwareTarget.enabled === 'boolean'
						? { enabled: jailHardwareTarget.enabled }
						: {})
				};
			} else if (jailNetworkTarget) {
				const identity = jailIdentityLabel(jailNetworkTarget.ctId);
				resolvedAction = `Jail Network - ${jailNetworkTarget.action} - ${identity}`;
				if (jailNetworkTarget.networkId !== undefined) {
					resolvedAction += ` - Network ID ${jailNetworkTarget.networkId}`;
				}
				if (jailNetworkTarget.action === 'Create' || jailNetworkTarget.action === 'Update') {
					const networkName = recordCopy.action.body?.name;
					if (typeof networkName === 'string' && networkName.trim()) {
						resolvedAction += ` - ${networkName.trim()}`;
					}
				} else if (jailNetworkTarget.action === 'Update Inheritance') {
					const ipv4 = recordCopy.action.body?.ipv4 === true;
					const ipv6 = recordCopy.action.body?.ipv6 === true;
					const mode = ipv4 && ipv6 ? 'IPv4 + IPv6' : ipv4 ? 'IPv4' : ipv6 ? 'IPv6' : 'Disabled';
					resolvedAction += ` - ${mode}`;
				}
				const networkBody = { ...(recordCopy.action.body || {}) };
				delete networkBody.id;
				recordCopy.action.body = {
					...networkBody,
					ctId: jailNetworkTarget.ctId,
					...(jailNetworkTarget.networkId !== undefined
						? { networkId: jailNetworkTarget.networkId }
						: {})
				};
			} else if (jailSnapshotTarget) {
				const identity = jailIdentityLabel(jailSnapshotTarget.ctId);
				const snapshotIdentity =
					jailSnapshotTarget.snapshotId !== undefined
						? ` - Snapshot ID ${jailSnapshotTarget.snapshotId}`
						: '';
				resolvedAction = `Jail Snapshot - ${jailSnapshotTarget.action} - ${identity}${snapshotIdentity}`;

				if (jailSnapshotTarget.action === 'Create') {
					const snapshotName = recordCopy.action.body?.name;
					if (typeof snapshotName === 'string' && snapshotName.trim()) {
						resolvedAction += ` - ${snapshotName.trim()}`;
					}
				}

				const snapshotBody = { ...(recordCopy.action.body || {}) };
				delete snapshotBody.id;
				recordCopy.action.body = {
					...snapshotBody,
					ctId: jailSnapshotTarget.ctId,
					...(jailSnapshotTarget.snapshotId !== undefined
						? { snapshotId: jailSnapshotTarget.snapshotId }
						: {})
				};
			} else if (method.toUpperCase() === 'POST' && path === '/api/jail/bootstraps') {
				const pool = recordCopy.action.body?.pool;
				const bootstrapName = bootstrapNameFromBody(recordCopy.action.body);
				const identity = bootstrapIdentityLabel(pool, bootstrapName);
				resolvedAction = `Jail Bootstrap - Create${identity ? ` - ${identity}` : ''}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					...(bootstrapName ? { bootstrapName } : {})
				};
			} else if (method.toUpperCase() === 'DELETE' && jailBootstrapMemberMatch) {
				const params = new URLSearchParams(recordCopy.action?.query || '');
				const pool = params.get('pool') || '';
				let bootstrapName = jailBootstrapMemberMatch[1] || '';
				try {
					bootstrapName = decodeURIComponent(bootstrapName);
				} catch {
					// Keep the recorded path segment if it was not valid URI encoding.
				}
				const identity = bootstrapIdentityLabel(pool, bootstrapName);
				resolvedAction = `Jail Bootstrap - Delete${identity ? ` - ${identity}` : ''}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					pool,
					bootstrapName
				};
			} else if (method.toUpperCase() === 'POST' && path === '/api/jail') {
				const bodyCTID = Number(recordCopy.action.body?.ctId);
				const bodyName = recordCopy.action.body?.name;
				if (Number.isSafeInteger(bodyCTID) && bodyCTID > 0) {
					resolvedAction = `Jail - Create - ${jailIdentityLabel(bodyCTID, bodyName)}`;
				} else if (typeof bodyName === 'string' && bodyName.trim()) {
					resolvedAction = `Jail - Create - ${bodyName.trim()}`;
				}
			} else if (method.toUpperCase() === 'POST' && jailActionMatch) {
				const actionCTID = Number(jailActionMatch[1]);
				const action = toTitleCase(jailActionMatch[2] || 'Action');
				resolvedAction = `Jail - ${action} - ${jailIdentityLabel(actionCTID)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: actionCTID
				};
			} else if (method.toUpperCase() === 'POST' && jailMigrationMatch) {
				const migrationCTID = Number(jailMigrationMatch[1]);
				resolvedAction = `Jail - Migrate - ${jailIdentityLabel(migrationCTID)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: migrationCTID
				};
			} else if (method.toUpperCase() === 'POST' && jailTemplateCaptureMatch) {
				const sourceCTID = Number(jailTemplateCaptureMatch[1]);
				resolvedAction = `Jail Template - Capture - ${jailIdentityLabel(sourceCTID)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					ctId: sourceCTID
				};
			} else if (method.toUpperCase() === 'POST' && jailTemplateInstantiationMatch) {
				const templateId = Number(jailTemplateInstantiationMatch[1]);
				resolvedAction = `Jail Template - Instantiate - ${jailTemplateIdentityLabel(templateId)}`;
				recordCopy.action.body = {
					...(recordCopy.action.body || {}),
					templateId
				};
			} else if (jailTemplateMemberMatch) {
				const templateId = Number(jailTemplateMemberMatch[1]);
				resolvedAction += ` - ${jailTemplateIdentityLabel(templateId)}`;
				recordCopy.action.body = { templateId };
			} else if (jailCoreMatch) {
				const coreCTID = Number(jailCoreMatch[1]);
				const coreResource = jailCoreMatch[2] || '';
				const identity = jailIdentityLabel(
					coreCTID,
					coreResource === 'name' ? recordCopy.action.body?.name : undefined
				);
				if (method.toUpperCase() === 'DELETE') {
					resolvedAction = `Jail - Delete - ${identity}`;
					recordCopy.action.body = { ctId: coreCTID };
				} else if (method.toUpperCase() === 'PATCH' && coreResource === 'description') {
					resolvedAction = `Jail - Update Description - ${identity}`;
					recordCopy.action.body = {
						...(recordCopy.action.body || {}),
						ctId: coreCTID
					};
				} else if (method.toUpperCase() === 'PATCH' && coreResource === 'name') {
					resolvedAction = `Jail - Update Name - ${identity}`;
					recordCopy.action.body = {
						...(recordCopy.action.body || {}),
						ctId: coreCTID
					};
				} else if (method.toUpperCase() === 'GET' && coreResource === '') {
					resolvedAction += ` - ${identity}`;
				}
			} else if (path.startsWith('/api/vm/') && !path.startsWith('/api/vm/templates/')) {
				const last = path.split('/').pop() || '';
				const rid = Number(last);
				if (Number.isFinite(rid) && rid > 0) {
					resolvedAction += ` - ${vmIdentityLabel(rid)}`;
				}
			} else if (path.startsWith('/api/vm/templates/convert/')) {
				const last = path.split('/').pop() || '';
				const rid = Number(last);
				if (Number.isFinite(rid) && rid > 0) {
					resolvedAction += ` - ${vmIdentityLabel(rid)}`;
				}
			} else if (path.startsWith('/api/vm/templates/create/')) {
				const last = path.split('/').pop() || '';
				const templateId = Number(last);
				if (Number.isFinite(templateId) && templateId > 0) {
					resolvedAction += ` - ${vmTemplateIdentityLabel(templateId)}`;
				}
			} else if (path.startsWith('/api/vm/templates/')) {
				const last = path.split('/').pop() || '';
				const templateId = Number(last);
				if (Number.isFinite(templateId) && templateId > 0) {
					resolvedAction += ` - ${vmTemplateIdentityLabel(templateId)}`;
				}
			}

			return {
				...recordCopy,
				resolvedAction
			};
		});
	});

	function toTitleCase(value: string): string {
		return value
			.trim()
			.split(/\s+/)
			.filter(Boolean)
			.map((word) => word.charAt(0).toUpperCase() + word.slice(1))
			.join(' ');
	}

	let auditDetailModal = $state<{
		open: boolean;
		record: ResolvedAuditRecord | null;
		section: AuditDetailSection;
	}>({
		open: false,
		record: null,
		section: 'response'
	});

	function openAuditDetails(record: ResolvedAuditRecord, section: AuditDetailSection) {
		auditDetailModal.record = $state.snapshot(record);
		auditDetailModal.section = section;
		auditDetailModal.open = true;
	}

	export function formatStatus(status: string): string {
		switch (status) {
			case 'started':
				return 'Started';
			case 'success':
				return 'OK';
			case 'client_error':
				return 'Bad Request';
			case 'server_error':
				return 'Error';
			case 'pending':
				return 'In Progress';
			case 'failed':
				return 'Failed';
			default:
				return status;
		}
	}
</script>

<Tabs.Root value="cluster" class="flex h-full w-full flex-col">
	<Tabs.Content value="cluster" class="flex h-full flex-col border-x border-b">
		<div class="relative flex h-full flex-col" transition:fade|global={{ duration: 400 }}>
			<div class="panel-table-scroll flex-1 min-h-0 overflow-auto" style="overflow-anchor: none">
				<Table.Root class="w-full table-auto border-collapse">
					<Table.Header class="bg-background sticky top-0 z-10">
						<Table.Row class="dark:hover:bg-background ">
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white"
								>Start Time</Table.Head
							>
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white"
								>End Time</Table.Head
							>
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white">
								{#if clustered && hostnameOptions.length > 0}
									<div class="w-44 max-w-full">
										<SimpleSelect
											placeholder="Node"
											options={hostnameOptions}
											value={effectiveHostname}
											onChange={(value: string) => {
												selectedHostname = value;
											}}
											classes={{
												parent: 'min-w-0 space-y-0',
												trigger:
													'inline-flex h-6 w-full items-center overflow-hidden rounded-sm border-0 bg-transparent px-1.5 text-left text-xs font-medium text-muted-foreground shadow-none ring-0 hover:bg-muted/40 focus:bg-muted/50'
											}}
										/>
									</div>
								{:else}
									Node
								{/if}
							</Table.Head>
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white"
								>User</Table.Head
							>
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white"
								>Action</Table.Head
							>
							<Table.Head class="h-10 px-4 py-2 font-semibold text-black dark:text-white"
								>Status</Table.Head
							>
						</Table.Row>
					</Table.Header>

					<Table.Body class="pb-32">
						{#each records as record, i (i)}
							<Table.Row>
								<Table.Cell class="px-4 py-2">{convertDbTime(record.started)}</Table.Cell>
								<Table.Cell class="px-4 py-2">{convertDbTime(record.ended)}</Table.Cell>
								<Table.Cell class="px-4 py-2">{record.node}</Table.Cell>
								<Table.Cell class="px-4 py-2"
									>{`${record.user}@${record.authType || 'cluster'}`}</Table.Cell
								>
								<Table.Cell class="w-full max-w-0 p-0">
									<button
										type="button"
										class="hover:bg-muted/40 focus-visible:ring-ring flex min-h-10 w-full items-center px-4 py-2 text-left transition-colors focus-visible:ring-2 focus-visible:ring-inset focus-visible:outline-none"
										title={record.resolvedAction}
										aria-label={`View request details for ${record.resolvedAction}`}
										onclick={() => openAuditDetails(record, 'request')}
									>
										<span class="truncate">{record.resolvedAction}</span>
									</button>
								</Table.Cell>
								<Table.Cell class="p-0">
									<button
										type="button"
										class="hover:bg-muted/40 focus-visible:ring-ring flex min-h-10 w-full items-center px-4 py-2 text-left transition-colors focus-visible:ring-2 focus-visible:ring-inset focus-visible:outline-none"
										aria-label={`View response details for ${record.resolvedAction}`}
										onclick={() => openAuditDetails(record, 'response')}
									>
										<div class="flex items-center gap-1">
											{#if record.status === 'pending'}
												<span
													class="icon-[mdi--loading] h-3.5 w-3.5 animate-spin text-muted-foreground"
												></span>
											{:else if record.status === 'failed'}
												<span class="icon-[mdi--alert-circle] h-3.5 w-3.5 text-destructive"></span>
											{/if}
											<span class={record.status === 'failed' ? 'text-destructive' : ''}>
												{formatStatus(record.status)}
											</span>
										</div>
									</button>
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			</div>
		</div>
	</Tabs.Content>
</Tabs.Root>

<AuditDetailModal
	bind:open={auditDetailModal.open}
	record={auditDetailModal.record}
	initialSection={auditDetailModal.section}
/>

<style>
	.panel-table-scroll :global([data-slot='table-container']) {
		overflow: visible;
	}
</style>
