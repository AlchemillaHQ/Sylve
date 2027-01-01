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
import type { BootstrapEntry } from '$lib/types/jail/bootstrap';
import {
	ExecPhaseDefs,
	type CreateData,
	type ExecPhaseKey,
	type ExecPhaseState,
	type Jail
} from '$lib/types/jail/jail';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import type { Download } from '$lib/types/utilities/downloader';
import type { Dataset } from '$lib/types/zfs/dataset';
import { parseSizeInputToBytes } from '$lib/utils/bytes';
import { fstabOutsideRoot, validateMetadata } from '$lib/utils/jail/jail';
import { parseVLANPolicyDraft } from '$lib/utils/network/vlan';
import { isValidIPv4, isValidIPv6, isValidMACAddress } from '$lib/utils/string';

export type Step = 'basics' | 'base' | 'network' | 'resources' | 'advanced' | 'review';

export const STEPS: { id: Step; label: string }[] = [
	{ id: 'basics', label: 'Basics' },
	{ id: 'base', label: 'Base System' },
	{ id: 'network', label: 'Network' },
	{ id: 'resources', label: 'Resources' },
	{ id: 'advanced', label: 'Advanced' },
	{ id: 'review', label: 'Review' }
];

export type Field =
	| 'name'
	| 'ctId'
	| 'hostname'
	| 'description'
	| 'pool'
	| 'base'
	| 'dataset'
	| 'network'
	| 'inherit'
	| 'ipv4'
	| 'ipv4Gateway'
	| 'ipv6'
	| 'ipv6Gateway'
	| 'mac'
	| 'vlan'
	| 'cores'
	| 'memory'
	| 'bootOrder'
	| 'fstab'
	| 'meta'
	| 'env'
	| 'hooks';

export const FIELD_STEP: Record<Field, Step> = {
	name: 'basics',
	ctId: 'basics',
	hostname: 'basics',
	description: 'basics',
	pool: 'base',
	base: 'base',
	dataset: 'base',
	network: 'network',
	inherit: 'network',
	ipv4: 'network',
	ipv4Gateway: 'network',
	ipv6: 'network',
	ipv6Gateway: 'network',
	mac: 'network',
	vlan: 'network',
	cores: 'resources',
	memory: 'resources',
	bootOrder: 'resources',
	fstab: 'advanced',
	meta: 'advanced',
	env: 'advanced',
	hooks: 'advanced'
};

export type AddressMode = 'off' | 'auto' | 'static' | 'linklocal';

export type Draft = {
	name: string;
	ctId: string;
	hostname: string;
	description: string;
	type: 'freebsd' | 'linux';
	pool: string;
	source: 'base' | 'zfs';
	base: string;
	dataset: string;
	guid: string;
	rename: boolean;
	network: string;
	inheritIPv4: boolean;
	inheritIPv6: boolean;
	ipv4Mode: AddressMode;
	ipv4: string;
	ipv4Gateway: string;
	ipv6Mode: AddressMode;
	ipv6: string;
	ipv6Gateway: string;
	mac: string;
	vlanMode: '' | 'access' | 'trunk';
	vlanUntagged: string;
	vlanTagged: string;
	dns: boolean;
	resolvConf: string;
	limits: boolean;
	cores: string;
	memory: string;
	startAtBoot: boolean;
	bootOrder: string;
	customDevfs: boolean;
	devfsRuleset: string;
	allowed: string[];
	cleanEnvironment: boolean;
	additionalOptions: string;
	fstab: string;
	meta: string;
	env: string;
	hooks: Record<ExecPhaseKey, ExecPhaseState>;
};

export const NONE = 'none';
export const INHERIT = 'inherit';

