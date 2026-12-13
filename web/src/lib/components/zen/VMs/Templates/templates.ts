/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { allowed, permissions } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import type { LifecycleTask } from '$lib/types/task/lifecycle';
import type { VM, VMTemplate } from '$lib/types/vm/vm';
import { isOn } from '../vms';

export type Pending = {
	id: number;
	hostname: string;
	kind: 'capture' | 'create';
	name: string;
	guestId: number;
	count: number;
	first: string;
};

const CAPTURE_ERRORS: Record<string, string> = {
	template_name_required: 'Give the template a name.',
	template_name_too_long: 'Use at most 120 characters for the name.',
	template_name_already_in_use: 'Another template has this name.',
	vm_must_be_shut_off: 'Shut the VM down first.',
	no_cloneable_storage: 'The VM has no disks to copy.',
	source_storage_dataset_not_found: 'One of the VM’s disks is missing from its pool.',
	vm_not_found: 'The VM no longer exists.',
	replication_lease_not_owned: 'Another node runs this VM right now.',
	lifecycle_task_in_progress: 'Another action is already running on this VM.'
};

const CREATE_ERRORS: Record<string, string> = {
	template_network_switch_not_found: 'A switch the template uses doesn’t exist on this node.',
	template_storage_dataset_not_found: 'The template’s disk copies are missing.',
	template_has_no_cloneable_storage: 'The template has no disks.',
	rid_range_contains_used_values: 'One of these IDs is already in use.',
	guest_id_already_in_use: 'One of these IDs is already used by a VM or jail.',
	guest_identity_inventory_conflict: 'Some VM or jail IDs clash across nodes. Fix that first.',
	guest_identity_inventory_unavailable: 'Sylve couldn’t check the IDs on every node. Try again.',
	guest_identity_inventory_scan_failed: 'Sylve couldn’t check the VM and jail IDs.',
	vm_name_already_in_use: 'One of these names is already in use.',
	invalid_rid_range: 'Use IDs from 1 to 9999.',
	invalid_rid: 'Use IDs from 1 to 9999.',
	invalid_vm_name: 'Use letters, digits, hyphens and underscores in the name.',
	invalid_name_prefix: 'Use letters, digits, hyphens and underscores in the prefix.',
	insufficient_pool_space: 'A pool doesn’t have enough free space.',
	target_vm_dataset_already_exists: 'A pool already has a dataset for one of these IDs.',
	pool_not_found: 'A chosen pool isn’t on this node.',
	storage_pool_required: 'Choose a pool for every disk.',
	invalid_cloud_init_metadata_yaml: 'The template’s cloud-init metadata isn’t valid YAML.',
	lifecycle_task_in_progress: 'VMs are already being created from this template.'
};

const DELETE_ERRORS: Record<string, string> = {
	vm_template_in_use: 'VMs are being created from it. Try again when they’re done.',
	vm_template_creation_in_progress: 'VMs are being created from it. Try again when they’re done.',
	template_not_found: 'It no longer exists.'
};

function explain(text: string, table: Record<string, string>, fallback: string): string {
	const lower = text.toLowerCase();
	return Object.entries(table).find(([code]) => lower.includes(code))?.[1] ?? fallback;
}

function joined(response: Pick<APIResponse, 'message' | 'error'>): string {
	const error = Array.isArray(response.error) ? response.error.join(' ') : response.error || '';
	return `${response.message ?? ''} ${error}`;
}

export function captureError(response: Pick<APIResponse, 'message' | 'error'>, fallback: string) {
	return explain(joined(response), CAPTURE_ERRORS, fallback);
}

export function createError(response: Pick<APIResponse, 'message' | 'error'>, fallback: string) {
	return explain(joined(response), CREATE_ERRORS, fallback);
}

export function deleteError(response: Pick<APIResponse, 'message' | 'error'>, fallback: string) {
	return explain(joined(response), DELETE_ERRORS, fallback);
}

