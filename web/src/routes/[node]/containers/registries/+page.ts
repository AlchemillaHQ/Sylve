import { getRegistryCredentials } from '$lib/api/container/resources';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load({ params }) {
	const node = params.node;
	if (ui.zen) return { zen: true as const, node };
	const credentials = await cachedFetch(
		'container-registries',
		() => getRegistryCredentials(node),
		SEVEN_DAYS,
		false,
		node
	);

	return { zen: false as const, node, credentials };
}
