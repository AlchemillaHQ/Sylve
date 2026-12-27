import { getNotes } from '$lib/api/cluster/notes';
import { ui } from '$lib/stores/interface.svelte';
import type { APIResponse } from '$lib/types/common';
import { NotesSchema, type Note } from '$lib/types/info/notes';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load() {
	if (ui.zen) {
		let fresh = false;
		const notes = await cachedFetch(
			'cluster-notes',
			() => {
				fresh = true;
				return getNotes({ preserveErrors: true });
			},
			SEVEN_DAYS,
			false,
			undefined,
			NotesSchema
		);
		return { zen: true as const, datacenter: true, hostname: '', notes, fresh };
	}

	const cacheDuration = SEVEN_DAYS;
	const [notes] = await Promise.all([
		cachedFetch('cluster-notes', async () => getNotes({ preserveErrors: true }), cacheDuration)
	]);

	return {
		zen: false as const,
		notes: notes as Note[] | APIResponse
	};
}
