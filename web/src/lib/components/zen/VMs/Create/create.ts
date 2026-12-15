/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Architecture } from '$lib/types/info/cpu';
import type { NetworkObject } from '$lib/types/network/object';
import { SLIRP_SWITCH_NAME, type SwitchList } from '$lib/types/network/switch';
import type { Download } from '$lib/types/utilities/downloader';
import type { CPUPin, CreateVMRequest, VM, VMBootRom } from '$lib/types/vm/vm';
import { parseSizeInputToBytes } from '$lib/utils/bytes';
import { generatePassword, isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { getInstallMedia } from '$lib/utils/utilities/downloader';

export type Step = 'basics' | 'hardware' | 'storage' | 'network' | 'console' | 'extras';

export const STEPS: { id: Step; label: string; icon: string }[] = [
	{ id: 'basics', label: 'Basics', icon: 'icon-[lucide--info]' },
	{ id: 'hardware', label: 'Hardware', icon: 'icon-[lucide--cpu]' },
	{ id: 'storage', label: 'Storage', icon: 'icon-[mdi--harddisk]' },
	{ id: 'network', label: 'Network', icon: 'icon-[mdi--lan]' },
	{ id: 'console', label: 'Console & Boot', icon: 'icon-[lucide--monitor]' },
	{ id: 'extras', label: 'Cloud-Init & Extras', icon: 'icon-[lucide--cloud]' }
];

export type Field =
	| 'name'
	| 'rid'
	| 'description'
	| 'media'
	| 'cpu'
	| 'memory'
	| 'pinning'
	| 'pci'
	| 'diskType'
	| 'pool'
	| 'size'
	| 'diskEmulation'
	| 'switch'
	| 'nicEmulation'
	| 'mac'
	| 'vncPort'
	| 'vncBind'
	| 'vncPassword'
	| 'vncResolution'
	| 'bootRom'
	| 'startOrder'
	| 'cloudInitData'
	| 'cloudInitMeta'
	| 'extraOptions';

export const FIELD_STEP: Record<Field, Step> = {
	name: 'basics',
	rid: 'basics',
	description: 'basics',
	media: 'basics',
	cpu: 'hardware',
	memory: 'hardware',
	pinning: 'hardware',
	pci: 'hardware',
	diskType: 'storage',
	pool: 'storage',
	size: 'storage',
	diskEmulation: 'storage',
	switch: 'network',
	nicEmulation: 'network',
	mac: 'network',
	vncPort: 'console',
	vncBind: 'console',
	vncPassword: 'console',
	vncResolution: 'console',
	bootRom: 'console',
	startOrder: 'console',
	cloudInitData: 'extras',
	cloudInitMeta: 'extras',
	extraOptions: 'extras'
};

export type DiskType = 'zvol' | 'raw' | 'none';

export type Draft = {
	name: string;
	rid: string;
	description: string;
	media: string;
	sockets: string;
	cores: string;
	threads: string;
	memory: string;
	pinning: CPUPin[];
	pci: number[];
	diskType: DiskType;
	pool: string;
	size: string;
	diskEmulation: 'nvme' | 'virtio-blk' | 'ahci-hd';
	switchName: string;
	nicEmulation: 'virtio' | 'e1000';
	mac: string;
	vnc: boolean;
	vncPort: string;
	vncBind: string;
	vncPassword: string;
	vncResolution: string;
	vncWait: boolean;
	serial: boolean;
	bootRom: VMBootRom;
	timeOffset: 'utc' | 'localtime';
	startAtBoot: boolean;
	startOrder: string;
	tpm: boolean;
	cloudInit: boolean;
	cloudInitData: string;
	cloudInitMeta: string;
	cloudInitNetwork: string;
	guestAgent: boolean;
	ignoreUMSR: boolean;
	extraOptions: string;
};

export type TextKey = { [K in keyof Draft]: string extends Draft[K] ? K : never }[keyof Draft];

export function defaultBootRom(architecture: Architecture | undefined): VMBootRom {
	return architecture === 'arm64' ? 'uboot' : 'uefi';
}

export function freeVNCPort(vms: VM[]): number {
	const used = new Set(vms.map((vm) => vm.vncPort));
	let port = 5900;
	while (used.has(port) && port < 65535) port += 1;
	return port;
}

export function initialDraft(vms: VM[], architecture: Architecture | undefined): Draft {
	return {
		name: '',
		rid: '',
		description: '',
		media: '',
		sockets: '1',
		cores: '2',
		threads: '1',
		memory: '2 GiB',
		pinning: [],
		pci: [],
		diskType: 'zvol',
		pool: '',
		size: '16 GiB',
		diskEmulation: 'nvme',
		switchName: '',
		nicEmulation: 'e1000',
		mac: '',
		vnc: true,
		vncPort: String(freeVNCPort(vms)),
		vncBind: '127.0.0.1',
		vncPassword: generatePassword(),
		vncResolution: '1024x768',
		vncWait: false,
		serial: false,
		bootRom: defaultBootRom(architecture),
		timeOffset: 'utc',
		startAtBoot: false,
		startOrder: '0',
		tpm: false,
		cloudInit: false,
		cloudInitData: '',
		cloudInitMeta: '',
		cloudInitNetwork: '',
		guestAgent: false,
		ignoreUMSR: false,
		extraOptions: ''
	};
}

export const BOOT_ROMS: Record<string, { value: VMBootRom; label: string; description: string }> = {
	uefi: { value: 'uefi', label: 'UEFI', description: 'Modern firmware' },
	uefi_csmwrap: {
		value: 'uefi_csmwrap',
		label: 'UEFI + CSM',
		description: 'For legacy BIOS guests'
	},
	uboot: { value: 'uboot', label: 'U-Boot', description: 'Firmware for ARM64 guests' },
	none: { value: 'none', label: 'None', description: 'Debugging only' }
};

export function bootRomChoices(architecture: Architecture | undefined) {
	if (architecture === 'arm64') return [BOOT_ROMS.uboot, BOOT_ROMS.none];
	if (architecture === 'amd64') return [BOOT_ROMS.uefi, BOOT_ROMS.uefi_csmwrap, BOOT_ROMS.none];
	return [BOOT_ROMS.uefi, BOOT_ROMS.none];
}

export type Choice = { value: string; label: string; detail: string; blocked: string };

export function mediaChoices(downloads: Download[], cloudInit: boolean): Choice[] {
	return getInstallMedia(downloads, cloudInit).map((media) => ({
		value: media.value,
		label: media.name,
		detail: media.name !== media.file ? media.file : media.cloud ? 'Cloud image' : '',
		blocked: media.blocked
	}));
}

export function switchChoices(
	switches: SwitchList | null,
	canUse: (name: string) => boolean
): Choice[] {
	const choices: Choice[] = [
		{
			value: SLIRP_SWITCH_NAME,
			label: 'User Mode (SLIRP)',
			detail: 'Outbound access only',
			blocked: canUse(SLIRP_SWITCH_NAME) ? '' : 'You can’t use this network'
		}
	];
	const add = (
		name: string,
		kind: string,
		vlanFiltering: boolean,
		defaultAccessVlan: number | null | undefined,
		runtime: boolean
	) => {
		choices.push({
			value: name,
			label: name,
			detail: vlanFiltering && defaultAccessVlan ? `${kind} · VLAN ${defaultAccessVlan}` : kind,
			blocked: !canUse(name)
				? 'You can’t use this switch'
				: !runtime
					? 'Its VLAN state can’t be read right now'
					: vlanFiltering && !defaultAccessVlan
						? 'It filters VLANs and has no default access VLAN'
						: ''
		});
	};
	for (const sw of switches?.standard ?? []) {
		add(sw.name, 'Standard switch', sw.vlanFiltering, sw.defaultAccessVlan, true);
	}
	for (const sw of switches?.manual ?? []) {
		add(
			sw.name,
			'Manual switch',
			sw.vlanFiltering,
			sw.defaultAccessVlan,
			sw.vlanStateAvailable !== false
		);
	}
	return choices;
}

export function macChoices(objects: NetworkObject[]): Choice[] {
	return objects
		.filter(
			(object) =>
				object.type === 'Mac' &&
				object.entries?.length === 1 &&
				object.usedBy.every((usage) => usage.type === 'dhcp')
		)
		.map((object) => ({
			value: String(object.id),
			label: object.name,
			detail: object.entries?.[0]?.value ?? '',
			blocked: ''
		}));
}

const NAME = /^[A-Za-z0-9_-]+$/;
const encoder = new TextEncoder();

export function whole(value: string, min: number, max: number): number | null {
	const text = value.trim();
	if (!/^\d+$/.test(text)) return null;
	const number = Number(text);
	return number >= min && number <= max ? number : null;
}

export function vcpuCount(draft: Draft): number {
	const counts = [draft.sockets, draft.cores, draft.threads].map((value) =>
		whole(value, 1, 1_000_000)
	);
	return counts.every((count) => count !== null)
		? counts.reduce<number>((total, count) => total * (count ?? 1), 1)
		: 0;
}

export function extraOptionLines(value: string): string[] {
	return value
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

export type Context = {
	vms: VM[];
	maxVCPUs: number;
	pools: { name: string; free: number | null; blocked: string }[];
	media: Choice[];
	cloudImages: Set<string>;
	switches: Choice[];
};

export const MIN_BYTES = 128 * 1024 * 1024;

export function problems(draft: Draft, context: Context): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const name = draft.name.trim();
	if (!name) issues.name = 'Required';
	else if (!NAME.test(name)) issues.name = 'Use letters, digits, hyphens and underscores';
	else if (context.vms.some((vm) => vm.name === name)) issues.name = 'Another VM has this name';

	const rid = whole(draft.rid, 1, 9999);
	if (!draft.rid.trim()) issues.rid = 'Required';
	else if (rid === null) issues.rid = 'Use 1–9999';
	else if (context.vms.some((vm) => vm.rid === rid)) issues.rid = 'Another VM uses this ID';

	if (encoder.encode(draft.description).length > 1024) {
		issues.description = 'Use at most 1024 bytes';
	}

	if (draft.cloudInit && !draft.media) issues.media = 'Pick a cloud image for Cloud-Init';
	else if (draft.cloudInit && !context.cloudImages.has(draft.media)) {
		issues.media = 'Cloud-Init needs a cloud image';
	} else if (
		draft.media &&
		!context.media.some((choice) => choice.value === draft.media && !choice.blocked)
	) {
		issues.media =
			!draft.cloudInit && context.cloudImages.has(draft.media)
				? 'This cloud image needs Cloud-Init'
				: 'This image isn’t available';
	}

	const counts = [draft.sockets, draft.cores, draft.threads].map((value) =>
		whole(value, 1, 1_000_000)
	);
	const vcpus = vcpuCount(draft);
	if (counts.some((count) => count === null)) issues.cpu = 'Use whole numbers of 1 or more';
	else if (context.maxVCPUs > 0 && vcpus > context.maxVCPUs) {
		issues.cpu = `This node allows at most ${context.maxVCPUs} vCPUs`;
	}
	const pinned = draft.pinning.reduce((total, pin) => total + pin.cores.length, 0);
	if (vcpus > 0 && pinned > vcpus) issues.pinning = `Pin at most ${vcpus} cores`;

	const memory = parseSizeInputToBytes(draft.memory);
	if (!draft.memory.trim()) issues.memory = 'Required';
	else if (memory === null) issues.memory = 'Use a size like 2 GiB';
	else if (memory < MIN_BYTES) issues.memory = 'Use at least 128 MiB';

	if (draft.diskType !== 'none') {
		const pool = context.pools.find((entry) => entry.name === draft.pool);
		if (!draft.pool) issues.pool = 'Required';
		else if (!pool) issues.pool = 'It isn’t on this node';
		else if (pool.blocked) issues.pool = pool.blocked;
		const size = parseSizeInputToBytes(draft.size);
		if (!draft.size.trim()) issues.size = 'Required';
		else if (size === null) issues.size = 'Use a size like 16 GiB';
		else if (size < MIN_BYTES) issues.size = 'Use at least 128 MiB';
		else if (pool?.free !== null && pool?.free !== undefined && size > pool.free) {
			issues.size = 'It’s more than the pool has free';
		}
	} else if (draft.cloudInit) {
		issues.diskType = 'Cloud-Init needs a disk';
	}

	if (draft.switchName) {
		const choice = context.switches.find((entry) => entry.value === draft.switchName);
		if (!choice) issues.switch = 'It isn’t on this node';
		else if (choice.blocked) issues.switch = choice.blocked;
	}

	if (draft.vnc) {
		const port = whole(draft.vncPort, 1, 65535);
		if (!draft.vncPort.trim()) issues.vncPort = 'Required';
		else if (port === null) issues.vncPort = 'Use 1–65535';
		else if (context.vms.some((vm) => vm.vncEnabled && vm.vncPort === port)) {
			issues.vncPort = 'Another VM uses this port';
		}
		const bind = draft.vncBind.trim();
		if (bind && !isValidIPv4(bind) && !isValidIPv6(bind)) {
			issues.vncBind = 'Use an IPv4 or IPv6 address';
		}
		if (draft.vncPassword.includes(',')) issues.vncPassword = 'Leave out commas';
		if (!draft.vncResolution) issues.vncResolution = 'Required';
	}

	if (draft.bootRom === 'uefi_csmwrap' && vcpus > 0 && vcpus < 2) {
		issues.bootRom = 'UEFI + CSM needs at least 2 vCPUs';
	}

	if (draft.startAtBoot && whole(draft.startOrder, 0, 1_000_000) === null) {
		issues.startOrder = 'Use a whole number';
	}

	if (draft.cloudInit) {
		if (!draft.cloudInitData.trim()) issues.cloudInitData = 'Required';
		if (!draft.cloudInitMeta.trim()) issues.cloudInitMeta = 'Required';
	}

	const lines = extraOptionLines(draft.extraOptions);
	if (lines.length > 128) issues.extraOptions = 'Use at most 128 lines';
	else if (lines.some((line) => line.length > 4096)) {
		issues.extraOptions = 'Keep each line under 4096 characters';
	} else if (draft.extraOptions.length > 65536) issues.extraOptions = 'It’s too long';

	return issues;
}

export function createRequest(draft: Draft): CreateVMRequest {
	const disk = draft.diskType !== 'none';
	return {
		name: draft.name.trim(),
		rid: Number(draft.rid.trim()),
		description: draft.description.trim(),
		iso: draft.media,
		storageType: draft.diskType,
		storagePool: disk ? draft.pool : '',
		storageSize: disk ? (parseSizeInputToBytes(draft.size) ?? 0) : 0,
		storageEmulationType: draft.diskEmulation,
		switchName: draft.switchName || 'None',
		switchEmulationType: draft.nicEmulation,
		macId: draft.switchName ? Number(draft.mac) || 0 : 0,
		cpuSockets: Number(draft.sockets.trim()),
		cpuCores: Number(draft.cores.trim()),
		cpuThreads: Number(draft.threads.trim()),
		cpuPinning: draft.pinning,
		ram: parseSizeInputToBytes(draft.memory) ?? 0,
		pciDevices: draft.pci,
		tpmEmulation: draft.tpm,
		serial: draft.serial,
		vncEnabled: draft.vnc,
		vncPort: draft.vnc ? Number(draft.vncPort.trim()) : 0,
		vncBind: draft.vncBind.trim(),
		vncPassword: draft.vncPassword,
		vncWait: draft.vnc && draft.vncWait,
		vncResolution: draft.vncResolution,
		startAtBoot: draft.startAtBoot,
		startOrder: draft.startAtBoot ? Number(draft.startOrder.trim()) : 0,
		timeOffset: draft.timeOffset,
		bootRom: draft.bootRom,
		cloudInit: draft.cloudInit,
		cloudInitData: draft.cloudInit ? draft.cloudInitData : '',
		cloudInitMetaData: draft.cloudInit ? draft.cloudInitMeta : '',
		cloudInitNetworkConfig: draft.cloudInit ? draft.cloudInitNetwork : '',
		extraBhyveOptions: extraOptionLines(draft.extraOptions),
		ignoreUMSR: draft.ignoreUMSR || draft.bootRom === 'uefi_csmwrap',
		qemuGuestAgent: draft.guestAgent
	};
}

export const CREATE_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_vm_name: { field: 'name', message: 'Use letters, digits, hyphens and underscores' },
	rid_or_name_already_in_use: { field: 'name', message: 'Another VM has this name or ID' },
	invalid_rid: { field: 'rid', message: 'Use 1–9999' },
	guest_id_already_in_use: { field: 'rid', message: 'Another VM or jail uses this ID' },
	vm_id_already_exists: { field: 'rid', message: 'Libvirt already has a VM with this ID' },
	invalid_description: { field: 'description', message: 'Use at most 1024 bytes' },
	cloud_init_requires_iso: { field: 'media', message: 'Pick a cloud image for Cloud-Init' },
	media_not_cloud_init_capable: { field: 'media', message: 'Cloud-Init needs a cloud image' },
	iso_or_image_not_found: { field: 'media', message: 'The image can’t be found on this node' },
	invalid_iso_or_image_format: { field: 'media', message: 'The image format isn’t supported' },
	unsupported_download_type: { field: 'media', message: 'This kind of download can’t be used' },
	cpu_sockets_cores_threads_must_be_greater_than_1: {
		field: 'cpu',
		message: 'Use whole numbers of 1 or more'
	},
	cpu_topology_must_be_positive: { field: 'cpu', message: 'Use whole numbers of 1 or more' },
	cpu_topology_overflow: { field: 'cpu', message: 'That’s too many vCPUs' },
	invalid_topology_vcpu_is_zero: { field: 'cpu', message: 'Use whole numbers of 1 or more' },
	vm_vcpu_limit_exceeded: { field: 'cpu', message: 'That’s more vCPUs than this node allows' },
	cpu_pinning_exceeds_total_vcpus: { field: 'pinning', message: 'Pin no more cores than vCPUs' },
	cpu_pinning_exceeds_logical_cores: {
		field: 'pinning',
		message: 'This node doesn’t have that many cores'
	},
	core_conflict: { field: 'pinning', message: 'A pinned core is used by another VM' },
	core_index_out_of_range: { field: 'pinning', message: 'A pinned core isn’t on this node' },
	calculated_core_out_of_range: { field: 'pinning', message: 'A pinned core isn’t on this node' },
	socket_index_out_of_range: { field: 'pinning', message: 'A pinned socket isn’t on this node' },
	socket_capacity_exceeded: { field: 'pinning', message: 'A socket doesn’t have that many cores' },
	duplicate_core_across_sockets: { field: 'pinning', message: 'A core is pinned twice' },
	duplicate_core_within_socket: { field: 'pinning', message: 'A core is pinned twice' },
	duplicate_socket_in_request: { field: 'pinning', message: 'A socket is listed twice' },
	empty_core_list_for_socket: { field: 'pinning', message: 'A socket has no cores picked' },
	memory_must_be_greater_than_128mb: { field: 'memory', message: 'Use at least 128 MiB' },
	memory_limit_exceeds_host_capacity: {
		field: 'memory',
		message: 'It’s more than this node can give'
	},
	passthrough_device_does_not_exist: { field: 'pci', message: 'A device is no longer set up' },
	csmwrap_pci_slot_in_use: { field: 'pci', message: 'A device uses the slot UEFI + CSM needs' },
	cloud_init_requires_storage: { field: 'diskType', message: 'Cloud-Init needs a disk' },
	pool_not_found: { field: 'pool', message: 'It isn’t on this node' },
	disk_size_must_be_greater_than_128mb: { field: 'size', message: 'Use at least 128 MiB' },
	storage_size_greater_than_available: {
		field: 'size',
		message: 'It’s more than the pool has free'
	},
	no_emulation_type_selected: { field: 'diskEmulation', message: 'Required' },
	switch_not_found: { field: 'switch', message: 'It isn’t on this node' },
	filtered_switch_vm_default_access_vlan_required: {
		field: 'switch',
		message: 'It filters VLANs and has no default access VLAN'
	},
	no_switch_emulation_type_selected: { field: 'nicEmulation', message: 'Required' },
	mac_object_already_in_use: { field: 'mac', message: 'Another guest uses it' },
	mac_object_not_found: { field: 'mac', message: 'It no longer exists' },
	mac_object_has_no_entries: { field: 'mac', message: 'It has no address' },
	invalid_mac_object_type: { field: 'mac', message: 'It isn’t a MAC object' },
	vnc_port_must_be_between_1_and_65535: { field: 'vncPort', message: 'Use 1–65535' },
	vnc_port_already_in_use_by_another_vm: { field: 'vncPort', message: 'Another VM uses this port' },
	vnc_port_already_in_use_by_another_service: {
		field: 'vncPort',
		message: 'Another program uses this port'
	},
	invalid_vnc_bind_ip: { field: 'vncBind', message: 'Use an IPv4 or IPv6 address' },
	vnc_password_cannot_contain_commas: { field: 'vncPassword', message: 'Leave out commas' },
	no_vnc_resolution_selected: { field: 'vncResolution', message: 'Required' },
	invalid_boot_rom: { field: 'bootRom', message: 'Pick one of the listed options' },
	csmwrap_only_available_on_amd64: { field: 'bootRom', message: 'Only amd64 nodes have it' },
	csmwrap_requires_two_vcpus: { field: 'bootRom', message: 'UEFI + CSM needs at least 2 vCPUs' },
	uboot_only_available_on_arm64: { field: 'bootRom', message: 'Only ARM64 nodes have it' },
	uefi_firmware_not_available_on_arm64: {
		field: 'bootRom',
		message: 'ARM64 nodes don’t have it'
	},
	start_order_must_be_greater_than_or_equal_to_0: {
		field: 'startOrder',
		message: 'Use a whole number'
	},
	cloud_init_data_missing: { field: 'cloudInitData', message: 'Required' },
	invalid_cloud_init_yaml: { field: 'cloudInitData', message: 'The YAML isn’t valid' }
};

