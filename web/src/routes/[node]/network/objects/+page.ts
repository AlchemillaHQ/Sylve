import { getNetworkObjects, getNetworkObjectsResult } from '$lib/api/network/object';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { NetworkObjectSchema } from '$lib/types/network/object';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	const node = params.node;
	if (ui.zen) {
		if (!(await canReadHost(node))) {
			return { zen: true as const, hostname: node, denied: true, objects: [], fresh: false };
		}
		let fresh = false;
		const objects = await cachedFetch(
			'network-objects',
			() => {
				fresh = true;
				return getNetworkObjectsResult({ hostname: node });
			},
			SEVEN_DAYS,
			false,
			node,
			NetworkObjectSchema.array()
		);
		return { zen: true as const, hostname: node, denied: false, objects, fresh };
	}

	const [objects] = await Promise.all([
		cachedFetch('network-objects', async () => await getNetworkObjects(), SEVEN_DAYS)
	]);

	return {
		zen: false as const,
		objects
	};
}) satisfies PageLoad;
