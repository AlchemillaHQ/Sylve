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

const PLACES: Record<string, string> = {
	'/': 'Everywhere',
	'/nodes': 'All Nodes',
	'/vm': 'All VMs',
	'/jail': 'All Jails',
	'/container': 'All Containers',
	'/storage': 'All Storage',
	'/switch': 'All Switches',
	'/access': 'Users and Permissions'
};

const KINDS: Record<string, string> = {
	vm: 'VM',
	jail: 'Jail',
	container: 'Container',
	storage: 'Pool',
	switch: 'Switch'
};

export function isAdmin(user: Pick<User, 'username' | 'source'>): boolean {
	return user.source === 'local' && user.username === 'admin';
}

export const PRIVILEGES: Record<string, { area: string; label: string; description: string }> = {
	'Guest.Audit': { area: 'Guests', label: 'View', description: 'See guests and their settings' },
	'Guest.PowerMgmt': { area: 'Guests', label: 'Power', description: 'Start, stop and restart' },
	'Guest.Console': { area: 'Guests', label: 'Console', description: 'Open the console' },
	'Guest.Config.CPU': { area: 'Guests', label: 'CPU', description: 'Change CPU settings' },
	'Guest.Config.Memory': { area: 'Guests', label: 'Memory', description: 'Change memory' },
	'Guest.Config.Disk': {
		area: 'Guests',
		label: 'Disks',
		description: 'Add, resize and remove disks'
	},
	'Guest.Config.Network': {
		area: 'Guests',
		label: 'Network',
		description: 'Change network interfaces'
	},
	'Guest.Config.Cloudinit': {
		area: 'Guests',
		label: 'Cloud-Init',
		description: 'Edit a VM’s cloud-init'
	},
	'Guest.Config.HWType': {
		area: 'Guests',
		label: 'Hardware Type',
		description: 'Change a VM’s display, boot ROM, MSR and TPM settings, and see its VNC password'
	},
	'Guest.Config.Options': { area: 'Guests', label: 'Options', description: 'Change other options' },
	'Guest.Allocate': {
		area: 'Guests',
		label: 'Create and Delete',
		description: 'Create and delete guests'
	},
	'Guest.Clone': {
		area: 'Guests',
		label: 'Clone',
		description: 'Create VMs and jails from templates, when granted on All VMs or All Jails'
	},
	'Guest.Migrate': { area: 'Guests', label: 'Migrate', description: 'Move guests between nodes' },
	'Guest.Snapshot': {
		area: 'Guests',
		label: 'Snapshots',
		description: 'Take and delete snapshots'
	},
	'Guest.Snapshot.Rollback': {
		area: 'Guests',
		label: 'Rollback',
		description: 'Roll back to a snapshot'
	},
	'Datastore.Audit': { area: 'Storage', label: 'View', description: 'See pools and datasets' },
	'Datastore.AllocateSpace': {
		area: 'Storage',
		label: 'Use Space',
		description: 'Take space for guest disks and datasets'
	},
	'Datastore.AllocateTemplate': {
		area: 'Storage',
		label: 'Templates',
		description: 'Add templates and images, like jail bootstraps'
	},
	'Network.Audit': { area: 'Network', label: 'View', description: 'See networks and switches' },
	'Network.Use': { area: 'Network', label: 'Use', description: 'Connect guests to networks' },
	'Sys.Audit': {
		area: 'System',
		label: 'View',
		description: 'See node status and settings, and, on Users and Permissions, users and grants'
	},
	'Sys.Syslog': { area: 'System', label: 'Logs', description: 'Read the logs' },
	'Sys.Console': { area: 'System', label: 'Shell', description: 'Open the host console' },
	'Sys.Modify': {
		area: 'System',
		label: 'Change',
		description: 'Change node settings, as good as root on that node'
	},
	'Sys.PowerMgmt': { area: 'System', label: 'Power', description: 'Reboot and shut down nodes' },
	'User.Modify': { area: 'Access', label: 'Users', description: 'Create, change and delete users' },
	'Permissions.Modify': {
		area: 'Access',
		label: 'Permissions',
		description: 'Change grants, roles, groups and realms'
	}
};

