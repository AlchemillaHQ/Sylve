import { getFirewallNATRules, getFirewallTrafficRules } from '$lib/api/network/firewall';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { IfaceSchema } from '$lib/types/network/iface';
import { SwitchListSchema } from '$lib/types/network/switch';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params, url }) => {
	const node = params.node;
	if (!ui.zen) return { zen: false as const };

	const rule = url.searchParams.get('rule') ?? 'all';
	if (!(await canReadHost(node))) {
		return {
			zen: true as const,
			hostname: node,
			denied: true,
			rule,
			trafficRules: [],
			natRules: [],
			interfaces: [],
			switches: null,
			fresh: { interfaces: false, switches: false }
		};
	}
	const fresh = { interfaces: false, switches: false };
	const [trafficRules, natRules, interfaces, switches] = await Promise.all([
		getFirewallTrafficRules({ hostname: node }),
		getFirewallNATRules({ hostname: node }),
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
		rule,
		trafficRules,
		natRules,
		interfaces,
		switches,
		fresh
	};
}) satisfies PageLoad;
