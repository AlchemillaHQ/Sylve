import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { getWireGuardServer } from '$lib/api/network/wireguard';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { IfaceSchema } from '$lib/types/network/iface';
import { SwitchListSchema } from '$lib/types/network/switch';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	const node = params.node;
	if (ui.zen) {
		if (!(await canReadHost(node))) {
			return {
				zen: true as const,
				hostname: node,
				denied: true,
				server: { status: 'error' as const, message: 'denied', error: 'permission_denied' },
				interfaces: [],
				switches: null,
				fresh: { interfaces: false, switches: false }
			};
		}
		const fresh = { interfaces: false, switches: false };
		const [server, interfaces, switches] = await Promise.all([
			getWireGuardServer({ hostname: node }),
			cachedFetch(
				'network-interfaces',
				() => {
					fresh.interfaces = true;
					return getInterfaces({ hostname: node });
				},
				SEVEN_DAYS,
				false,
				node,
				IfaceSchema.array()
			),
			cachedFetch(
				'network-switches',
				() => {
					fresh.switches = true;
					return getSwitches(node);
				},
				SEVEN_DAYS,
				false,
				node,
				SwitchListSchema
			)
		]);
		return {
			zen: true as const,
			hostname: node,
			denied: false,
			server,
			interfaces,
			switches,
			fresh
		};
	}

	const [server, interfaces, switches] = await Promise.all([
		cachedFetch('network-vpn-wireguard-server', async () => await getWireGuardServer(), SEVEN_DAYS),
		cachedFetch('network-interfaces', async () => await getInterfaces(), SEVEN_DAYS),
		cachedFetch('network-switches', async () => await getSwitches(), SEVEN_DAYS)
	]);

	return { zen: false as const, server, interfaces, switches };
}) satisfies PageLoad;