export function initialDraft(): Draft {
	return {
		name: '',
		ctId: '',
		hostname: '',
		description: '',
		type: 'freebsd',
		pool: '',
		source: 'base',
		base: '',
		dataset: '',
		guid: '',
		rename: true,
		network: NONE,
		inheritIPv4: true,
		inheritIPv6: true,
		ipv4Mode: 'auto',
		ipv4: '',
		ipv4Gateway: '',
		ipv6Mode: 'off',
		ipv6: '',
		ipv6Gateway: '',
		mac: '',
		vlanMode: '',
		vlanUntagged: '',
		vlanTagged: '',
		dns: false,
		resolvConf: '',
		limits: true,
		cores: '1',
		memory: '1 GiB',
		startAtBoot: false,
		bootOrder: '0',
		customDevfs: false,
		devfsRuleset: '',
		allowed: [],
		cleanEnvironment: true,
		additionalOptions: '',
		fstab: '',
		meta: '',
		env: '',
		hooks: Object.fromEntries(
			ExecPhaseDefs.map((phase) => [phase.key, { enabled: false, script: '' }])
		) as Record<ExecPhaseKey, ExecPhaseState>
	};
}

export type Choice = { value: string; label: string; detail: string; blocked: string };

export type SwitchChoice = Choice & { vlanFiltering: boolean };

export type Context = {
	jails: Jail[];
	guestIds: Set<number>;
	pools: { name: string; free: number | null; blocked: string }[];
	bases: Choice[];
	datasets: Dataset[];
	switches: SwitchChoice[];
	canInherit: boolean;
	logicalCores: number;
	root: string;
};

export const ALLOWED_OPTIONS: { value: string; label: string }[] = [
	{ value: 'allow.adjtime', label: 'Adjust the Clock' },
	{ value: 'allow.chflags', label: 'Change File Flags' },
	{ value: 'allow.extattr', label: 'Extended Attributes' },
	{ value: 'allow.mlock', label: 'Lock Memory' },
	{ value: 'allow.mount', label: 'Mount Filesystems' },
	{ value: 'allow.mount.devfs', label: 'Mount devfs' },
	{ value: 'allow.mount.fdescfs', label: 'Mount fdescfs' },
	{ value: 'allow.mount.fusefs', label: 'Mount FUSE' },
	{ value: 'allow.mount.linprocfs', label: 'Mount linprocfs' },
	{ value: 'allow.mount.linsysfs', label: 'Mount linsysfs' },
	{ value: 'allow.mount.nullfs', label: 'Mount nullfs' },
	{ value: 'allow.mount.procfs', label: 'Mount procfs' },
	{ value: 'allow.mount.tmpfs', label: 'Mount tmpfs' },
	{ value: 'allow.mount.zfs', label: 'Mount ZFS' },
	{ value: 'allow.nfsd', label: 'Run an NFS Server' },
	{ value: 'allow.quotas', label: 'Filesystem Quotas' },
	{ value: 'allow.raw_sockets', label: 'Raw Sockets (Ping)' },
	{ value: 'allow.read_msgbuf', label: 'Read the Kernel Message Buffer' },
	{ value: 'allow.reserved_ports', label: 'Bind Reserved Ports as Non-Root' },
	{ value: 'allow.routing', label: 'Change Routes' },
	{ value: 'allow.set_hostname', label: 'Change Its Hostname' },
	{ value: 'allow.setaudit', label: 'Set Audit Settings' },
	{ value: 'allow.settime', label: 'Set the Time' },
	{ value: 'allow.socket_af', label: 'Any Socket Family' },
	{ value: 'allow.suser', label: 'Root Privileges' },
	{ value: 'allow.sysvipc', label: 'System V IPC' },
	{ value: 'allow.unprivileged_parent_tampering', label: 'Unprivileged Parent Tampering' },
	{ value: 'allow.unprivileged_proc_debug', label: 'Unprivileged Debugging' },
	{ value: 'allow.vmm', label: 'Run bhyve VMs' }
];

export function baseChoices(downloads: Download[], bootstraps: BootstrapEntry[]): Choice[] {
	return [
		...bootstraps
			.filter((entry) => entry.exists && entry.status === 'completed')
			.map((entry) => ({
				value: `bootstrap:${entry.name}`,
				label: entry.label,
				detail: 'Downloaded base',
				blocked: entry.endOfLife ? `Support ended on ${entry.supportEnds}` : ''
			})),
		...downloads
			.filter((download) => download.uType === 'base-rootfs' && download.status === 'done')
			.map((download) => ({
				value: download.uuid,
				label: download.name,
				detail: 'From Downloads',
				blocked: ''
			}))
	];
}

