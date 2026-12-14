import { getDynamicDNSEntries } from '$lib/api/services/dynamic-dns';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load({ params }) {
	if (ui.zen) return { zen: true as const, hostname: params.node };
	const [entryResult, interfaceResult, switchResult] = await Promise.all([
		cachedFetch('dynamic-dns-entries', async () => await getDynamicDNSEntries(), SEVEN_DAYS),
		cachedFetch('network-interfaces', async () => await getInterfaces(), SEVEN_DAYS),
		cachedFetch('network-switches', async () => await getSwitches(), SEVEN_DAYS)
	]);

	return {
		zen: false as const,
		hostname: params.node,
		entries: Array.isArray(entryResult) ? entryResult : [],
		interfaces: interfaceResult,
		switches: switchResult ?? {}
	};
}
