import { getMdnsSettings } from '$lib/api/network/mdns';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { loadMdns } from '$lib/components/zen/Network/MDNS/mdns';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return await loadMdns(params.node, false);

	const cacheDuration = SEVEN_DAYS;
	const [settings, interfaces, switches] = await Promise.all([
		cachedFetch('mdns-settings', async () => await getMdnsSettings(), cacheDuration),
		cachedFetch('network-interfaces', async () => await getInterfaces(), cacheDuration),
		cachedFetch('network-switches', async () => await getSwitches(), cacheDuration)
	]);

	return {
		zen: false as const,
		settings,
		interfaces,
		switches
	};
}) satisfies PageLoad;
