import { ui } from '$lib/stores/interface.svelte';

export function load({ params }) {
	return { zen: ui.zen, node: String(params.node) };
}
