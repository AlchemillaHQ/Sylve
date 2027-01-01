/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { UserPayload } from '$lib/api/auth/local';
import type { ACLGrant, ACLGroup, Group, User } from '$lib/types/auth';
import type { APIResponse } from '$lib/types/common';
import { errorText, technicalDetail } from '../../../Datacenter/Backups/shared';
import { userError } from '../../../Datacenter/Permissions/access.svelte';

export type Memory = {
	users: User[];
	groups: Group[];
	doas: boolean;
	grants: ACLGrant[] | null;
	aclGroups: ACLGroup[] | null;
};

const memory = new Map<string, Memory>();

export function recallUsers(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberUsers(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export const NO_HOME = '/nonexistent';

export const SHELLS: { path: string; label: string }[] = [
	{ path: '/bin/sh', label: 'sh' },
	{ path: '/bin/csh', label: 'csh' },
	{ path: '/bin/tcsh', label: 'tcsh' },
	{ path: '/usr/local/bin/bash', label: 'bash' },
	{ path: '/usr/local/bin/zsh', label: 'zsh' },
	{ path: '/usr/sbin/nologin', label: 'No Login' }
];

export type Tone = 'good' | 'warning' | 'danger' | 'muted';

export type Action = {
	id: string;
	label: string;
	icon: string;
	destructive?: boolean;
	blocked: string;
	run: () => void;
};

export function statusOf(user: User): { tone: Tone; label: string } {
	if (user.locked) return { tone: 'danger', label: 'Locked' };
	if (user.disablePassword) return { tone: 'muted', label: 'Password Off' };
	return { tone: 'good', label: 'Active' };
}

export function primaryOf(user: User): string {
	if (user.primaryGroupId == null) return '';
	return user.groups?.find((group) => group.id === user.primaryGroupId)?.name ?? '';
}

export function auxOf(user: User): NonNullable<User['groups']> {
	return (user.groups ?? [])
		.filter((group) => group.id !== user.primaryGroupId)
		.sort((a, b) => a.name.localeCompare(b.name));
}

export function primaryName(user: User): string {
	const recorded = primaryOf(user);
	if (recorded) return recorded;
	if (user.username === 'root') return 'wheel';
	return user.externallyManaged ? '' : 'sylve_g';
}

export function otherGroups(user: User): NonNullable<User['groups']> {
	const primary = primaryName(user);
	return auxOf(user).filter((group) => group.name !== primary);
}

export function groupNames(user: User): string[] {
	const primary = primaryName(user);
	return [...(primary ? [primary] : []), ...otherGroups(user).map((group) => group.name)];
}

export type Who = 'owner' | 'group' | 'others';
export type Bit = 'read' | 'write' | 'execute';
export type Perms = Record<Who, Record<Bit, boolean>>;

export const WHO: { key: Who; label: string }[] = [
	{ key: 'owner', label: 'Owner' },
	{ key: 'group', label: 'Group' },
	{ key: 'others', label: 'Others' }
];

export const BITS: { key: Bit; label: string; value: number }[] = [
	{ key: 'read', label: 'Read', value: 4 },
	{ key: 'write', label: 'Write', value: 2 },
	{ key: 'execute', label: 'Open', value: 1 }
];

export function permsOf(mode: number): Perms {
	const part = (shift: number) => {
		const digit = (mode >> shift) & 7;
		return { read: (digit & 4) !== 0, write: (digit & 2) !== 0, execute: (digit & 1) !== 0 };
	};
	return { owner: part(6), group: part(3), others: part(0) };
}

export function modeOf(perms: Perms): number {
	const digit = (who: Who) =>
		BITS.reduce((sum, bit) => sum + (perms[who][bit.key] ? bit.value : 0), 0);
	return (digit('owner') << 6) | (digit('group') << 3) | digit('others');
}

export function modeLabel(mode: number): string {
	const text = WHO.map(({ key }) => {
		const part = permsOf(mode)[key];
		return `${part.read ? 'r' : '-'}${part.write ? 'w' : '-'}${part.execute ? 'x' : '-'}`;
	}).join('');
	return `${text} (${mode.toString(8).padStart(3, '0')})`;
}

const PROTECTED = [
	'/bin',
	'/boot',
	'/compat',
	'/dev',
	'/entropy',
	'/etc',
	'/lib',
	'/libexec',
	'/net',
	'/proc',
	'/rescue',
	'/root',
	'/sbin',
	'/sys',
	'/usr',
	'/var'
];

export function cleanPath(path: string): string {
	const parts: string[] = [];
	for (const part of path.split('/')) {
		if (!part || part === '.') continue;
		if (part === '..') parts.pop();
		else parts.push(part);
	}
	return `/${parts.join('/')}`;
}

export function systemHome(home: string): boolean {
	if (home === NO_HOME) return false;
	if (home.slice(1).split('/').length < 2) return true;
	return PROTECTED.some(
		(folder) =>
			!(folder === '/usr' && home.startsWith('/usr/home/')) &&
			(home === folder || home.startsWith(`${folder}/`))
	);
}

export function homeProblem(home: string, users: User[], id: number | null): string {
	if (!home) return '';
	if (!home.startsWith('/')) return 'An absolute path, like /home/alice';
	if (home.includes('\0') || /[\r\n\t]/.test(home)) return 'No tabs or line breaks';
	if (home === '/') return 'Not the root folder';
	const clean = cleanPath(home);
	if (clean !== home) return `Write it as ${clean}`;
	if (systemHome(home)) {
		return home.slice(1).split('/').length < 2
			? 'Two levels deep at least, like /home/alice'
			: 'A system folder can’t be a home';
	}
	if (users.some((user) => user.id !== id && user.homeDirectory === home)) {
		return 'Another user’s home';
	}
	return '';
}

export function payloadOf(user: User, changes: Partial<UserPayload> = {}): UserPayload {
	return {
		username: user.username,
		fullName: user.fullName,
		email: user.email,
		confirmGuestActions: user.confirmGuestActions,
		uid: user.uid,
		shell: user.shell,
		homeDirectory: user.homeDirectory,
		homeDirPerms: user.homeDirPerms,
		sshPublicKey: user.sshPublicKey,
		disablePassword: user.disablePassword,
		locked: user.locked,
		doasEnabled: user.doasEnabled,
		primaryGroupId: user.primaryGroupId ?? undefined,
		auxGroupIds: auxOf(user).map((group) => group.id),
		sambaAction: 'keep',
		...changes
	};
}

export function fingerprint(payload: UserPayload): string {
	return JSON.stringify([
		payload.username,
		payload.fullName,
		payload.email,
		payload.confirmGuestActions,
		payload.uid,
		payload.shell,
		payload.homeDirectory,
		payload.homeDirPerms,
		payload.sshPublicKey,
		payload.disablePassword,
		payload.locked,
		payload.doasEnabled,
		Boolean(payload.newPrimaryGroup),
		payload.primaryGroupId ?? null,
		[...(payload.auxGroupIds ?? [])].sort((a, b) => a - b)
	]);
}

export function keySummary(key: string): string {
	const [type = '', , ...comment] = key.trim().split(/\s+/);
	if (!type) return '';
	return comment.length ? `${type} · ${comment.join(' ')}` : type;
}

export type Field =
	| 'username'
	| 'email'
	| 'password'
	| 'confirm'
	| 'samba'
	| 'primary'
	| 'aux'
	| 'uid'
	| 'home'
	| 'perms'
	| 'shell'
	| 'ssh'
	| 'doas';

const FIELDS: Record<string, [Field, string]> = {
	username_already_exists: ['username', 'Already taken'],
	unix_username_already_exists: ['username', 'This node already has a Unix user by this name'],
	user_source_conflict: ['username', 'A Sylve user already has this name'],
	reserved_username: ['username', 'Reserved'],
	invalid_username_format: ['username', 'Use up to 32 lowercase letters, digits, - and _'],
	invalid_username_length: ['username', 'Use up to 32 lowercase letters, digits, - and _'],
	protected_system_user: ['username', 'A system account'],
	invalid_email_format: ['email', 'Not a valid email address'],
	invalid_password_length: ['password', '8 to 72 characters'],
	password_required_to_enable: ['password', 'Required to turn password sign-in back on'],
	samba_password_required: ['password', 'Required to set up their Samba account'],
	samba_user_already_exists: ['samba', 'Samba already has a user by this name'],
	samba_unavailable: ['samba', 'Samba isn’t installed'],
	invalid_uid: ['uid', '1000 to 65533'],
	uid_already_in_use: ['uid', 'Already in use'],
	cannot_change_root_uid: ['uid', 'root’s UID can’t change'],
	invalid_home_directory: ['home', 'An absolute path, like /home/alice'],
	unsafe_home_directory: ['home', 'A system folder or a link can’t be a home'],
	home_directory_already_in_use: ['home', 'Another user’s home'],
	home_directory_is_not_empty: ['home', 'This folder isn’t empty'],
	invalid_home_directory_permissions: ['perms', 'Pick at least one'],
	invalid_shell: ['shell', 'Not a valid shell'],
	ssh_key_requires_home_directory: ['ssh', 'Needs a home directory'],
	doas_unavailable: ['doas', 'doas isn’t installed'],
	conflicting_primary_group_options: ['primary', 'Pick one primary group'],
	primary_group_not_found: ['primary', 'That group no longer exists'],
	external_group_read_only: ['primary', 'That group is managed outside Sylve'],
	unix_group_does_not_exist: ['primary', 'That group isn’t on this node'],
	group_not_found: ['aux', 'One of these groups no longer exists'],
	invalid_group_id: ['aux', 'One of these groups no longer exists'],
	invalid_auxiliary_group_id: ['aux', 'One of these groups no longer exists'],
	cannot_remove_root_from_wheel: ['aux', 'root has to stay in wheel']
};

const GENERAL: Record<string, string> = {
	external_user_read_only:
		'This user is managed outside Sylve. Only their Sylve settings can change.',
	cannot_delete_root_user: 'root can’t be deleted.',
	unix_user_not_found: 'Their Unix account is no longer on this node.',
	unix_identity_mismatch: 'Their Unix account changed outside Sylve. Refresh and check it first.',
	pam_user_update_partially_applied:
		'Only some of the changes were applied. Check the user and try again.',
	pam_user_delete_partially_applied: 'They were only partly removed. Check the node and try again.',
	unix_user_create_failed: 'The Unix account couldn’t be created.',
	primary_group_create_failed: 'Their own group couldn’t be created.',
	samba_user_create_failed: 'Their Samba account couldn’t be created.',
	ssh_key_update_failed: 'The SSH key couldn’t be saved.',
	doas_update_failed: 'doas couldn’t be updated.',
	home_ownership_update_failed: 'Their home folder’s owner couldn’t be changed.',
	home_permissions_update_failed: 'Their home folder’s permissions couldn’t be changed.',
	unix_password_update_failed: 'The Unix password couldn’t be changed.',
	unix_user_lock_failed: 'The Unix account couldn’t be locked or unlocked.'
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
