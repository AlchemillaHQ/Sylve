/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Group, Passkey, User } from '$lib/types/auth';
import type { Disk, SmartSelfTestSchedule } from '$lib/types/disk/disk';
import { isPoolScrubActive, type PoolScrubRun, type PoolScrubSchedule } from '$lib/types/zfs/pool';
import type { ISCSIInitiator } from '$lib/types/iscsi/initiator';
import type { ISCSITarget } from '$lib/types/iscsi/target';
import type { SambaConfig } from '$lib/types/samba/config';
import type { SambaShare } from '$lib/types/samba/shares';
import type { NFSConfig, NFSShare } from '$lib/types/nfs';
import { demoDirectoryPrincipals } from './directory-fixtures';
import type { AvailableService } from '$lib/types/system/settings';

type DemoStorageRequestConfig = {
	url: string;
	method?: string;
	headers?: Record<string, string>;
	data?: unknown;
};

export type DemoStorageResponse<T = unknown> = {
	status: number;
	data: T;
	headers: Record<string, string>;
	ok: boolean;
};

type DatasetType = 'FILESYSTEM' | 'VOLUME' | 'SNAPSHOT';

type DemoDataset = {
	name: string;
	guid: string;
	used: number;
	pool: string;
	available: number;
	mountpoint: string;
	type: DatasetType;
	referenced: number;
	properties: Record<string, string>;
};

type DemoPeriodicSnapshot = {
	id: number;
	guid: string;
	prefix: string;
	recursive: boolean;
	interval: number;
	cronExpr: string;
	pool: string;
	keepLast?: number;
	maxAgeDays?: number;
	keepHourly?: number;
	keepDaily?: number;
	keepWeekly?: number;
	keepMonthly?: number;
	keepYearly?: number;
	createdAt: string;
	lastRunAt: string;
	lastExecutedAt: string | null;
};

type DemoPoolProperty = {
	value: string;
	source: { type: string; data: string };
};

type DemoPoolVdev = {
	name: string;
	vdev_type: string;
	guid: string;
	path?: string;
	phys_path?: string | null;
	class: string;
	state: string;
	size: number;
	free: number;
	allocated: number;
	fragmentation?: number;
	properties?: Record<string, DemoPoolProperty> | null;
	vdevs?: Record<string, DemoPoolVdev> | null;
};

type DemoPool = {
	name: string;
	type: string;
	state: string;
	size: number;
	free: number;
	allocated: number;
	fragmentation: number;
	dedup_ratio: number;
	pool_guid: string;
	txg: string;
	spa_version: string;
	zpl_version: string;
	properties: Record<string, DemoPoolProperty>;
	vdevs: Record<string, DemoPoolVdev>;
	spares: Record<string, DemoPoolVdev> | null;
	logs: Record<string, DemoPoolVdev> | null;
	l2cache: Record<string, DemoPoolVdev> | null;
	special: Record<string, DemoPoolVdev> | null;
	dedup: Record<string, DemoPoolVdev> | null;
};

type DemoFileEntry = {
	id: string;
	date: string;
	type: 'folder' | 'file';
	lazy?: boolean;
	size?: number;
	mode?: string;
	owner?: string;
	group?: string;
};

const demoFileAccounts = {
	users: [
		{ name: 'root', id: 0 },
		{ name: 'operator', id: 2 },
		{ name: 'www', id: 80 },
		{ name: 'media', id: 1001 },
		{ name: 'backup', id: 1002 }
	],
	groups: [
		{ name: 'wheel', id: 0 },
		{ name: 'operator', id: 5 },
		{ name: 'www', id: 80 },
		{ name: 'media', id: 1001 },
		{ name: 'backup', id: 1002 }
	]
};

function demoFileDetails(entry: DemoFileEntry): DemoFileEntry {
	return {
		...entry,
		mode: entry.mode ?? (entry.type === 'folder' ? '0755' : '0644'),
		owner: entry.owner ?? 'root',
		group: entry.group ?? 'wheel'
	};
}

function demoAccountID(list: { name: string; id: number }[], name: string): number {
	return list.find((account) => account.name === name)?.id ?? (Number(name) || 0);
}

type DemoSambaAuditRow = {
	id: number;
	share: string;
	user: string;
	client: string;
	ip: string;
	result: string;
	action: string;
	path: string;
	target: string;
	occurrences?: number;
	createdAt: string;
};

type DemoStorageState = {
	services: AvailableService[];
	usablePools: string[];
	disks: Disk[];
	smartTests: Record<string, Record<string, unknown>>;
	smartSchedules: SmartSelfTestSchedule[];
	scrubSchedules: PoolScrubSchedule[];
	scrubRuns: PoolScrubRun[];
	scrubCooldowns: Record<string, string>;
	pools: DemoPool[];
	datasets: DemoDataset[];
	periodicSnapshots: DemoPeriodicSnapshot[];
	files: Record<string, DemoFileEntry>;
	sambaConfig: SambaConfig;
	sambaShares: SambaShare[];
	sambaAuditRows: DemoSambaAuditRow[];
	nfsConfig: NFSConfig;
	nfsShares: NFSShare[];
	users: User[];
	groups: Group[];
	passkeys: Record<number, Passkey[]>;
	pendingPasskeyUser: Record<string, number>;
	iscsiTargets: ISCSITarget[];
	targetSessions: Record<string, number>;
	iscsiInitiators: ISCSIInitiator[];
	iscsiStatus: Record<string, string>;
	iscsiExtraConfig: string;
};

const GIB = 1024 ** 3;
const TIB = 1024 ** 4;
const createdAt = '2026-04-18T08:30:00.000Z';
const updatedAt = '2026-08-14T11:45:00.000Z';
const storageStates = new Map<string, DemoStorageState>();
const defaultServices: AvailableService[] = [
	'virtualization',
	'jails',
	'dhcp-server',
	'samba-server',
	'nfs',
	'wol-server',
	'firewall',
	'wireguard',
	'iscsi',
	'mdns',
	'guard'
];

function success<T>(
	data: T,
	message = 'demo_fixture_loaded',
	status = 200
): DemoStorageResponse<{
	status: 'success';
	message: string;
	error: '';
	data: T;
}> {
	return {
		status,
		data: { status: 'success', message, error: '', data },
		headers: { 'content-type': 'application/json' },
		ok: true
	};
}

function mutationSuccess(message: string, status = 200): DemoStorageResponse {
	return success(null, message, status);
}

function failure(message: string, error: string, status = 404): DemoStorageResponse {
	return {
		status,
		data: { status: 'error', message, error },
		headers: { 'content-type': 'application/json' },
		ok: false
	};
}

function payload(config: DemoStorageRequestConfig): Record<string, unknown> {
	return typeof config.data === 'object' && config.data !== null
		? (config.data as Record<string, unknown>)
		: {};
}

function stringValue(body: Record<string, unknown>, key: string, fallback = ''): string {
	return typeof body[key] === 'string' ? body[key] : fallback;
}

function numberValue(body: Record<string, unknown>, key: string, fallback = 0): number {
	const value = Number(body[key]);
	return Number.isFinite(value) ? value : fallback;
}

function byteSizeValue(value: unknown, fallback: number): number {
	if (typeof value === 'number' && Number.isFinite(value)) return value;
	if (typeof value !== 'string') return fallback;
	const match = value.trim().match(/^(\d+(?:\.\d+)?)\s*([kmgtpe]?)(?:i?b)?$/i);
	if (!match) return fallback;
	const amount = Number(match[1]);
	const power = ['', 'k', 'm', 'g', 't', 'p', 'e'].indexOf(match[2].toLowerCase());
	return power >= 0 ? amount * 1024 ** power : fallback;
}

function booleanValue(body: Record<string, unknown>, key: string, fallback = false): boolean {
	return typeof body[key] === 'boolean' ? body[key] : fallback;
}

function stringArray(body: Record<string, unknown>, key: string): string[] {
	return Array.isArray(body[key])
		? (body[key] as unknown[]).filter((value): value is string => typeof value === 'string')
		: [];
}

function numberArray(value: unknown): number[] {
	return Array.isArray(value)
		? value.map(Number).filter((item) => Number.isFinite(item) && item > 0)
		: [];
}

function syncAuthRelationships(state: DemoStorageState): void {
	for (const user of state.users) {
		user.groups = state.groups
			.filter((group) => group.users?.some((member) => member.id === user.id))
			.map(({ id, name, notes, externallyManaged }) => ({ id, name, notes, externallyManaged }));
	}
	for (const group of state.groups) {
		const memberIDs = new Set(group.users?.map((user) => user.id) ?? []);
		group.users = state.users.filter((user) => memberIDs.has(user.id));
	}
}

function userFromPayload(
	id: number,
	body: Record<string, unknown>,
	source: User['source'],
	previous?: User
): User {
	const now = new Date().toISOString();
	return {
		id,
		username: stringValue(body, 'username', previous?.username ?? `user${id}`),
		fullName: stringValue(body, 'fullName', previous?.fullName ?? ''),
		email: stringValue(body, 'email', previous?.email ?? ''),
		notes: stringValue(body, 'notes', previous?.notes ?? ''),
		admin: booleanValue(body, 'admin', previous?.admin ?? false),
		confirmGuestActions: booleanValue(
			body,
			'confirmGuestActions',
			previous?.confirmGuestActions ?? false
		),
		uid: Math.trunc(numberValue(body, 'uid', previous?.uid ?? 1000 + id)),
		shell: stringValue(body, 'shell', previous?.shell ?? '/usr/sbin/nologin'),
		homeDirectory: stringValue(body, 'homeDirectory', previous?.homeDirectory ?? '/nonexistent'),
		homeDirPerms: Math.trunc(numberValue(body, 'homeDirPerms', previous?.homeDirPerms ?? 493)),
		sshPublicKey: stringValue(body, 'sshPublicKey', previous?.sshPublicKey ?? ''),
		disablePassword: booleanValue(body, 'disablePassword', previous?.disablePassword ?? false),
		locked: booleanValue(body, 'locked', previous?.locked ?? false),
		doasEnabled: booleanValue(body, 'doasEnabled', previous?.doasEnabled ?? false),
		primaryGroupId:
			body.primaryGroupId === null
				? null
				: Math.trunc(numberValue(body, 'primaryGroupId', previous?.primaryGroupId ?? 0)) || null,
		source,
		externallyManaged: previous?.externallyManaged ?? false,
		shared: previous?.shared ?? source === 'local',
		nameTaken: false,
		mappedGroups: previous?.mappedGroups ?? [],
		passkeyEligible: source === 'local' && booleanValue(body, 'admin', previous?.admin ?? false),
		twoFactorEnabled: previous?.twoFactorEnabled ?? false,
		createdAt: previous?.createdAt ?? now,
		updatedAt: now,
		lastLoginTime: previous?.lastLoginTime ?? '',
		groups: previous?.groups ?? []
	};
}

function applyUserGroups(state: DemoStorageState, user: User, body: Record<string, unknown>): void {
	if (!Array.isArray(body.auxGroupIds) && body.primaryGroupId === undefined) return;
	const selected = new Set(numberArray(body.auxGroupIds));
	if (user.primaryGroupId) selected.add(user.primaryGroupId);
	for (const group of state.groups) {
		const members = group.users ?? [];
		group.users = selected.has(group.id)
			? [...members.filter((member) => member.id !== user.id), user]
			: members.filter((member) => member.id !== user.id);
	}
	syncAuthRelationships(state);
}

function nextID(items: Array<{ id: number }>): number {
	return Math.max(0, ...items.map((item) => item.id)) + 1;
}

function nextGuid(prefix: string, items: Array<{ guid: string }>): string {
	return `${prefix}-${items.length + 1}-${Date.now().toString(36)}`;
}

function diskDeviceInfo(device: string, protocol: string) {
	return { name: device, info_name: `/dev/${device}`, type: 'disk', protocol };
}

function ataSmart(device: string, temperature: number, hours: number) {
	return {
		device: diskDeviceInfo(device, 'ATA'),
		passed: true,
		health_known: true,
		checksum_valid: true,
		power_on_hours: hours,
		power_cycle_count: 38,
		temperature,
		smart_capability: 3,
		attributes: [
			{
				page: 0,
				id: 5,
				name: 'Reallocated_Sector_Ct',
				value: 100,
				worst: 100,
				thresh: 10,
				raw_value: 0,
				raw_string: '0',
				state: 0,
				when_failed: '',
				pre_failure: true,
				online: true,
				performance: false,
				error_rate: false,
				event_count: false,
				auto_keep: true
			},
			{
				page: 0,
				id: 194,
				name: 'Temperature_Celsius',
				value: temperature,
				worst: temperature,
				thresh: 0,
				raw_value: temperature,
				raw_string: String(temperature),
				state: 0,
				when_failed: '',
				pre_failure: false,
				online: true,
				performance: false,
				error_rate: false,
				event_count: false,
				auto_keep: true
			}
		]
	};
}

function nvmeSmart(device: string, temperature: number, hours: number, percentageUsed: number) {
	return {
		device: diskDeviceInfo(device, 'NVMe'),
		passed: true,
		health_known: true,
		power_on_hours: hours,
		power_on_hours_exact: String(hours),
		power_cycle_count: 24,
		power_cycle_count_exact: '24',
		temperature,
		criticalWarning: '0x00',
		criticalWarningState: {
			availableSpare: 0,
			temperature: 0,
			deviceReliability: 0,
			readOnly: 0,
			volatileMemoryBackup: 0
		},
		availableSpare: 100,
		availableSpareThreshold: 10,
		percentageUsed,
		dataUnitsRead: 35_812_452,
		dataUnitsReadExact: '35,812,452',
		dataUnitsWritten: 19_384_102,
		dataUnitsWrittenExact: '19,384,102',
		hostReadCommands: 982_224_187,
		hostReadCommandsExact: '982,224,187',
		hostWriteCommands: 442_981_001,
		hostWriteCommandsExact: '442,981,001',
		controllerBusyTime: 481,
		controllerBusyTimeExact: '481',
		unsafeShutdowns: 1,
		unsafeShutdownsExact: '1',
		mediaErrors: 0,
		mediaErrorsExact: '0',
		errorInfoLogEntries: 0,
		errorInfoLogEntriesExact: '0',
		warningCompositeTempTime: 0,
		errorCompositeTempTime: 0,
		temperature1TransitionCnt: 0,
		temperature2TransitionCnt: 0,
		totalTimeForTemperature1: 0,
		totalTimeForTemperature2: 0
	};
}

function createDisks(hostname: string): Disk[] {
	const serialPrefix = hostname.toUpperCase().slice(0, 3);
	return [
		{
			uuid: `${hostname}-nvme0`,
			identityStable: true,
			device: 'nvme0',
			type: 'NVMe',
			usage: 'ZFS',
			size: 2 * TIB,
			model: 'Samsung PM9A3 1.92TB',
			serial: `${serialPrefix}NVME0001`,
			gpt: true,
			smartData: nvmeSmart('nvme0', 38, 8_412, 7),
			wearOut: '93%',
			partitions: [
				{
					uuid: `${hostname}-nvme0p1`,
					name: 'nvme0p1',
					usage: 'ZFS',
					size: 1.86 * TIB
				}
			]
		},
		{
			uuid: `${hostname}-nvme1`,
			identityStable: true,
			device: 'nvme1',
			type: 'NVMe',
			usage: 'ZFS',
			size: 2 * TIB,
			model: 'Samsung PM9A3 1.92TB',
			serial: `${serialPrefix}NVME0002`,
			gpt: true,
			smartData: nvmeSmart('nvme1', 40, 8_397, 8),
			wearOut: '92%',
			partitions: [
				{
					uuid: `${hostname}-nvme1p1`,
					name: 'nvme1p1',
					usage: 'ZFS',
					size: 1.86 * TIB
				}
			]
		},
		{
			uuid: `${hostname}-ada0`,
			identityStable: true,
			device: 'ada0',
			type: 'HDD',
			usage: 'ZFS',
			size: 4 * TIB,
			model: 'Seagate Exos X18',
			serial: `${serialPrefix}EXOS0001`,
			gpt: true,
			smartData: ataSmart('ada0', 34, 12_804),
			wearOut: 'Healthy',
			partitions: [
				{
					uuid: `${hostname}-ada0p1`,
					name: 'ada0p1',
					usage: 'ZFS',
					size: 3.64 * TIB
				}
			]
		},
		{
			uuid: `${hostname}-ada1`,
			identityStable: true,
			device: 'ada1',
			type: 'HDD',
			usage: 'Unused',
			size: 4 * TIB,
			model: 'Seagate Exos X18',
			serial: `${serialPrefix}EXOS0002`,
			gpt: false,
			smartData: ataSmart('ada1', 31, 2_240),
			wearOut: 'Healthy',
			partitions: []
		},
		{
			uuid: `${hostname}-nda0`,
			identityStable: true,
			device: 'nda0',
			type: 'SSD',
			usage: 'Partitions',
			size: 960 * GIB,
			model: 'Micron 5400 PRO',
			serial: `${serialPrefix}MICRON01`,
			gpt: true,
			smartData: ataSmart('nda0', 36, 4_820),
			wearOut: '96%',
			partitions: [
				{
					uuid: `${hostname}-nda0p1`,
					name: 'nda0p1',
					usage: 'FreeBSD UFS',
					size: 200 * GIB
				}
			]
		},
		{
			uuid: `${hostname}-da0`,
			identityStable: true,
			device: 'da0',
			type: 'Virtual',
			usage: 'Unused',
			size: 128 * GIB,
			model: 'VirtIO Block Device',
			serial: `${serialPrefix}VIRT0001`,
			gpt: true,
			smartData: null,
			wearOut: 'N/A',
			partitions: []
		}
	];
}

function property(value: string, type = 'LOCAL'): DemoPoolProperty {
	return { value, source: { type, data: type === 'DEFAULT' ? '-' : value } };
}

function leafVdev(name: string, size: number, allocated: number): DemoPoolVdev {
	return {
		name,
		vdev_type: 'disk',
		guid: `vdev-${name}`,
		path: `/dev/${name}`,
		phys_path: null,
		class: 'normal',
		state: 'ONLINE',
		size,
		free: Math.max(0, size - allocated),
		allocated,
		fragmentation: 0,
		properties: null,
		vdevs: null
	};
}

function createPools(hostname: string): DemoPool[] {
	const atlasSize = 1.86 * TIB;
	const atlasAllocated =
		hostname === 'alia' ? 0.72 * TIB : hostname === 'paul' ? 0.91 * TIB : 0.82 * TIB;
	const vaultSize = 3.64 * TIB;
	const vaultAllocated = hostname === 'alia' ? 1.12 * TIB : 1.48 * TIB;
	return [
		{
			name: 'atlas',
			type: 'zpool',
			state: 'ONLINE',
			size: atlasSize,
			free: atlasSize - atlasAllocated,
			allocated: atlasAllocated,
			fragmentation: 9,
			dedup_ratio: 1,
			pool_guid: `${hostname}-atlas-guid`,
			txg: '284391',
			spa_version: '5000',
			zpl_version: '5',
			properties: {
				ashift: property('12'),
				autoexpand: property('off'),
				autotrim: property('on'),
				comment: property('Primary virtualisation storage')
			},
			vdevs: {
				'mirror-0': {
					name: 'mirror-0',
					vdev_type: 'mirror',
					guid: `${hostname}-atlas-mirror`,
					class: 'normal',
					state: 'ONLINE',
					size: atlasSize,
					free: atlasSize - atlasAllocated,
					allocated: atlasAllocated,
					fragmentation: 9,
					properties: null,
					vdevs: {
						nvme0p1: leafVdev('nvme0p1', atlasSize, atlasAllocated),
						nvme1p1: leafVdev('nvme1p1', atlasSize, atlasAllocated)
					}
				}
			},
			spares: null,
			logs: null,
			l2cache: null,
			special: null,
			dedup: null
		},
		{
			name: 'vault',
			type: 'zpool',
			state: 'ONLINE',
			size: vaultSize,
			free: vaultSize - vaultAllocated,
			allocated: vaultAllocated,
			fragmentation: 4,
			dedup_ratio: 1,
			pool_guid: `${hostname}-vault-guid`,
			txg: '108441',
			spa_version: '5000',
			zpl_version: '5',
			properties: {
				ashift: property('12'),
				autoexpand: property('off'),
				autotrim: property('off'),
				comment: property('Local backup and archive pool')
			},
			vdevs: {
				ada0p1: leafVdev('ada0p1', vaultSize, vaultAllocated)
			},
			spares: null,
			logs: null,
			l2cache: null,
			special: null,
			dedup: null
		}
	];
}

