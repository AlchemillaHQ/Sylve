/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	subjectOf,
	type ACLGrant,
	type ACLGroup,
	type AuthRealm,
	type JWTClaims,
	type User
} from '$lib/types/auth';
import type { NodeResource } from '$lib/types/cluster/cluster';
import type { APIResponse } from '$lib/types/common';
import { permissions } from '$lib/stores/permissions.svelte';
import { plural } from '$lib/utils';
import { errorText } from '../Backups/shared';

export type AccessEntry = { role: string; path: string; propagate: boolean; group: string };

export type Access = { superuser: boolean; entries: AccessEntry[]; none: boolean };

export type Mapping = { realm: string; claim: string };

export type Option = {
	value: string;
	label: string;
	detail?: string;
	icon?: string;
	reason?: string;
};

export type Member = { subject: string; name: string; source: string; user: User | null };

// @wc-ignore
export const NO_ACCESS = 'NoAccess';

function places(): Record<string, string> {
	return {
		'/': 'Everywhere',
		'/nodes': 'All Nodes',
		'/vm': 'All VMs',
		'/jail': 'All Jails',
		'/container': 'All Containers',
		'/storage': 'All Storage',
		'/switch': 'All Switches',
		'/access': 'Users and Permissions'
	};
}

function kinds(): Record<string, string> {
	return {
		vm: 'VM',
		jail: 'Jail',
		container: 'Container',
		storage: 'Pool',
		switch: 'Switch'
	};
}

function unique<T>(items: T[]): T[] {
	return [...new Set(items)];
}

function dateOf(value: string): Date {
	return new Date(value);
}

export function isAdmin(user: Pick<User, 'username' | 'source'>): boolean {
	return user.source === 'local' && user.username === 'admin';
}

export type Area = 'guests' | 'storage' | 'network' | 'system' | 'access';

export type Privilege = { id: string; area: Area; label: string; description: string };

// @wc-ignore
const PRIVILEGE_IDS = {
	GuestAudit: 'Guest.Audit',
	GuestPowerMgmt: 'Guest.PowerMgmt',
	GuestConsole: 'Guest.Console',
	GuestConfigCPU: 'Guest.Config.CPU',
	GuestConfigMemory: 'Guest.Config.Memory',
	GuestConfigDisk: 'Guest.Config.Disk',
	GuestConfigNetwork: 'Guest.Config.Network',
	GuestConfigCloudinit: 'Guest.Config.Cloudinit',
	GuestConfigHWType: 'Guest.Config.HWType',
	GuestConfigOptions: 'Guest.Config.Options',
	GuestAllocate: 'Guest.Allocate',
	GuestClone: 'Guest.Clone',
	GuestMigrate: 'Guest.Migrate',
	GuestSnapshot: 'Guest.Snapshot',
	GuestSnapshotRollback: 'Guest.Snapshot.Rollback',
	DatastoreAudit: 'Datastore.Audit',
	DatastoreAllocateSpace: 'Datastore.AllocateSpace',
	DatastoreAllocateTemplate: 'Datastore.AllocateTemplate',
	NetworkAudit: 'Network.Audit',
	NetworkUse: 'Network.Use',
	SysAudit: 'Sys.Audit',
	SysSyslog: 'Sys.Syslog',
	SysConsole: 'Sys.Console',
	SysModify: 'Sys.Modify',
	SysPowerMgmt: 'Sys.PowerMgmt',
	UserModify: 'User.Modify',
	PermissionsModify: 'Permissions.Modify'
} as const;

