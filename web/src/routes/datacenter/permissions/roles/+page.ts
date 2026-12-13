import { listRoles } from '$lib/api/auth/permissions';
import { accessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
import { ui } from '$lib/stores/interface.svelte';
import { isAPIResponse } from '$lib/utils/http';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await accessSeeds() };

	const roles = await listRoles();
	return {
		zen: false as const,
		roles: isAPIResponse(roles) ? [] : roles,
		loadErrors: isAPIResponse(roles) ? [roles] : []
	};
}