function dataset(
	name: string,
	guid: string,
	type: DatasetType,
	used: number,
	available: number,
	properties: Record<string, string> = {}
): DemoDataset {
	const pool = name.split('/')[0].split('@')[0];
	const isSnapshot = type === 'SNAPSHOT';
	const isVolume = type === 'VOLUME';
	return {
		name,
		guid,
		used,
		pool,
		available,
		mountpoint: isSnapshot ? '-' : isVolume ? '-' : `/${name}`,
		type,
		referenced: Math.max(0, Math.round(used * 0.82)),
		properties: {
			compression: 'zstd',
			compressratio: '1.37x',
			encryption: 'off',
			readonly: 'off',
			...properties
		}
	};
}

function createDatasets(hostname: string): DemoDataset[] {
	const prefix = `demo-${hostname}`;
	return [
		dataset('atlas', `${prefix}-atlas-root`, 'FILESYSTEM', 1.4 * GIB, 1.04 * TIB, {
			mountpoint: '/atlas',
			recordsize: '128K',
			mounted: 'yes'
		}),
		dataset('atlas/apps', `${prefix}-apps`, 'FILESYSTEM', 84 * GIB, 1.04 * TIB, {
			recordsize: '16K',
			mounted: 'yes'
		}),
		dataset('atlas/data', `${prefix}-data`, 'FILESYSTEM', 312 * GIB, 1.04 * TIB, {
			recordsize: '128K',
			mounted: 'yes'
		}),
		dataset('atlas/data/projects', `${prefix}-projects`, 'FILESYSTEM', 118 * GIB, 1.04 * TIB, {
			recordsize: '128K',
			mounted: 'yes'
		}),
		dataset('atlas/media', `${prefix}-media`, 'FILESYSTEM', 226 * GIB, 1.04 * TIB, {
			recordsize: '1M',
			mounted: 'yes'
		}),
		dataset('atlas/volumes', `${prefix}-volumes`, 'FILESYSTEM', 192 * 1024 ** 2, 1.04 * TIB, {
			mounted: 'yes'
		}),
		dataset('vault', `${prefix}-vault-root`, 'FILESYSTEM', 768 * 1024 ** 2, 2.16 * TIB, {
			mountpoint: '/vault',
			mounted: 'yes'
		}),
		dataset('vault/backups', `${prefix}-backups`, 'FILESYSTEM', 1.12 * TIB, 2.16 * TIB, {
			recordsize: '1M',
			mounted: 'yes'
		}),
		dataset('vault/archive', `${prefix}-archive`, 'FILESYSTEM', 188 * GIB, 2.16 * TIB, {
			recordsize: '1M',
			mounted: 'yes'
		}),
		dataset('atlas/volumes/postgres', `${prefix}-zvol-postgres`, 'VOLUME', 64 * GIB, 1.04 * TIB, {
			volsize: String(64 * GIB),
			volblocksize: '16K',
			volmode: 'dev',
			refreservation: 'none'
		}),
		dataset(
			'atlas/volumes/build-cache',
			`${prefix}-zvol-build-cache`,
			'VOLUME',
			96 * GIB,
			1.04 * TIB,
			{
				volsize: String(96 * GIB),
				volblocksize: '16K',
				volmode: 'dev',
				refreservation: 'none'
			}
		),
		dataset(
			'atlas/data@manual-before-upgrade',
			`${prefix}-snap-upgrade`,
			'SNAPSHOT',
			8.4 * GIB,
			0,
			{
				readonly: 'on',
				written: String(8.4 * GIB)
			}
		),
		dataset('atlas/apps@hourly-2026-08-14-1100', `${prefix}-snap-apps`, 'SNAPSHOT', 1.8 * GIB, 0, {
			readonly: 'on',
			written: String(1.8 * GIB)
		}),
		dataset('vault/backups@daily-2026-08-14', `${prefix}-snap-backups`, 'SNAPSHOT', 14.2 * GIB, 0, {
			readonly: 'on',
			written: String(14.2 * GIB)
		})
	];
}

function createUsersAndGroups(): { users: User[]; groups: Group[] } {
	const operators = {
		id: 10,
		name: 'operators',
		notes: 'Infrastructure operators',
		externallyManaged: false
	};
	const media = { id: 11, name: 'media', notes: 'Media library users', externallyManaged: false };
	const users: User[] = [
		{
			id: 1,
			username: 'admin',
			fullName: 'Sylve Administrator',
			email: 'admin@sylve.local',
			notes: 'Demo administrator',
			admin: true,
			confirmGuestActions: false,
			uid: 1001,
			shell: '/bin/sh',
			homeDirectory: '/home/admin',
			homeDirPerms: 493,
			sshPublicKey: '',
			disablePassword: false,
			locked: false,
			doasEnabled: true,
			primaryGroupId: 10,
			source: 'local',
			externallyManaged: false,
			shared: true,
			nameTaken: false,
			mappedGroups: [],
			passkeyEligible: true,
			twoFactorEnabled: false,
			createdAt,
			updatedAt,
			lastLoginTime: '2026-08-14T11:38:00.000Z',
			groups: [operators]
		},
		{
			id: 2,
			username: 'alice',
			fullName: 'Alice Morgan',
			email: 'alice@sylve.local',
			notes: 'Application owner',
			admin: false,
			confirmGuestActions: false,
			uid: 1002,
			shell: '/usr/sbin/nologin',
			homeDirectory: '/nonexistent',
			homeDirPerms: 493,
			sshPublicKey: '',
			disablePassword: false,
			locked: false,
			doasEnabled: false,
			primaryGroupId: 10,
			source: 'local',
			externallyManaged: false,
			shared: true,
			nameTaken: false,
			mappedGroups: [],
			passkeyEligible: false,
			twoFactorEnabled: true,
			createdAt,
			updatedAt,
			lastLoginTime: '2026-08-13T16:14:00.000Z',
			groups: [operators]
		},
		{
			id: 3,
			username: 'media',
			fullName: 'Media Service',
			email: '',
			notes: 'Service account for media workflows',
			admin: false,
			confirmGuestActions: false,
			uid: 1003,
			shell: '/usr/sbin/nologin',
			homeDirectory: '/nonexistent',
			homeDirPerms: 493,
			sshPublicKey: '',
			disablePassword: false,
			locked: false,
			doasEnabled: false,
			primaryGroupId: 11,
			source: 'local',
			externallyManaged: false,
			shared: true,
			nameTaken: false,
			mappedGroups: [],
			passkeyEligible: false,
			twoFactorEnabled: false,
			createdAt,
			updatedAt,
			lastLoginTime: '2026-08-12T09:05:00.000Z',
			groups: [media]
		},
		{
			id: 4,
			username: 'deploy',
			fullName: 'Deployment Operator',
			email: 'deploy@sylve.local',
			notes: 'FreeBSD account imported for deployment work',
			admin: false,
			confirmGuestActions: false,
			uid: 1201,
			shell: '/bin/sh',
			homeDirectory: '/home/deploy',
			homeDirPerms: 493,
			sshPublicKey: 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDemoKey sylve-demo',
			disablePassword: true,
			locked: false,
			doasEnabled: true,
			primaryGroupId: 10,
			source: 'pam',
			externallyManaged: false,
			shared: false,
			nameTaken: false,
			mappedGroups: [],
			passkeyEligible: false,
			twoFactorEnabled: false,
			createdAt,
			updatedAt,
			lastLoginTime: '2026-08-14T10:22:00.000Z',
			groups: [operators]
		}
	];
	const groups: Group[] = [
		{ ...operators, createdAt, updatedAt, users: [users[0], users[1], users[3]] },
		{ ...media, createdAt, updatedAt, users: [users[2]] }
	];
	return { users, groups };
}

function createFiles(hostname: string): Record<string, DemoFileEntry> {
	const file = (id: string, size: number, date: string): DemoFileEntry => ({
		id,
		date,
		type: 'file',
		size
	});
	const folder = (id: string, date: string): DemoFileEntry => ({
		id,
		date,
		type: 'folder',
		lazy: true
	});
	return {
		'/atlas': folder('/atlas', '2026-04-18T08:30:00.000Z'),
		'/vault': folder('/vault', '2026-04-18T08:32:00.000Z'),
		'/tmp': folder('/tmp', '2026-08-14T05:00:00.000Z'),
		'/atlas/apps': folder('/atlas/apps', '2026-04-20T10:20:00.000Z'),
		'/atlas/data': folder('/atlas/data', '2026-04-19T08:14:00.000Z'),
		'/atlas/media': folder('/atlas/media', '2026-05-01T12:00:00.000Z'),
		'/atlas/volumes': folder('/atlas/volumes', '2026-04-22T06:40:00.000Z'),
		'/atlas/data/projects': folder('/atlas/data/projects', '2026-06-02T14:10:00.000Z'),
		'/atlas/data/incoming': folder('/atlas/data/incoming', '2026-08-13T17:50:00.000Z'),
		'/atlas/data/README.md': file('/atlas/data/README.md', 4_862, '2026-08-14T08:30:00.000Z'),
		'/atlas/data/inventory.csv': file(
			'/atlas/data/inventory.csv',
			186_420,
			'2026-08-14T09:12:00.000Z'
		),
		'/atlas/data/projects/sylve': folder('/atlas/data/projects/sylve', '2026-07-12T07:35:00.000Z'),
		'/atlas/data/projects/release-notes.md': file(
			'/atlas/data/projects/release-notes.md',
			18_904,
			'2026-08-13T11:42:00.000Z'
		),
		'/atlas/media/library': folder('/atlas/media/library', '2026-05-01T12:02:00.000Z'),
		'/atlas/media/cover.jpg': file('/atlas/media/cover.jpg', 842_221, '2026-08-10T18:42:00.000Z'),
		'/vault/backups': folder('/vault/backups', '2026-04-21T01:00:00.000Z'),
		'/vault/archive': folder('/vault/archive', '2026-05-11T07:15:00.000Z'),
		'/vault/backups/latest.txt': file('/vault/backups/latest.txt', 128, '2026-08-14T02:00:00.000Z'),
		[`/tmp/${hostname}-diagnostics.txt`]: file(
			`/tmp/${hostname}-diagnostics.txt`,
			32_842,
			'2026-08-14T10:45:00.000Z'
		)
	};
}

function createSmartTest(device: string, protocol: string): Record<string, unknown> {
	return {
		device,
		capabilities: {
			protocol,
			scope: protocol === 'NVMe' ? 'controller' : 'device',
			namespace_id: protocol === 'NVMe' ? 1 : 0,
			supported: true,
			single_operation: true,
			execution_support_known: true,
			offline: true,
			default: true,
			short: true,
			extended: true,
			conveyance: protocol !== 'NVMe',
			selective: protocol !== 'NVMe',
			short_captive: false,
			extended_captive: false,
			conveyance_captive: false,
			selective_captive: false,
			abort: true,
			result_log: true,
			progress: true,
			offline_duration_minutes: 2,
			short_duration_minutes: 3,
			extended_duration_minutes: protocol === 'NVMe' ? 18 : 310,
			conveyance_duration_minutes: protocol === 'NVMe' ? 0 : 5
		},
		status: {
			protocol,
			namespace_id: protocol === 'NVMe' ? 1 : 0,
			state: 'idle',
			execution_status: 'Completed without error',
			type: 'short',
			running: false,
			progress_pct: 100,
			progress_known: true,
			remaining_pct: 0,
			remaining_known: true,
			estimated_duration_minutes: 3,
			offline_collection_status: 'idle',
			offline_collection_running: false,
			checksum_valid: true,
			results: [
				{
					protocol,
					type: 'short',
					mode: 'background',
					status: 'completed',
					outcome: 'passed',
					remaining_pct: 0,
					lifetime_hours: 8_412,
					lifetime_hours_exact: '8,412',
					lba: 0,
					lba_exact: '0',
					lba_valid: false,
					nsid: protocol === 'NVMe' ? 1 : 0,
					nsid_valid: protocol === 'NVMe',
					segment_num: 0,
					sense_key: 0,
					asc: 0,
					ascq: 0,
					status_code_type: 0,
					status_code_type_valid: false,
					status_code: 0,
					status_code_valid: false,
					checkpoint: 0,
					parameter_code: 0,
					vendor_specific: 0,
					started_at: '2026-08-13T03:30:00.000Z'
				}
			]
		}
	};
}

function seedStorageState(hostname: string): DemoStorageState {
	const disks = createDisks(hostname);
	const pools = createPools(hostname);
	const datasets = createDatasets(hostname);
	const { users, groups } = createUsersAndGroups();
	const postgresVolume = datasets.find((item) => item.name === 'atlas/volumes/postgres')!;
	const apps = datasets.find((item) => item.name === 'atlas/apps')!;
	const mediaDataset = datasets.find((item) => item.name === 'atlas/media')!;
	const backups = datasets.find((item) => item.name === 'vault/backups')!;
	const iscsiTargetName = `iqn.2026-04.io.sylve:${hostname.toLowerCase()}.postgres`;
	const smartTests = Object.fromEntries(
		disks
			.filter((disk) => disk.smartData)
			.map((disk) => [
				disk.device,
				createSmartTest(disk.device, disk.type === 'NVMe' ? 'NVMe' : 'ATA')
			])
	);
	const now = Date.now();
	const scrubRuns: PoolScrubRun[] = [
		{
			id: 1,
			poolGuid: pools[0].pool_guid,
			poolName: pools[0].name,
			source: 'scheduled',
			scheduleId: 1,
			scheduledFor: new Date(now - 10_000).toISOString(),
			requestedAt: new Date(now - 10_000).toISOString(),
			startedAt: new Date(now - 10_000).toISOString(),
			completedAt: null,
			status: 'running',
			error: '',
			progressPct: 33,
			progressKnown: true,
			errors: '0',
			repairedBytes: '0',
			examinedBytes: String(Math.floor(pools[0].size / 3)),
			issuedBytes: String(Math.floor(pools[0].size / 3)),
			totalBytes: String(pools[0].size)
		},
		...(['passed', 'failed', 'cancelled', 'unknown'] as const).map((status, index) => ({
			id: index + 2,
			poolGuid: pools[0].pool_guid,
			poolName: pools[0].name,
			source: 'manual' as const,
			scheduleId: null,
			scheduledFor: null,
			requestedAt: new Date(now - (index + 1) * 86400_000 - 7200_000).toISOString(),
			startedAt: new Date(now - (index + 1) * 86400_000 - 7200_000).toISOString(),
			completedAt: new Date(now - (index + 1) * 86400_000).toISOString(),
			status,
			error:
				status === 'failed'
					? 'scrub completed with 2 errors'
					: status === 'unknown'
						? 'scrub scan was replaced by a resilver'
						: '',
			progressPct: status === 'passed' || status === 'failed' ? 100 : -1,
			progressKnown: status === 'passed' || status === 'failed',
			errors: status === 'unknown' ? null : status === 'failed' ? '2' : '0',
			repairedBytes: status === 'unknown' ? null : status === 'failed' ? '4096' : '0',
			examinedBytes: status === 'unknown' ? null : String(pools[0].size),
			issuedBytes: status === 'unknown' ? null : String(pools[0].size),
			totalBytes: String(pools[0].size)
		}))
	];
	return {
		services: [...defaultServices],
		usablePools: pools.map((pool) => pool.name),
		disks,
		smartTests,
		smartSchedules: [
			{
				id: 1,
				diskKey: `${hostname}-nvme0`,
				device: 'nvme0',
				model: 'Samsung PM9A3 1.92TB',
				serial: `${hostname.toUpperCase().slice(0, 3)}NVME0001`,
				testType: 'short',
				cronExpr: '0 3 * * 0',
				enabled: true,
				queuedAt: null,
				lastRunAt: '2026-08-10T03:00:00.000Z',
				nextRunAt: '2026-08-17T03:00:00.000Z',
				lastStatus: 'passed',
				lastError: '',
				progressPct: 100,
				progressKnown: true,
				estimatedMinutes: 3
			},
			{
				id: 2,
				diskKey: `${hostname}-ada0`,
				device: 'ada0',
				model: 'Seagate Exos X18',
				serial: `${hostname.toUpperCase().slice(0, 3)}EXOS0001`,
				testType: 'extended',
				cronExpr: '30 2 1 * *',
				enabled: true,
				queuedAt: null,
				lastRunAt: '2026-08-01T02:30:00.000Z',
				nextRunAt: '2026-09-01T02:30:00.000Z',
				lastStatus: 'passed',
				lastError: '',
				progressPct: 100,
				progressKnown: true,
				estimatedMinutes: 310
			}
		],
		scrubRuns,
		scrubCooldowns: Object.fromEntries(
			scrubRuns
				.filter(
					(run) =>
						run.startedAt &&
						run.completedAt &&
						['passed', 'failed', 'cancelled'].includes(run.status)
				)
				.sort((a, b) => Date.parse(a.completedAt!) - Date.parse(b.completedAt!))
				.map((run) => [run.poolGuid, run.completedAt!])
		),
		scrubSchedules: [
			{
				id: 1,
				poolGuid: pools[0].pool_guid,
				poolName: pools[0].name,
				cronExpr: '0 3 1 * *',
				enabled: true,
				active: true,
				queuedAt: null,
				lastRunAt: scrubRuns[0].requestedAt,
				nextRunAt: new Date(now + 7 * 86400_000).toISOString(),
				lastStatus: 'running',
				lastError: '',
				progressPct: 33,
				progressKnown: true
			},
			{
				id: 2,
				poolGuid: pools[1].pool_guid,
				poolName: pools[1].name,
				cronExpr: '0 3 * * 0',
				enabled: true,
				active: false,
				queuedAt: new Date(now).toISOString(),
				lastRunAt: null,
				nextRunAt: new Date(now + 7 * 86400_000).toISOString(),
				lastStatus: 'queued',
				lastError: '',
				progressPct: -1,
				progressKnown: false
			},
			{
				id: 3,
				poolGuid: '999999999999',
				poolName: 'retired-backups',
				cronExpr: '0 3 1 * *',
				enabled: false,
				active: false,
				queuedAt: null,
				lastRunAt: null,
				nextRunAt: null,
				lastStatus: 'idle',
				lastError: 'pool is no longer managed by Sylve',
				progressPct: -1,
				progressKnown: false
			},
			{
				id: 4,
				poolGuid: pools[0].pool_guid,
				poolName: pools[0].name,
				cronExpr: '0 3 * * 0',
				enabled: true,
				active: true,
				queuedAt: new Date(now).toISOString(),
				lastRunAt: null,
				nextRunAt: new Date(now + 7 * 86400_000).toISOString(),
				lastStatus: 'queued',
				lastError: '',
				progressPct: -1,
				progressKnown: false
			}
		],
		pools,
		datasets,
		periodicSnapshots: [
			{
				id: 1,
				guid: apps.guid,
				prefix: 'hourly',
				recursive: true,
				interval: 3600,
				cronExpr: '0 * * * *',
				pool: 'atlas',
				keepHourly: 24,
				keepDaily: 7,
				keepWeekly: 4,
				createdAt: '2026-06-12T07:00:00.000Z',
				lastRunAt: '2026-08-14T11:00:00.000Z',
				lastExecutedAt: '2026-08-14T11:00:03.000Z'
			},
			{
				id: 2,
				guid: backups.guid,
				prefix: 'daily',
				recursive: false,
				interval: 86400,
				cronExpr: '15 2 * * *',
				pool: 'vault',
				keepLast: 14,
				maxAgeDays: 30,
				createdAt: '2026-05-01T02:15:00.000Z',
				lastRunAt: '2026-08-14T02:15:00.000Z',
				lastExecutedAt: '2026-08-14T02:15:04.000Z'
			}
		],
		files: createFiles(hostname),
		sambaConfig: {
			id: 1,
			unixCharset: 'UTF-8',
			workgroup: 'SYLVE',
			serverString: `Sylve storage on ${hostname}`,
			interfaces: 'vm-production,bridge-lab',
			bindInterfacesOnly: true,
			appleExtensions: true,
			advertiseMdns: true,
			extraGlobalConfig: ''
		},
		nfsConfig: {
			protocol: 'v3v4',
			v4MaxVersion: '4.2',
			numericIds: false,
			udp: false,
			allowNonroot: false,
			bindAddresses: [],
			mountdPort: 0,
			minThreads: 0,
			maxThreads: 0,
			kerberosPrincipal: ''
		},
		nfsShares: [
			{
				id: 1,
				dataset: mediaDataset.guid,
				description: 'Media library for the living room players',
				enabled: true,
				readOnly: true,
				everyone: false,
				clients: ['192.168.1.0/24'],
				maprootUser: '',
				maprootGroup: '',
				mapallUser: '',
				mapallGroup: '',
				allDirs: false,
				security: ['sys'],
				datasetName: mediaDataset.name,
				mountpoint: mediaDataset.mountpoint,
				createdAt,
				updatedAt
			},
			{
				id: 2,
				dataset: backups.guid,
				description: 'Nightly backups from the build servers',
				enabled: true,
				readOnly: false,
				everyone: false,
				clients: ['10.0.20.11', '10.0.20.12', '10.0.20.13'],
				maprootUser: '',
				maprootGroup: '',
				mapallUser: 'nobody',
				mapallGroup: 'nogroup',
				allDirs: true,
				security: ['sys'],
				datasetName: backups.name,
				mountpoint: backups.mountpoint,
				createdAt,
				updatedAt
			},
			{
				id: 3,
				dataset: apps.guid,
				description: '',
				enabled: false,
				readOnly: true,
				everyone: true,
				clients: [],
				maprootUser: '',
				maprootGroup: '',
				mapallUser: '',
				mapallGroup: '',
				allDirs: false,
				security: ['sys'],
				datasetName: apps.name,
				mountpoint: apps.mountpoint,
				createdAt,
				updatedAt
			}
		],
		sambaShares: [
			{
				id: 1,
				name: 'apps',
				dataset: apps.guid,
				enabled: true,
				permissions: {
					read: {
						users: [],
						groups: [{ id: groups[1].id, name: groups[1].name }],
						directory: []
					},
					write: {
						users: [{ id: users[3].id, username: users[3].username }],
						groups: [{ id: groups[0].id, name: groups[0].name }],
						directory: [demoDirectoryPrincipals[2]]
					}
				},
				guest: { enabled: false, writeable: false },
				createMask: '0664',
				directoryMask: '0775',
				timeMachine: false,
				timeMachineMaxSize: 0,
				auditEnabled: true,
				auditRetentionDays: 70,
				auditedOperations: ['create_file', 'mkdirat', 'renameat', 'unlinkat'],
				extraShareConfig: '',
				createdAt,
				updatedAt,
				datasetName: '',
				mountpoint: ''
			},
			{
				id: 2,
				name: 'media',
				dataset: mediaDataset.guid,
				enabled: true,
				permissions: {
					read: { users: [], groups: [], directory: [] },
					write: { users: [], groups: [], directory: [] }
				},
				guest: { enabled: true, writeable: false },
				createMask: '0664',
				directoryMask: '0775',
				timeMachine: true,
				timeMachineMaxSize: 500,
				auditEnabled: true,
				auditRetentionDays: 70,
				auditedOperations: ['create_file', 'renameat', 'unlinkat'],
				extraShareConfig: '',
				createdAt,
				updatedAt,
				datasetName: '',
				mountpoint: ''
			}
		],
		sambaAuditRows: [
			{
				id: 1,
				share: 'apps',
				user: 'deploy',
				client: 'build-01',
				ip: '192.0.2.24',
				result: 'ok',
				action: 'create_file',
				path: '/atlas/apps/releases/0.3.0.txt',
				target: '',
				createdAt: '2026-08-14T11:32:14.000Z'
			},
			{
				id: 2,
				share: 'apps',
				user: 'deploy',
				client: 'build-01',
				ip: '192.0.2.24',
				result: 'ok',
				action: 'renameat',
				path: '/atlas/apps/releases/candidate.txt',
				target: '/atlas/apps/releases/0.3.0.txt',
				createdAt: '2026-08-14T11:31:58.000Z'
			},
			{
				id: 3,
				share: 'apps',
				user: 'deploy',
				client: 'build-01',
				ip: '192.0.2.24',
				result: 'ok',
				action: 'write',
				path: '/atlas/apps/releases/candidate.txt',
				target: '',
				occurrences: 3,
				createdAt: '2026-08-14T11:31:40.000Z'
			},
			{
				id: 4,
				share: 'apps',
				user: 'deploy',
				client: 'build-01',
				ip: '192.0.2.24',
				result: 'ok',
				action: 'connect',
				path: '/atlas/apps',
				target: '',
				createdAt: '2026-08-14T11:30:02.000Z'
			},
			{
				id: 5,
				share: 'media',
				user: 'nobody',
				client: 'living-room',
				ip: '192.0.2.41',
				result: 'ok',
				action: 'mkdirat',
				path: '/atlas/media/library/documentaries',
				target: '',
				createdAt: '2026-08-14T10:48:22.000Z'
			},
			{
				id: 6,
				share: 'media',
				user: 'nobody',
				client: 'living-room',
				ip: '192.0.2.41',
				result: 'fail',
				action: 'unlinkat',
				path: '/atlas/media/library/locked.mkv',
				target: '',
				createdAt: '2026-08-14T10:47:51.000Z'
			},
			{
				id: 7,
				share: 'media',
				user: 'nobody',
				client: 'living-room',
				ip: '192.0.2.41',
				result: 'ok',
				action: 'unlinkat',
				path: '/atlas/media/incoming/duplicate.mkv',
				target: '',
				createdAt: '2026-08-14T09:15:03.000Z'
			}
		],
		users,
		groups,
		passkeys: {
			1: [
				{
					id: 1,
					userId: 1,
					credentialId: 'demo-admin-macbook-passkey',
					label: 'Admin MacBook',
					createdAt: '2026-07-18T06:40:00.000Z',
					updatedAt: '2026-07-18T06:40:00.000Z'
				}
			]
		},
		pendingPasskeyUser: {},
		iscsiTargets: [
			{
				id: 1,
				targetName: iscsiTargetName,
				alias: 'PostgreSQL primary',
				authMethod: 'CHAP',
				chapName: 'postgres-node',
				chapSecret: 'demo-chap-secret',
				mutualChapName: '',
				mutualChapSecret: '',
				portals: [
					{
						id: 1,
						targetId: 1,
						address: '10.20.0.10',
						port: 3260,
						createdAt,
						updatedAt
					}
				],
				luns: [
					{
						id: 1,
						targetId: 1,
						lunNumber: 0,
						zvol: postgresVolume.name,
						createdAt,
						updatedAt
					}
				],
				createdAt,
				updatedAt
			}
		],
		targetSessions: { [iscsiTargetName]: 2 },
		iscsiInitiators: [
			{
				id: 1,
				nickname: 'offsite-backup',
				targetAddress: '10.40.0.12:3260',
				targetName: 'iqn.2026-02.io.sylve:backup.vault',
				initiatorName: `iqn.2026-04.io.sylve:${hostname}`,
				authMethod: 'CHAP',
				chapName: 'sylve-backup',
				chapSecret: 'demo-backup-key1',
				tgtChapName: '',
				tgtChapSecret: '',
				createdAt,
				updatedAt
			}
		],
		iscsiStatus: {
			'iqn.2026-02.io.sylve:backup.vault': 'Connected'
		},
		iscsiExtraConfig: ''
	};
}

