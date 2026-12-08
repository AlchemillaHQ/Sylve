import { loadVMs } from '$lib/components/zen/VMs/vms';
import { ui } from '$lib/stores/interface.svelte';
import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (!ui.zen) redirect(307, `/${params.node}/summary`);
	return await loadVMs(params.node);
}) satisfies PageLoad;
