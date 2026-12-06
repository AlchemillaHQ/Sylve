import { loadMdns } from '$lib/components/zen/Network/MDNS/mdns';
import { ui } from '$lib/stores/interface.svelte';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadMdns(params.node, true);
	return { zen: false as const };
}) satisfies PageLoad;
