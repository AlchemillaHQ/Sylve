import { accessSeeds } from '$lib/components/zen/Datacenter/Permissions/data.svelte';
import { ui } from '$lib/stores/interface.svelte';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await accessSeeds() };
	return { zen: false as const };
}
