import { getInterfaces } from '$lib/api/network/iface';
import { getHostInterfaceL3 } from '$lib/api/network/ifaceL3';
import { getNetworkObjects } from '$lib/api/network/object';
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
				switches: null,
				interfaces: [],
				fresh: { switches: false, interfaces: false }
			};
		}
		const fresh = { switches: false, interfaces: false };
		const [switches, interfaces] = await Promise.all([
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
			),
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
			)
		]);
		return { zen: true as const, hostname: node, denied: false, switches, interfaces, fresh };
	}

	const cacheDuration = 1000 * 60000;
	const [interfaces, switches, objects, hostInterfaceL3] = await Promise.all([
		cachedFetch('network-interfaces', async () => await getInterfaces(), cacheDuration),
		cachedFetch('network-switches', async () => await getSwitches(), cacheDuration),
		cachedFetch('network-objects', async () => await getNetworkObjects(), cacheDuration),
		getHostInterfaceL3()
	]);

	return {
		zen: false as const,
		interfaces,
		switches,
		objects,
		hostInterfaceL3
	};
}) satisfies PageLoad;
