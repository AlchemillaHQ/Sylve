import { getDHCPConfig } from '$lib/api/network/dhcp';
import { getSwitches } from '$lib/api/network/switch';
import { loadDHCP } from '$lib/components/zen/Network/DHCP/load';
import { ui } from '$lib/stores/interface.svelte';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadDHCP(params.node, ['config', 'ranges']);

	const cacheDuration = 1000 * 60000;
	const [switches, dhcpConfig] = await Promise.all([
		cachedFetch('network-switches', async () => await getSwitches(), cacheDuration),
		cachedFetch('dhcp-config', async () => await getDHCPConfig(), cacheDuration)
	]);

	return {
		zen: false as const,
		switches,
		dhcpConfig
	};
}) satisfies PageLoad;