export function privileges(): Privilege[] {
	const texts: Record<keyof typeof PRIVILEGE_IDS, Omit<Privilege, 'id'>> = {
		GuestAudit: { area: 'guests', label: 'View', description: 'See guests and their settings' },
		GuestPowerMgmt: { area: 'guests', label: 'Power', description: 'Start, stop and restart' },
		GuestConsole: { area: 'guests', label: 'Console', description: 'Open the console' },
		GuestConfigCPU: { area: 'guests', label: 'CPU', description: 'Change CPU settings' },
		GuestConfigMemory: { area: 'guests', label: 'Memory', description: 'Change memory' },
		GuestConfigDisk: {
			area: 'guests',
			label: 'Disks',
			description: 'Add, resize and remove disks'
		},
		GuestConfigNetwork: {
			area: 'guests',
			label: 'Network',
			description: 'Change network interfaces'
		},
		GuestConfigCloudinit: {
			area: 'guests',
			label: 'Cloud-Init',
			description: 'Edit a VM’s cloud-init'
		},
		GuestConfigHWType: {
			area: 'guests',
			label: 'Hardware Type',
			description: 'Change a VM’s display, boot ROM, MSR and TPM settings, and see its VNC password'
		},
		GuestConfigOptions: { area: 'guests', label: 'Options', description: 'Change other options' },
		GuestAllocate: {
			area: 'guests',
			label: 'Create and Delete',
			description: 'Create and delete guests'
		},
		GuestClone: {
			area: 'guests',
			label: 'Clone',
			description: 'Create VMs and jails from templates, when granted on All VMs or All Jails'
		},
		GuestMigrate: { area: 'guests', label: 'Migrate', description: 'Move guests between nodes' },
		GuestSnapshot: {
			area: 'guests',
			label: 'Snapshots',
			description: 'Take and delete snapshots'
		},
		GuestSnapshotRollback: {
			area: 'guests',
			label: 'Rollback',
			description: 'Roll back to a snapshot'
		},
		DatastoreAudit: { area: 'storage', label: 'View', description: 'See pools and datasets' },
		DatastoreAllocateSpace: {
			area: 'storage',
			label: 'Use Space',
			description: 'Take space for guest disks and datasets'
		},
		DatastoreAllocateTemplate: {
			area: 'storage',
			label: 'Templates',
			description: 'Add templates and images, like jail bootstraps'
		},
		NetworkAudit: { area: 'network', label: 'View', description: 'See networks and switches' },
		NetworkUse: { area: 'network', label: 'Use', description: 'Connect guests to networks' },
		SysAudit: {
			area: 'system',
			label: 'View',
			description: 'See node status and settings, and, on Users and Permissions, users and grants'
		},
		SysSyslog: { area: 'system', label: 'Logs', description: 'Read the logs' },
		SysConsole: { area: 'system', label: 'Shell', description: 'Open the host console' },
		SysModify: {
			area: 'system',
			label: 'Change',
			description: 'Change node settings, as good as root on that node'
		},
		SysPowerMgmt: { area: 'system', label: 'Power', description: 'Reboot and shut down nodes' },
		UserModify: { area: 'access', label: 'Users', description: 'Create, change and delete users' },
		PermissionsModify: {
			area: 'access',
			label: 'Permissions',
			description: 'Change grants, roles, groups and realms'
		}
	};
	return (Object.keys(PRIVILEGE_IDS) as (keyof typeof PRIVILEGE_IDS)[]).map((key) => ({
		id: PRIVILEGE_IDS[key],
		...texts[key]
	}));
}

export function roleGuide(): Record<string, string> {
	return {
		Administrator:
			'Everything: guests, storage, networks, the hosts, users and permissions. A few actions stay with root@pam and admin alone: forming and changing the cluster, resetting a node, the File Explorer, and editing those two accounts.',
		SysAdmin:
			'Runs the hosts: view and change node settings, read logs, open the host console, and reboot or shut down. Changing node settings is as good as root on that node, and covers guest settings that reach the host, like PCI passthrough and jail fstab. Granted everywhere, it can also see users and permissions, but not change them.',
		GuestAdmin:
			'Full control of VMs, jails and containers: create and delete them, change their hardware and options, create them from templates, migrate, snapshot and roll back, power and console. Settings that reach the host itself still need host admin rights.',
		GuestUser:
			'Day-to-day use of guests: see them, start, stop and restart them, open their console, and edit a VM’s cloud-init. It can’t change their hardware or create and delete them.',
		DatastoreUser:
			'Use storage: see pools, take space for guest disks and datasets, and add templates and images such as jail bootstraps and container images.',
		Auditor:
			'Read-only: see guests, storage, networks and node status, and read the logs, without changing anything. Granted everywhere, it can also see users and permissions.',
		NoAccess:
			'Takes away what the same user, or the same groups, get where it’s granted, and below if it applies below. A user’s own grant there still beats a group’s NoAccess, and any grant further down replaces it. Use it to carve an exception out of a broader grant.'
	};
}

