/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type {
	CreateData,
	JailLifecycleAction,
	JailLifecycleBadgeStyle
} from '$lib/types/jail/jail';
import type { APIResponse } from '$lib/types/common';
import { kvStorage } from '$lib/types/db';
import type { Dataset } from '$lib/types/zfs/dataset';
import { toast } from 'svelte-sonner';
import { removeCache } from '$lib/utils/http';
import { parseVLANPolicyDraft } from '$lib/utils/network/vlan';
import { isValidIPv4, isValidIPv6, isValidMACAddress, isValidVMName } from '../string';

const DNS_PRESETS = {
	cloudflare: `nameserver 1.1.1.1
nameserver 1.0.0.1
nameserver 2606:4700:4700::1111
nameserver 2606:4700:4700::1001
`,
	google: `nameserver 8.8.8.8
nameserver 8.8.4.4
nameserver 2001:4860:4860::8888
nameserver 2001:4860:4860::8844
`,
	quad9: `nameserver 9.9.9.9
nameserver 149.112.112.112
nameserver 2620:fe::fe
nameserver 2620:fe::9
`
} as const;

export function validateMetadata(meta: string): boolean {
	if (meta.length === 0) {
		return true;
	}

	if (meta.length > 2048) {
		return false;
	}

	const lines = meta.split('\n');
	for (const line of lines) {
		const trimmed = line.trim();
		if (trimmed.length === 0) continue;

		const eqCount = (trimmed.match(/=/g) || []).length;
		if (eqCount !== 1) return false;

		const equalIndex = trimmed.indexOf('=');
		if (equalIndex <= 0 || equalIndex === trimmed.length - 1) {
			return false;
		}
	}

	return true;
}

export async function isValidCreateData(modal: CreateData): Promise<boolean> {
	const toastConfig: Record<string, unknown> = {
		duration: 3000,
		position: 'bottom-center'
	};

	if (!isValidVMName(modal.name)) {
		toast.error('Invalid name', toastConfig);
		return false;
	}

	if (modal.id < 1 || modal.id > 9999) {
		toast.error('Invalid ID', toastConfig);
		return false;
	}

	if (modal.description && (modal.description.length < 1 || modal.description.length > 1024)) {
		toast.error('Invalid description', toastConfig);
		return false;
	}

	if (modal.storage.pool.length < 1) {
		toast.error('No ZFS pool selected', toastConfig);
		return false;
	}

	if (modal.storage.source === 'zfs') {
		if (!modal.storage.zfsSource.dataset || !modal.storage.zfsSource.guid) {
			toast.error('Select a ZFS source dataset', toastConfig);
			return false;
		}
		if (
			modal.storage.zfsSource.rename &&
			modal.storage.zfsSource.dataset.split('/')[0] !== modal.storage.pool
		) {
			toast.error(
				'Rename requires the source pool. Uncheck Rename to copy across pools.',
				toastConfig
			);
			return false;
		}
	} else if (modal.storage.base.length < 1 && modal.storage.bootstrapName.length < 1) {
		toast.error('No base selected', toastConfig);
		return false;
	}

	if (modal.network.switch.toLowerCase() !== 'none') {
		if (modal.network.vlanFiltering) {
			const policy = parseVLANPolicyDraft(
				modal.network.vlanPolicyMode,
				modal.network.vlanPolicyUntagged,
				modal.network.vlanPolicyTagged
			);
			if (!policy) {
				toast.error('A valid access or trunk VLAN policy is required', toastConfig);
				return false;
			}
		}

		if (modal.advanced.jailType === 'linux') {
			if (modal.network.dhcp === true || modal.network.slaac === true) {
				toast.error('Linux jails cannot use DHCP or SLAAC', toastConfig);
				return false;
			}
		}

		if (modal.network.switch.toLowerCase() === 'inherit') {
			if (modal.network.inheritIPv4 === false && modal.network.inheritIPv6 === false) {
				toast.error('Either IPv4 or IPv6 must be inherited', toastConfig);
				return false;
			}
		}

		if (modal.network.macRaw && !isValidMACAddress(modal.network.macRaw)) {
			toast.error('Invalid MAC address', toastConfig);
			return false;
		}

		if (modal.network.ipv4Raw && !isValidIPv4(modal.network.ipv4Raw, true)) {
			toast.error('Invalid IPv4 network (CIDR required)', toastConfig);
			return false;
		}

		if (modal.network.ipv4GatewayRaw && !isValidIPv4(modal.network.ipv4GatewayRaw)) {
			toast.error('Invalid IPv4 gateway address', toastConfig);
			return false;
		}

		if (modal.network.ipv6Raw && !isValidIPv6(modal.network.ipv6Raw, true)) {
			toast.error('Invalid IPv6 network (CIDR required)', toastConfig);
			return false;
		}

		if (modal.network.ipv6GatewayRaw && !isValidIPv6(modal.network.ipv6GatewayRaw)) {
			toast.error('Invalid IPv6 gateway address', toastConfig);
			return false;
		}
	}

	if (modal.advanced.metadata.env.length > 2048 || modal.advanced.metadata.meta.length > 2048) {
		toast.error('Metadata too long', toastConfig);
		return false;
	}

	if (
		!validateMetadata(modal.advanced.metadata.env) ||
		!validateMetadata(modal.advanced.metadata.meta)
	) {
		toast.error('Invalid metadata format', toastConfig);
		return false;
	}

	return true;
}

