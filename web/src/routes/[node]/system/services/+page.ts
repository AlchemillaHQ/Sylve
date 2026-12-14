import { getPools } from '$lib/api/zfs/pool';
import { basicSettingsOrFallback, getBasicSettings } from '$lib/api/system/settings';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load({ params }) {
	const node = params.node;
	if (ui.zen) return { zen: true as const, node };
	const [pools, basicSettings] = await Promise.all([
		cachedFetch('zfs-pools-full', () => getPools(true, node), SEVEN_DAYS, false, node),
		cachedFetch('system-basic-settings', () => getBasicSettings(node), SEVEN_DAYS, false, node)
	]);

	return {
		zen: false as const,
		node,
		pools,
		basicSettings: basicSettingsOrFallback(basicSettings)
	};
}
