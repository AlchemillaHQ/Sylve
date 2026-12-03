import { getDHCPRanges, getLeases } from '$lib/api/network/dhcp';
import { getNetworkObjects } from '$lib/api/network/object';
import { loadDHCP } from '$lib/components/zen/Network/DHCP/load';
import { ui } from '$lib/stores/interface.svelte';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadDHCP(params.node, ['ranges', 'leases']);

	const cacheDuration = 1000 * 60000;
	const [dhcpRanges, dhcpLeases, networkObjects] = await Promise.all([
		cachedFetch('dhcp-ranges', async () => await getDHCPRanges(), cacheDuration),
		cachedFetch('dhcp-leases', async () => await getLeases(), cacheDuration),
		cachedFetch('network-objects', async () => await getNetworkObjects(), cacheDuration)
	]);

	return {
		zen: false as const,
		dhcpRanges,
		dhcpLeases,
		networkObjects
	};
}) satisfies PageLoad;
