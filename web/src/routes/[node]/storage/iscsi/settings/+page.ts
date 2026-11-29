import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	if (!ui.zen) redirect(307, `/${params.node}/storage/iscsi/targets`);
	return {
		zen: true as const,
		hostname: params.node,
		denied: !(await canReadHost(params.node))
	};
}) satisfies PageLoad;
