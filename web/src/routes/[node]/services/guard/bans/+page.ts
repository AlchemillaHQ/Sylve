import { getGuardBans, getGuardProtections } from '$lib/api/services/guard';
import { loadGuard } from '$lib/components/zen/Services/Guard/guard';
import { ui } from '$lib/stores/interface.svelte';
import { asResult } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (ui.zen) return { zen: true as const, ...(await loadGuard(params.node, true)) };
	const [bans, protections] = await Promise.all([
		asResult(getGuardBans()),
		asResult(getGuardProtections())
	]);
	return { zen: false as const, hostname: params.node, bans, protections };
}) satisfies PageLoad;