const MESSAGES: Record<string, string> = {
	vm_create_stale_artifacts_detected:
		'Leftovers from an earlier VM with this ID are still on disk. Remove them or pick another ID.',
	guest_identity_inventory_conflict:
		'Some guest IDs on this node conflict. Resolve them before creating another guest.',
	guest_identity_inventory_scan_failed: 'Sylve couldn’t check the guest IDs on this node.',
	guest_identity_claim_conflict: 'Another node is claiming this ID right now. Try again.',
	guest_identity_cluster_formation_in_progress:
		'The cluster isn’t ready yet. Try again in a moment.',
	cluster_consensus_unavailable: 'The cluster isn’t ready yet. Try again in a moment.',
	replication_lease_not_owned: 'Another node owns this ID right now.',
	vm_cpu_limit_unavailable: 'Sylve couldn’t read this node’s vCPU limit.',
	vm_create_dependency_not_ready: 'Libvirt or ZFS isn’t ready on this node yet.',
	failed_to_inspect_manual_switch_vlan_state: 'Sylve couldn’t read the switch’s VLAN state.'
};

export function createError(code: string): { field?: Field; message: string } {
	if (CREATE_ERRORS[code]) return CREATE_ERRORS[code];
	if (code.startsWith('no_pool_selected_for_')) return { field: 'pool', message: 'Required' };
	if (code.startsWith('size_should_be_at_least_')) {
		return { field: 'size', message: 'Use at least 128 MiB' };
	}
	return { message: MESSAGES[code] ?? 'The VM couldn’t be created.' };
}