export const AREAS: Area[] = ['guests', 'storage', 'network', 'system', 'access'];

export function areaName(area: Area): string {
	const names: Record<Area, string> = {
		guests: 'Guests',
		storage: 'Storage',
		network: 'Network',
		system: 'System',
		access: 'Access'
	};
	return names[area];
}

export function roleAreas(
	held: string[]
): { area: Area; name: string; labels: string[]; all: boolean }[] {
	const known = privileges();
	return AREAS.map((area) => {
		const inArea = known.filter((privilege) => privilege.area === area);
		const labels = inArea
			.filter((privilege) => held.includes(privilege.id))
			.map((privilege) => privilege.label);
		return { area, name: areaName(area), labels, all: labels.length === inArea.length };
	}).filter((entry) => entry.labels.length > 0);
}

export function roleSummary(held: string[]): string {
	if (held.length === 0) return 'Blocks access';
	if (held.length >= Object.keys(PRIVILEGE_IDS).length) return 'Everything';
	return roleAreas(held)
		.map((entry) => entry.name)
		.join(', ');
}

export type PlaceKind =
	| 'root'
	| 'nodes'
	| 'vm'
	| 'jail'
	| 'container'
	| 'storage'
	| 'switch'
	| 'access';

export function placeKind(path: string): PlaceKind {
	if (path === '/') return 'root';
	const kind = path.split('/')[1] ?? '';
	return (['nodes', 'vm', 'jail', 'container', 'storage', 'switch', 'access'] as string[]).includes(
		kind
	)
		? (kind as PlaceKind)
		: 'root';
}

export function passesDown(path: string): boolean {
	if (path === '/') return true;
	const parts = path.split('/').filter(Boolean);
	return parts.length === 1 && parts[0] !== 'access';
}

export function choosesPropagation(path: string): boolean {
	return path === '/' || path === '/vm' || path === '/jail';
}

function reachTexts(): Record<string, [string, string]> {
	const notBelow =
		'Covers nothing, because it was saved to apply here only. Save it again to make it apply below.';
	return {
		'/': [
			'Covers everything in the cluster: nodes, guests, storage, switches and users.',
			'Covers cluster-wide things only, like backups, replication and notes. Not nodes, guests or storage.'
		],
		'/nodes': ['Covers every node, including ones that join later.', notBelow],
		'/vm': [
			'Covers every VM, including new ones, and VM templates.',
			'Covers VM templates only, not each VM.'
		],
		'/jail': [
			'Covers every jail, including new ones, and jail templates.',
			'Covers jail templates only, not each jail.'
		],
		'/container': ['Covers every container, including new ones.', notBelow],
		'/storage': ['Covers every pool on every node.', notBelow],
		'/switch': ['Covers every switch on every node.', notBelow]
	};
}

export function reach(path: string, propagate: boolean): string {
	const entry = reachTexts()[path];
	return entry ? entry[propagate ? 0 : 1] : '';
}