function stateFor(hostname: string): DemoStorageState {
	let state = storageStates.get(hostname);
	if (!state) {
		state = seedStorageState(hostname);
		storageStates.set(hostname, state);
	}
	return state;
}

function normalizePath(path: string): string {
	if (!path || path === '/') return '/';
	return `/${path.split('/').filter(Boolean).join('/')}`;
}

function parentPath(path: string): string {
	const normalized = normalizePath(path);
	const index = normalized.lastIndexOf('/');
	return index <= 0 ? '/' : normalized.slice(0, index);
}

function baseName(path: string): string {
	return normalizePath(path).split('/').filter(Boolean).pop() ?? '';
}

function joinPath(parent: string, name: string): string {
	const normalizedParent = normalizePath(parent);
	return normalizedParent === '/' ? `/${name}` : `${normalizedParent}/${name}`;
}

function directoryEntries(state: DemoStorageState, directory: string): DemoFileEntry[] {
	const normalized = normalizePath(directory);
	return Object.values(state.files)
		.filter((entry) => parentPath(entry.id) === normalized)
		.map(demoFileDetails)
		.sort((left, right) => {
			if (left.type !== right.type) return left.type === 'folder' ? -1 : 1;
			return left.id.localeCompare(right.id);
		});
}

function deleteFileTree(state: DemoStorageState, path: string): void {
	const normalized = normalizePath(path);
	for (const key of Object.keys(state.files)) {
		if (key === normalized || key.startsWith(`${normalized}/`)) delete state.files[key];
	}
}

function moveFileTree(
	state: DemoStorageState,
	source: string,
	destination: string,
	copy: boolean
): void {
	const normalizedSource = normalizePath(source);
	const targetRoot = joinPath(destination, baseName(normalizedSource));
	const matches = Object.entries(state.files).filter(
		([key]) => key === normalizedSource || key.startsWith(`${normalizedSource}/`)
	);
	for (const [key, entry] of matches) {
		const nextPath = `${targetRoot}${key.slice(normalizedSource.length)}`;
		state.files[nextPath] = {
			...entry,
			id: nextPath,
			date: new Date().toISOString()
		};
	}
	if (!copy) deleteFileTree(state, normalizedSource);
}

function renameFileTree(state: DemoStorageState, source: string, destination: string): void {
	const normalizedSource = normalizePath(source);
	const normalizedDestination = normalizePath(destination);
	const matches = Object.entries(state.files).filter(
		([key]) => key === normalizedSource || key.startsWith(`${normalizedSource}/`)
	);
	const renamed = matches.map(([key, entry]) => {
		const nextPath = `${normalizedDestination}${key.slice(normalizedSource.length)}`;
		return [
			nextPath,
			{
				...entry,
				id: nextPath,
				date: new Date().toISOString()
			}
		] as const;
	});

	deleteFileTree(state, normalizedSource);
	for (const [nextPath, entry] of renamed) state.files[nextPath] = entry;
}

function updateDiskUsage(state: DemoStorageState): void {
	const usedDevices = new Set<string>();
	const collect = (vdevs: Record<string, DemoPoolVdev> | null | undefined) => {
		for (const vdev of Object.values(vdevs ?? {})) {
			if (vdev.vdevs) collect(vdev.vdevs);
			else usedDevices.add(vdev.name);
		}
	};
	for (const pool of state.pools) {
		collect(pool.vdevs);
		collect(pool.spares);
	}
	for (const disk of state.disks) {
		const diskUsed = usedDevices.has(disk.device);
		let partitionUsed = false;
		for (const partition of disk.partitions) {
			const used = usedDevices.has(partition.name);
			if (used) {
				partition.usage = 'ZFS';
				partitionUsed = true;
			} else if (partition.usage === 'ZFS') {
				partition.usage = 'Unused';
			}
		}
		disk.usage =
			diskUsed || partitionUsed ? 'ZFS' : disk.partitions.length > 0 ? 'Partitions' : 'Unused';
	}
}

function replaceVdevName(
	vdevs: Record<string, DemoPoolVdev> | null | undefined,
	oldName: string,
	newName: string,
	size: number
): boolean {
	if (!vdevs) return false;
	for (const [key, vdev] of Object.entries(vdevs)) {
		if (vdev.name === oldName) {
			const replacement = leafVdev(newName, size, vdev.allocated);
			delete vdevs[key];
			vdevs[newName] = replacement;
			return true;
		}
		if (replaceVdevName(vdev.vdevs, oldName, newName, size)) return true;
	}
	return false;
}

function detachVdev(vdevs: Record<string, DemoPoolVdev> | null | undefined, name: string): boolean {
	if (!vdevs) return false;
	for (const [key, vdev] of Object.entries(vdevs)) {
		if (vdev.name === name) {
			delete vdevs[key];
			return true;
		}
		if (detachVdev(vdev.vdevs, name)) return true;
	}
	return false;
}

function poolStatus(pool: DemoPool, scrub?: PoolScrubRun) {
	const statusVdev = (vdev: DemoPoolVdev): Record<string, unknown> => ({
		name: vdev.name,
		vdev_type: vdev.vdev_type,
		guid: vdev.guid,
		path: vdev.path ?? null,
		class: vdev.class,
		state: vdev.state,
		alloc_space: String(vdev.allocated),
		total_space: String(vdev.size),
		def_space: String(vdev.free),
		rep_dev_size: '0',
		read_errors: '0',
		write_errors: '0',
		checksum_errors: '0',
		properties: null,
		vdevs: vdev.vdevs
			? Object.fromEntries(
					Object.entries(vdev.vdevs).map(([key, child]) => [key, statusVdev(child)])
				)
			: null
	});
	return {
		name: pool.name,
		state: pool.state,
		pool_guid: pool.pool_guid,
		txg: pool.txg,
		spa_version: pool.spa_version,
		zpl_version: pool.zpl_version,
		status: 'All devices are healthy.',
		action: 'No action is required.',
		scan_stats:
			scrub && scrub.startedAt
				? {
						function: 'SCRUB',
						state: isPoolScrubActive(scrub.status)
							? 'SCANNING'
							: scrub.status === 'cancelled'
								? 'CANCELED'
								: 'FINISHED',
						start_time: String(Math.floor(Date.parse(scrub.startedAt) / 1000)),
						end_time: scrub.completedAt
							? String(Math.floor(Date.parse(scrub.completedAt) / 1000))
							: '0',
						to_examine: String(pool.size),
						examined: scrub.examinedBytes ?? '0',
						skipped: '0',
						processed: scrub.repairedBytes ?? '0',
						errors: scrub.errors ?? '0',
						bytes_per_scan: String(420 * 1024 ** 2),
						pass_start: '0',
						scrub_pause: scrub.status === 'paused' ? String(Math.floor(Date.now() / 1000)) : '0',
						scrub_spent_paused: '0',
						issued_bytes_per_scan: String(420 * 1024 ** 2),
						issued: scrub.issuedBytes ?? '0'
					}
				: null,
		vdevs: Object.fromEntries(
			Object.entries(pool.vdevs).map(([key, vdev]) => [key, statusVdev(vdev)])
		),
		logs: null,
		spares: pool.spares
			? Object.fromEntries(
					Object.entries(pool.spares).map(([key, vdev]) => [key, statusVdev(vdev)])
				)
			: null,
		l2cache: null,
		special: null,
		dedup: null
	};
}

function demoScrubSkipReason(
	state: DemoStorageState,
	guid: string,
	due: string,
	now: number
): string {
	if (state.scrubRuns.some((run) => run.poolGuid === guid && isPoolScrubActive(run.status))) {
		return 'Scheduled occurrence skipped because another scrub is active or starting on this pool.';
	}
	const completedAt = state.scrubCooldowns[guid];
	if (completedAt) {
		const until = Date.parse(completedAt) + 24 * 3600_000;
		if (now < until || Date.parse(due) < until) {
			return `Scheduled occurrence skipped by the 24-hour minimum gap after scrub completion at ${completedAt} (UTC).`;
		}
	}
	return '';
}

function trimDemoScrubHistory(state: DemoStorageState, guid: string) {
	let completed = 0;
	state.scrubRuns = state.scrubRuns.filter((run) => {
		if (run.poolGuid !== guid || isPoolScrubActive(run.status)) return true;
		completed++;
		return completed <= 64;
	});
}

function skipDemoScrub(
	state: DemoStorageState,
	schedule: PoolScrubSchedule,
	due: string,
	now: number,
	reason: string
) {
	state.scrubRuns.unshift({
		id: Math.max(0, ...state.scrubRuns.map((run) => run.id)) + 1,
		poolGuid: schedule.poolGuid,
		poolName: schedule.poolName,
		source: 'scheduled',
		scheduleId: schedule.id,
		scheduledFor: due,
		requestedAt: new Date(now).toISOString(),
		startedAt: null,
		completedAt: new Date(now).toISOString(),
		status: 'skipped',
		error: reason,
		progressPct: -1,
		progressKnown: false,
		errors: null,
		repairedBytes: null,
		examinedBytes: null,
		issuedBytes: null,
		totalBytes: null
	});
	trimDemoScrubHistory(state, schedule.poolGuid);
	if (!isPoolScrubActive(schedule.lastStatus)) {
		schedule.lastStatus = 'skipped';
		schedule.queuedAt = null;
		schedule.lastError = reason;
		schedule.progressPct = -1;
		schedule.progressKnown = false;
	}
}

function skipRedundantDemoScrubs(state: DemoStorageState, now: number) {
	for (const schedule of state.scrubSchedules) {
		if (!schedule.enabled || schedule.lastStatus !== 'queued' || !schedule.queuedAt) continue;
		const reason = demoScrubSkipReason(state, schedule.poolGuid, schedule.queuedAt, now);
		if (reason) skipDemoScrub(state, schedule, schedule.queuedAt, now, reason);
	}
}

function startDemoScrub(state: DemoStorageState, pool: DemoPool, schedule?: PoolScrubSchedule) {
	const now = new Date().toISOString();
	state.scrubRuns.unshift({
		id: Math.max(0, ...state.scrubRuns.map((run) => run.id)) + 1,
		poolGuid: pool.pool_guid,
		poolName: pool.name,
		source: schedule ? 'scheduled' : 'manual',
		scheduleId: schedule?.id ?? null,
		scheduledFor: schedule?.queuedAt ?? null,
		requestedAt: now,
		startedAt: now,
		completedAt: null,
		status: 'running',
		error: '',
		progressPct: 0,
		progressKnown: true,
		errors: '0',
		repairedBytes: '0',
		examinedBytes: '0',
		issuedBytes: '0',
		totalBytes: String(pool.size)
	});
	if (schedule) {
		schedule.queuedAt = null;
		schedule.lastRunAt = now;
		schedule.lastStatus = 'running';
		schedule.lastError = '';
	}
	for (const candidate of state.scrubSchedules) {
		if (candidate.poolGuid === pool.pool_guid) candidate.active = true;
	}
}

// Demo scans finish in 30 seconds, with a short externally-paused phase. This
// never runs native ZFS commands and does not represent real scrub durations.
function advanceDemoScrubs(state: DemoStorageState) {
	const now = Date.now();
	for (const run of state.scrubRuns.filter((run) => isPoolScrubActive(run.status))) {
		const elapsed = now - Date.parse(run.startedAt || run.requestedAt);
		run.progressPct = Math.min(100, Math.floor(elapsed / 300));
		run.examinedBytes = run.issuedBytes = String(
			Math.floor((Number(run.totalBytes) * run.progressPct) / 100)
		);
		if (elapsed >= 30_000) {
			run.status = run.poolName === 'vault' ? 'failed' : 'passed';
			run.completedAt = new Date(
				Date.parse(run.startedAt || run.requestedAt) + 30_000
			).toISOString();
			run.errors = run.status === 'failed' ? '2' : '0';
			run.repairedBytes = run.status === 'failed' ? '4096' : '0';
			run.error = run.status === 'failed' ? 'scrub completed with 2 errors' : '';
			state.scrubCooldowns[run.poolGuid] = run.completedAt;
			trimDemoScrubHistory(state, run.poolGuid);
		} else {
			run.status = elapsed >= 12_000 && elapsed < 18_000 ? 'paused' : 'running';
		}
		const schedule = state.scrubSchedules.find((candidate) => candidate.id === run.scheduleId);
		if (schedule) {
			schedule.lastStatus = run.status;
			schedule.progressPct = run.progressPct;
			schedule.progressKnown = run.progressKnown;
			schedule.lastError = run.error;
		}
	}
	skipRedundantDemoScrubs(state, now);
	for (const schedule of state.scrubSchedules) {
		schedule.active = state.scrubRuns.some(
			(run) => run.poolGuid === schedule.poolGuid && isPoolScrubActive(run.status)
		);
		if (schedule.enabled && schedule.nextRunAt && Date.parse(schedule.nextRunAt) <= now) {
			const due = schedule.nextRunAt;
			const reason = demoScrubSkipReason(state, schedule.poolGuid, due, now);
			if (reason) {
				skipDemoScrub(state, schedule, due, now, reason);
			} else if (schedule.lastStatus !== 'queued') {
				schedule.lastStatus = 'queued';
				schedule.queuedAt = due;
				schedule.lastError = '';
				schedule.progressPct = -1;
				schedule.progressKnown = false;
			}
			schedule.nextRunAt = new Date(now + 60_000).toISOString();
		}
	}
	if (!state.scrubRuns.some((run) => run.source === 'scheduled' && isPoolScrubActive(run.status))) {
		const next = state.scrubSchedules
			.filter(
				(schedule) => schedule.enabled && schedule.lastStatus === 'queued' && !schedule.active
			)
			.sort(
				(a, b) =>
					(a.queuedAt ? Date.parse(a.queuedAt) : 0) - (b.queuedAt ? Date.parse(b.queuedAt) : 0) ||
					a.id - b.id
			)[0];
		const pool =
			next &&
			state.pools.find(
				(candidate) =>
					candidate.pool_guid === next.poolGuid && state.usablePools.includes(candidate.name)
			);
		if (next && pool) {
			startDemoScrub(state, pool, next);
			skipRedundantDemoScrubs(state, now);
		}
	}
}

