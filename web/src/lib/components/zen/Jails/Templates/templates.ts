/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { allowed } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import type { Jail, JailTemplate } from '$lib/types/jail/jail';
import type { SwitchList } from '$lib/types/network/switch';
import type { LifecycleTask } from '$lib/types/task/lifecycle';
import { formatBytesBinary } from '$lib/utils/bytes';
import { explain, joined } from '../../Templates/errors';
import type { Pending } from '../../Templates/tasks.svelte';
import { isRunning, rootPool, type Live } from '../jails';

const CAPTURE_ERRORS: Record<string, string> = {
	template_name_required: 'Give the template a name.',
	template_name_too_long: 'Use at most 120 characters for the name.',
	template_name_already_in_use: 'Another template has this name.',
	jail_must_be_stopped: 'Stop the jail first.',
	jail_has_active_lifecycle_task: 'Another action is already running on this jail.',
	source_jail_dataset_not_found: 'The jail’s root dataset is missing.',
	jail_base_pool_not_found: 'The jail’s pool is missing.',
	jail_dataset_mountpoint_not_usable: 'The jail’s root dataset isn’t mounted where Sylve expects.',
	jail_not_found: 'The jail no longer exists.',
	replication_lease_not_owned: 'Another node runs this jail right now.',
	lifecycle_task_in_progress: 'Another action is already running on this jail.'
};

const CREATE_ERRORS: Record<string, string> = {
	template_network_switch_not_found: 'A switch the template uses doesn’t exist on this node.',
	template_dataset_not_found: 'The template’s files are missing.',
	ctid_range_contains_used_values: 'One of these IDs is already in use.',
	guest_id_already_in_use: 'One of these IDs is already used by a VM or jail.',
	guest_identity_inventory_conflict: 'Some VM or jail IDs clash across nodes. Fix that first.',
	guest_identity_inventory_unavailable: 'Sylve couldn’t check the IDs on every node. Try again.',
	guest_identity_inventory_scan_failed: 'Sylve couldn’t check the VM and jail IDs.',
	jail_name_already_in_use: 'One of these names is already in use.',
	duplicate_jail_names_requested: 'Two of the new jails would get the same name.',
	invalid_ctid_range: 'Use IDs from 1 to 9999.',
	invalid_ctid: 'Use IDs from 1 to 9999.',
	count_too_large: 'Create at most 200 jails at once.',
	invalid_jail_name: 'Use letters, digits, hyphens and underscores in the name.',
	invalid_name_prefix: 'Use up to 15 letters, digits, hyphens and underscores in the prefix.',
	insufficient_pool_space: 'The pool doesn’t have enough free space.',
	target_dataset_already_exists: 'The pool already has a dataset for one of these IDs.',
	pool_not_found: 'The chosen pool isn’t on this node.',
	cannot_set_dhcp_or_slaac_when_linux_jail:
		'The template’s network uses DHCP or SLAAC, which Linux jails can’t use.',
	invalid_template_network_vlan_policy:
		'The template’s VLAN settings don’t fit its switch anymore.',
	jail_template_in_use: 'Jails are already being created from this template.',
	lifecycle_task_in_progress: 'Jails are already being created from this template.'
};

const DELETE_ERRORS: Record<string, string> = {
	jail_template_in_use: 'Jails are being created from it. Try again when they’re done.',
	template_not_found: 'It no longer exists.'
};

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
	return explain(
		text,
		kind === 'capture' ? CAPTURE_ERRORS : CREATE_ERRORS,
		task.error?.trim() || 'It failed.'
	);
}

export function captureBlock(
	jail: Jail,
	live: Live | undefined,
	canAllocate: boolean,
	pending: Pending[]
): string {
	if (!canAllocate) return 'You can’t make templates from this jail';
	if (pending.some((task) => task.kind === 'capture' && task.guestId === jail.ctId)) {
		return 'A template is already being made from it';
	}
	if (!live || live.state === 'UNKNOWN') return 'Its state is unknown right now';
	if (live.pending) return 'Wait for its current action to finish';
	if (isRunning(live)) return 'Stop it first';
	if (!rootPool(jail)) return 'It has no root dataset';
	return '';
}

export function createBlock(template: JailTemplate, pending: Pending[]): string {
	if (!allowed('Guest.Clone', '/jail')) return 'You can’t create jails from templates';
	if (pending.some((task) => task.kind === 'create' && task.guestId === template.id)) {
		return 'Jails are already being created from it';
	}
	return '';
}

export function limitsLabel(template: JailTemplate): string {
	if (!template.resourceLimits) return 'No Limits';
	const cores = `${template.cores} ${template.cores === 1 ? 'core' : 'cores'}`;
	return `${cores} · ${formatBytesBinary(template.memory, { fallback: '0 B' })}`;
}

export function networkLabels(template: JailTemplate, switches: SwitchList | null): string[] {
	const labels = template.networks.map((network) => {
		const list = network.switchType === 'manual' ? switches?.manual : switches?.standard;
		return list?.find((entry) => entry.id === network.switchId)?.name ?? network.name;
	});
	if (template.inheritIPv4 || template.inheritIPv6) {
		const families = [template.inheritIPv4 ? 'IPv4' : '', template.inheritIPv6 ? 'IPv6' : '']
			.filter(Boolean)
			.join(', ');
		labels.push(`Host Network (${families})`);
	}
	return labels;
}