export function guestName(kind: string, id: string, resources: NodeResource[]): string {
	for (const node of resources) {
		if (kind === 'vm') {
			const vm = node.vms?.find((entry) => String(entry.rid) === id);
			if (vm) return vm.name;
		} else if (kind === 'jail') {
			const jail = node.jails?.find((entry) => String(entry.ctId) === id);
			if (jail) return jail.name;
		} else if (kind === 'container') {
			const container = node.containers?.find((entry) => String(entry.ocId) === id);
			if (container) return container.title || container.name;
		}
	}
	return '';
}

export function place(
	path: string,
	nodes: Record<string, string>,
	resources: NodeResource[] = []
): string {
	const fixed = places()[path];
	if (fixed) return fixed;
	const [, kind = '', id = '', ...rest] = path.split('/');
	if (rest.length === 0 && id) {
		if (kind === 'nodes') {
			const hostname = Object.entries(nodes).find(([, nodeId]) => nodeId === id)?.[0];
			return hostname ?? `Node ${id.slice(0, 8)}`;
		}
		const label = kinds()[kind];
		if (label) {
			const name = guestName(kind, id, resources);
			return name ? `${label} ${id} · ${name}` : `${label} ${id}`;
		}
	}
	return path;
}

function collect(grants: ACLGrant[], keep: (grant: ACLGrant) => boolean): Access {
	const entries = grants
		.filter(keep)
		.map((grant) => ({
			role: grant.role,
			path: grant.path,
			propagate: grant.propagate,
			group: grant.subjectType === 'group' ? grant.subject : ''
		}))
		.sort(
			(a, b) =>
				a.path.split('/').length - b.path.split('/').length ||
				a.path.localeCompare(b.path) ||
				a.role.localeCompare(b.role)
		);
	return {
		superuser: false,
		entries,
		none: entries.every((entry) => entry.role === NO_ACCESS)
	};
}

export function isSuperuserAccount(user: Pick<User, 'username' | 'source'>): boolean {
	return isAdmin(user) || (user.source === 'pam' && user.username === 'root');
}

export function groupsOf(subject: string, user: User | null, groups: ACLGroup[]): string[] {
	return groups
		.filter(
			(group) => group.members.includes(subject) || (user?.mappedGroups ?? []).includes(group.name)
		)
		.map((group) => group.name);
}

function linkedUsers(group: ACLGroup, users: User[]): User[] {
	return users.filter(
		(user) => user.mappedGroups.includes(group.name) && !group.members.includes(subjectOf(user))
	);
}

export function memberCount(group: ACLGroup, users: User[]): number {
	return group.members.length + linkedUsers(group, users).length;
}

export function membersOf(
	group: ACLGroup,
	users: User[],
	realms: AuthRealm[]
): (Member & { linked: boolean })[] {
	return [
		...group.members.map((subject) => ({ ...memberOf(subject, users, realms), linked: false })),
		...linkedUsers(group, users).map((user) => ({
			...memberOf(subjectOf(user), users, realms),
			linked: true
		}))
	];
}

export function accessOf(user: User, grants: ACLGrant[], groups: ACLGroup[]): Access {
	if (isSuperuserAccount(user)) return { superuser: true, entries: [], none: false };
	const subject = subjectOf(user);
	const memberOf = groupsOf(subject, user, groups);
	return collect(grants, (grant) =>
		grant.subjectType === 'user' ? grant.subject === subject : memberOf.includes(grant.subject)
	);
}

export function groupAccess(name: string, grants: ACLGrant[]): Access {
	return collect(grants, (grant) => grant.subjectType === 'group' && grant.subject === name);
}

export function mappingsOf(name: string, realms: AuthRealm[]): Mapping[] {
	return realms.flatMap((realm) =>
		realm.groupMappings
			.filter((mapping) => mapping.group === name)
			.map((mapping) => ({ realm: realm.label || realm.name, claim: mapping.claim }))
	);
}