export const ROLE_GUIDE: Record<string, string> = {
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

export const AREAS = ['Guests', 'Storage', 'Network', 'System', 'Access'];

export function roleAreas(
	privileges: string[]
): { area: string; labels: string[]; all: boolean }[] {
	return AREAS.map((area) => {
		const known = Object.entries(PRIVILEGES).filter(([, info]) => info.area === area);
		const held = known.filter(([name]) => privileges.includes(name)).map(([, info]) => info.label);
		return { area, labels: held, all: held.length === known.length };
	}).filter((entry) => entry.labels.length > 0);
}

export function roleSummary(privileges: string[]): string {
	if (privileges.length === 0) return 'Blocks access';
	if (privileges.length >= Object.keys(PRIVILEGES).length) return 'Everything';
	return roleAreas(privileges)
		.map((entry) => entry.area)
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

const NOT_BELOW =
	'Covers nothing, because it was saved to apply here only. Save it again to make it apply below.';

const REACH: Record<string, [string, string]> = {
	'/': [
		'Covers everything in the cluster: nodes, guests, storage, switches and users.',
		'Covers cluster-wide things only, like backups, replication and notes. Not nodes, guests or storage.'
	],
	'/nodes': ['Covers every node, including ones that join later.', NOT_BELOW],
	'/vm': [
		'Covers every VM, including new ones, and VM templates.',
		'Covers VM templates only, not each VM.'
	],
	'/jail': [
		'Covers every jail, including new ones, and jail templates.',
		'Covers jail templates only, not each jail.'
	],
	'/container': ['Covers every container, including new ones.', NOT_BELOW],
	'/storage': ['Covers every pool on every node.', NOT_BELOW],
	'/switch': ['Covers every switch on every node.', NOT_BELOW]
};

export function reach(path: string, propagate: boolean): string {
	const entry = REACH[path];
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
	if (PLACES[path]) return PLACES[path];
	const [, kind = '', id = '', ...rest] = path.split('/');
	if (rest.length === 0 && id) {
		if (kind === 'nodes') {
			const hostname = Object.entries(nodes).find(([, nodeId]) => nodeId === id)?.[0];
			return hostname ?? `Node ${id.slice(0, 8)}`;
		}
		if (KINDS[kind]) {
			const name = guestName(kind, id, resources);
			return name ? `${KINDS[kind]} ${id} · ${name}` : `${KINDS[kind]} ${id}`;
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
		none: entries.every((entry) => entry.role === 'NoAccess')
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

export function accessOf(user: User, grants: ACLGrant[], groups: ACLGroup[]): Access {
	if (isSuperuserAccount(user)) return { superuser: true, entries: [], none: false };
	const subject = subjectOf(user);
	const memberOf = new Set(groupsOf(subject, user, groups));
	return collect(grants, (grant) =>
		grant.subjectType === 'user' ? grant.subject === subject : memberOf.has(grant.subject)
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

export const NO_ACCESS = 'NoAccess';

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
	const subjects = new Set([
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
					groups: [...new Set(shared.map((grant) => grant.subject))]
				};
			}
		}
		if (!decided) continue;
		const roles = [...new Set(decided.grants.map((grant) => grant.role))];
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
	for (const name of new Set(empty.map((grant) => grant.subject))) {
		const own = empty.filter((grant) => grant.subject === name);
		const roles = [...new Set(own.map((grant) => grant.role))];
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
		const count = group?.members.length ?? 0;
		return {
			name: grant.subject,
			detail: group
				? count === 1
					? 'Group · 1 member'
					: `Group · ${count} members`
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
	const date = new Date(user.lastLoginTime);
	return Number.isNaN(date.getTime()) || date.getFullYear() < 2000 ? null : date;
}

export function isSelf(user: User, claims: JWTClaims | null): boolean {
	if (!claims) return false;
	const { username, authType } = claims.custom_claims;
	const source = authType === 'sylve' ? 'local' : authType;
	return user.username === username && user.source === source;
}

const MESSAGES: Record<string, string> = {
	username_already_exists: 'That username is already taken',
	user_source_conflict: 'A PAM user already has that username',
	reserved_username: 'That username is reserved',
	invalid_username_format:
		'Use up to 32 lowercase letters, digits, - and _, starting with a letter or _',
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

export function userError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const text = errorText(response);
	const code = Object.keys(MESSAGES).find((key) => text.includes(key));
	return code ? MESSAGES[code] : fallback;
}