export function switchChoices(
	switches: SwitchList | null,
	canUse: (name: string) => boolean
): SwitchChoice[] {
	const choices: SwitchChoice[] = [];
	for (const sw of switches?.standard ?? []) {
		choices.push({
			value: sw.name,
			label: sw.name,
			detail: sw.vlanFiltering ? 'Standard switch · filters VLANs' : 'Standard switch',
			blocked: canUse(sw.name) ? '' : 'You can’t use this switch',
			vlanFiltering: sw.vlanFiltering
		});
	}
	for (const sw of switches?.manual ?? []) {
		const runtime = sw.vlanStateAvailable !== false;
		choices.push({
			value: sw.name,
			label: sw.name,
			detail: sw.vlanFiltering ? 'Manual switch · filters VLANs' : 'Manual switch',
			blocked: !canUse(sw.name)
				? 'You can’t use this switch'
				: runtime
					? ''
					: 'Its VLAN state can’t be read right now',
			vlanFiltering: runtime && sw.vlanFiltering
		});
	}
	return choices;
}

export const ADDRESS_MODES: Record<4 | 6, { value: AddressMode; label: string; linux: boolean }[]> =
	{
		4: [
			{ value: 'auto', label: 'DHCP', linux: false },
			{ value: 'static', label: 'Static', linux: true },
			{ value: 'off', label: 'None', linux: true }
		],
		6: [
			{ value: 'auto', label: 'SLAAC', linux: false },
			{ value: 'static', label: 'Static', linux: true },
			{ value: 'linklocal', label: 'Link-Local', linux: true },
			{ value: 'off', label: 'None', linux: true }
		]
	};

export function typedAddress(family: 4 | 6, cidr: boolean) {
	return (typed: string) =>
		(family === 4 ? isValidIPv4(typed, cidr) : isValidIPv6(typed, cidr)) ? typed : '';
}

export type Option = { value: string; label: string; detail?: string; icon?: string };

function single(object: NetworkObject, test: (value: string) => boolean): boolean {
	return object.entries?.length === 1 && test(object.entries[0].value);
}

export function objectOptions(
	objects: NetworkObject[],
	kind: Field,
	keep: ReadonlySet<number> = new Set()
): Option[] {
	const free = (object: NetworkObject) => !object.isUsed || keep.has(object.id);
	const pick = (object: NetworkObject) => ({
		value: `obj:${object.id}`,
		label: object.name,
		detail: object.entries?.[0]?.value ?? ''
	});
	switch (kind) {
		case 'mac':
			return objects
				.filter(
					(object) => object.type === 'Mac' && free(object) && single(object, isValidMACAddress)
				)
				.map(pick);
		case 'ipv4':
			return objects
				.filter(
					(object) =>
						object.type === 'Network' &&
						free(object) &&
						single(object, (value) => isValidIPv4(value, true))
				)
				.map(pick);
		case 'ipv6':
			return objects
				.filter(
					(object) =>
						object.type === 'Network' &&
						free(object) &&
						single(object, (value) => isValidIPv6(value, true))
				)
				.map(pick);
		case 'ipv4Gateway':
			return objects
				.filter((object) => object.type === 'Host' && single(object, (value) => isValidIPv4(value)))
				.map(pick);
		case 'ipv6Gateway':
			return objects
				.filter((object) => object.type === 'Host' && single(object, (value) => isValidIPv6(value)))
				.map(pick);
		default:
			return [];
	}
}

