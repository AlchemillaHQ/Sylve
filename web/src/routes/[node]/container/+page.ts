import { loadContainers } from '$lib/components/zen/Containers/containers';
import { ui } from '$lib/stores/interface.svelte';
import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (!ui.zen) redirect(307, `/${params.node}/summary`);
	return await loadContainers(params.node);
}) satisfies PageLoad;