function dashboardSnapshot(state: DemoStorageState) {
	const now = Date.now();
	return {
		pools: state.pools.map((pool, index) => ({
			guid: pool.pool_guid,
			name: pool.name,
			state: pool.state,
			size: pool.size,
			allocated: pool.allocated,
			free: pool.free,
			fragmentation: pool.fragmentation,
			dedupRatio: pool.dedup_ratio,
			statusAvailable: true,
			status: 'All devices are healthy.',
			action: 'No action is required.',
			errors: { read: 0, write: 0, checksum: 0, scan: 0 },
			scan: state.scrubRuns.some(
				(run) => run.poolGuid === pool.pool_guid && isPoolScrubActive(run.status)
			)
				? {
						function: 'SCRUB',
						state: 'SCANNING',
						startTime: new Date(now - 180_000).toISOString(),
						endTime: '',
						examined: pool.size * 0.31,
						toExamine: pool.size,
						issued: pool.size * 0.31,
						processed: pool.size * 0.31,
						errors: 0,
						progressPercent: 31
					}
				: null,
			topology: {
				dataVdevs: Object.keys(pool.vdevs).length,
				disks: pool.name === 'atlas' ? 2 : 1,
				logs: 0,
				cache: 0,
				spares: Object.keys(pool.spares ?? {}).length,
				special: 0,
				dedup: 0
			},
			io: {
				sampledAt: now,
				intervalSeconds: 10,
				valid: true,
				latencyAvailable: true,
				readIOPS: 820 + index * 110,
				writeIOPS: 410 + index * 70,
				readBytesPerSecond: (92 + index * 18) * 1024 ** 2,
				writeBytesPerSecond: (48 + index * 12) * 1024 ** 2,
				readLatencyNanos: 420_000 + index * 90_000,
				writeLatencyNanos: 710_000 + index * 120_000
			}
		})),
		arc: {
			id: Math.floor(now / 10_000),
			time: now,
			size: 18.4 * GIB,
			targetSize: 24 * GIB,
			minSize: 2 * GIB,
			maxSize: 32 * GIB,
			dataSize: 14.8 * GIB,
			metadataSize: 2.7 * GIB,
			otherSize: 0.9 * GIB,
			headerSize: 320 * 1024 ** 2,
			compressedSize: 14.1 * GIB,
			uncompressedSize: 19.6 * GIB,
			hitRatio: 94.7,
			demandHitRatio: 97.2,
			prefetchHitRatio: 71.4,
			l2HitRatio: null,
			evictionsPerSecond: 8,
			l2ReadBytesPerSecond: 0,
			l2WriteBytesPerSecond: 0,
			memoryThrottleEvents: 0,
			evictNotEnoughEvents: 0,
			l2DeviceCount: 0,
			l2Size: 0,
			l2Allocated: 0
		},
		sampledAt: now,
		generatedAt: now,
		stale: false
	};
}

function dashboardHistory(state: DemoStorageState, maxPoints: number) {
	const now = Date.now();
	const count = Math.min(Math.max(12, maxPoints), 96);
	const points = (pool: DemoPool, poolIndex: number) =>
		Array.from({ length: count }, (_, index) => {
			const phase = index / 4 + poolIndex;
			return {
				id: index + 1,
				health: 'ONLINE',
				worstHealth: 'ONLINE',
				allocated: pool.allocated + Math.sin(phase) * 1.2 * GIB,
				free: pool.free - Math.sin(phase) * 1.2 * GIB,
				size: pool.size,
				fragmentation: pool.fragmentation,
				dedupRatio: pool.dedup_ratio,
				readIOPS: 620 + poolIndex * 180 + Math.sin(phase) * 190,
				writeIOPS: 340 + poolIndex * 90 + Math.cos(phase) * 120,
				readBytesPerSecond: (68 + poolIndex * 22 + Math.sin(phase) * 18) * 1024 ** 2,
				writeBytesPerSecond: (38 + poolIndex * 15 + Math.cos(phase) * 12) * 1024 ** 2,
				readLatencyNanos: 410_000 + Math.abs(Math.sin(phase)) * 280_000,
				writeLatencyNanos: 680_000 + Math.abs(Math.cos(phase)) * 360_000,
				maxReadIOPS: 1_240,
				maxWriteIOPS: 780,
				maxReadBytesPerSecond: 160 * 1024 ** 2,
				maxWriteBytesPerSecond: 96 * 1024 ** 2,
				maxReadLatencyNanos: 1_200_000,
				maxWriteLatencyNanos: 1_850_000,
				sampleCount: 1,
				intervalSeconds: 10,
				time: now - (count - 1 - index) * 10_000
			};
		});
	const arc = Array.from({ length: count }, (_, index) => ({
		id: index + 1,
		time: now - (count - 1 - index) * 10_000,
		size: (18 + Math.sin(index / 7) * 1.4) * GIB,
		targetSize: 24 * GIB,
		minSize: 2 * GIB,
		maxSize: 32 * GIB,
		dataSize: (14.5 + Math.sin(index / 7) * 1.1) * GIB,
		metadataSize: 2.7 * GIB,
		otherSize: 0.8 * GIB,
		headerSize: 320 * 1024 ** 2,
		compressedSize: 14.1 * GIB,
		uncompressedSize: 19.6 * GIB,
		hitRatio: 93.8 + Math.sin(index / 5) * 1.4,
		demandHitRatio: 96.7 + Math.sin(index / 6) * 0.8,
		prefetchHitRatio: 70 + Math.cos(index / 4) * 5,
		l2HitRatio: null,
		evictionsPerSecond: Math.max(0, 8 + Math.sin(index / 3) * 4),
		l2ReadBytesPerSecond: 0,
		l2WriteBytesPerSecond: 0,
		memoryThrottleEvents: 0,
		evictNotEnoughEvents: 0,
		l2DeviceCount: 0,
		l2Size: 0,
		l2Allocated: 0
	}));
	return {
		pools: state.pools.map((pool, index) => ({
			guid: pool.pool_guid,
			name: pool.name,
			points: points(pool, index)
		})),
		arc,
		cursors: { pool: count, arc: count },
		resolutionSeconds: 10,
		generatedAt: now,
		resetRequired: false
	};
}

function principals(
	state: DemoStorageState,
	value: unknown,
	previous?: SambaShare['permissions']['read']
): SambaShare['permissions']['read'] {
	const input =
		typeof value === 'object' && value !== null ? (value as Record<string, unknown>) : {};
	const userIds = numberArray(input.userIds);
	const groupIds = numberArray(input.groupIds);
	return {
		users: state.users
			.filter((user) => userIds.includes(user.id))
			.map((user) => ({ id: user.id, username: user.username })),
		groups: state.groups
			.filter((group) => groupIds.includes(group.id))
			.map((group) => ({ id: group.id, name: group.name })),
		directory:
			input.directorySids === undefined
				? (previous?.directory ?? [])
				: demoDirectoryPrincipals.filter((principal) =>
						stringArray(input, 'directorySids').includes(principal.sid)
					)
	};
}

function buildSambaShare(
	state: DemoStorageState,
	id: number,
	body: Record<string, unknown>,
	existing?: SambaShare
): SambaShare {
	const permissions =
		typeof body.permissions === 'object' && body.permissions !== null
			? (body.permissions as Record<string, unknown>)
			: {};
	const guest =
		typeof body.guest === 'object' && body.guest !== null
			? (body.guest as Record<string, unknown>)
			: {};
	return {
		id,
		name: stringValue(body, 'name', existing?.name ?? `share-${id}`),
		dataset: stringValue(body, 'dataset', existing?.dataset ?? ''),
		enabled: booleanValue(body, 'enabled', existing?.enabled ?? true),
		permissions: {
			read: principals(state, permissions.read, existing?.permissions.read),
			write: principals(state, permissions.write, existing?.permissions.write)
		},
		guest: {
			enabled: booleanValue(guest, 'enabled', existing?.guest.enabled ?? false),
			writeable: booleanValue(guest, 'writeable', existing?.guest.writeable ?? false)
		},
		createMask: stringValue(body, 'createMask', existing?.createMask ?? '0664'),
		directoryMask: stringValue(body, 'directoryMask', existing?.directoryMask ?? '0775'),
		timeMachine: booleanValue(body, 'timeMachine', existing?.timeMachine ?? false),
		timeMachineMaxSize: numberValue(body, 'timeMachineMaxSize', existing?.timeMachineMaxSize ?? 0),
		auditEnabled: booleanValue(body, 'auditEnabled', existing?.auditEnabled ?? false),
		auditRetentionDays: numberValue(body, 'auditRetentionDays', existing?.auditRetentionDays ?? 70),
		auditedOperations: stringArray(body, 'auditedOperations'),
		extraShareConfig: stringValue(body, 'extraShareConfig', existing?.extraShareConfig ?? ''),
		createdAt: existing?.createdAt ?? new Date().toISOString(),
		updatedAt: new Date().toISOString(),
		datasetName: '',
		mountpoint: '',
		permissionsJob: existing?.permissionsJob
	};
}

const DEMO_SAMBA_SYSTEM_PATHS = [
	'/bin',
	'/boot',
	'/lib',
	'/libexec',
	'/rescue',
	'/sbin',
	'/usr',
	'/etc',
	'/var',
	'/tmp',
	'/dev',
	'/proc',
	'/root',
	'/compat'
];
const DEMO_SAMBA_RESERVED_NAMES = new Set(['global', 'homes', 'printers', 'print$', 'ipc$']);

function pathWithin(path: string, root: string): boolean {
	return root === '/' ? path.startsWith('/') : path === root || path.startsWith(`${root}/`);
}

function demoShareBlock(state: DemoStorageState, dataset: DemoDataset): string {
	if (/^[^/@]+\/ROOT(\/|$)/.test(dataset.name)) return 'boot_environment';
	if (/^[^/@]+\/sylve(\/|$)/.test(dataset.name)) return 'sylve_data';
	const mountpoint = dataset.mountpoint;
	if (!mountpoint.startsWith('/')) return '';
	if (mountpoint === '/') return 'root';
	if (pathWithin(mountpoint, '/usr/home') || mountpoint.startsWith('/usr/local/')) return '';
	if (DEMO_SAMBA_SYSTEM_PATHS.some((root) => pathWithin(mountpoint, root))) return 'system_path';
	const protectedRoots = state.datasets
		.filter((item) => /^[^/@]+\/(sylve|ROOT)(\/|$)/.test(item.name))
		.map((item) => item.mountpoint)
		.filter((path) => path.startsWith('/'));
	return protectedRoots.some((root) => pathWithin(root, mountpoint))
		? 'contains_protected_data'
		: '';
}

function demoHash(text: string): string {
	let hash = 5381;
	for (let i = 0; i < text.length; i++) hash = ((hash << 5) + hash + text.charCodeAt(i)) >>> 0;
	return hash.toString(16);
}

function demoShareView<
	T extends { dataset: string; enabled: boolean; datasetName: string; mountpoint: string }
>(state: DemoStorageState, share: T, keepSaved: boolean): T {
	const dataset = state.datasets.find((item) => item.guid === share.dataset);
	const block = dataset ? demoShareBlock(state, dataset) : '';
	return {
		...share,
		datasetName: dataset?.name ?? (keepSaved ? share.datasetName : ''),
		mountpoint: dataset?.mountpoint ?? (keepSaved ? share.mountpoint : ''),
		state: !share.enabled
			? 'disabled'
			: !dataset
				? 'dataset_missing'
				: dataset.properties.mounted === 'yes'
					? 'active'
					: 'dataset_unmounted',
		...(block ? { datasetBlock: block } : {})
	};
}

function nfsShareView(state: DemoStorageState, share: NFSShare): NFSShare {
	return demoShareView(state, share, true);
}

const NFS_BLOCK_REASONS: Record<string, string> = {
	root: 'The root file system cannot be exported.',
	system_path: 'Datasets mounted on system paths cannot be exported.',
	boot_environment: 'Boot environments cannot be exported.',
	sylve_data: 'Sylve-managed datasets cannot be exported.',
	contains_protected_data:
		'Datasets containing Sylve data or a boot environment cannot be exported.'
};
const NFS_PREVIEW_WARNINGS = [
	'Preview only: no host changes were made.',
	'AUTH_SYS trusts client-supplied numeric identities; filesystem permissions are not changed.'
];
const NFS_SECURITY: NFSShare['security'] = ['sys', 'krb5', 'krb5i', 'krb5p'];

function nfsDatasetIssue(
	state: DemoStorageState,
	dataset: DemoDataset | undefined,
	lenient = false
): { code: string; block?: string; reason: string } | null {
	if (!dataset) {
		return { code: 'dataset_missing', reason: 'The selected dataset is unavailable.' };
	}
	if (!state.usablePools.includes(dataset.pool)) {
		return {
			code: 'dataset_not_in_usable_pool',
			reason: "Select a filesystem in one of Sylve's usable pools."
		};
	}
	const block = demoShareBlock(state, dataset);
	if (block && (!lenient || block === 'boot_environment' || block === 'sylve_data')) {
		return { code: 'dataset_not_shareable', block, reason: NFS_BLOCK_REASONS[block] };
	}
	if (!dataset.mountpoint.startsWith('/')) {
		return { code: 'invalid_mountpoint', reason: 'The dataset has no usable mountpoint.' };
	}
	if (dataset.properties.mounted !== 'yes') {
		return {
			code: 'dataset_not_mounted',
			reason: 'The selected filesystem must be unlocked and mounted.'
		};
	}
	return null;
}

function nfsPlanIssue(
	state: DemoStorageState
): { code: string; block?: string; message: string } | null {
	for (const share of [...state.nfsShares].sort((left, right) => left.id - right.id)) {
		if (!share.enabled) continue;
		const dataset = state.datasets.find((item) => item.guid === share.dataset);
		const issue = nfsDatasetIssue(state, dataset, true);
		const label = dataset?.name || share.datasetName;
		if (issue) {
			return {
				...issue,
				message: `${label ? `Share of ${label}` : `Share ${share.id}`}: ${issue.reason}`
			};
		}
	}
	return null;
}

function nfsStatus(state: DemoStorageState) {
	const enabled = state.services.includes('nfs');
	const active = state.nfsShares.filter((share) => share.enabled);
	const problem = enabled ? nfsPlanIssue(state) : null;
	const filesystems =
		enabled && !problem
			? [...new Set(active.map((share) => share.dataset))]
					.map((guid) => state.datasets.find((item) => item.guid === guid))
					.filter((item): item is DemoDataset => Boolean(item))
					.map((item) => ({ guid: item.guid, name: item.name, mountpoint: item.mountpoint }))
			: [];
	return {
		enabled,
		runtimeAvailable: true,
		applyStatus: !enabled
			? 'stopped'
			: problem
				? 'pending'
				: filesystems.length
					? 'applied'
					: 'idle',
		desiredExports: active.length,
		message: enabled
			? 'NFS health is sampled by the runtime monitor; client access policy is not independently verified.'
			: 'NFS is disabled in Sylve. Host NFS configuration and services are left alone.',
		managed: enabled,
		running: enabled ? filesystems.length > 0 : null,
		appliedExports: filesystems.length,
		policyVerified: false,
		lastError: problem?.message ?? '',
		checkedAt: enabled ? new Date().toISOString() : null,
		sharesVersion: demoHash(JSON.stringify(state.nfsShares)),
		configVersion: demoHash(JSON.stringify(state.nfsConfig)),
		filesystems
	};
}

function nfsMutation(state: DemoStorageState, status = 200, share?: NFSShare): DemoStorageResponse {
	const current = nfsStatus(state);
	const result = {
		saved: true,
		applied: current.managed && ['applied', 'idle'].includes(current.applyStatus),
		applyStatus: current.applyStatus,
		...(share ? { share } : {})
	};
	if (!current.lastError) return success(result, 'nfs_configuration_saved', status);
	const message = 'nfs_configuration_saved_apply_pending';
	return {
		status: 202,
		data: { status: 'success', message, error: `${message}: ${current.lastError}`, data: result },
		headers: { 'content-type': 'application/json' },
		ok: true
	};
}

function nfsValidation(
	field: string,
	code: string,
	message: string,
	status = 400,
	block?: string
): DemoStorageResponse {
	return {
		status,
		data: {
			status: 'error',
			message,
			error: message,
			data: { field, code, message, ...(block ? { block } : {}) }
		},
		headers: { 'content-type': 'application/json' },
		ok: false
	};
}

function nfsShareFromBody(body: Record<string, unknown>, previous?: NFSShare): NFSShare {
	const requested = stringArray(body, 'security');
	const security = NFS_SECURITY.filter((flavor) => requested.includes(flavor));
	return {
		id: previous?.id ?? 0,
		dataset: stringValue(body, 'dataset', previous?.dataset ?? ''),
		description: stringValue(body, 'description').trim(),
		enabled: booleanValue(body, 'enabled', true),
		readOnly: booleanValue(body, 'readOnly', true),
		everyone: booleanValue(body, 'everyone', false),
		clients: booleanValue(body, 'everyone', false) ? [] : stringArray(body, 'clients'),
		maprootUser: stringValue(body, 'maprootUser').trim(),
		maprootGroup: stringValue(body, 'maprootGroup').trim(),
		mapallUser: stringValue(body, 'mapallUser').trim(),
		mapallGroup: stringValue(body, 'mapallGroup').trim(),
		allDirs: booleanValue(body, 'allDirs', false),
		security: security.length ? security : ['sys'],
		datasetName: previous?.datasetName ?? '',
		mountpoint: previous?.mountpoint ?? '',
		createdAt: previous?.createdAt ?? new Date().toISOString(),
		updatedAt: new Date().toISOString()
	};
}

function nfsShareProblem(
	state: DemoStorageState,
	share: NFSShare,
	previous?: NFSShare
): DemoStorageResponse | null {
	if (!share.dataset) {
		return nfsValidation('dataset', 'invalid_dataset', 'Select a ZFS filesystem by its GUID.');
	}
	if (!share.everyone && share.clients.length === 0) {
		return nfsValidation(
			'clients',
			'clients_required',
			'Specify at least one client, or explicitly select Everyone.'
		);
	}
	if (share.maprootUser && share.mapallUser) {
		return nfsValidation(
			'mapallUser',
			'maproot_with_mapall',
			'Maproot and Mapall cannot be combined.'
		);
	}
	const checked =
		!previous ||
		share.dataset !== previous.dataset ||
		(share.enabled &&
			JSON.stringify({ ...share, description: '', updatedAt: '' }) !==
				JSON.stringify({ ...previous, description: '', updatedAt: '' }));
	if (!checked) return null;
	const dataset = state.datasets.find((item) => item.guid === share.dataset);
	const issue = nfsDatasetIssue(state, dataset);
	return issue ? nfsValidation('dataset', issue.code, issue.reason, 409, issue.block) : null;
}

function nfsExports(state: DemoStorageState): string {
	const marker = "# === This file is automatically generated by Sylve, don't edit! ===";
	const active = state.nfsShares
		.filter((share) => share.enabled)
		.map((share) => ({
			share,
			dataset: state.datasets.find((item) => item.guid === share.dataset)
		}))
		.filter((entry): entry is { share: NFSShare; dataset: DemoDataset } => Boolean(entry.dataset))
		.sort(
			(left, right) =>
				left.dataset.mountpoint.localeCompare(right.dataset.mountpoint) ||
				left.share.id - right.share.id
		);
	if (!active.length) return `${marker}\n`;
	const lines = [marker, ''];
	if (state.nfsConfig.protocol !== 'v3') {
		const flavors = NFS_SECURITY.filter((flavor) =>
			active.some(({ share }) => share.security.includes(flavor))
		);
		lines.push(`V4: / -sec=${flavors.join(':')}`, '');
	}
	for (const { share, dataset } of active) {
		const options = [`-sec=${share.security.join(':')}`];
		if (share.mapallUser)
			options.push(
				`-mapall=${share.mapallUser}${share.mapallGroup ? ':' + share.mapallGroup : ''}`
			);
		else if (share.maprootUser)
			options.push(
				`-maproot=${share.maprootUser}${share.maprootGroup ? ':' + share.maprootGroup : ''}`
			);
		if (share.allDirs) options.push('-alldirs');
		if (share.readOnly) options.push('-ro');
		lines.push(`# Share ${share.id}`);
		for (const client of share.everyone ? [''] : share.clients) {
			const target = client.includes('/') ? `-network=${client}` : client;
			lines.push([dataset.mountpoint, ...options, target].filter(Boolean).join(' '));
		}
		lines.push('');
	}
	return lines.join('\n') + '\n';
}

function sambaShareView(state: DemoStorageState, share: SambaShare): SambaShare {
	return demoShareView(state, share, false);
}

function demoShareConflict(
	state: DemoStorageState,
	body: Record<string, unknown>,
	id?: number
): { error: string; status: number } | null {
	const name = stringValue(body, 'name', '').trim().toLowerCase();
	if (DEMO_SAMBA_RESERVED_NAMES.has(name)) return { error: 'share_name_reserved', status: 400 };
	const others = state.sambaShares.filter((share) => share.id !== id);
	if (others.some((share) => share.name.toLowerCase() === name))
		return { error: 'share_with_name_exists', status: 409 };
	const dataset = stringValue(body, 'dataset', '');
	if (others.some((share) => share.dataset === dataset))
		return { error: 'share_with_dataset_exists', status: 409 };
	return null;
}