export function memberOf(subject: string, users: User[], realms: AuthRealm[]): Member {
	const user = users.find((entry) => subjectOf(entry) === subject) ?? null;
	const realm = subject.slice(subject.lastIndexOf('@') + 1);
	const source =
		realm === 'pam'
			? 'PAM'
			: realm === 'sylve'
				? 'Sylve'
				: realms.find((entry) => entry.name === realm)?.label || realm;
	if (user) return { subject, name: displayName(user), source, user };
	return { subject, name: subject.slice(0, subject.lastIndexOf('@')) || subject, source, user };
}

export type Reach = {
	key: string;
	kind: 'user' | 'group';
	subject: string;
	name: string;
	user: User | null;
	superuser: boolean;
	roles: string[];
	blocked: boolean;
	level: string;
	groups: string[];
	grants: ACLGrant[];
};

function levels(path: string): string[] {
	const parts = path.split('/').filter(Boolean);
	return ['/', ...parts.map((_, index) => `/${parts.slice(0, index + 1).join('/')}`)];
}

function reaches(grant: ACLGrant, level: string, path: string): boolean {
	return grant.path === level && (level === path || grant.propagate);
}

export function reachOn(
	path: string,
	users: User[],
	grants: ACLGrant[],
	groups: ACLGroup[],
	realms: AuthRealm[]
): Reach[] {
	const subjects = unique([
		'root@pam',
		...users.map(subjectOf),
		...grants.filter((grant) => grant.subjectType === 'user').map((grant) => grant.subject),
		...groups.flatMap((group) => group.members)
	]);
	const rows: Reach[] = [];
	for (const subject of subjects) {
		const member = memberOf(subject, users, realms);
		const base = {
			key: `user:${subject}`,
			kind: 'user' as const,
			subject,
			name: member.name,
			user: member.user
		};
		if (subject === 'root@pam' || subject === 'admin@sylve') {
			rows.push({
				...base,
				superuser: true,
				roles: [],
				blocked: false,
				level: '/',
				groups: [],
				grants: []
			});
			continue;
		}
		const joined = groupsOf(subject, member.user, groups);
		let decided: { level: string; grants: ACLGrant[]; groups: string[] } | null = null;
		for (const level of levels(path)) {
			const own = grants.filter(
				(grant) =>
					grant.subjectType === 'user' && grant.subject === subject && reaches(grant, level, path)
			);
			const shared = grants.filter(
				(grant) =>
					grant.subjectType === 'group' &&
					joined.includes(grant.subject) &&
					reaches(grant, level, path)
			);
			if (own.length) decided = { level, grants: own, groups: [] };
			else if (shared.length) {
				decided = {
					level,
					grants: shared,
					groups: unique(shared.map((grant) => grant.subject))
				};
			}
		}
		if (!decided) continue;
		const roles = unique(decided.grants.map((grant) => grant.role));
		const blocked = roles.includes(NO_ACCESS);
		if (blocked && decided.level === '/') continue;
		rows.push({ ...base, superuser: false, roles: blocked ? [] : roles, blocked, ...decided });
	}
	const empty = grants.filter(
		(grant) =>
			grant.subjectType === 'group' &&
			grant.path === path &&
			!groups.some(
				(group) =>
					group.name === grant.subject &&
					(group.members.length > 0 || users.some((user) => user.mappedGroups.includes(group.name)))
			)
	);
	for (const name of unique(empty.map((grant) => grant.subject))) {
		const own = empty.filter((grant) => grant.subject === name);
		const roles = unique(own.map((grant) => grant.role));
		const blocked = roles.includes(NO_ACCESS);
		rows.push({
			key: `group:${name}`,
			kind: 'group',
			subject: name,
			name,
			user: null,
			superuser: false,
			roles: blocked ? [] : roles,
			blocked,
			level: path,
			groups: [name],
			grants: own
		});
	}
	return rows;
}

export function cutOff(
	users: User[],
	before: { grants: ACLGrant[]; groups: ACLGroup[] },
	after: { grants: ACLGrant[]; groups: ACLGroup[] }
): User[] {
	return users
		.filter(
			(user) =>
				!accessOf(user, before.grants, before.groups).none &&
				accessOf(user, after.grants, after.groups).none
		)
		.sort((a, b) => displayName(a).localeCompare(displayName(b)));
}

