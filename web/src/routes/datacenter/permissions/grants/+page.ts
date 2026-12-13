import { listUsers } from '$lib/api/auth/local';
import { listACLGroups, listGrants, listRoles } from '$lib/api/auth/permissions';
import { accessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
import { ui } from '$lib/stores/interface.svelte';
import type { APIResponse } from '$lib/types/common';
import { isAPIResponse } from '$lib/utils/http';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await accessSeeds() };

	const [grants, roles, users, groups] = await Promise.all([
		listGrants(),
		listRoles(),
		listUsers(),
		listACLGroups()
	]);

	const loadErrors: APIResponse[] = [grants, roles, users, groups].filter(isAPIResponse);

	return {
		zen: false as const,
		grants: isAPIResponse(grants) ? [] : grants,
		roles: isAPIResponse(roles) ? [] : roles,
		users: isAPIResponse(users) ? [] : users,
		groups: isAPIResponse(groups) ? [] : groups,
		loadErrors
	};
}
