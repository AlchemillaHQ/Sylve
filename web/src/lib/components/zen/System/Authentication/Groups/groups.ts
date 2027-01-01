/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Group, User } from '$lib/types/auth';
import type { APIResponse } from '$lib/types/common';
import type { SambaShare } from '$lib/types/samba/shares';
import { errorText, technicalDetail } from '../../../Datacenter/Backups/shared';
import { userError } from '../../../Datacenter/Permissions/access.svelte';
import { primaryName } from '../Users/users';

export type Memory = { groups: Group[]; users: User[]; shares: SambaShare[] | null };

const memory = new Map<string, Memory>();

export function recallGroups(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberGroups(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export function builtIn(group: Pick<Group, 'name'>): boolean {
	return group.name === 'wheel' || group.name === 'sylve_g';
}

export function unixUsers(users: User[]): User[] {
	return users
		.filter((user) => user.source === 'pam')
		.sort((a, b) => a.username.localeCompare(b.username));
}

export function membersOf(group: Group): string[] {
	return (group.users ?? [])
		.filter((user) => user.source === 'pam')
		.map((user) => user.username)
		.sort((a, b) => a.localeCompare(b));
}

export function primaryFor(group: Group, users: User[]): string[] {
	return unixUsers(users)
		.filter((user) => primaryName(user) === group.name)
		.map((user) => user.username);
}

export function sharesUsing(group: Group, shares: SambaShare[] | null): string[] {
	return (shares ?? [])
		.filter((share) =>
			[...share.permissions.read.groups, ...share.permissions.write.groups].some(
				(entry) => entry.id === group.id
			)
		)
		.map((share) => share.name)
		.sort((a, b) => a.localeCompare(b));
}

export function keepReason(group: Group, user: User): string {
	if (user.externallyManaged) return 'Managed outside Sylve';
	if (group.name === 'wheel' && user.username === 'root') return 'root has to stay in wheel';
	if (primaryName(user) === group.name) return 'Their primary group';
	return '';
}

export function deleteReason(group: Group, users: User[], shares: SambaShare[] | null): string {
	if (group.name === 'wheel') return 'wheel is a system group';
	if (group.name === 'sylve_g') return 'Sylve’s shared group can’t be deleted';
	if (group.externallyManaged) return 'Managed outside Sylve';
	if ((group.users ?? []).some((user) => user.externallyManaged)) {
		return 'It has members managed outside Sylve';
	}
	const primary = primaryFor(group, users);
	if (primary.length) {
		return primary.length === 1
			? `It’s ${primary[0]}’s primary group`
			: `It’s the primary group of ${primary.length} users`;
	}
	const used = sharesUsing(group, shares);
	if (used.length) {
		return used.length === 1
			? `The ${used[0]} share uses it`
			: `${used.length} Samba shares use it`;
	}
	return '';
}

export function nameProblem(value: string, groups: Group[]): string {
	const name = value.trim();
	if (!name) return 'Required';
	if (name.length > 32) return 'Up to 32 characters';
	if (!/^[A-Za-z0-9_-]+$/.test(name) || name.startsWith('-')) {
		return 'Letters, digits, - and _, not starting with -';
	}
	if (groups.some((group) => group.name === name)) return 'Already exists';
	return '';
}

export type Field = 'name' | 'members';

const FIELDS: Record<string, [Field, string]> = {
	invalid_group_name: ['name', 'Letters, digits, - and _, not starting with -'],
	group_already_exists: ['name', 'This node already has a group by this name'],
	group_members_required: ['members', 'Pick at least one'],
	group_members_require_pam_users: ['members', 'Only Unix users can be members'],
	group_member_not_found: ['members', 'One of these users no longer exists'],
	invalid_group_member: ['members', 'One of these users no longer exists'],
	duplicate_group_member: ['members', 'Someone is listed twice'],
	unix_user_does_not_exist: ['members', 'One of these users is no longer on this node'],
	external_user_read_only: ['members', 'Users managed outside Sylve can’t join or leave'],
	cannot_remove_root_from_wheel: ['members', 'root has to stay in wheel'],
	cannot_remove_primary_group_member: ['members', 'Users can’t leave their primary group']
};

const GENERAL: Record<string, string> = {
	group_not_found: 'This group no longer exists.',
	unix_group_does_not_exist: 'This group is no longer on this node.',
	external_group_read_only: 'This group is managed outside Sylve.',
	protected_group_cannot_be_deleted: 'Built-in groups can’t be deleted.',
	group_is_primary_for_users: 'It’s still someone’s primary group.',
	group_in_use_by_samba_share: 'A Samba share still uses it.',
	group_create_partially_applied:
		'The group was only partly created. Check the node and try again.',
	group_delete_partially_applied:
		'The group was only partly deleted. Check the node and try again.',
	unix_group_create_failed: 'The Unix group couldn’t be created.',
	unix_group_delete_failed: 'The Unix group couldn’t be deleted.',
	unix_group_membership_update_failed: 'The Unix group’s members couldn’t be changed.'
};

export type Problem = { field: Field | null; message: string; detail: string };

export function problemOf(response: APIResponse, fallback: string): Problem {
	const codes = errorText(response).split(/[^a-z0-9_]+/);
	const detail = technicalDetail(response);
	const field = codes.find((code) => code in FIELDS);
	if (field) return { field: FIELDS[field][0], message: FIELDS[field][1], detail };
	const general = codes.find((code) => code in GENERAL);
	if (general) return { field: null, message: GENERAL[general], detail };
	return { field: null, message: userError(response, fallback), detail };
}