const NAME = /^[A-Za-z0-9_-]+$/;
const HOSTNAME =
	/^(?=.{1,253}$)[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$/;

export function whole(value: string, min: number, max: number): number | null {
	const trimmed = value.trim();
	if (!/^\d+$/.test(trimmed)) return null;
	const parsed = Number(trimmed);
	return parsed >= min && parsed <= max ? parsed : null;
}

export function poolOf(dataset: string): string {
	return dataset.split('/')[0] ?? '';
}

function addressIssue(value: string, cidr: boolean, family: 4 | 6): string {
	if (!value) return cidr ? 'Required' : '';
	if (value.startsWith('obj:')) return '';
	const valid = family === 4 ? isValidIPv4(value, cidr) : isValidIPv6(value, cidr);
	if (valid) return '';
	return cidr ? `Use an IPv${family} address with a prefix length` : `Use an IPv${family} address`;
}

export function problems(draft: Draft, context: Context): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const name = draft.name.trim();
	if (!name) issues.name = 'Required';
	else if (!NAME.test(name)) issues.name = 'Use letters, digits, hyphens and underscores';
	else if (context.jails.some((jail) => jail.name === name))
		issues.name = 'Another jail has this name';

	const ctId = whole(draft.ctId, 1, 9999);
	if (!draft.ctId.trim()) issues.ctId = 'Required';
	else if (ctId === null) issues.ctId = 'Use 1–9999';
	else if (context.guestIds.has(ctId)) issues.ctId = 'Another VM or jail uses this ID';

	if (draft.hostname.trim() && !HOSTNAME.test(draft.hostname.trim())) {
		issues.hostname = 'Use letters, digits, dots and hyphens';
	}
	if (draft.description.length > 1024) issues.description = 'Use at most 1024 characters';

	const pool = context.pools.find((entry) => entry.name === draft.pool);
	if (!draft.pool) issues.pool = 'Required';
	else if (pool?.blocked) issues.pool = pool.blocked;

	if (draft.source === 'base') {
		const base = context.bases.find((entry) => entry.value === draft.base);
		if (!draft.base) issues.base = 'Required';
		else if (base?.blocked) issues.base = base.blocked;
	} else if (!draft.dataset) {
		issues.dataset = 'Required';
	} else if (draft.rename && draft.pool && poolOf(draft.dataset) !== draft.pool) {
		issues.dataset = `Moving keeps it on ${poolOf(draft.dataset)}. Copy it instead`;
	}

	if (draft.network === INHERIT) {
		if (!context.canInherit) issues.network = 'You need Sys.Modify on this node';
		else if (!draft.inheritIPv4 && !draft.inheritIPv6) issues.inherit = 'Choose IPv4, IPv6 or both';
	} else if (draft.network !== NONE) {
		const choice = context.switches.find((entry) => entry.value === draft.network);
		if (!choice) issues.network = 'It no longer exists';
		else if (choice.blocked) issues.network = choice.blocked;
		if (choice?.vlanFiltering) {
			if (!draft.vlanMode) issues.vlan = 'Required on this switch';
			else if (!parseVLANPolicyDraft(draft.vlanMode, draft.vlanUntagged, draft.vlanTagged)) {
				issues.vlan =
					draft.vlanMode === 'access'
						? 'Give the VLAN number (1–4094)'
						: 'List the tagged VLANs, and don’t repeat the untagged one';
			}
		}
		if (draft.type === 'linux' && (draft.ipv4Mode === 'auto' || draft.ipv6Mode === 'auto')) {
			issues.network = 'Linux jails can’t use DHCP or SLAAC';
		}
		if (draft.ipv4Mode === 'static') {
			const issue = addressIssue(draft.ipv4.trim(), true, 4);
			if (issue) issues.ipv4 = issue;
			const gateway = addressIssue(draft.ipv4Gateway.trim(), false, 4);
			if (gateway) issues.ipv4Gateway = gateway;
		}
		if (draft.ipv6Mode === 'static') {
			const issue = addressIssue(draft.ipv6.trim(), true, 6);
			if (issue) issues.ipv6 = issue;
			const gateway = addressIssue(draft.ipv6Gateway.trim(), false, 6);
			if (gateway) issues.ipv6Gateway = gateway;
		}
		if (draft.mac && !draft.mac.startsWith('obj:') && !isValidMACAddress(draft.mac)) {
			issues.mac = 'Use a MAC address';
		}
	}

	if (draft.limits) {
		const max = context.logicalCores > 0 ? context.logicalCores : 1024;
		if (whole(draft.cores, 1, max) === null) issues.cores = `Use 1–${max}`;
		const bytes = parseSizeInputToBytes(draft.memory);
		if (!draft.memory.trim()) issues.memory = 'Required';
		else if (bytes === null) issues.memory = 'Use a size like 2 GiB or 512 MiB';
		else if (bytes < 64 * 1024 * 1024) issues.memory = 'Use at least 64 MiB';
	}
	if (whole(draft.bootOrder, 0, 9999) === null) issues.bootOrder = 'Use 0–9999';
	const outside = context.root ? fstabOutsideRoot(draft.fstab, context.root) : null;
	if (outside) {
		issues.fstab = `Mount points are host paths, so ${outside.mountPoint} would be mounted on the host. For the jail’s ${outside.mountPoint}, use ${outside.suggested}.`;
	}

	if (draft.meta.length > 2048) issues.meta = 'Use at most 2048 characters';
	else if (!validateMetadata(draft.meta)) issues.meta = 'Use one KEY=VALUE per line';
	if (draft.env.length > 2048) issues.env = 'Use at most 2048 characters';
	else if (!validateMetadata(draft.env)) issues.env = 'Use one KEY=VALUE per line';
	if (Object.values(draft.hooks).some((hook) => hook.enabled && !hook.script.trim())) {
		issues.hooks = 'Write a script for each hook you turn on';
	}
	return issues;
}

