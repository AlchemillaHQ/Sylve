import { getDHCPConfig, getDHCPRanges } from '$lib/api/network/dhcp';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { loadDHCP } from '$lib/components/zen/Network/DHCP/load';
import { ui } from '$lib/stores/interface.svelte';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadDHCP(params.node, ['config', 'ranges', 'leases']);

	const cacheDuration = 1000 * 60000;
	const [interfaces, switches, dhcpConfig, dhcpRanges] = await Promise.all([
		cachedFetch('network-interfaces', async () => await getInterfaces(), cacheDuration),
		cachedFetch('network-switches', async () => await getSwitches(), cacheDuration),
		cachedFetch('dhcp-config', async () => await getDHCPConfig(), cacheDuration),
		cachedFetch('dhcp-ranges', async () => await getDHCPRanges(), cacheDuration)
	]);

	return {
		zen: false as const,
		interfaces,
		switches,
		dhcpConfig,
		dhcpRanges
	};
}) satisfies PageLoad;
