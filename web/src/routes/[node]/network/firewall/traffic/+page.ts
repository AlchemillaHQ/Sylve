import { getFirewallTrafficRules } from '$lib/api/network/firewall';
import { getInterfaces } from '$lib/api/network/iface';
import { getNetworkObjects } from '$lib/api/network/object';
import { getSwitches } from '$lib/api/network/switch';
import { getWireGuardClients } from '$lib/api/network/wireguard';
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
				rules: [],
				interfaces: [],
				switches: null,
				fresh: { rules: false, interfaces: false, switches: false }
			};
		}
		const fresh = { rules: true, interfaces: false, switches: false };
		const [rules, interfaces, switches] = await Promise.all([
			getFirewallTrafficRules({ hostname: node }),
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
			rules,
			interfaces,
			switches,
			fresh
		};
	}

	const [trafficRules, objects, interfaces, switches, wgClients] = await Promise.all([
		cachedFetch('firewall-traffic-rules', async () => await getFirewallTrafficRules(), SEVEN_DAYS),
		cachedFetch('network-objects', async () => await getNetworkObjects(), SEVEN_DAYS),
		cachedFetch('network-interfaces', async () => await getInterfaces(), SEVEN_DAYS),
		cachedFetch('network-switches', async () => await getSwitches(), SEVEN_DAYS),
		cachedFetch(
			'network-vpn-wireguard-clients',
			async () => await getWireGuardClients(),
			SEVEN_DAYS
		)
	]);

	return {
		zen: false as const,
		trafficRules,
		objects,
		interfaces,
		switches,
		wgClients
	};
}) satisfies PageLoad;