function objectId(value: string): number {
	return value.startsWith('obj:') ? Number(value.slice(4)) : 0;
}

function rawValue(value: string): string {
	return value && !value.startsWith('obj:') ? value.trim() : '';
}

export function createRequest(draft: Draft, hostname: string): CreateData {
	const onSwitch = draft.network !== NONE && draft.network !== INHERIT;
	const ipv4 = onSwitch && draft.ipv4Mode === 'static';
	const ipv6 = onSwitch && draft.ipv6Mode === 'static';
	const bootstrap = draft.source === 'base' && draft.base.startsWith('bootstrap:');
	return {
		name: draft.name.trim(),
		hostname: draft.hostname.trim(),
		id: Number(draft.ctId),
		node: hostname,
		description: draft.description,
		storage: {
			pool: draft.pool,
			base: draft.source === 'base' && !bootstrap ? draft.base : '',
			bootstrapName: bootstrap ? draft.base.slice('bootstrap:'.length) : '',
			source: draft.source,
			zfsSource:
				draft.source === 'zfs'
					? {
							dataset: draft.dataset,
							guid: draft.guid,
							rename: draft.rename
						}
					: { dataset: '', guid: '', rename: true },
			fstab: draft.fstab
		},
		network: {
			switch:
				draft.network === NONE ? 'None' : draft.network === INHERIT ? 'Inherit' : draft.network,
			mac: onSwitch ? objectId(draft.mac) : 0,
			macRaw: onSwitch ? rawValue(draft.mac) : '',
			inheritIPv4: draft.network === INHERIT && draft.inheritIPv4,
			inheritIPv6: draft.network === INHERIT && draft.inheritIPv6,
			ipv4: ipv4 ? objectId(draft.ipv4) : 0,
			ipv4Raw: ipv4 ? rawValue(draft.ipv4) : '',
			ipv4Gateway: ipv4 ? objectId(draft.ipv4Gateway) : 0,
			ipv4GatewayRaw: ipv4 ? rawValue(draft.ipv4Gateway) : '',
			ipv6: ipv6 ? objectId(draft.ipv6) : 0,
			ipv6Raw: ipv6 ? rawValue(draft.ipv6) : '',
			ipv6Gateway: ipv6 ? objectId(draft.ipv6Gateway) : 0,
			ipv6GatewayRaw: ipv6 ? rawValue(draft.ipv6Gateway) : '',
			dhcp: onSwitch && draft.ipv4Mode === 'auto',
			slaac: onSwitch && draft.ipv6Mode === 'auto',
			ipv6LinkLocal: onSwitch && draft.ipv6Mode === 'linklocal',
			resolvConf: draft.dns ? draft.resolvConf : '',
			vlanFiltering: onSwitch && draft.vlanMode !== '',
			vlanPolicyMode: onSwitch ? draft.vlanMode : '',
			vlanPolicyUntagged: onSwitch ? draft.vlanUntagged : '',
			vlanPolicyTagged: onSwitch ? draft.vlanTagged : ''
		},
		hardware: {
			cpuCores: draft.limits ? Number(draft.cores) : 0,
			ram: draft.limits ? (parseSizeInputToBytes(draft.memory) ?? 0) : 0,
			startAtBoot: draft.startAtBoot,
			resourceLimits: draft.limits,
			bootOrder: Number(draft.bootOrder) || 0,
			devfsRuleset: draft.customDevfs ? draft.devfsRuleset : ''
		},
		advanced: {
			jailType: draft.type,
			additionalOptions: draft.additionalOptions,
			cleanEnvironment: draft.cleanEnvironment,
			execScripts: draft.hooks,
			allowedOptions: draft.allowed,
			metadata: { env: draft.env, meta: draft.meta }
		}
	};
}

