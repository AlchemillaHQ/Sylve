import { getHostUpdates } from '$lib/api/system/updates';
import { ui } from '$lib/stores/interface.svelte';
import { isAPIResponse } from '$lib/utils/http';

export async function load({ params }) {
	const node = String(params.node);
	if (ui.zen) return { zen: true as const, node, updates: null, updatesError: null };
	const result = await getHostUpdates({ hostname: node });
	return {
		zen: false as const,
		node,
		updates: isAPIResponse(result) ? null : result,
		updatesError: isAPIResponse(result) ? result : null
	};
}
