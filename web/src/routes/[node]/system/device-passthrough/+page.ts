import { getPCIDevices, getPPTDevices } from '$lib/api/system/pci';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';

export async function load({ params }) {
	const node = String(params.node);
	if (ui.zen) return { zen: true as const, node, pciDevices: [], pptDevices: [] };
	const cacheDuration = SEVEN_DAYS;
	const [pciDevices, pptDevices] = await Promise.all([
		cachedFetch('pci-devices', async () => await getPCIDevices(), cacheDuration),
		cachedFetch('ppt-devices', async () => await getPPTDevices(), cacheDuration)
	]);

	return {
		zen: false as const,
		node,
		pciDevices: isAPIResponse(pciDevices) ? [] : pciDevices,
		pptDevices: isAPIResponse(pptDevices) ? [] : pptDevices
	};
}
