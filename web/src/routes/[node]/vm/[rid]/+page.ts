import { resolve } from '$app/paths';
import { ui } from '$lib/stores/interface.svelte';
import { redirect } from '@sveltejs/kit';

export function load({ params }) {
	if (ui.zen) {
		redirect(307, resolve('/[node]/vm/[rid]/summary', { node: params.node, rid: params.rid }));
	}
}
