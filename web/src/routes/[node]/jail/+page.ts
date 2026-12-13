import { loadJails } from '$lib/components/zen/Jails/jails';
import { ui } from '$lib/stores/interface.svelte';
import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (!ui.zen) redirect(307, `/${params.node}/summary`);
	return await loadJails(params.node);
}) satisfies PageLoad;