export const CREATE_ERRORS: Record<string, { field?: Field; message: string }> = {
	jail_creation_in_progress: {
		message: 'A jail with this ID or source dataset is already being created.'
	},
	zfs_source_identity_changed: { field: 'dataset', message: 'It changed. Choose it again' },
	zfs_source_jail_running: { field: 'dataset', message: 'Stop the jail that uses it first' },
	zfs_source_rename_requires_same_pool: { field: 'dataset', message: 'Moving needs the same pool' },
	zfs_source_protected: { field: 'dataset', message: 'It’s protected or in use. Choose another' },
	zfs_source_layout_unsupported: {
		field: 'dataset',
		message: 'It isn’t a self-contained jail root'
	},
	zfs_source_encryption_unsupported: {
		field: 'dataset',
		message: 'Encrypted datasets can’t be used'
	},
	zfs_source_insufficient_space: { field: 'pool', message: 'Not enough free space for the copy' },
	zfs_source_unsafe_configuration_path: {
		field: 'dataset',
		message: 'It has symlinked configuration paths'
	},
	zfs_source_destination_overlap: {
		field: 'dataset',
		message: 'It overlaps the new jail’s dataset'
	},
	bootstrap_mountpoint_not_usable: { field: 'base', message: 'Its dataset isn’t mounted' },
	bootstrap_record_mismatch: { field: 'base', message: 'It no longer matches its dataset' },
	base_is_not_a_directory: { field: 'base', message: 'It isn’t extracted. Download it again' },
	base_path_does_not_exist: { field: 'base', message: 'It’s missing on disk' },
	download_uuid_required: { field: 'base', message: 'Required' },
	download_uuid_or_bootstrap_name_required: { field: 'base', message: 'Required' },
	guest_id_already_in_use: { field: 'ctId', message: 'Another VM or jail uses this ID' },
	guest_identity_inventory_conflict: {
		message: 'Some VM or jail IDs clash across nodes. Fix that first.'
	},
	guest_identity_inventory_scan_failed: { message: 'Sylve couldn’t check the guest IDs.' },
	guest_identity_inventory_unavailable: {
		message: 'Sylve couldn’t check the IDs on every node. Try again.'
	},
	invalid_ct_id: { field: 'ctId', message: 'Use 1–9999' },
	invalid_vm_name: { field: 'name', message: 'Use letters, digits, hyphens and underscores' },
	invalid_hostname: { field: 'hostname', message: 'Use letters, digits, dots and hyphens' },
	invalid_mac: { field: 'mac', message: 'It isn’t a valid MAC address' },
	invalid_ipv4_cidr: { field: 'ipv4', message: 'Use an IPv4 address with a prefix length' },
	invalid_ipv4_gateway: { field: 'ipv4Gateway', message: 'Use an IPv4 address' },
	invalid_ipv6_cidr: { field: 'ipv6', message: 'Use an IPv6 address with a prefix length' },
	invalid_ipv6_gateway: { field: 'ipv6Gateway', message: 'Use an IPv6 address' },
	invalid_jail_allowed_options: { message: 'One of the allowed options isn’t valid.' },
	jail_with_ctid_already_exists: { field: 'ctId', message: 'A jail already uses this ID' },
	jail_base_fs_with_ctid_already_exists: {
		field: 'ctId',
		message: 'A dataset for this ID is left over'
	},
	jail_create_stale_artifacts_detected: {
		field: 'ctId',
		message: 'Files for this ID are left over'
	},
	jail_create_dependency_not_ready: { message: 'The jail service isn’t ready on this node yet.' },
	linux_jails_cannot_use_dhcp_or_slaac: {
		field: 'network',
		message: 'Linux jails can’t use DHCP or SLAAC'
	},
	mac_already_used: { field: 'mac', message: 'It’s already in use' },
	pool_not_found: { field: 'pool', message: 'It isn’t on this node' },
	standard_switch_not_found: { field: 'network', message: 'It no longer exists' },
	switch_name_required: { field: 'network', message: 'Required' },
	filtered_switch_vlan_policy_required: { field: 'vlan', message: 'Required on this switch' },
	vlan_policy_requires_switch: { field: 'vlan', message: 'Pick a switch first' },
	lifecycle_hook_script_required: { field: 'hooks', message: 'Write a script for each hook' }
};

