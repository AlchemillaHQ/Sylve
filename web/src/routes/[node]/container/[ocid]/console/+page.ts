import { storage } from '$lib';
import { sha256 } from '$lib/utils/string';
import { ui } from '$lib/stores/interface.svelte';

export async function load() {
	if (ui.zen) return { zen: true as const };
	return {
		zen: false as const,
		hash: await sha256(storage.token || '', 1)
	};
}