export function losingAccess(
	group: ACLGroup,
	users: User[],
	grants: ACLGrant[],
	groups: ACLGroup[]
): User[] {
	return cutOff(
		users,
		{ grants, groups },
		{
			grants: grants.filter(
				(grant) => grant.subjectType !== 'group' || grant.subject !== group.name
			),
			groups: groups.filter((entry) => entry.name !== group.name)
		}
	);
}

export function subjectLabel(
	grant: ACLGrant,
	users: User[],
	groups: ACLGroup[] | null,
	realms: AuthRealm[]
): { name: string; detail: string; icon: string; missing: boolean } {
	if (grant.subjectType === 'group') {
		const group = groups?.find((entry) => entry.name === grant.subject);
		const count = group ? memberCount(group, users) : 0;
		return {
			name: grant.subject,
			detail: group
				? plural(count, ['Group · # member', 'Group · # members'])
				: 'Group no longer exists',
			icon: 'icon-[lucide--users]',
			missing: groups !== null && !group
		};
	}
	return {
		name: memberOf(grant.subject, users, realms).name,
		detail: grant.subject,
		icon: 'icon-[lucide--user]',
		missing: false
	};
}

export function grantKey(grant: ACLGrant): string {
	return [grant.path, grant.subjectType, grant.subject, grant.role].join('\u0000');
}

export function realmName(user: User, realms: AuthRealm[]): string {
	if (user.source !== 'oidc') return '';
	const realm = user.username.slice(user.username.lastIndexOf('@') + 1);
	return realms.find((entry) => entry.name === realm)?.label || realm;
}

export function displayName(user: User): string {
	const name = user.fullName.trim();
	if (!name) return user.username;
	if (user.source !== 'pam') return name;
	return name.replace(/&/g, user.username.charAt(0).toUpperCase() + user.username.slice(1));
}

export function signedIn(user: User): Date | null {
	const date = dateOf(user.lastLoginTime);
	return Number.isNaN(date.getTime()) || date.getFullYear() < 2000 ? null : date;
}

export function isSelf(user: User, claims: JWTClaims | null): boolean {
	if (!claims) return false;
	const { username, authType } = claims.custom_claims;
	const source = authType === 'sylve' ? 'local' : authType;
	return user.username === username && user.source === source;
}