function demoPermissionJob(body: Record<string, unknown>, share: SambaShare): void {
	if (!booleanValue(body, 'applyToExisting', false)) return;
	const now = Date.now();
	if (!share.enabled) {
		const at = new Date(now).toISOString();
		share.permissionsJob = {
			state: 'failed',
			processed: 0,
			failed: 0,
			startedAt: at,
			finishedAt: at,
			error: 'share_disabled'
		};
		return;
	}
	share.permissionsJob = {
		state: 'completed',
		processed: 1284,
		failed: 0,
		startedAt: new Date(now - 3_000).toISOString(),
		finishedAt: new Date(now).toISOString()
	};
}

function iscsiFailure(code: string, status: number): DemoStorageResponse {
	return failure(code, code, status);
}

function iscsiVolumeAvailable(state: DemoStorageState, zvol: string): boolean {
	const volume = state.datasets.find((item) => item.name === zvol && item.type === 'VOLUME');
	return Boolean(volume) && volume?.properties.volmode !== 'none';
}

function iscsiTargetView(state: DemoStorageState, target: ISCSITarget): ISCSITarget {
	return {
		...target,
		chapSecret: '',
		mutualChapSecret: '',
		luns: target.luns.map((lun) => ({ ...lun, available: iscsiVolumeAvailable(state, lun.zvol) }))
	};
}

function iscsiApplied(state: DemoStorageState): boolean {
	return state.iscsiTargets.every((target) =>
		target.luns.every((lun) => iscsiVolumeAvailable(state, lun.zvol))
	);
}

function iscsiSaved(state: DemoStorageState, message: string, status = 200): DemoStorageResponse {
	return iscsiApplied(state)
		? mutationSuccess(message, status)
		: mutationSuccess('iscsi_configuration_saved_apply_pending', 202);
}

function iscsiVolumeConflict(
	state: DemoStorageState,
	shared: (zvol: string) => boolean
): DemoStorageResponse | null {
	for (const target of state.iscsiTargets) {
		const lun = target.luns.find((item) => shared(item.zvol));
		if (lun)
			return iscsiFailure(`volume_${lun.zvol}_shared_over_iscsi_by_${target.targetName}`, 409);
	}
	return null;
}

function datasetVolumeConflict(state: DemoStorageState, guid: string): DemoStorageResponse | null {
	const dataset = state.datasets.find((item) => item.guid === guid);
	return dataset
		? iscsiVolumeConflict(
				state,
				(zvol) => zvol === dataset.name || zvol.startsWith(`${dataset.name}/`)
			)
		: null;
}

function chapProblem(
	method: string,
	name: string,
	secret: string,
	mutualName: string,
	mutualSecret: string,
	mutualPrefix: 'mutual' | 'tgt'
): string {
	if (method === 'None') return '';
	if (!name || !secret) {
		return `chap_name_and_secret_required_for_${method === 'CHAP' ? 'chap' : 'mutual_chap'}`;
	}
	if (method === 'MutualCHAP' && (!mutualName || !mutualSecret)) {
		return `${mutualPrefix}_chap_name_and_secret_required_for_mutual_chap`;
	}
	if (secret.length < 12 || secret.length > 16) return 'chap_secret_must_be_12_to_16_characters';
	if (method === 'MutualCHAP' && (mutualSecret.length < 12 || mutualSecret.length > 16)) {
		return `${mutualPrefix}_chap_secret_must_be_12_to_16_characters`;
	}
	return '';
}

function saveISCSITargetDemo(
	state: DemoStorageState,
	id: number | null,
	body: Record<string, unknown>
): DemoStorageResponse {
	const targetName = stringValue(body, 'targetName').trim().toLowerCase();
	if (!targetName) return iscsiFailure('target_name_required', 400);
	const existing = id === null ? undefined : state.iscsiTargets.find((item) => item.id === id);
	if (id !== null && !existing) return iscsiFailure('target_not_found', 404);
	const authMethod = stringValue(body, 'authMethod', 'None').trim() || 'None';
	if (!['None', 'CHAP', 'MutualCHAP'].includes(authMethod)) {
		return iscsiFailure(`invalid_auth_method: ${authMethod}`, 400);
	}
	if (
		state.iscsiTargets.some(
			(item) => item.id !== id && item.targetName.toLowerCase() === targetName
		)
	) {
		return iscsiFailure('target_with_name_exists', 409);
	}
	let chapSecret = stringValue(body, 'chapSecret');
	let mutualChapSecret = stringValue(body, 'mutualChapSecret');
	if (!chapSecret && ['CHAP', 'MutualCHAP'].includes(existing?.authMethod ?? '')) {
		chapSecret = existing?.chapSecret ?? '';
	}
	if (!mutualChapSecret && existing?.authMethod === 'MutualCHAP') {
		mutualChapSecret = existing.mutualChapSecret;
	}
	const chapName = authMethod === 'None' ? '' : stringValue(body, 'chapName').trim();
	const mutualChapName =
		authMethod === 'MutualCHAP' ? stringValue(body, 'mutualChapName').trim() : '';
	if (authMethod === 'None') chapSecret = '';
	if (authMethod !== 'MutualCHAP') mutualChapSecret = '';
	const authIssue = chapProblem(
		authMethod,
		chapName,
		chapSecret,
		mutualChapName,
		mutualChapSecret,
		'mutual'
	);
	if (authIssue) return iscsiFailure(authIssue, 400);

	const now = new Date().toISOString();
	const targetId = id ?? nextID(state.iscsiTargets);
	let portals = existing?.portals ?? [];
	if (Array.isArray(body.portals)) {
		const seen = new Set<string>();
		const next: ISCSITarget['portals'] = [];
		for (const entry of body.portals as Record<string, unknown>[]) {
			const address = stringValue(entry, 'address').trim();
			const port = Math.trunc(numberValue(entry, 'port', 3260)) || 3260;
			if (!address) return iscsiFailure('portal_address_required', 400);
			if (port < 1 || port > 65535) {
				return iscsiFailure('portal_port_must_be_between_1_and_65535', 400);
			}
			const key = `${address}|${port}`;
			if (seen.has(key)) return iscsiFailure('portal_already_exists', 409);
			seen.add(key);
			const kept = portals.find((portal) => portal.address === address && portal.port === port);
			next.push(
				kept ?? {
					id: nextID([...portals, ...next]),
					targetId,
					address,
					port,
					createdAt: now,
					updatedAt: now
				}
			);
		}
		portals = next;
	}
	let luns = existing?.luns ?? [];
	if (Array.isArray(body.luns)) {
		const numbers = new Set<number>();
		const zvols = new Set<string>();
		const next: ISCSITarget['luns'] = [];
		for (const entry of body.luns as Record<string, unknown>[]) {
			const lunNumber = Math.trunc(numberValue(entry, 'lunNumber', -1));
			const zvol = stringValue(entry, 'zvol').trim();
			if (!zvol) return iscsiFailure('zvol_required', 400);
			if (lunNumber < 0 || lunNumber > 1023) {
				return iscsiFailure('lun_number_must_be_between_0_and_1023', 400);
			}
			if (numbers.has(lunNumber)) return iscsiFailure('lun_number_already_in_use', 409);
			if (
				zvols.has(zvol) ||
				state.iscsiTargets.some(
					(target) => target.id !== targetId && target.luns.some((lun) => lun.zvol === zvol)
				)
			) {
				return iscsiFailure('zvol_already_in_use', 409);
			}
			numbers.add(lunNumber);
			zvols.add(zvol);
			const kept = luns.find((lun) => lun.zvol === zvol && lun.lunNumber === lunNumber);
			if (!kept && !luns.some((lun) => lun.zvol === zvol) && !iscsiVolumeAvailable(state, zvol)) {
				return iscsiFailure('zvol_backing_not_available', 400);
			}
			next.push(
				kept ?? {
					id: nextID([...luns, ...next]),
					targetId,
					lunNumber,
					zvol,
					createdAt: now,
					updatedAt: now
				}
			);
		}
		luns = next;
	}

	const target: ISCSITarget = {
		id: targetId,
		targetName,
		alias: stringValue(body, 'alias').trim(),
		authMethod,
		chapName,
		chapSecret,
		mutualChapName,
		mutualChapSecret,
		portals,
		luns,
		createdAt: existing?.createdAt ?? now,
		updatedAt: now
	};
	if (existing) {
		if (existing.targetName.toLowerCase() !== targetName) {
			state.targetSessions[targetName] =
				state.targetSessions[existing.targetName.toLowerCase()] ?? 0;
			delete state.targetSessions[existing.targetName.toLowerCase()];
		}
		state.iscsiTargets[state.iscsiTargets.indexOf(existing)] = target;
		return iscsiSaved(state, 'target_updated');
	}
	state.iscsiTargets.push(target);
	return iscsiSaved(state, 'target_created', 201);
}

function iscsiInitiatorView(initiator: ISCSIInitiator): ISCSIInitiator {
	return { ...initiator, chapSecret: '', tgtChapSecret: '' };
}

function saveISCSIInitiatorDemo(
	state: DemoStorageState,
	id: number | null,
	body: Record<string, unknown>
): DemoStorageResponse {
	const nickname = stringValue(body, 'nickname').trim();
	const targetAddress = stringValue(body, 'targetAddress').trim();
	const targetName = stringValue(body, 'targetName').trim();
	if (!nickname) return iscsiFailure('nickname_required', 400);
	if (!targetAddress) return iscsiFailure('target_address_required', 400);
	if (!targetName) return iscsiFailure('target_name_required', 400);
	const existing = id === null ? undefined : state.iscsiInitiators.find((item) => item.id === id);
	if (id !== null && !existing) return iscsiFailure('initiator_not_found', 404);
	if (state.iscsiInitiators.some((item) => item.id !== id && item.nickname === nickname)) {
		return iscsiFailure('initiator_with_nickname_exists', 409);
	}
	const authMethod = stringValue(body, 'authMethod', 'None').trim() || 'None';
	if (!['None', 'CHAP', 'MutualCHAP'].includes(authMethod)) {
		return iscsiFailure(`invalid_auth_method: ${authMethod}`, 400);
	}
	let chapSecret = stringValue(body, 'chapSecret');
	let tgtChapSecret = stringValue(body, 'tgtChapSecret');
	if (!chapSecret && ['CHAP', 'MutualCHAP'].includes(existing?.authMethod ?? '')) {
		chapSecret = existing?.chapSecret ?? '';
	}
	if (!tgtChapSecret && existing?.authMethod === 'MutualCHAP')
		tgtChapSecret = existing.tgtChapSecret;
	const chapName = authMethod === 'None' ? '' : stringValue(body, 'chapName').trim();
	const tgtChapName = authMethod === 'MutualCHAP' ? stringValue(body, 'tgtChapName').trim() : '';
	if (authMethod === 'None') chapSecret = '';
	if (authMethod !== 'MutualCHAP') tgtChapSecret = '';
	const authIssue = chapProblem(
		authMethod,
		chapName,
		chapSecret,
		tgtChapName,
		tgtChapSecret,
		'tgt'
	);
	if (authIssue) return iscsiFailure(authIssue, 400);
	const now = new Date().toISOString();
	const initiator: ISCSIInitiator = {
		id: id ?? nextID(state.iscsiInitiators),
		nickname,
		targetAddress,
		targetName,
		initiatorName: stringValue(body, 'initiatorName').trim(),
		authMethod,
		chapName,
		chapSecret,
		tgtChapName,
		tgtChapSecret,
		createdAt: existing?.createdAt ?? now,
		updatedAt: now
	};
	if (existing) {
		delete state.iscsiStatus[existing.targetName];
		state.iscsiInitiators[state.iscsiInitiators.indexOf(existing)] = initiator;
	} else {
		state.iscsiInitiators.push(initiator);
	}
	state.iscsiStatus[targetName] = 'Connected';
	return mutationSuccess(
		existing ? 'initiator_updated' : 'initiator_created',
		existing ? 200 : 201
	);
}

function iscsiConfigFailure(
	code: string,
	status: number,
	lineNumber: number | null
): DemoStorageResponse {
	return {
		status,
		data: { status: 'error', message: code, error: code, data: { reasonCode: code, lineNumber } },
		headers: { 'content-type': 'application/json' },
		ok: false
	};
}

function iscsiConfig(state: DemoStorageState) {
	const enabled = state.services.includes('iscsi');
	const applied = iscsiApplied(state);
	return {
		extraTargetConfig: state.iscsiExtraConfig,
		applyStatus: !applied ? 'invalid' : enabled ? 'checked' : 'disabled',
		reasonCode: applied ? null : 'invalid_target_configuration',
		lineNumber: null
	};
}

function datasetList(state: DemoStorageState, parsed: URL): DemoDataset[] {
	const requestedType =
		parsed.searchParams.get('type') ?? parsed.searchParams.get('datasetType') ?? 'ALL';
	let datasets =
		requestedType === 'ALL'
			? [...state.datasets]
			: state.datasets.filter((item) => item.type === requestedType);
	const excluded = (parsed.searchParams.get('nameFilter') ?? '')
		.split(',')
		.map((value) => value.trim())
		.filter(Boolean);
	if (excluded.length > 0) {
		datasets = datasets.filter((item) => !excluded.some((value) => item.name.includes(value)));
	}
	const search = (parsed.searchParams.get('search') ?? '').trim().toLowerCase();
	if (search) datasets = datasets.filter((item) => item.name.toLowerCase().includes(search));
	return datasets;
}

function paginated<T>(items: T[], parsed: URL): { last_page: number; data: T[] } {
	const page = Math.max(1, Number(parsed.searchParams.get('page') || 1));
	const size = Math.max(1, Math.min(100, Number(parsed.searchParams.get('size') || 25)));
	const offset = (page - 1) * size;
	return {
		last_page: Math.max(1, Math.ceil(items.length / size)),
		data: items.slice(offset, offset + size)
	};
}

function removeDataset(state: DemoStorageState, guid: string): boolean {
	const target = state.datasets.find((item) => item.guid === guid);
	if (!target) return false;
	state.datasets = state.datasets.filter(
		(item) =>
			item.guid !== guid &&
			!item.name.startsWith(`${target.name}/`) &&
			!item.name.startsWith(`${target.name}@`)
	);
	state.periodicSnapshots = state.periodicSnapshots.filter((item) => item.guid !== guid);
	state.sambaShares = state.sambaShares.filter((share) => share.dataset !== guid);
	for (const share of state.nfsShares) {
		if (!state.datasets.some((item) => item.guid === share.dataset)) share.enabled = false;
	}
	return true;
}

