import { getInterfaces } from '$lib/api/network/iface';
import { getNetworkObjects } from '$lib/api/network/object';
import { getStaticRoutes } from '$lib/api/network/route';
import { getSwitches } from '$lib/api/network/switch';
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
				routes: [],
				interfaces: [],
				switches: null,
				fresh: { routes: false, interfaces: false, switches: false }
			};
		}
		const fresh = { routes: true, interfaces: false, switches: false };
		const [routes, interfaces, switches] = await Promise.all([
			getStaticRoutes({ hostname: node }),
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
			routes,
			interfaces,
			switches,
			fresh
		};
	}

	const [routes, interfaces, switches, objects] = await Promise.all([
		getStaticRoutes(),
		cachedFetch('network-interfaces', async () => await getInterfaces(), SEVEN_DAYS),
		cachedFetch('network-switches', async () => await getSwitches(), SEVEN_DAYS),
		cachedFetch('network-objects', async () => await getNetworkObjects(), SEVEN_DAYS)
	]);

	return {
		zen: false as const,
		routes,
		interfaces,
		switches,
		objects
	};
}) satisfies PageLoad;