function toJailCreateErrorText(error: APIResponse['error']): string {
	if (typeof error === 'string') {
		return error;
	}

	if (Array.isArray(error)) {
		return error.join(' ');
	}

	return '';
}

const jailCreateErrorMessageByCode: Record<string, string> = {
	jail_creation_in_progress:
		'Creation is already active for this ID or source dataset. Wait for the active task to finish.',
	zfs_source_identity_changed: 'The ZFS source changed. Select it again and retry.',
	zfs_source_jail_running: 'Stop the source jail before importing it.',
	zfs_source_rename_requires_same_pool:
		'Rename requires the source pool. Uncheck Rename to copy across pools.',
	invalid_zfs_source_mode: 'Select whether to rename or copy the source dataset.',
	zfs_source_protected:
		'The source is read-only, replication-protected, referenced by another service, or has an active operation. Choose another dataset.',
	zfs_source_layout_unsupported:
		'Select a self-contained jail root filesystem. Thin jails and external base mounts are not supported.',
	zfs_source_encryption_unsupported:
		'Encrypted ZFS sources and encrypted copy destinations are not supported.',
	zfs_source_insufficient_space:
		'The destination has less available space than the estimated source size.',
	zfs_source_unsafe_configuration_path:
		'The source root contains symlinked configuration paths that cannot be safely rewritten.',
	zfs_source_destination_overlap:
		'The source must not contain the destination or staging datasets.',
	bootstrap_mountpoint_not_usable:
		'The selected bootstrap dataset does not have a usable filesystem mountpoint.',
	bootstrap_record_mismatch:
		'The selected bootstrap record no longer matches its managed ZFS dataset.',
	base_is_not_a_directory:
		'Selected base image path is not a directory. Re-extract the base/rootfs and retry.',
	base_path_does_not_exist: 'Selected base image could not be found on disk.',
	download_uuid_required: 'A base image is required to create a jail.',
	guest_id_already_in_use:
		'This numeric guest ID is already used by a VM or jail. Choose a different ID.',
	guest_identity_inventory_conflict:
		'Existing VM/jail ID conflicts must be resolved before creating another guest.',
	guest_identity_inventory_scan_failed:
		'Could not check local VM and jail IDs. Check the server logs and retry.',
	guest_identity_inventory_unavailable:
		'Could not verify guest IDs on every cluster node. Check node health and retry.',
	invalid_ct_id: 'Invalid jail ID. Use a value between 1 and 9999.',
	invalid_hostname: 'Invalid hostname.',
	invalid_ipv4_gateway: 'Invalid IPv4 gateway selection.',
	invalid_ipv6_gateway: 'Invalid IPv6 gateway selection.',
	invalid_jail_allowed_options: 'One or more allowed options are invalid.',
	jail_dataset_mountpoint_not_usable:
		'The jail dataset does not have a usable filesystem mountpoint.',
	jail_base_fs_with_ctid_already_exists:
		'A jail root dataset already exists for this CTID. Clean up leftovers before retrying.',
	jail_create_database_failure: 'Failed to persist jail metadata in the database.',
	jail_create_dependency_not_ready:
		'Required jail dependencies are not ready (system/ZFS services).',
	jail_create_runtime_failure: 'Jail provisioning failed while applying runtime resources.',
	jail_create_stale_artifacts_detected:
		'Stale jail artifacts were found for this CTID. Clean up leftovers before retrying.',
	jail_with_ctid_already_exists:
		'Jail ID already exists. Choose a different ID or remove the existing jail.',
	linux_jails_cannot_use_dhcp_or_slaac: 'Linux jails cannot use DHCP or SLAAC.',
	mac_already_used: 'Selected MAC object is already in use.',
	pool_not_found: 'Selected storage pool was not found.',
	standard_switch_not_found: 'Selected network switch was not found.',
	switch_name_required: 'Network switch selection is required.'
};

