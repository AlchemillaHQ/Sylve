import { getWireGuardClients } from '$lib/api/network/wireguard';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

const WIREGUARD_RUNTIME_CACHE_TTL = 5_000;

export const load = (async ({ params }) => {
	const node = params.node;
	if (ui.zen) {
		if (!(await canReadHost(node))) {
			return {
				zen: true as const,
				hostname: node,
				denied: true,
				clients: { status: 'error' as const, message: 'denied', error: 'permission_denied' }
			};
		}
		return {
			zen: true as const,
			hostname: node,
			denied: false,
			clients: await getWireGuardClients({ hostname: node })
		};
	}

	const clients = await cachedFetch(
		'network-vpn-wireguard-clients',
		async () => await getWireGuardClients(),
		WIREGUARD_RUNTIME_CACHE_TTL
	);

	return { zen: false as const, clients };
}) satisfies PageLoad;