export function handleDemoStorageRequest<T = unknown>(
	config: DemoStorageRequestConfig,
	parsed: URL,
	path: string,
	method: string,
	hostname: string
): DemoStorageResponse<T> | null {
	const state = stateFor(hostname);
	const body = payload(config);
	if (path.startsWith('/zfs/')) advanceDemoScrubs(state);

	if ((path === '/basic/settings' || path === '/system/basic-settings') && method === 'GET') {
		return success({
			pools: state.usablePools,
			services: state.services,
			initialized: true
		}) as DemoStorageResponse<T>;
	}

	const serviceMatch = path.match(/^\/system\/basic-settings\/services\/([^/]+)$/);
	if (serviceMatch && method === 'PATCH') {
		const service = decodeURIComponent(serviceMatch[1]) as AvailableService;
		if (!defaultServices.includes(service)) {
			return failure(
				'service_not_found',
				`Service ${service} is unavailable`,
				404
			) as DemoStorageResponse<T>;
		}
		const enabled = booleanValue(body, 'enabled');
		state.services = enabled
			? [...new Set([...state.services, service])]
			: state.services.filter((item) => item !== service);
		return mutationSuccess(
			enabled ? 'service_enabled' : 'service_disabled'
		) as DemoStorageResponse<T>;
	}
	if (path === '/system/basic-settings/pools' && method === 'PUT') {
		const requested = Array.isArray(config.data)
			? config.data.filter((item): item is string => typeof item === 'string')
			: [];
		const available = new Set(state.pools.map((pool) => pool.name));
		if (
			state.scrubRuns.some(
				(run) => isPoolScrubActive(run.status) && !requested.includes(run.poolName)
			)
		) {
			return failure(
				'pool_scrub_operation_conflict',
				'pool_scrub_active',
				409
			) as DemoStorageResponse<T>;
		}
		state.usablePools = requested.filter((pool) => available.has(pool));
		for (const schedule of state.scrubSchedules.filter(
			(schedule) => !state.usablePools.includes(schedule.poolName)
		)) {
			schedule.enabled = false;
			schedule.queuedAt = null;
			schedule.nextRunAt = null;
			schedule.lastStatus = 'idle';
			schedule.lastError = 'pool is no longer managed by Sylve';
		}
		return mutationSuccess('usable_pools_updated') as DemoStorageResponse<T>;
	}

	if (path === '/auth/preferences' && method === 'GET') {
		const user = state.users.find((candidate) => candidate.id === 1);
		if (!user)
			return failure('invalid_credentials', 'invalid_credentials', 401) as DemoStorageResponse<T>;
		return success({ confirmGuestActions: user.confirmGuestActions }) as DemoStorageResponse<T>;
	}

	if (path === '/auth/users' && method === 'GET') {
		const source = parsed.searchParams.get('source');
		return success(
			source === 'local' || source === 'pam'
				? state.users.filter((user) => user.source === source)
				: state.users
		) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users/uid/next' && method === 'GET') {
		return success({
			nextUID: Math.max(999, ...state.users.map((user) => user.uid ?? 999)) + 1
		}) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users/capabilities' && method === 'GET') {
		return success({ doasAvailable: true }) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users/importable' && method === 'GET') {
		return success([
			{
				username: 'backup',
				fullName: 'Backup Operator',
				uid: 1202,
				gid: 1202,
				shell: '/bin/sh',
				homeDirectory: '/home/backup'
			},
			{
				username: 'observability',
				fullName: 'Observability Service',
				uid: 1203,
				gid: 1203,
				shell: '/usr/sbin/nologin',
				homeDirectory: '/nonexistent'
			}
		]) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users' && method === 'POST') {
		const user = userFromPayload(nextID(state.users), body, 'local');
		state.users.push(user);
		applyUserGroups(state, user, body);
		return success(
			{ id: user.id, username: user.username },
			'user_created',
			201
		) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users/pam' && method === 'POST') {
		const user = userFromPayload(nextID(state.users), body, 'pam');
		state.users.push(user);
		applyUserGroups(state, user, body);
		return success(
			{ id: user.id, username: user.username },
			'user_created',
			201
		) as DemoStorageResponse<T>;
	}
	if (path === '/auth/users/import' && method === 'POST') {
		const username = stringValue(body, 'username');
		const id = nextID(state.users);
		const user = userFromPayload(
			id,
			{
				...body,
				username,
				fullName: username === 'backup' ? 'Backup Operator' : 'Observability Service',
				uid: username === 'backup' ? 1202 : 1203,
				homeDirectory: username === 'backup' ? '/home/backup' : '/nonexistent',
				shell: username === 'backup' ? '/bin/sh' : '/usr/sbin/nologin'
			},
			'pam'
		);
		state.users.push(user);
		return success({ id, username }, 'user_imported', 201) as DemoStorageResponse<T>;
	}
	if (path === '/auth/groups' && method === 'GET') {
		return success(state.groups) as DemoStorageResponse<T>;
	}
	if (path === '/auth/groups' && method === 'POST') {
		const id = nextID(state.groups);
		const name = stringValue(body, 'name', `group${id}`);
		const members = new Set(stringArray(body, 'members'));
		state.groups.push({
			id,
			name,
			notes: '',
			externallyManaged: false,
			createdAt: new Date().toISOString(),
			updatedAt: new Date().toISOString(),
			users: state.users.filter((user) => members.has(user.username))
		});
		syncAuthRelationships(state);
		return success({ id, name }, 'group_created', 201) as DemoStorageResponse<T>;
	}
	let authMatch = path.match(/^\/auth\/groups\/(\d+)\/members$/);
	if (authMatch && method === 'PUT') {
		const group = state.groups.find((item) => item.id === Number(authMatch?.[1]));
		if (!group) return failure('group_not_found', 'group_not_found') as DemoStorageResponse<T>;
		const members = new Set(stringArray(body, 'usernames'));
		group.users = state.users.filter((user) => members.has(user.username));
		group.updatedAt = new Date().toISOString();
		syncAuthRelationships(state);
		return success(
			{ id: group.id, name: group.name },
			'group_members_updated'
		) as DemoStorageResponse<T>;
	}
	authMatch = path.match(/^\/auth\/groups\/(\d+)$/);
	if (authMatch && method === 'DELETE') {
		const index = state.groups.findIndex((item) => item.id === Number(authMatch?.[1]));
		if (index < 0) return failure('group_not_found', 'group_not_found') as DemoStorageResponse<T>;
		const [group] = state.groups.splice(index, 1);
		syncAuthRelationships(state);
		return success({ id: group.id, name: group.name }, 'group_deleted') as DemoStorageResponse<T>;
	}
	authMatch = path.match(/^\/auth\/users\/(\d+)$/);
	if (authMatch && method === 'PUT') {
		const index = state.users.findIndex((item) => item.id === Number(authMatch?.[1]));
		if (index < 0) return failure('user_not_found', 'user_not_found') as DemoStorageResponse<T>;
		const previous = state.users[index];
		const user = userFromPayload(previous.id, body, previous.source, previous);
		state.users[index] = user;
		for (const group of state.groups) {
			if (group.users?.some((member) => member.id === user.id))
				group.users = group.users.map((member) => (member.id === user.id ? user : member));
		}
		applyUserGroups(state, user, body);
		return success(
			{ id: user.id, username: user.username },
			'user_updated'
		) as DemoStorageResponse<T>;
	}
	if (authMatch && method === 'DELETE') {
		const index = state.users.findIndex((item) => item.id === Number(authMatch?.[1]));
		if (index < 0) return failure('user_not_found', 'user_not_found') as DemoStorageResponse<T>;
		const [user] = state.users.splice(index, 1);
		for (const group of state.groups)
			group.users = group.users?.filter((member) => member.id !== user.id);
		delete state.passkeys[user.id];
		syncAuthRelationships(state);
		return success(
			{ id: user.id, username: user.username },
			'user_deleted'
		) as DemoStorageResponse<T>;
	}
	authMatch = path.match(
		/^\/auth\/users\/(\d+)\/2fa(?:\/(enroll\/begin|enroll\/finish|recovery-codes|unlock))?$/
	);
	if (authMatch) {
		const user = state.users.find((item) => item.id === Number(authMatch?.[1]));
		if (!user) return failure('user_not_found', 'user_not_found') as DemoStorageResponse<T>;
		const action = authMatch[2] ?? '';
		const recoveryCodes = Array.from({ length: 10 }, (_, i) => `dem${i}${i}-c0de${i}`);
		if (action === '' && method === 'GET') {
			return success({
				eligible: user.source !== 'oidc' && !user.disablePassword,
				enabled: user.twoFactorEnabled,
				sharedAcrossCluster: user.shared,
				recoveryCodesLeft: user.twoFactorEnabled ? recoveryCodes.length : 0
			}) as DemoStorageResponse<T>;
		}
		if (action === '' && method === 'DELETE') {
			if (!user.twoFactorEnabled)
				return failure(
					'two_factor_not_enabled',
					'two_factor_not_enabled'
				) as DemoStorageResponse<T>;
			user.twoFactorEnabled = false;
			return success(null, 'two_factor_reset') as DemoStorageResponse<T>;
		}
		if (action === 'enroll/begin' && method === 'POST') {
			if (user.twoFactorEnabled)
				return failure(
					'two_factor_already_enabled',
					'two_factor_already_enabled'
				) as DemoStorageResponse<T>;
			const secret = 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP';
			return success({
				requestId: `demo-totp-${Date.now().toString(36)}`,
				secret,
				uri: `otpauth://totp/Sylve:${encodeURIComponent(user.username)}?secret=${secret}&issuer=Sylve&algorithm=SHA1&digits=6&period=30`,
				expiresAt: new Date(Date.now() + 10 * 60 * 1000).toISOString()
			}) as DemoStorageResponse<T>;
		}
		if (action === 'enroll/finish' && method === 'POST') {
			if (!/^\d{6}$/.test(stringValue(body, 'code')))
				return failure('invalid_second_factor', 'invalid_second_factor') as DemoStorageResponse<T>;
			user.twoFactorEnabled = true;
			return success({ recoveryCodes }, 'two_factor_enabled') as DemoStorageResponse<T>;
		}
		if (action === 'recovery-codes' && method === 'POST') {
			if (!user.twoFactorEnabled)
				return failure(
					'two_factor_not_enabled',
					'two_factor_not_enabled'
				) as DemoStorageResponse<T>;
			return success({ recoveryCodes }, 'recovery_codes_regenerated') as DemoStorageResponse<T>;
		}
		if (action === 'unlock' && method === 'POST') {
			return success(null, 'sign_in_unlocked') as DemoStorageResponse<T>;
		}
	}
	authMatch = path.match(/^\/auth\/users\/(\d+)\/passkeys$/);
	if (authMatch && method === 'GET') {
		return success(state.passkeys[Number(authMatch[1])] ?? []) as DemoStorageResponse<T>;
	}
	authMatch = path.match(/^\/auth\/users\/(\d+)\/passkeys\/([^/]+)$/);
	if (authMatch && method === 'DELETE') {
		const userID = Number(authMatch[1]);
		const credentialID = decodeURIComponent(authMatch[2]);
		const passkeys = state.passkeys[userID] ?? [];
		const index = passkeys.findIndex((passkey) => passkey.credentialId === credentialID);
		if (index < 0)
			return failure('passkey_not_found', 'passkey_not_found') as DemoStorageResponse<T>;
		const [passkey] = passkeys.splice(index, 1);
		return success(passkey, 'passkey_deleted') as DemoStorageResponse<T>;
	}
	if (path === '/auth/passkeys/register/begin' && method === 'POST') {
		const requestId = `demo-passkey-${Date.now().toString(36)}`;
		state.pendingPasskeyUser[requestId] = Math.trunc(numberValue(body, 'userId'));
		return success({ requestId, publicKey: {} }) as DemoStorageResponse<T>;
	}
	if (path === '/auth/passkeys/register/finish' && method === 'POST') {
		const requestId = stringValue(body, 'requestId');
		const userID = state.pendingPasskeyUser[requestId];
		if (!userID)
			return failure(
				'passkey_request_not_found',
				'passkey_request_not_found'
			) as DemoStorageResponse<T>;
		const now = new Date().toISOString();
		const passkey: Passkey = {
			id:
				Math.max(
					0,
					...Object.values(state.passkeys)
						.flat()
						.map((item) => item.id)
				) + 1,
			userId: userID,
			credentialId: `demo-credential-${Date.now().toString(36)}`,
			label: stringValue(body, 'label', 'Demo passkey'),
			createdAt: now,
			updatedAt: now
		};
		(state.passkeys[userID] ??= []).push(passkey);
		delete state.pendingPasskeyUser[requestId];
		return success(passkey, 'passkey_registered', 201) as DemoStorageResponse<T>;
	}

	if (path === '/disk' && method === 'GET') {
		return success(state.disks) as DemoStorageResponse<T>;
	}
	if (path === '/disk/smart/self-test' && method === 'GET') {
		const device = parsed.searchParams.get('device') ?? '';
		const test = state.smartTests[device];
		return (
			test ? success(test) : failure('smart_test_unavailable', `No SMART data for ${device}`)
		) as DemoStorageResponse<T>;
	}
	if (path === '/disk/smart/self-test' && method === 'POST') {
		const device = stringValue(body, 'device');
		const test = state.smartTests[device];
		if (!test)
			return failure(
				'smart_test_unavailable',
				`No SMART data for ${device}`
			) as DemoStorageResponse<T>;
		const status = test.status as Record<string, unknown>;
		status.state = 'running';
		status.running = true;
		status.type = stringValue(body, 'testType', 'short');
		status.progress_pct = 4;
		status.progress_known = true;
		status.remaining_pct = 96;
		status.remaining_known = true;
		status.execution_status = 'Self-test routine in progress';
		return success(test, 'smart_test_started') as DemoStorageResponse<T>;
	}
	if (path === '/disk/smart/self-test/abort' && method === 'POST') {
		const device = stringValue(body, 'device');
		const test = state.smartTests[device];
		if (!test)
			return failure(
				'smart_test_unavailable',
				`No SMART data for ${device}`
			) as DemoStorageResponse<T>;
		const status = test.status as Record<string, unknown>;
		status.state = 'idle';
		status.running = false;
		status.progress_pct = -1;
		status.progress_known = false;
		status.remaining_pct = -1;
		status.remaining_known = false;
		status.execution_status = 'Aborted by user';
		return success(test, 'smart_test_aborted') as DemoStorageResponse<T>;
	}
	if (path === '/disk/smart/self-test/schedules' && method === 'GET') {
		return success(state.smartSchedules) as DemoStorageResponse<T>;
	}
	if (path === '/disk/smart/self-test/schedules' && method === 'POST') {
		const device = stringValue(body, 'device');
		const disk = state.disks.find((item) => item.device === device);
		if (!disk)
			return failure('disk_not_found', `Disk ${device} was not found`) as DemoStorageResponse<T>;
		const schedule: SmartSelfTestSchedule = {
			id: nextID(state.smartSchedules),
			diskKey: disk.uuid,
			device,
			model: disk.model,
			serial: disk.serial,
			testType: stringValue(body, 'testType') === 'extended' ? 'extended' : 'short',
			cronExpr: stringValue(body, 'cronExpr', '0 3 * * 0'),
			enabled: booleanValue(body, 'enabled', true),
			queuedAt: null,
			lastRunAt: null,
			nextRunAt: '2026-08-17T03:00:00.000Z',
			lastStatus: 'idle',
			lastError: '',
			progressPct: -1,
			progressKnown: false,
			estimatedMinutes: stringValue(body, 'testType') === 'extended' ? 310 : 3
		};
		state.smartSchedules.push(schedule);
		return success(schedule, 'smart_schedule_created', 201) as DemoStorageResponse<T>;
	}
	let match = path.match(/^\/disk\/smart\/self-test\/schedules\/(\d+)$/);
	if (match && method === 'PUT') {
		const id = Number(match[1]);
		const schedule = state.smartSchedules.find((item) => item.id === id);
		if (!schedule)
			return failure(
				'smart_schedule_not_found',
				`Schedule ${id} was not found`
			) as DemoStorageResponse<T>;
		schedule.testType = stringValue(body, 'testType') === 'extended' ? 'extended' : 'short';
		schedule.cronExpr = stringValue(body, 'cronExpr', schedule.cronExpr);
		schedule.enabled = booleanValue(body, 'enabled', schedule.enabled);
		return success(schedule, 'smart_schedule_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const id = Number(match[1]);
		const index = state.smartSchedules.findIndex((item) => item.id === id);
		if (index < 0)
			return failure(
				'smart_schedule_not_found',
				`Schedule ${id} was not found`
			) as DemoStorageResponse<T>;
		state.smartSchedules.splice(index, 1);
		return mutationSuccess('smart_schedule_deleted') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/disk\/([^/]+)\/partition-table$/);
	if (match && method === 'POST') {
		const device = decodeURIComponent(match[1]);
		const disk = state.disks.find((item) => item.device === device);
		if (!disk)
			return failure('disk_not_found', `Disk ${device} was not found`) as DemoStorageResponse<T>;
		disk.gpt = true;
		return mutationSuccess('partition_table_initialized') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const device = decodeURIComponent(match[1]);
		const disk = state.disks.find((item) => item.device === device);
		if (!disk)
			return failure('disk_not_found', `Disk ${device} was not found`) as DemoStorageResponse<T>;
		if (disk.usage === 'ZFS')
			return failure(
				'disk_busy',
				`${device} belongs to an active pool`,
				409
			) as DemoStorageResponse<T>;
		disk.partitions = [];
		disk.gpt = false;
		disk.usage = 'Unused';
		return mutationSuccess('partition_table_cleared') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/disk\/([^/]+)\/partitions$/);
	if (match && method === 'POST') {
		const device = decodeURIComponent(match[1]);
		const disk = state.disks.find((item) => item.device === device);
		if (!disk)
			return failure('disk_not_found', `Disk ${device} was not found`) as DemoStorageResponse<T>;
		const sizes = Array.isArray(body.sizes) ? body.sizes.map(Number).filter(Number.isFinite) : [];
		for (const size of sizes) {
			const partNumber = disk.partitions.length + 1;
			disk.partitions.push({
				uuid: `${hostname}-${device}p${partNumber}-${Date.now().toString(36)}`,
				name: `${device}p${partNumber}`,
				usage: 'Unused',
				size
			});
		}
		disk.gpt = true;
		disk.usage = disk.partitions.length > 0 ? 'Partitions' : 'Unused';
		return mutationSuccess('partitions_created') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/disk\/partitions\/([^/]+)$/);
	if (match && method === 'DELETE') {
		const partitionName = decodeURIComponent(match[1]);
		for (const disk of state.disks) {
			const index = disk.partitions.findIndex((item) => item.name === partitionName);
			if (index < 0) continue;
			if (disk.partitions[index].usage === 'ZFS')
				return failure(
					'partition_busy',
					`${partitionName} belongs to an active pool`,
					409
				) as DemoStorageResponse<T>;
			disk.partitions.splice(index, 1);
			disk.usage = disk.partitions.length > 0 ? 'Partitions' : 'Unused';
			return mutationSuccess('partition_deleted') as DemoStorageResponse<T>;
		}
		return failure(
			'partition_not_found',
			`Partition ${partitionName} was not found`
		) as DemoStorageResponse<T>;
	}

	if (path === '/zfs/pools' && method === 'GET') {
		return success(state.pools) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/pools/disks-usage' && method === 'GET') {
		const total = state.pools.reduce((sum, pool) => sum + pool.size, 0);
		const allocated = state.pools.reduce((sum, pool) => sum + pool.allocated, 0);
		return success({
			total,
			usage: total > 0 ? (allocated / total) * 100 : 0
		}) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/pools' && method === 'POST') {
		const name = stringValue(body, 'name').trim();
		if (!name)
			return failure('invalid_pool_name', 'Pool name is required', 400) as DemoStorageResponse<T>;
		if (state.pools.some((pool) => pool.name.toLowerCase() === name.toLowerCase())) {
			return failure('pool_exists', `Pool ${name} already exists`, 409) as DemoStorageResponse<T>;
		}
		const vdevInput = Array.isArray(body.vdevs) ? body.vdevs : [];
		const vdevs: Record<string, DemoPoolVdev> = {};
		let poolSize = 0;
		for (const [index, raw] of vdevInput.entries()) {
			const value = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {};
			const devices = stringArray(value, 'devices');
			const raidType = stringValue(value, 'raidType', 'stripe');
			const sizes = devices.map((device) => {
				const disk = state.disks.find((item) => item.device === device);
				if (disk) return disk.size;
				for (const candidate of state.disks) {
					const partition = candidate.partitions.find((item) => item.name === device);
					if (partition) return partition.size;
				}
				return 64 * GIB;
			});
			const total = sizes.reduce((sum, size) => sum + size, 0);
			const usable = raidType === 'mirror' ? Math.min(...sizes) : total;
			poolSize += Number.isFinite(usable) ? usable : 0;
			const key =
				raidType === 'stripe' && devices.length === 1 ? devices[0] : `${raidType}-${index}`;
			if (raidType === 'stripe' && devices.length === 1) {
				vdevs[key] = leafVdev(devices[0], usable, 0);
			} else {
				vdevs[key] = {
					name: key,
					vdev_type: raidType,
					guid: `${hostname}-${name}-${key}`,
					class: 'normal',
					state: 'ONLINE',
					size: usable,
					free: usable,
					allocated: 0,
					fragmentation: 0,
					properties: null,
					vdevs: Object.fromEntries(
						devices.map((device, deviceIndex) => [device, leafVdev(device, sizes[deviceIndex], 0)])
					)
				};
			}
		}
		if (Object.keys(vdevs).length === 0)
			return failure('no_vdevs', 'At least one device is required', 400) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? (body.properties as Record<string, unknown>)
				: {};
		const pool: DemoPool = {
			name,
			type: 'zpool',
			state: 'ONLINE',
			size: poolSize,
			free: poolSize,
			allocated: 0,
			fragmentation: 0,
			dedup_ratio: 1,
			pool_guid: `${hostname}-${name}-${Date.now().toString(36)}`,
			txg: '1',
			spa_version: '5000',
			zpl_version: '5',
			properties: Object.fromEntries(
				Object.entries(properties).map(([key, value]) => [key, property(String(value))])
			),
			vdevs,
			spares: null,
			logs: null,
			l2cache: null,
			special: null,
			dedup: null
		};
		state.pools.push(pool);
		state.datasets.push(
			dataset(name, `${pool.pool_guid}-root`, 'FILESYSTEM', 256 * 1024 ** 2, poolSize, {
				mountpoint: `/${name}`,
				mounted: 'yes'
			})
		);
		updateDiskUsage(state);
		return mutationSuccess('pool_created', 201) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/pools/scrub/schedules' && method === 'GET') {
		return success(structuredClone(state.scrubSchedules)) as DemoStorageResponse<T>;
	}
	const scrubScheduleMatch = path.match(/^\/zfs\/pools\/scrub\/schedules\/(\d+)$/);
	if (
		(path === '/zfs/pools/scrub/schedules' && method === 'POST') ||
		(scrubScheduleMatch && method === 'PUT')
	) {
		const guid = stringValue(body, 'poolGuid');
		const existing = scrubScheduleMatch
			? state.scrubSchedules.find((schedule) => schedule.id === Number(scrubScheduleMatch[1]))
			: undefined;
		if (scrubScheduleMatch && !existing)
			return failure('scrub_schedule_not_found', 'schedule_not_found') as DemoStorageResponse<T>;
		if (existing?.active)
			return failure(
				'scrub_schedule_update_failed',
				'pool_scrub_active',
				409
			) as DemoStorageResponse<T>;
		if (existing && existing.poolGuid !== guid)
			return failure(
				'invalid_scrub_schedule_payload',
				'scrub_schedule_pool_cannot_change',
				400
			) as DemoStorageResponse<T>;
		const pool = state.pools.find(
			(candidate) => candidate.pool_guid === guid && state.usablePools.includes(candidate.name)
		);
		const enabled = booleanValue(body, 'enabled');
		if (!pool && (!existing || enabled))
			return failure(
				'scrub_schedule_create_failed',
				'scrub_pool_unavailable_or_unmanaged'
			) as DemoStorageResponse<T>;
		const cronExpr = stringValue(body, 'cronExpr').trim();
		if (cronExpr.split(/\s+/).length !== 5)
			return failure(
				'invalid_scrub_schedule_payload',
				'scrub_schedule_requires_five_field_cron',
				400
			) as DemoStorageResponse<T>;
		const schedule: PoolScrubSchedule = existing || {
			id: Math.max(0, ...state.scrubSchedules.map((candidate) => candidate.id)) + 1,
			poolGuid: guid,
			poolName: pool!.name,
			cronExpr,
			enabled,
			active: state.scrubRuns.some((run) => run.poolGuid === guid && isPoolScrubActive(run.status)),
			queuedAt: null,
			lastRunAt: null,
			nextRunAt: null,
			lastStatus: 'idle',
			lastError: '',
			progressPct: -1,
			progressKnown: false
		};
		schedule.cronExpr = cronExpr;
		schedule.enabled = enabled;
		schedule.queuedAt = null;
		schedule.lastError = '';
		if (schedule.lastStatus === 'queued') schedule.lastStatus = 'idle';
		schedule.nextRunAt = new Date(
			Date.now() + (cronExpr === '* * * * *' ? 60_000 : 7 * 86400_000)
		).toISOString();
		if (!existing) state.scrubSchedules.push(schedule);
		return success(
			structuredClone(schedule),
			existing ? 'scrub_schedule_updated' : 'scrub_schedule_created',
			existing ? 200 : 201
		) as DemoStorageResponse<T>;
	}
	if (scrubScheduleMatch && method === 'DELETE') {
		const schedule = state.scrubSchedules.find(
			(candidate) => candidate.id === Number(scrubScheduleMatch[1])
		);
		if (!schedule)
			return failure('scrub_schedule_not_found', 'schedule_not_found') as DemoStorageResponse<T>;
		if (schedule.active)
			return failure(
				'scrub_schedule_delete_failed',
				'pool_scrub_active',
				409
			) as DemoStorageResponse<T>;
		state.scrubSchedules = state.scrubSchedules.filter((candidate) => candidate.id !== schedule.id);
		return mutationSuccess('scrub_schedule_deleted') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)\/scrub\/runs$/);
	if (match && method === 'GET') {
		const guid = match[1];
		return success(
			structuredClone(
				state.scrubRuns
					.filter((run) => run.poolGuid === guid)
					.sort((a, b) => Date.parse(b.requestedAt) - Date.parse(a.requestedAt))
					.slice(0, 65)
			)
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)\/status$/);
	if (match && method === 'GET') {
		const guid = decodeURIComponent(match[1]);
		const pool = state.pools.find((item) => item.pool_guid === guid);
		return (
			pool
				? success(
						poolStatus(
							pool,
							state.scrubRuns
								.filter((run) => run.poolGuid === guid && run.startedAt !== null)
								.sort((a, b) => Date.parse(b.requestedAt) - Date.parse(a.requestedAt))[0]
						)
					)
				: failure('pool_not_found', `Pool ${guid} was not found`)
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)\/scrub$/);
	if (match && method === 'POST') {
		const guid = decodeURIComponent(match[1]);
		const pool = state.pools.find(
			(pool) => pool.pool_guid === guid && state.usablePools.includes(pool.name)
		);
		if (!pool)
			return failure('pool_not_found', `Pool ${guid} was not found`) as DemoStorageResponse<T>;
		if (
			state.scrubRuns.some((run) => run.poolGuid === guid && isPoolScrubActive(run.status)) ||
			state.scrubSchedules.some(
				(schedule) => schedule.poolGuid === guid && schedule.lastStatus === 'queued'
			)
		) {
			return failure(
				'pool_scrub_failed',
				'pool_scan_already_active_or_queued',
				409
			) as DemoStorageResponse<T>;
		}
		startDemoScrub(state, pool);
		return mutationSuccess('pool_scrub_started') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)\/replace-device$/);
	if (match && method === 'POST') {
		const guid = decodeURIComponent(match[1]);
		const pool = state.pools.find((item) => item.pool_guid === guid);
		const oldName = stringValue(body, 'old');
		const newName = stringValue(body, 'new');
		const replacementDisk = state.disks.find((item) => item.device === newName);
		const replacementPartition = state.disks
			.flatMap((item) => item.partitions)
			.find((item) => item.name === newName);
		if (
			!pool ||
			!newName ||
			!replaceVdevName(
				pool.vdevs,
				oldName,
				newName,
				replacementDisk?.size ?? replacementPartition?.size ?? 64 * GIB
			)
		) {
			return failure(
				'device_replace_failed',
				'Unable to replace the selected device',
				409
			) as DemoStorageResponse<T>;
		}
		updateDiskUsage(state);
		return mutationSuccess('pool_device_replaced') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)\/detach$/);
	if (match && method === 'POST') {
		const guid = decodeURIComponent(match[1]);
		const pool = state.pools.find((item) => item.pool_guid === guid);
		if (!pool || !detachVdev(pool.vdevs, stringValue(body, 'device')))
			return failure(
				'device_detach_failed',
				'Unable to detach the selected device',
				409
			) as DemoStorageResponse<T>;
		updateDiskUsage(state);
		return mutationSuccess('pool_device_detached') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/pools\/([^/]+)$/);
	if (match && method === 'PATCH') {
		const guid = decodeURIComponent(match[1]);
		const pool = state.pools.find((item) => item.pool_guid === guid);
		if (!pool)
			return failure('pool_not_found', `Pool ${guid} was not found`) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? (body.properties as Record<string, unknown>)
				: {};
		for (const [key, value] of Object.entries(properties))
			pool.properties[key] = property(String(value));
		const spareNames = stringArray(body, 'spares');
		pool.spares = spareNames.length
			? Object.fromEntries(
					spareNames.map((name) => {
						const disk = state.disks.find((item) => item.device === name);
						const partition = state.disks
							.flatMap((item) => item.partitions)
							.find((item) => item.name === name);
						return [name, leafVdev(name, disk?.size ?? partition?.size ?? 64 * GIB, 0)];
					})
				)
			: null;
		updateDiskUsage(state);
		return mutationSuccess('pool_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const guid = decodeURIComponent(match[1]);
		const index = state.pools.findIndex((item) => item.pool_guid === guid);
		if (index < 0)
			return failure('pool_not_found', `Pool ${guid} was not found`) as DemoStorageResponse<T>;
		if (state.scrubRuns.some((run) => run.poolGuid === guid && isPoolScrubActive(run.status))) {
			return failure('pool_delete_failed', 'pool_scrub_active', 409) as DemoStorageResponse<T>;
		}
		const poolName = state.pools[index].name;
		const shared = iscsiVolumeConflict(state, (zvol) => zvol.startsWith(`${poolName}/`));
		if (shared) return shared as DemoStorageResponse<T>;
		for (const schedule of state.scrubSchedules.filter((schedule) => schedule.poolGuid === guid)) {
			schedule.enabled = false;
			schedule.queuedAt = null;
			schedule.nextRunAt = null;
			schedule.lastStatus = 'idle';
			schedule.lastError = 'pool was destroyed';
		}
		const [pool] = state.pools.splice(index, 1);
		state.datasets = state.datasets.filter((item) => item.pool !== pool.name);
		state.periodicSnapshots = state.periodicSnapshots.filter((item) => item.pool !== pool.name);
		state.sambaShares = state.sambaShares.filter((share) =>
			state.datasets.some((item) => item.guid === share.dataset)
		);
		for (const share of state.nfsShares) {
			if (!state.datasets.some((item) => item.guid === share.dataset)) share.enabled = false;
		}
		updateDiskUsage(state);
		return mutationSuccess('pool_deleted') as DemoStorageResponse<T>;
	}

	if (path === '/zfs/dashboard/snapshot' && method === 'GET') {
		return success(dashboardSnapshot(state)) as DemoStorageResponse<T>;
	}
	if (
		(path === '/zfs/dashboard/history' || path === '/zfs/dashboard/history/delta') &&
		method === 'GET'
	) {
		const maxPoints = Math.max(12, Number(parsed.searchParams.get('maxPoints') || 72));
		const history = dashboardHistory(state, maxPoints);
		const poolGuid = parsed.searchParams.get('poolGuid') ?? '';
		if (poolGuid) history.pools = history.pools.filter((pool) => pool.guid === poolGuid);
		return success(history) as DemoStorageResponse<T>;
	}

	if ((path === '/zfs/datasets' || path === '/zfs/datasets/paginated') && method === 'GET') {
		const items = datasetList(state, parsed);
		const remote =
			path.endsWith('/paginated') ||
			parsed.searchParams.has('datasetType') ||
			parsed.searchParams.has('page') ||
			parsed.searchParams.has('size');
		return success(remote ? paginated(items, parsed) : items) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets' && method === 'DELETE') {
		const guids = parsed.searchParams.getAll('guid');
		for (const guid of guids) {
			const shared = datasetVolumeConflict(state, guid);
			if (shared) return shared as DemoStorageResponse<T>;
		}
		let deleted = 0;
		for (const guid of guids) if (removeDataset(state, guid)) deleted += 1;
		return success({ deleted }, 'datasets_deleted') as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/filesystem' && method === 'POST') {
		const parent = stringValue(body, 'parent');
		const name = stringValue(body, 'name').trim();
		const parentDataset = state.datasets.find(
			(item) => item.name === parent && item.type === 'FILESYSTEM'
		);
		if (!parentDataset || !name)
			return failure(
				'invalid_dataset',
				'A parent and name are required',
				400
			) as DemoStorageResponse<T>;
		const fullName = `${parent}/${name}`;
		if (state.datasets.some((item) => item.name === fullName))
			return failure('dataset_exists', `${fullName} already exists`, 409) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? Object.fromEntries(
						Object.entries(body.properties as Record<string, unknown>)
							.filter(([, value]) => value !== undefined)
							.map(([key, value]) => [key, String(value)])
					)
				: {};
		state.datasets.push(
			dataset(
				fullName,
				nextGuid(`${hostname}-filesystem`, state.datasets),
				'FILESYSTEM',
				0,
				parentDataset.available,
				{ mounted: 'yes', ...properties }
			)
		);
		return mutationSuccess('filesystem_created', 201) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/filesystem\/([^/]+)$/);
	if (match && method === 'PATCH') {
		const guid = decodeURIComponent(match[1]);
		const item = state.datasets.find(
			(dataset) => dataset.guid === guid && dataset.type === 'FILESYSTEM'
		);
		if (!item)
			return failure(
				'filesystem_not_found',
				`Filesystem ${guid} was not found`
			) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? (body.properties as Record<string, unknown>)
				: {};
		for (const [key, value] of Object.entries(properties)) {
			if (value !== undefined) item.properties[key] = String(value);
		}
		return mutationSuccess('filesystem_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const guid = decodeURIComponent(match[1]);
		const shared = datasetVolumeConflict(state, guid);
		if (shared) return shared as DemoStorageResponse<T>;
		return (
			removeDataset(state, guid)
				? mutationSuccess('filesystem_deleted')
				: failure('filesystem_not_found', `Filesystem ${guid} was not found`)
		) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/volume' && method === 'POST') {
		const parent = stringValue(body, 'parent');
		const name = stringValue(body, 'name').trim();
		const parentDataset = state.datasets.find((item) => item.name === parent);
		if (!parentDataset || !name)
			return failure(
				'invalid_volume',
				'A parent and name are required',
				400
			) as DemoStorageResponse<T>;
		const fullName = `${parent}/${name}`;
		if (state.datasets.some((item) => item.name === fullName))
			return failure('dataset_exists', `${fullName} already exists`, 409) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? Object.fromEntries(
						Object.entries(body.properties as Record<string, unknown>).map(([key, value]) => [
							key,
							String(value)
						])
					)
				: {};
		const size = byteSizeValue(properties.volsize, 16 * GIB);
		state.datasets.push(
			dataset(
				fullName,
				nextGuid(`${hostname}-volume`, state.datasets),
				'VOLUME',
				size,
				parentDataset.available,
				{
					volsize: String(size),
					volblocksize: '16K',
					volmode: 'dev',
					...properties
				}
			)
		);
		return mutationSuccess('volume_created', 201) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/volume\/([^/]+)\/flash$/);
	if (match && method === 'POST') {
		const guid = decodeURIComponent(match[1]);
		const item = state.datasets.find(
			(dataset) => dataset.guid === guid && dataset.type === 'VOLUME'
		);
		return (
			item
				? mutationSuccess('volume_flashed')
				: failure('volume_not_found', `Volume ${guid} was not found`)
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/volume\/([^/]+)$/);
	if (match && method === 'PATCH') {
		const guid = decodeURIComponent(match[1]);
		const item = state.datasets.find(
			(dataset) => dataset.guid === guid && dataset.type === 'VOLUME'
		);
		if (!item)
			return failure('volume_not_found', `Volume ${guid} was not found`) as DemoStorageResponse<T>;
		const properties =
			typeof body.properties === 'object' && body.properties !== null
				? (body.properties as Record<string, unknown>)
				: {};
		for (const [key, value] of Object.entries(properties)) item.properties[key] = String(value);
		if (properties.volsize) item.used = byteSizeValue(properties.volsize, item.used);
		return mutationSuccess('volume_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const guid = decodeURIComponent(match[1]);
		const shared = datasetVolumeConflict(state, guid);
		if (shared) return shared as DemoStorageResponse<T>;
		return (
			removeDataset(state, guid)
				? mutationSuccess('volume_deleted')
				: failure('volume_not_found', `Volume ${guid} was not found`)
		) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/snapshot' && method === 'POST') {
		const guid = stringValue(body, 'guid');
		const source = state.datasets.find((item) => item.guid === guid);
		const name = stringValue(body, 'name').trim();
		if (!source || !name)
			return failure(
				'invalid_snapshot',
				'A dataset and snapshot name are required',
				400
			) as DemoStorageResponse<T>;
		const createFor = booleanValue(body, 'recursive')
			? state.datasets.filter(
					(item) =>
						item.type !== 'SNAPSHOT' &&
						(item.name === source.name || item.name.startsWith(`${source.name}/`))
				)
			: [source];
		for (const item of createFor) {
			state.datasets.push(
				dataset(
					`${item.name}@${name}`,
					nextGuid(`${hostname}-snapshot`, state.datasets),
					'SNAPSHOT',
					Math.max(64 * 1024 ** 2, item.used * 0.03),
					0,
					{ readonly: 'on', written: String(Math.max(64 * 1024 ** 2, item.used * 0.03)) }
				)
			);
		}
		return mutationSuccess('snapshot_created', 201) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/snapshot\/([^/]+)\/rollback$/);
	if (match && method === 'POST') {
		const guid = decodeURIComponent(match[1]);
		return (
			state.datasets.some((item) => item.guid === guid && item.type === 'SNAPSHOT')
				? mutationSuccess('snapshot_rolled_back')
				: failure('snapshot_not_found', `Snapshot ${guid} was not found`)
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/snapshot\/([^/]+)$/);
	if (match && method === 'DELETE') {
		const guid = decodeURIComponent(match[1]);
		const index = state.datasets.findIndex(
			(item) => item.guid === guid && item.type === 'SNAPSHOT'
		);
		if (index < 0)
			return failure(
				'snapshot_not_found',
				`Snapshot ${guid} was not found`
			) as DemoStorageResponse<T>;
		state.datasets.splice(index, 1);
		return mutationSuccess('snapshot_deleted') as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/snapshot/periodic' && method === 'GET') {
		return success(state.periodicSnapshots) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/snapshot/periodic' && method === 'POST') {
		const guid = stringValue(body, 'guid');
		const source = state.datasets.find((item) => item.guid === guid);
		if (!source)
			return failure(
				'dataset_not_found',
				`Dataset ${guid} was not found`
			) as DemoStorageResponse<T>;
		const periodic: DemoPeriodicSnapshot = {
			id: nextID(state.periodicSnapshots),
			guid,
			prefix: stringValue(body, 'prefix', 'auto'),
			recursive: booleanValue(body, 'recursive'),
			interval: numberValue(body, 'interval', 86400),
			cronExpr: stringValue(body, 'cronExpr', '0 2 * * *'),
			pool: source.pool,
			keepLast: numberValue(body, 'keepLast') || undefined,
			maxAgeDays: numberValue(body, 'maxAgeDays') || undefined,
			keepHourly: numberValue(body, 'keepHourly') || undefined,
			keepDaily: numberValue(body, 'keepDaily') || undefined,
			keepWeekly: numberValue(body, 'keepWeekly') || undefined,
			keepMonthly: numberValue(body, 'keepMonthly') || undefined,
			keepYearly: numberValue(body, 'keepYearly') || undefined,
			createdAt: new Date().toISOString(),
			lastRunAt: new Date().toISOString(),
			lastExecutedAt: new Date().toISOString()
		};
		state.periodicSnapshots.push(periodic);
		return mutationSuccess('periodic_snapshot_created', 201) as DemoStorageResponse<T>;
	}
	if (path === '/zfs/datasets/snapshot/periodic' && method === 'DELETE') {
		const submitted = Array.isArray(body.ids) ? body.ids : [];
		const ids = submitted.filter(
			(value): value is number => typeof value === 'number' && Number.isInteger(value) && value > 0
		);
		if (
			ids.length === 0 ||
			ids.length > 1024 ||
			ids.length !== submitted.length ||
			new Set(ids).size !== ids.length
		) {
			return failure(
				'invalid_request',
				'invalid_periodic_snapshot_job_ids',
				400
			) as DemoStorageResponse<T>;
		}
		const missing = ids.find(
			(id) => !state.periodicSnapshots.some((snapshot) => snapshot.id === id)
		);
		if (missing !== undefined) {
			return failure(
				'periodic_snapshots_delete_failed',
				`periodic_snapshot_job_${missing}_not_found`
			) as DemoStorageResponse<T>;
		}
		const selected = new Set(ids);
		state.periodicSnapshots = state.periodicSnapshots.filter(
			(snapshot) => !selected.has(snapshot.id)
		);
		return mutationSuccess('deleted_periodic_snapshots') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/zfs\/datasets\/snapshot\/periodic\/(\d+)$/);
	if (match && method === 'PATCH') {
		const id = Number(match[1]);
		const periodic = state.periodicSnapshots.find((item) => item.id === id);
		if (!periodic)
			return failure(
				'periodic_snapshot_not_found',
				`Schedule ${id} was not found`
			) as DemoStorageResponse<T>;
		if ('interval' in body) periodic.interval = numberValue(body, 'interval');
		if ('cronExpr' in body) periodic.cronExpr = stringValue(body, 'cronExpr');
		for (const key of [
			'keepLast',
			'maxAgeDays',
			'keepHourly',
			'keepDaily',
			'keepWeekly',
			'keepMonthly',
			'keepYearly'
		] as const) {
			if (!(key in body)) continue;
			const value = numberValue(body, key);
			periodic[key] = value || undefined;
		}
		return mutationSuccess('periodic_snapshot_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const id = Number(match[1]);
		const index = state.periodicSnapshots.findIndex((item) => item.id === id);
		if (index < 0)
			return failure(
				'periodic_snapshot_not_found',
				`Schedule ${id} was not found`
			) as DemoStorageResponse<T>;
		state.periodicSnapshots.splice(index, 1);
		return mutationSuccess('periodic_snapshot_deleted') as DemoStorageResponse<T>;
	}

	if (path === '/system/file-explorer' && method === 'GET') {
		const id = parsed.searchParams.get('id') ?? '/';
		return success(directoryEntries(state, id)) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/properties' && method === 'GET') {
		const entry = state.files[normalizePath(parsed.searchParams.get('id') ?? '')];
		if (!entry)
			return failure(
				'file_explorer_entry_not_found',
				'file_explorer_entry_not_found'
			) as DemoStorageResponse<T>;
		const details = demoFileDetails(entry);
		return success({
			...details,
			uid: demoAccountID(demoFileAccounts.users, details.owner ?? ''),
			gid: demoAccountID(demoFileAccounts.groups, details.group ?? ''),
			...(entry.type === 'file' ? { allocated: Math.ceil((entry.size ?? 0) / 4096) * 4096 } : {}),
			created: entry.date,
			accessed: entry.date
		}) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/usage' && method === 'GET') {
		const root = normalizePath(parsed.searchParams.get('id') ?? '/');
		const inside = Object.values(state.files).filter(
			(entry) => root === '/' || entry.id.startsWith(`${root}/`)
		);
		const bytes = inside.reduce((total, entry) => total + (entry.size ?? 0), 0);
		return success({
			files: inside.filter((entry) => entry.type === 'file').length,
			folders: inside.filter((entry) => entry.type === 'folder').length,
			bytes,
			allocated: bytes,
			mounts: 0,
			unreadable: 0
		}) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/accounts' && method === 'GET') {
		return success(demoFileAccounts) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/permissions' && method === 'POST') {
		const root = normalizePath(stringValue(body, 'id'));
		const entry = state.files[root];
		if (!entry)
			return failure(
				'file_explorer_entry_not_found',
				'file_explorer_entry_not_found'
			) as DemoStorageResponse<T>;
		const owner = stringValue(body, 'owner');
		const group = stringValue(body, 'group');
		const mode = stringValue(body, 'mode');
		if (mode && !/^[0-7]{1,4}$/.test(mode))
			return failure(
				'file_explorer_invalid_mode',
				'file_explorer_invalid_mode',
				400
			) as DemoStorageResponse<T>;
		const before = parseInt(demoFileDetails(entry).mode ?? '0', 8);
		const after = mode ? parseInt(mode, 8) : before;
		const add = after & ~before & 0o777;
		const remove = before & ~after & 0o777;
		const targets = booleanValue(body, 'recursive')
			? Object.values(state.files).filter(
					(item) => item.id === root || item.id.startsWith(`${root}/`)
				)
			: [entry];
		for (const item of targets) {
			const current = parseInt(demoFileDetails(item).mode ?? '0', 8);
			const executable = item.type === 'folder' || (current & 0o111) !== 0;
			const next = item === entry ? after : (current & ~remove) | (executable ? add : add & ~0o111);
			state.files[item.id] = {
				...item,
				mode: next.toString(8).padStart(4, '0'),
				...(owner ? { owner } : {}),
				...(group ? { group } : {})
			};
		}
		return success(
			{ updated: targets.length, failed: 0, mounts: 0 },
			'file_permissions_changed'
		) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/list' && method === 'GET') {
		const entries = directoryEntries(state, parsed.searchParams.get('id') ?? '/');
		const limit = Number(parsed.searchParams.get('limit')) || 10000;
		const query = (parsed.searchParams.get('q') ?? '').trim().toLowerCase();
		const matched = query
			? entries.filter((entry) =>
					entry.id
						.slice(entry.id.lastIndexOf('/') + 1)
						.toLowerCase()
						.includes(query)
				)
			: entries;
		return success({
			entries: matched.slice(0, limit),
			total: entries.length,
			matched: matched.length,
			truncated: matched.length > limit
		}) as DemoStorageResponse<T>;
	}
	if (path === '/auth/download-tickets' && method === 'POST') {
		return success(
			{
				ticket: `demo-${Date.now().toString(36)}`,
				expiresAt: new Date(Date.now() + 60_000).toISOString()
			},
			'download_ticket_created'
		) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer' && method === 'POST') {
		const parent = normalizePath(stringValue(body, 'path', '/'));
		const name = stringValue(body, 'name').trim();
		if (!name || name.includes('/'))
			return failure(
				'invalid_file_name',
				'Enter a valid file or folder name',
				400
			) as DemoStorageResponse<T>;
		const id = joinPath(parent, name);
		if (state.files[id])
			return failure('file_exists', `${id} already exists`, 409) as DemoStorageResponse<T>;
		state.files[id] = {
			id,
			date: new Date().toISOString(),
			type: booleanValue(body, 'isFolder') ? 'folder' : 'file',
			...(booleanValue(body, 'isFolder') ? { lazy: true } : { size: numberValue(body, 'size', 0) })
		};
		return mutationSuccess('file_created', 201) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/upload' && method === 'POST') {
		return success(
			`demo-upload-${Date.now().toString(36)}`,
			'upload_complete',
			201
		) as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/upload' && method === 'DELETE') {
		return mutationSuccess('upload_reverted') as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/rename' && method === 'POST') {
		const source = normalizePath(stringValue(body, 'id'));
		const newName = stringValue(body, 'newName').trim();
		const entry = state.files[source];
		if (!entry)
			return failure('file_not_found', `${source} was not found`) as DemoStorageResponse<T>;
		const destination = joinPath(parentPath(source), newName);
		if (state.files[destination])
			return failure('file_exists', `${destination} already exists`, 409) as DemoStorageResponse<T>;
		renameFileTree(state, source, destination);
		return mutationSuccess('file_renamed') as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/delete' && method === 'POST') {
		const paths = stringArray(body, 'paths');
		for (const item of paths) deleteFileTree(state, item);
		return success({ deleted: paths.length }, 'files_deleted') as DemoStorageResponse<T>;
	}
	if (path === '/system/file-explorer/copy-or-move-batch' && method === 'POST') {
		const items = Array.isArray(body.items) ? body.items : [];
		const move = booleanValue(body, 'move');
		for (const value of items) {
			if (typeof value !== 'object' || value === null) continue;
			const item = value as Record<string, unknown>;
			const source = stringValue(item, 'source');
			const destination = stringValue(item, 'destination', '/');
			if (state.files[normalizePath(source)]) moveFileTree(state, source, destination, !move);
		}
		return mutationSuccess(move ? 'files_moved' : 'files_copied') as DemoStorageResponse<T>;
	}

	if (path === '/samba/config' && method === 'GET') {
		return success(state.sambaConfig) as DemoStorageResponse<T>;
	}
	if (path === '/samba/config' && method === 'PUT') {
		state.sambaConfig = {
			id: state.sambaConfig.id,
			unixCharset: stringValue(body, 'unixCharset', state.sambaConfig.unixCharset),
			workgroup: stringValue(body, 'workgroup', state.sambaConfig.workgroup),
			serverString: stringValue(body, 'serverString', state.sambaConfig.serverString),
			interfaces: stringValue(body, 'interfaces', state.sambaConfig.interfaces),
			bindInterfacesOnly: booleanValue(
				body,
				'bindInterfacesOnly',
				state.sambaConfig.bindInterfacesOnly
			),
			appleExtensions: booleanValue(body, 'appleExtensions', state.sambaConfig.appleExtensions),
			advertiseMdns: booleanValue(body, 'advertiseMdns', state.sambaConfig.advertiseMdns),
			extraGlobalConfig: stringValue(body, 'extraGlobalConfig', state.sambaConfig.extraGlobalConfig)
		};
		return success(state.sambaConfig, 'samba_global_config_updated') as DemoStorageResponse<T>;
	}
	if (path === '/samba/shares' && method === 'GET') {
		return success(
			state.sambaShares.map((share) => sambaShareView(state, share)),
			'shares_retrieved'
		) as DemoStorageResponse<T>;
	}
	if (path === '/samba/shares' && method === 'POST') {
		const conflict = demoShareConflict(state, body);
		if (conflict)
			return failure(
				'failed_to_create_share',
				conflict.error,
				conflict.status
			) as DemoStorageResponse<T>;
		const share = buildSambaShare(state, nextID(state.sambaShares), body);
		demoPermissionJob(body, share);
		state.sambaShares.push(share);
		return success(sambaShareView(state, share), 'share_created', 201) as DemoStorageResponse<T>;
	}
	if (path === '/samba/status' && method === 'GET') {
		const running = state.services.includes('samba-server');
		const share = running ? state.sambaShares.find((item) => item.enabled) : undefined;
		const session = '3184588419';
		return success({
			serviceEnabled: running,
			running,
			version: '4.23.13',
			sessions: share
				? [
						{
							id: session,
							pid: '8123',
							username: 'deploy',
							group: 'operators',
							remoteMachine: '192.0.2.24',
							hostname: 'ipv4:192.0.2.24:51234',
							dialect: 'SMB3_11',
							encryption: 'AES-128-GCM partial',
							signing: 'AES-128-GMAC partial'
						}
					]
				: [],
			connections: share
				? [
						{
							share: share.name,
							sessionId: session,
							pid: '8123',
							machine: '192.0.2.24',
							connectedAt: new Date(Date.now() - 42 * 60_000).toISOString(),
							encryption: 'AES-128-GCM full',
							signing: 'AES-128-GMAC full'
						}
					]
				: [],
			openFiles: share ? 3 : 0
		}) as DemoStorageResponse<T>;
	}
	if (path === '/samba/principals' && method === 'GET') {
		return success({
			users: state.users
				.filter((user) => user.source === 'pam')
				.map((user) => ({ id: user.id, username: user.username, sambaAccount: true })),
			groups: state.groups.map((group) => ({ id: group.id, name: group.name }))
		}) as DemoStorageResponse<T>;
	}
	if (path === '/samba/datasets' && method === 'GET') {
		return success(
			state.datasets
				.filter((item) => item.type === 'FILESYSTEM')
				.map((item) => {
					const owner = state.sambaShares.find((share) => share.dataset === item.guid);
					const block = demoShareBlock(state, item);
					return {
						guid: item.guid,
						name: item.name,
						mountpoint: item.mountpoint,
						mounted: item.properties.mounted === 'yes',
						...(owner ? { sharedBy: { id: owner.id, name: owner.name } } : {}),
						...(block ? { block } : {})
					};
				})
				.sort((left, right) => left.name.localeCompare(right.name))
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/samba\/shares\/(\d+)\/permissions-job$/);
	if (match && method === 'DELETE') {
		return failure(
			'permissions_job_not_running',
			'permissions_job_not_running'
		) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/samba\/shares\/(\d+)\/enabled$/);
	if (match && method === 'PUT') {
		const id = Number(match[1]);
		const share = state.sambaShares.find((item) => item.id === id);
		if (!share)
			return failure('failed_to_set_share_enabled', 'share_not_found') as DemoStorageResponse<T>;
		share.enabled = booleanValue(body, 'enabled', share.enabled);
		share.updatedAt = new Date().toISOString();
		return success(sambaShareView(state, share), 'share_state_updated') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/samba\/shares\/(\d+)$/);
	if (match && method === 'PUT') {
		const id = Number(match[1]);
		const index = state.sambaShares.findIndex((item) => item.id === id);
		if (index < 0)
			return failure('failed_to_update_share', 'share_not_found') as DemoStorageResponse<T>;
		const conflict = demoShareConflict(state, body, id);
		if (conflict)
			return failure(
				'failed_to_update_share',
				conflict.error,
				conflict.status
			) as DemoStorageResponse<T>;
		const share = buildSambaShare(state, id, body, state.sambaShares[index]);
		demoPermissionJob(body, share);
		state.sambaShares[index] = share;
		return success(sambaShareView(state, share), 'share_updated') as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const id = Number(match[1]);
		const index = state.sambaShares.findIndex((item) => item.id === id);
		if (index < 0)
			return failure('failed_to_delete_share', 'share_not_found') as DemoStorageResponse<T>;
		state.sambaShares.splice(index, 1);
		return mutationSuccess('share_deleted') as DemoStorageResponse<T>;
	}
	if (path === '/samba/audit-logs' && method === 'GET') {
		const params = parsed.searchParams;
		const search = (params.get('q') ?? '').trim().toLowerCase();
		const share = params.get('share') ?? '';
		const user = (params.get('user') ?? '').trim().toLowerCase();
		const actions = (params.get('action') ?? '').split(',').filter(Boolean);
		const from = params.get('from') ? Date.parse(params.get('from')!) : NaN;
		const to = params.get('to') ? Date.parse(params.get('to')!) : NaN;
		const sortKeys: Record<string, keyof DemoSambaAuditRow> = {
			id: 'id',
			action: 'action',
			share: 'share',
			user: 'user',
			client: 'client',
			ip: 'ip',
			path: 'path',
			target: 'target',
			occurrences: 'occurrences',
			created_at: 'createdAt',
			createdat: 'createdAt'
		};
		const requested = sortKeys[(params.get('sort[0][field]') ?? '').toLowerCase()];
		const sortKey = requested ?? 'id';
		const descending = requested
			? (params.get('sort[0][dir]') ?? '').toUpperCase() === 'DESC'
			: true;
		const rows = state.sambaAuditRows
			.map((row) => ({ ...row, occurrences: row.occurrences ?? 1 }))
			.filter((row) => !share || row.share === share)
			.filter((row) => !user || row.user.toLowerCase().includes(user))
			.filter((row) => actions.length === 0 || actions.includes(row.action))
			.filter(
				(row) =>
					!search ||
					[row.path, row.target, row.user, row.share, row.client, row.ip].some((value) =>
						value.toLowerCase().includes(search)
					)
			)
			.filter((row) => Number.isNaN(from) || Date.parse(row.createdAt) >= from)
			.filter((row) => Number.isNaN(to) || Date.parse(row.createdAt) <= to)
			.sort((left, right) => {
				const order = String(left[sortKey] ?? '').localeCompare(
					String(right[sortKey] ?? ''),
					undefined,
					{ numeric: true }
				);
				return descending ? -order : order;
			});
		const page = Math.max(1, Number(params.get('page') || 1));
		const size = Math.max(1, Math.min(500, Number(params.get('size') || 100)));
		return success({
			last_page: Math.ceil(rows.length / size),
			total: rows.length,
			data: rows.slice((page - 1) * size, page * size)
		}) as DemoStorageResponse<T>;
	}

	if (path === '/nfs/config' && method === 'GET') {
		return success(state.nfsConfig) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/config' && method === 'PUT') {
		const protocol = stringValue(
			body,
			'protocol',
			state.nfsConfig.protocol
		) as NFSConfig['protocol'];
		const udp = booleanValue(body, 'udp', false);
		if (udp && protocol === 'v4') {
			return nfsValidation(
				'udp',
				'udp_requires_nfsv3',
				'UDP is only available with NFSv3.'
			) as DemoStorageResponse<T>;
		}
		const minThreads = numberValue(body, 'minThreads', 0);
		const maxThreads = numberValue(body, 'maxThreads', 0);
		if (
			(minThreads || maxThreads) &&
			(minThreads < 1 || maxThreads > 256 || minThreads > maxThreads)
		) {
			return nfsValidation(
				'minThreads',
				'invalid_thread_range',
				'Set both thread bounds between 1 and 256, or use 0 for automatic.'
			) as DemoStorageResponse<T>;
		}
		state.nfsConfig = {
			protocol,
			v4MaxVersion: stringValue(
				body,
				'v4MaxVersion',
				state.nfsConfig.v4MaxVersion
			) as NFSConfig['v4MaxVersion'],
			numericIds: booleanValue(body, 'numericIds', false),
			udp,
			allowNonroot: booleanValue(body, 'allowNonroot', false),
			bindAddresses: stringArray(body, 'bindAddresses'),
			mountdPort: numberValue(body, 'mountdPort', 0),
			minThreads,
			maxThreads,
			kerberosPrincipal: stringValue(body, 'kerberosPrincipal').trim()
		};
		return nfsMutation(state) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/shares' && method === 'GET') {
		return success(
			state.nfsShares.map((share) => nfsShareView(state, share))
		) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/shares' && method === 'POST') {
		const share = nfsShareFromBody(body);
		const problem = nfsShareProblem(state, share);
		if (problem) return problem as DemoStorageResponse<T>;
		share.id = nextID(state.nfsShares);
		const view = nfsShareView(state, share);
		const saved = { ...share, datasetName: view.datasetName, mountpoint: view.mountpoint };
		state.nfsShares.push(saved);
		return nfsMutation(state, 201, saved) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/datasets' && method === 'GET') {
		const referenced = new Set(state.nfsShares.map((share) => share.dataset));
		const options = state.datasets
			.filter(
				(item) =>
					item.type === 'FILESYSTEM' &&
					(state.usablePools.includes(item.pool) || referenced.has(item.guid))
			)
			.map((item) => {
				referenced.delete(item.guid);
				const issue = nfsDatasetIssue(state, item);
				return {
					guid: item.guid,
					name: item.name,
					mountpoint: item.mountpoint,
					available: !issue,
					reason: issue?.reason ?? '',
					...(issue ? { code: issue.code } : {}),
					...(issue?.block ? { block: issue.block } : {})
				};
			});
		for (const guid of referenced) {
			options.push({
				guid,
				name: guid,
				mountpoint: '',
				available: false,
				reason: 'The saved dataset is unavailable.',
				code: 'dataset_missing'
			});
		}
		return success(
			options.sort((left, right) => left.name.localeCompare(right.name))
		) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/status' && method === 'GET') {
		return success(nfsStatus(state)) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/preview' && method === 'GET') {
		const problem = nfsPlanIssue(state);
		if (problem) {
			return nfsValidation(
				'dataset',
				problem.code,
				problem.message,
				409,
				problem.block
			) as DemoStorageResponse<T>;
		}
		const warnings = state.nfsShares.some((share) => share.enabled)
			? NFS_PREVIEW_WARNINGS
			: [...NFS_PREVIEW_WARNINGS, 'No shares are enabled.'];
		return success({ exports: nfsExports(state), warnings }) as DemoStorageResponse<T>;
	}
	if (path === '/nfs/apply' && method === 'POST') {
		if (!booleanValue(body, 'confirm', false)) {
			return failure(
				'invalid_nfs_configuration',
				'invalid_nfs_configuration',
				400
			) as DemoStorageResponse<T>;
		}
		return nfsMutation(state) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/nfs\/shares\/(\d+)\/enabled$/);
	if (match && method === 'PUT') {
		const share = state.nfsShares.find((item) => item.id === Number(match![1]));
		if (!share)
			return failure('nfs_share_not_found', 'nfs_share_not_found') as DemoStorageResponse<T>;
		const enabled = booleanValue(body, 'enabled', share.enabled);
		if (enabled && !share.enabled) {
			const issue = nfsDatasetIssue(
				state,
				state.datasets.find((item) => item.guid === share.dataset)
			);
			if (issue)
				return nfsValidation(
					'dataset',
					issue.code,
					issue.reason,
					409,
					issue.block
				) as DemoStorageResponse<T>;
		}
		share.enabled = enabled;
		share.updatedAt = new Date().toISOString();
		return nfsMutation(state) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/nfs\/shares\/(\d+)$/);
	if (match && method === 'PUT') {
		const index = state.nfsShares.findIndex((item) => item.id === Number(match![1]));
		if (index < 0)
			return failure('nfs_share_not_found', 'nfs_share_not_found') as DemoStorageResponse<T>;
		const previous = state.nfsShares[index];
		const share = nfsShareFromBody(body, previous);
		const problem = nfsShareProblem(state, share, previous);
		if (problem) return problem as DemoStorageResponse<T>;
		const view = nfsShareView(state, share);
		const saved = { ...share, datasetName: view.datasetName, mountpoint: view.mountpoint };
		state.nfsShares[index] = saved;
		return nfsMutation(state, 200, saved) as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const index = state.nfsShares.findIndex((item) => item.id === Number(match![1]));
		if (index < 0)
			return failure('nfs_share_not_found', 'nfs_share_not_found') as DemoStorageResponse<T>;
		state.nfsShares.splice(index, 1);
		return nfsMutation(state) as DemoStorageResponse<T>;
	}

	if (path === '/iscsi/targets' && method === 'GET') {
		return success(
			state.iscsiTargets.map((target) => iscsiTargetView(state, target))
		) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/config' && method === 'GET') {
		return success(iscsiConfig(state)) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/config/saved' && method === 'GET') {
		return success({ extraTargetConfig: state.iscsiExtraConfig }) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/config' && method === 'PUT') {
		const value = body.extraTargetConfig;
		if (typeof value === 'string') {
			if (new TextEncoder().encode(value).length > 256 * 1024) {
				return iscsiConfigFailure('extra_config_too_large', 413, null) as DemoStorageResponse<T>;
			}
			const lines = value.split('\n');
			const reserved = lines.findIndex((line) =>
				/\b(portal-group|auth-group)\s+("?)(pg-|ag-|default\b)/.test(line)
			);
			if (reserved >= 0) {
				return iscsiConfigFailure(
					'extra_config_reserved_group',
					400,
					reserved + 1
				) as DemoStorageResponse<T>;
			}
			state.iscsiExtraConfig = value;
		}
		return success(iscsiConfig(state), 'iscsi_config_saved') as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/target-sessions' && method === 'GET') {
		return success(state.targetSessions) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/targets' && method === 'POST') {
		return saveISCSITargetDemo(state, null, body) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/targets\/(\d+)\/portals$/);
	if (match && method === 'POST') {
		const targetId = Number(match[1]);
		const target = state.iscsiTargets.find((item) => item.id === targetId);
		if (!target) return iscsiFailure('target_not_found', 404) as DemoStorageResponse<T>;
		target.portals.push({
			id: nextID(target.portals),
			targetId,
			address: stringValue(body, 'address'),
			port: Math.trunc(numberValue(body, 'port', 3260)),
			createdAt: new Date().toISOString(),
			updatedAt: new Date().toISOString()
		});
		return mutationSuccess('iscsi_portal_added', 201) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/targets\/(\d+)\/portals\/(\d+)$/);
	if (match && method === 'DELETE') {
		const targetId = Number(match[1]);
		const portalId = Number(match[2]);
		const target = state.iscsiTargets.find((item) => item.id === targetId);
		const portalIndex = target?.portals.findIndex((item) => item.id === portalId) ?? -1;
		if (!target || portalIndex < 0)
			return iscsiFailure('portal_not_found', 404) as DemoStorageResponse<T>;
		target.portals.splice(portalIndex, 1);
		return mutationSuccess('iscsi_portal_removed') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/targets\/(\d+)\/luns$/);
	if (match && method === 'POST') {
		const targetId = Number(match[1]);
		const target = state.iscsiTargets.find((item) => item.id === targetId);
		if (!target) return iscsiFailure('target_not_found', 404) as DemoStorageResponse<T>;
		target.luns.push({
			id: nextID(target.luns),
			targetId,
			lunNumber: Math.trunc(numberValue(body, 'lunNumber')),
			zvol: stringValue(body, 'zvol'),
			createdAt: new Date().toISOString(),
			updatedAt: new Date().toISOString()
		});
		return mutationSuccess('iscsi_lun_added', 201) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/targets\/(\d+)\/luns\/(\d+)$/);
	if (match && method === 'DELETE') {
		const targetId = Number(match[1]);
		const lunId = Number(match[2]);
		const target = state.iscsiTargets.find((item) => item.id === targetId);
		const lunIndex = target?.luns.findIndex((item) => item.id === lunId) ?? -1;
		if (!target || lunIndex < 0)
			return iscsiFailure('lun_not_found', 404) as DemoStorageResponse<T>;
		target.luns.splice(lunIndex, 1);
		return mutationSuccess('iscsi_lun_removed') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/targets\/(\d+)$/);
	if (match && method === 'PUT') {
		return saveISCSITargetDemo(state, Number(match[1]), body) as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const id = Number(match[1]);
		const index = state.iscsiTargets.findIndex((item) => item.id === id);
		if (index < 0) return iscsiFailure('target_not_found', 404) as DemoStorageResponse<T>;
		const name = state.iscsiTargets[index].targetName.toLowerCase();
		if ((state.targetSessions[name] ?? 0) > 0) {
			return iscsiFailure('target_has_active_connections', 409) as DemoStorageResponse<T>;
		}
		state.iscsiTargets.splice(index, 1);
		delete state.targetSessions[name];
		return iscsiSaved(state, 'target_deleted') as DemoStorageResponse<T>;
	}

	if (path === '/iscsi/initiators' && method === 'GET') {
		return success(state.iscsiInitiators.map(iscsiInitiatorView)) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/status' && method === 'GET') {
		return success(state.iscsiStatus) as DemoStorageResponse<T>;
	}
	if (path === '/iscsi/initiators' && method === 'POST') {
		return saveISCSIInitiatorDemo(state, null, body) as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/initiators\/(\d+)\/connect$/);
	if (match && method === 'POST') {
		const id = Number(match[1]);
		const initiator = state.iscsiInitiators.find((item) => item.id === id);
		if (!initiator) return iscsiFailure('initiator_not_found', 404) as DemoStorageResponse<T>;
		state.iscsiStatus[initiator.targetName] = 'Connected';
		return mutationSuccess('initiator_connected') as DemoStorageResponse<T>;
	}
	match = path.match(/^\/iscsi\/initiators\/(\d+)$/);
	if (match && method === 'PUT') {
		return saveISCSIInitiatorDemo(state, Number(match[1]), body) as DemoStorageResponse<T>;
	}
	if (match && method === 'DELETE') {
		const id = Number(match[1]);
		const index = state.iscsiInitiators.findIndex((item) => item.id === id);
		if (index < 0) return iscsiFailure('initiator_not_found', 404) as DemoStorageResponse<T>;
		const [initiator] = state.iscsiInitiators.splice(index, 1);
		delete state.iscsiStatus[initiator.targetName];
		return mutationSuccess('initiator_deleted') as DemoStorageResponse<T>;
	}

	return null;
}
