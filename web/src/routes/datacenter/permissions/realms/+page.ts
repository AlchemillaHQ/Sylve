import { listACLGroups, listRealms } from '$lib/api/auth/permissions';
import { accessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
import { ui } from '$lib/stores/interface.svelte';
import type { APIResponse } from '$lib/types/common';
import { isAPIResponse } from '$lib/utils/http';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await accessSeeds() };

	const [realms, groups] = await Promise.all([listRealms(), listACLGroups()]);
	const loadErrors: APIResponse[] = [realms, groups].filter(isAPIResponse);
	return {
		zen: false as const,
		realms: isAPIResponse(realms) ? [] : realms,
		groups: isAPIResponse(groups) ? [] : groups,
		loadErrors
	};
}