export function getJailCreateErrorCode(response: Pick<APIResponse, 'message' | 'error'>): string {
	const backendCode =
		typeof response.message === 'string' ? response.message.trim().toLowerCase() : '';
	if (backendCode !== '' && backendCode !== 'failed_to_create') {
		return backendCode;
	}

	const errorText = toJailCreateErrorText(response.error).toLowerCase();
	if (errorText === '') {
		return 'failed_to_create_jail';
	}

	if (errorText.includes('jail_with_ctid_') && errorText.includes('already_exists')) {
		return 'jail_with_ctid_already_exists';
	}

	const fallbackMatchers: Record<string, string> = {
		failed_to_begin_tx: 'jail_create_database_failure',
		failed_to_commit_tx: 'jail_create_database_failure',
		failed_to_create_jail: 'jail_create_runtime_failure',
		failed_to_create_jail_config: 'jail_create_runtime_failure',
		failed_to_create_jail_dataset: 'jail_create_runtime_failure',
		failed_to_create_network: 'jail_create_runtime_failure',
		failed_to_find_base: 'base_path_does_not_exist'
	};

	for (const [needle, mappedCode] of Object.entries(fallbackMatchers)) {
		if (errorText.includes(needle)) {
			return mappedCode;
		}
	}

	return 'failed_to_create_jail';
}

export function getJailCreateErrorMessage(
	response: Pick<APIResponse, 'message' | 'error'>
): string {
	const code = getJailCreateErrorCode(response);
	return (
		jailCreateErrorMessageByCode[code] || 'Failed to create jail. Check backend logs for details.'
	);
}

export function generateSimpleLinuxFSTab(jailRoot: string): string {
	const entries = [
		{ fs: 'devfs', mp: `${jailRoot}/dev`, type: 'devfs', opts: 'rw' },
		{ fs: 'tmpfs', mp: `${jailRoot}/dev/shm`, type: 'tmpfs', opts: 'rw,size=1g,mode=1777' },
		{ fs: 'fdescfs', mp: `${jailRoot}/dev/fd`, type: 'fdescfs', opts: 'rw,linrdlnk' },
		{ fs: 'linprocfs', mp: `${jailRoot}/proc`, type: 'linprocfs', opts: 'rw' },
		{ fs: 'linsysfs', mp: `${jailRoot}/sys`, type: 'linsysfs', opts: 'rw' }
	];

	return entries.map((e) => `${e.fs}\t${e.mp}\t${e.type}\t${e.opts}\t0\t0`).join('\n') + '\n';
}

function cleanFstabPath(value: string): string {
	const parts: string[] = [];
	for (const part of value.split('/')) {
		if (!part || part === '.') continue;
		if (part === '..') parts.pop();
		else parts.push(part);
	}
	return `/${parts.join('/')}`;
}

function decodeFstabField(value: string): string {
	return value.replace(/\\([0-3][0-7]{2})/g, (_, octal: string) =>
		String.fromCharCode(parseInt(octal, 8))
	);
}

