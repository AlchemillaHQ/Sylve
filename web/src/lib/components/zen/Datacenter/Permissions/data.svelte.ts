/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { storage } from '$lib';
import { listUsers } from '$lib/api/auth/local';
import { listACLGroups, listGrants, listRealms, listRoles } from '$lib/api/auth/permissions';
import { getClusterResourcesResult } from '$lib/api/cluster/cluster';
import { allowed } from '$lib/stores/permissions.svelte';
import {
	ACLGrantSchema,
	ACLGroupSchema,
	AuthRealmSchema,
	RoleSchema,
	UserSchema,
	type ACLGrant,
	type ACLGroup,
	type AuthRealm,
	type Role,
	type User
} from '$lib/types/auth';
import { NodeResourceSchema, type NodeResource } from '$lib/types/cluster/cluster';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, isAPIResponse, updateCache } from '$lib/utils/http';
import { useInterval, watch } from 'runed';
import { onDestroy } from 'svelte';
import { z } from 'zod/v4';

export type AccessSeeds = {
	node: string;
	users: unknown;
	grants: unknown;
	groups: unknown;
	realms: unknown;
	roles: unknown;
	resources: unknown;
};

type Snapshot = {
	node: string;
	users: User[] | null;
	grants: ACLGrant[] | null;
	groups: ACLGroup[] | null;
	realms: AuthRealm[] | null;
	roles: Role[] | null;
	resources: NodeResource[] | null;
};

let remembered: Snapshot | null = null;

function cached(key: string, hostname?: string): Promise<unknown> {
	return cachedFetch<unknown>(key, async () => null, SEVEN_DAYS, true, hostname).catch(() => null);
}

function parsed<T>(schema: z.ZodType<T>, value: unknown): T | null {
	const result = schema.safeParse(value);
	return result.success ? result.data : null;
}

export async function accessSeeds(): Promise<AccessSeeds> {
	const node = storage.hostname ?? '';
	const [users, grants, groups, realms, roles, resources] = await Promise.all([
		cached('permission-users', node),
		cached('permission-grants'),
		cached('permission-groups'),
		cached('permission-realms'),
		cached('permission-roles'),
		cached('permission-resources')
	]);
	return { node, users, grants, groups, realms, roles, resources };
}

export class AccessData {
	readonly node: string;
	users = $state.raw<User[] | null>(null);
	grants = $state.raw<ACLGrant[] | null>(null);
	groups = $state.raw<ACLGroup[] | null>(null);
	realms = $state.raw<AuthRealm[] | null>(null);
	roles = $state.raw<Role[] | null>(null);
	resources = $state.raw<NodeResource[] | null>(null);
	failed = $state({
		users: false,
		grants: false,
		groups: false,
		realms: false,
		roles: false,
		resources: false
	});
	refreshing = $state(false);
	destroyed = false;

	canModify = $derived(allowed('User.Modify', '/access'));
	canGrant = $derived(allowed('Permissions.Modify', '/'));

	constructor(seeds: AccessSeeds) {
		this.node = seeds.node;
		const initial =
			remembered?.node === seeds.node
				? remembered
				: {
						users: parsed(z.array(UserSchema), seeds.users),
						grants: parsed(z.array(ACLGrantSchema), seeds.grants),
						groups: parsed(z.array(ACLGroupSchema), seeds.groups),
						realms: parsed(z.array(AuthRealmSchema), seeds.realms),
						roles: parsed(z.array(RoleSchema), seeds.roles),
						resources: parsed(z.array(NodeResourceSchema), seeds.resources)
					};
		this.users = initial.users;
		this.grants = initial.grants;
		this.groups = initial.groups;
		this.realms = initial.realms;
		this.roles = initial.roles;
		this.resources = initial.resources;
	}

	#remember() {
		remembered = {
			node: this.node,
			users: this.users,
			grants: this.grants,
			groups: this.groups,
			realms: this.realms,
			roles: this.roles,
			resources: this.resources
		};
	}

	async loadUsers() {
		const options = { hostname: this.node };
		const lists = await Promise.all(
			(['local', 'oidc', 'pam'] as const).map((source) =>
				listUsers(source, options).catch(() => null)
			)
		);
		if (this.destroyed) return;
		const users = lists.filter((list): list is User[] => Array.isArray(list));
		if (users.length === lists.length) {
			this.users = users.flat();
			this.failed.users = false;
			void updateCache('permission-users', this.users, this.node);
		} else {
			this.failed.users = true;
		}
		this.#remember();
	}

	async loadGrants() {
		const result = await listGrants().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.grants = result;
			this.failed.grants = false;
			void updateCache('permission-grants', result);
		} else {
			this.failed.grants = true;
		}
		this.#remember();
	}

	async loadGroups() {
		const result = await listACLGroups().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.groups = result;
			this.failed.groups = false;
			void updateCache('permission-groups', result);
		} else {
			this.failed.groups = true;
		}
		this.#remember();
	}

	async loadRealms() {
		const result = await listRealms().catch(() => null);
		if (this.destroyed) return;
		if (result && !isAPIResponse(result)) {
			this.realms = result;
			this.failed.realms = false;
			void updateCache('permission-realms', result);
		} else {
			this.failed.realms = true;
		}
		this.#remember();
	}

	async loadRoles() {
		const result = await listRoles().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.roles = result;
			this.failed.roles = false;
			void updateCache('permission-roles', result);
		} else {
			this.failed.roles = true;
		}
		this.#remember();
	}

	async loadResources() {
		const result = await getClusterResourcesResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.resources = result;
			this.failed.resources = false;
			void updateCache('permission-resources', result);
		} else {
			this.failed.resources = true;
		}
		this.#remember();
	}

	async refresh() {
		if (this.refreshing) return;
		this.refreshing = true;
		await Promise.allSettled([
			this.loadUsers(),
			this.loadGrants(),
			this.loadGroups(),
			this.loadRealms(),
			this.loadRoles(),
			this.loadResources()
		]);
		if (!this.destroyed) this.refreshing = false;
	}
}

export function useAccessData(seeds: AccessSeeds): AccessData {
	const data = new AccessData(seeds);
	void data.refresh();
	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible) void data.refresh();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) void data.refresh();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		data.destroyed = true;
		interval.pause();
	});
	return data;
}