export function taskError(task: LifecycleTask, kind: Pending['kind']): string {
	const text = `${task.error ?? ''} ${task.message ?? ''}`;
	return kind === 'capture'
		? explain(text, CAPTURE_ERRORS, task.error?.trim() || 'It failed.')
		: explain(text, CREATE_ERRORS, task.error?.trim() || 'It failed.');
}

export function vcpus(template: VMTemplate): number {
	return template.cpuSockets * template.cpuCores * template.cpuThreads;
}

export function diskSize(template: VMTemplate): number {
	return template.storages.reduce((total, storage) => total + storage.size, 0);
}

export function hasCloudInit(template: VMTemplate): boolean {
	return Boolean(
		template.cloudInitData?.trim() ||
		template.cloudInitMetaData?.trim() ||
		template.cloudInitNetworkConfig?.trim()
	);
}

export const BOOT_ROMS: Record<string, string> = {
	uefi: 'UEFI',
	uefi_csmwrap: 'UEFI with CSM',
	uboot: 'U-Boot',
	none: 'No Firmware'
};

export const EMULATIONS: Record<string, string> = {
	'virtio-blk': 'VirtIO',
	'ahci-hd': 'AHCI',
	'ahci-cd': 'AHCI CD',
	nvme: 'NVMe',
	virtio: 'VirtIO',
	e1000: 'Intel E1000'
};

export function switchLabel(network: VMTemplate['networks'][number]): string {
	return network.switchName || 'No Switch';
}

export function cloneable(vm: VM): boolean {
	return vm.storages.some((storage) => storage.type === 'zvol' || storage.type === 'raw');
}

export function captureBlock(vm: VM, canAllocate: boolean, pending: Pending[]): string {
	if (!canAllocate) return 'You can’t make templates from this VM';
	if (vm.orphaned) return 'Its libvirt definition is missing';
	if (pending.some((task) => task.kind === 'capture' && task.guestId === vm.rid)) {
		return 'A template is already being made from it';
	}
	if (vm.pendingAction) return 'Wait for its current action to finish';
	if (isOn(vm)) return 'Shut it down first';
	if (!cloneable(vm)) return 'It has no disks to copy';
	return '';
}

export function createBlock(template: VMTemplate, hostname: string, pending: Pending[]): string {
	if (!allowed('Guest.Clone', '/vm')) return 'You can’t create VMs from templates';
	if (!template.storages.length) return 'It has no disks';
	const denied = template.networks.find(
		(network) => network.switchName && !allowed('Network.Use', `/switch/${network.switchName}`)
	);
	if (denied) return `You can’t use the switch ${denied.switchName}`;
	if (template.extraBhyveOptions?.length) {
		const node = permissions.data?.nodes?.[hostname];
		if (!allowed('Sys.Modify', node ? `/nodes/${node}` : '/nodes')) {
			return 'It has extra bhyve options, which only node admins can use';
		}
	}
	if (pending.some((task) => task.kind === 'create' && task.guestId === template.id)) {
		return 'VMs are already being created from it';
	}
	return '';
}

export function pendingOf(task: LifecycleTask, hostname: string): Pending | null {
	let payload: Record<string, unknown> = {};
	try {
		payload = JSON.parse(task.payload || '{}');
	} catch {
		payload = {};
	}
	if (task.action === 'convert') {
		return {
			id: task.id,
			hostname,
			kind: 'capture',
			name: typeof payload.name === 'string' ? payload.name : 'Template',
			guestId: task.guestId,
			count: 1,
			first: ''
		};
	}
	if (task.action === 'create') {
		const multiple = payload.mode === 'multiple';
		const count = multiple && typeof payload.count === 'number' ? payload.count : 1;
		return {
			id: task.id,
			hostname,
			kind: 'create',
			name: '',
			guestId: task.guestId,
			count,
			first: ''
		};
	}
	return null;
}