export function createError(response: Pick<APIResponse, 'message' | 'error'>): {
	field?: Field;
	message: string;
} {
	const message = typeof response.message === 'string' ? response.message.trim() : '';
	const error = Array.isArray(response.error) ? response.error.join(' ') : response.error || '';
	const text = `${message} ${error}`.toLowerCase();
	if (/jail_with_ctid_\d*_?already_exists/.test(text))
		return CREATE_ERRORS.jail_with_ctid_already_exists;
	const code = Object.keys(CREATE_ERRORS).find((key) => text.includes(key));
	return code ? CREATE_ERRORS[code] : { message: 'The jail couldn’t be created.' };
}

export function hasStepProblems(step: Step, issues: Partial<Record<Field, string>>): boolean {
	return Object.entries(issues).some(
		([field, issue]) => issue && FIELD_STEP[field as Field] === step
	);
}

export const PHASES = [
	'Queued',
	'Preparing',
	'Setting Up Files',
	'Checking',
	'Configuring',
	'Finishing'
];

const PHASE_OF: Record<string, number> = {
	queued: 0,
	running: 1,
	preparing: 1,
	snapshotting: 2,
	provisioning: 2,
	copying: 2,
	renaming: 2,
	verifying: 3,
	publishing: 3,
	configuring: 4,
	ready: 5,
	creation_completion_pending: 5
};

export function phaseOf(message: string | null | undefined): number {
	return PHASE_OF[(message ?? '').trim()] ?? 0;
}

export const DNS_PRESETS: Record<string, { label: string; text: string }> = {
	cloudflare: {
		label: 'Cloudflare',
		text: 'nameserver 1.1.1.1\nnameserver 1.0.0.1\nnameserver 2606:4700:4700::1111\nnameserver 2606:4700:4700::1001\n'
	},
	google: {
		label: 'Google',
		text: 'nameserver 8.8.8.8\nnameserver 8.8.4.4\nnameserver 2001:4860:4860::8888\nnameserver 2001:4860:4860::8844\n'
	},
	quad9: {
		label: 'Quad9',
		text: 'nameserver 9.9.9.9\nnameserver 149.112.112.112\nnameserver 2620:fe::fe\nnameserver 2620:fe::9\n'
	}
};

export const FIELD_KEYS: Record<Field, (keyof Draft)[]> = {
	name: ['name'],
	ctId: ['ctId'],
	hostname: ['hostname'],
	description: ['description'],
	pool: ['pool'],
	base: ['source', 'base'],
	dataset: ['source', 'dataset', 'rename', 'pool'],
	network: ['network', 'type', 'ipv4Mode', 'ipv6Mode'],
	inherit: ['inheritIPv4', 'inheritIPv6'],
	ipv4: ['ipv4Mode', 'ipv4'],
	ipv4Gateway: ['ipv4Gateway'],
	ipv6: ['ipv6Mode', 'ipv6'],
	ipv6Gateway: ['ipv6Gateway'],
	mac: ['mac'],
	vlan: ['vlanMode', 'vlanUntagged', 'vlanTagged'],
	cores: ['limits', 'cores'],
	memory: ['limits', 'memory'],
	bootOrder: ['bootOrder'],
	fstab: ['fstab'],
	meta: ['meta'],
	env: ['env'],
	hooks: ['hooks']
};

export const BOOTSTRAP_PHASES: Record<string, { label: string; percent: number }> = {
	'': { label: 'Queued', percent: 0 },
	pre_check: { label: 'Checking', percent: 2 },
	creating_dataset: { label: 'Creating the dataset', percent: 5 },
	copying_keys: { label: 'Copying signing keys', percent: 15 },
	writing_repo_conf: { label: 'Setting up the repository', percent: 20 },
	updating_repo: { label: 'Fetching the package index', percent: 35 },
	installing: { label: 'Installing packages', percent: 80 },
	writing_config: { label: 'Writing the configuration', percent: 95 }
};