export const FIELD_KEYS: Record<Field, (keyof Draft)[]> = {
	name: ['name'],
	rid: ['rid'],
	description: ['description'],
	media: ['media', 'cloudInit'],
	cpu: ['sockets', 'cores', 'threads'],
	memory: ['memory'],
	pinning: ['pinning'],
	pci: ['pci'],
	diskType: ['diskType', 'cloudInit'],
	pool: ['pool', 'diskType'],
	size: ['size', 'pool'],
	diskEmulation: ['diskEmulation'],
	switch: ['switchName'],
	nicEmulation: ['nicEmulation'],
	mac: ['mac', 'switchName'],
	vncPort: ['vncPort', 'vnc'],
	vncBind: ['vncBind'],
	vncPassword: ['vncPassword'],
	vncResolution: ['vncResolution'],
	bootRom: ['bootRom', 'sockets', 'cores', 'threads', 'pci'],
	startOrder: ['startOrder'],
	cloudInitData: ['cloudInitData'],
	cloudInitMeta: ['cloudInitMeta'],
	extraOptions: ['extraOptions']
};

export function hasStepProblems(step: Step, issues: Partial<Record<Field, string>>): boolean {
	return (Object.keys(issues) as Field[]).some(
		(field) => issues[field] && FIELD_STEP[field] === step
	);
}
