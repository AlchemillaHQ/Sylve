import { listUsers } from '$lib/api/auth/local';
import { listACLGroups } from '$lib/api/auth/permissions';
import { accessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
import { ui } from '$lib/stores/interface.svelte';
import type { APIResponse } from '$lib/types/common';
import { isAPIResponse } from '$lib/utils/http';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await accessSeeds() };

	const [groups, users] = await Promise.all([listACLGroups(), listUsers()]);
	const loadErrors: APIResponse[] = [groups, users].filter(isAPIResponse);
	return {
		zen: false as const,
		groups: isAPIResponse(groups) ? [] : groups,
		users: isAPIResponse(users) ? [] : users,
		loadErrors
	};
}
