import { getDetails } from '$lib/api/cluster/cluster.js';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load() {
	const cacheDuration = SEVEN_DAYS;
	const [cluster, nodes] = await Promise.all([
		cachedFetch('cluster-info', async () => getDetails(), cacheDuration),
		ui.zen
			? cachedFetch<unknown>('cluster-nodes', async () => null, cacheDuration, true).catch(
					() => null
				)
			: null
	]);

	return {
		cluster,
		nodes
	};
}
