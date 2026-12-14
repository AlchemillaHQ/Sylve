import { getNotificationTransports } from '$lib/api/notifications';
import { listUsers } from '$lib/api/auth/local';
import { ui } from '$lib/stores/interface.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';

export async function load({ params }) {
	const node = params.node;
	if (ui.zen) return { zen: true as const, node };
	const [response, usersResponse] = await Promise.all([
		cachedFetch('notification-config', async () => await getNotificationTransports(), SEVEN_DAYS),
		cachedFetch(
			'users',
			async () => await listUsers(undefined, { hostname: node }),
			SEVEN_DAYS,
			false,
			node
		)
	]);

	const config = isAPIResponse(response)
		? {
				transports: []
			}
		: response;
	const users = Array.isArray(usersResponse) ? usersResponse : [];

	return {
		zen: false as const,
		node,
		config,
		users,
		loadErrors: isAPIResponse(usersResponse) ? [usersResponse] : []
	};
}