export function fstabOutsideRoot(
	fstab: string,
	root: string
): { mountPoint: string; suggested: string } | null {
	const base = cleanFstabPath(root);
	if (base === '/') return null;
	for (const line of fstab.split('\n')) {
		const fields = line.trim().split(/[ \t]+/);
		if (!fields[0] || fields[0].startsWith('#') || !fields[1] || fields[1].startsWith('#')) {
			continue;
		}
		const mountPoint = cleanFstabPath(decodeFstabField(fields[1]));
		if (mountPoint === base || mountPoint.startsWith(`${base}/`)) continue;
		return { mountPoint, suggested: cleanFstabPath(`${base}/${mountPoint}`) };
	}
	return null;
}

export function defaultJailAllowedOptions(
	jailType: 'freebsd' | 'linux',
	devFSDisabled: boolean
): string[] {
	const options =
		jailType === 'linux'
			? [
					'allow.chflags',
					'allow.set_hostname',
					'allow.raw_sockets',
					'allow.socket_af',
					'allow.suser',
					'allow.sysvipc',
					'allow.mount.tmpfs',
					'allow.mount.linprocfs',
					'allow.mount.linsysfs'
				]
			: [
					'allow.chflags',
					'allow.set_hostname',
					'allow.raw_sockets',
					'allow.socket_af',
					'allow.suser',
					'allow.sysvipc',
					'allow.reserved_ports'
				];

	return devFSDisabled ? options : [...options, 'allow.mount.devfs'];
}

export function resolveJailRootPreview(
	datasets: Dataset[],
	pool: string,
	ctId: number
): string | null {
	if (!pool || !Number.isInteger(ctId) || ctId < 1) return null;

	const groupingDataset = datasets.find(
		(dataset) => dataset.type === 'FILESYSTEM' && dataset.name === `${pool}/sylve/jails`
	);
	if (!groupingDataset) return null;

	const base = groupingDataset.mountpoint.replace(/\/+$/, '');
	if (!base.startsWith('/')) return null;

	return `${base}/${ctId}`;
}

export function dnsConfigPresets(resolver: keyof typeof DNS_PRESETS): string {
	return DNS_PRESETS[resolver];
}

const jailLifecycleBadgeStyles: Record<JailLifecycleAction, JailLifecycleBadgeStyle> = {
	start: {
		variant: 'outline',
		className: 'border-green-500/40 bg-green-500/10 text-green-700 dark:text-green-300',
		label: 'Start'
	},
	stop: {
		variant: 'outline',
		className: 'border-red-500/40 bg-red-500/10 text-red-700 dark:text-red-300',
		label: 'Stop'
	},
	restart: {
		variant: 'outline',
		className: 'border-blue-500/40 bg-blue-500/10 text-blue-700 dark:text-blue-300',
		label: 'Restart'
	}
};

const jailPackageActionLabels: Record<string, string> = {
	'pkg-audit': 'Audit',
	'pkg-check-updates': 'Check Updates',
	'pkg-preview': 'Upgrade Preview',
	'pkg-upgrade': 'Upgrade'
};

export function getJailLifecycleBadgeStyle(action: string): JailLifecycleBadgeStyle {
	const packageLabel = jailPackageActionLabels[action];
	if (packageLabel) {
		return { ...jailLifecycleBadgeStyles.restart, label: packageLabel };
	}
	if (action in jailLifecycleBadgeStyles) {
		return jailLifecycleBadgeStyles[action as JailLifecycleAction];
	}

	return {
		variant: 'outline',
		className: 'text-muted-foreground',
		label: action ? action.charAt(0).toUpperCase() + action.slice(1) : 'Working'
	};
}

export async function removeStaleJailCacheByCTID(ctId: number, hostname: string): Promise<void> {
	const keys = [
		`jail-${ctId}`,
		`simple-jail-${ctId}`,
		`jail-${ctId}-state`,
		`jail-${ctId}-logs`,
		`jail-${ctId}-snapshots`,
		`guest-stats-v2:jail:${ctId}:bootstrap`,
		'jail-list',
		`simple-jail-list-${hostname}`,
		`jail-list-${hostname}`,
		'simple-jails'
	];

	await Promise.allSettled(keys.map((key) => removeCache(key, hostname)));

	// Clear entries written before caches were scoped by hostname as well.
	await Promise.allSettled(keys.map((key) => kvStorage.removeItem(key)));
}
