import { getNotificationRules } from '$lib/api/notifications';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';

export async function load({ params }) {
	if (ui.zen) return { zen: true as const, node: params.node };
	const response = await cachedFetch(
		'notification-rules',
		async () => await getNotificationRules(),
		SEVEN_DAYS
	);

	const rules = isAPIResponse(response)
		? {
				rules: [],
				templates: []
			}
		: response;

	return {
		zen: false as const,
		node: params.node,
		rules
	};
}
