import { getNetworkGlobalConfig } from '$lib/api/network/global-config';
import { loadGlobalConfig } from '$lib/components/zen/Network/GlobalConfig/globalConfig';
import { ui } from '$lib/stores/interface.svelte';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadGlobalConfig(params.node);
	try {
		return {
			zen: false as const,
			node: params.node,
			config: await getNetworkGlobalConfig({ hostname: params.node }),
			loadFailed: false
		};
	} catch {
		return { zen: false as const, node: params.node, config: null, loadFailed: true };
	}
}) satisfies PageLoad;