function messages(): Record<string, string> {
	return {
		username_already_exists: 'That username is already taken',
		user_source_conflict: 'A PAM user already has that username',
		reserved_username: 'That username is reserved',
		invalid_username_format:
			'Use up to 32 lowercase letters, digits, - and _, starting with a letter or _; a $ may end it',
		invalid_username_length: 'Usernames need 1 to 32 characters',
		invalid_email_format: 'That email address isn’t valid',
		invalid_password_length: 'Passwords need 8 to 72 bytes. Most characters take one byte',
		cannot_change_admin_username: 'The admin account can’t be renamed',
		cannot_delete_admin_user: 'The admin account can’t be deleted',
		cannot_lock_admin_user: 'The admin account can’t be locked',
		cannot_delete_self: 'You can’t delete the account you’re signed in with',
		cannot_lock_self: 'You can’t lock the account you’re signed in with',
		invalid_full_name: 'Full names can be up to 256 characters',
		invalid_notes: 'Notes can be up to 4,096 characters',
		external_user_read_only: 'A realm user’s name and password come from their provider',
		invalid_realm_name: 'Realm names use lowercase letters, digits and -, starting with a letter',
		invalid_issuer: 'The issuer must be an https:// address',
		invalid_client_id: 'Enter the client ID',
		scopes_need_openid: 'Scopes must include openid',
		invalid_username_claim: 'Choose a username claim of up to 128 characters',
		invalid_groups_claim: 'The groups claim can be up to 128 characters',
		invalid_session_hours: 'Sessions can last 1 to 168 hours',
		invalid_ca_cert: 'The CA certificate couldn’t be read, or is larger than 64 KiB',
		group_mappings_need_claim: 'Group links need a groups claim to read the provider groups from',
		invalid_group_mapping:
			'Every group link needs a provider group and a permission group, and each link can appear once',
		invalid_label: 'Labels can be up to 64 characters',
		invalid_scopes: 'The scopes can be up to 1,024 characters',
		invalid_prompt: 'Choose one of the listed prompts',
		invalid_acr_values: 'The ACR values can be up to 1,024 characters',
		realm_exists: 'A realm with that name already exists',
		auth_realm_issuer_fixed: 'The issuer and client ID can’t change. Create a new realm instead',
		invalid_hosted_domain: 'One of the hosted domains isn’t a valid domain',
		unknown_realm: 'This realm no longer exists',
		default_needs_enabled: 'Enable the realm before making it the default',
		oidc_provider_unavailable: 'Sylve couldn’t reach the provider or read its configuration',
		invalid_username: 'Usernames use lowercase letters, digits and . _ @ + -',
		invalid_acl_path: 'That place doesn’t exist',
		unknown_node: 'That node isn’t in the cluster',
		invalid_acl_subject: 'That user doesn’t exist',
		unknown_role: 'That role doesn’t exist',
		role_exists: 'A role with that name already exists',
		builtin_role: 'Built-in roles can’t be changed',
		invalid_role_name: 'Role names start with a letter and use letters, digits, . _ and -',
		unknown_group: 'That group doesn’t exist',
		group_exists: 'A group with that name already exists',
		invalid_group_name: 'Group names start with a letter and use letters, digits, . _ and -',
		invalid_group_member: 'One of the members isn’t a known user',
		acl_writes_unavailable:
			'Permissions can’t be changed right now. Check that enough cluster nodes are online.',
		cluster_write_failed:
			'The cluster couldn’t save the change. Check that enough nodes are online and try again.',
		superuser_required: 'Only a superuser can change this user',
		permission_denied: 'You don’t have permission to do this',
		user_not_found: 'This user no longer exists',
		request_body_too_large: 'The request is too large',
		passkey_label_required: 'Give the passkey a name',
		passkey_label_too_long: 'Passkey names can be up to 128 characters',
		passkey_limit_reached: 'This user has the most passkeys allowed. Remove one first',
		passkey_registration_not_allowed: 'This user can’t register passkeys',
		passkey_requires_https: 'Passkeys need Sylve to be opened over HTTPS',
		invalid_challenge_session: 'The passkey request expired. Try again',
		invalid_passkey_registration: 'The passkey couldn’t be verified. Try again'
	};
}

function denial(data: unknown): string {
	if (!data || typeof data !== 'object') return '';
	const { path, privileges, below, handout } = data as Record<string, unknown>;
	if (typeof path !== 'string' || !Array.isArray(privileges) || privileges.length === 0) return '';
	const what = privileges.join(', ');
	const where = place(path, permissions.data?.nodes ?? {});
	if (!handout) return `You need ${what} on ${where}`;
	if (!below) return `You can’t hand out ${what} on ${where}, because you don’t hold it there`;
	if (path === '/') {
		return `You can’t hand out ${what} across the cluster, because you don’t hold it everywhere`;
	}
	return `You can’t hand out ${what} on everything in ${where}, because you don’t hold it there`;
}

export function userError(
	response: Pick<APIResponse, 'message' | 'error'> & { data?: unknown },
	fallback: string
): string {
	const text = errorText(response);
	const denied = text.includes('permission_denied') ? denial(response.data) : '';
	if (denied) return denied;
	const table = messages();
	const code = Object.keys(table).find((key) => text.includes(key));
	return code ? table[code] : fallback;
}
