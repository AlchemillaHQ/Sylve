import { getJails } from '$lib/api/jail/jail';
import { getVMs } from '$lib/api/vm/vm';
import { getInterfaces } from '$lib/api/network/iface';
import { getHostInterfaceL3, getHostInterfaceL3Pending } from '$lib/api/network/ifaceL3';
import { getSwitches } from '$lib/api/network/switch';
import { getWireGuardClients } from '$lib/api/network/wireguard';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { IfaceSchema } from '$lib/types/network/iface';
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
				interfaces: [],
				fresh: false,
				l3: null,
				pending: []
			};
		}
		let fresh = false;
		const [interfaces, l3, pending] = await Promise.all([
			cachedFetch(
				'network-interfaces',
				() => {
					fresh = true;
					return getInterfaces({ hostname: node });
				},
				SEVEN_DAYS,
				false,
				node,
				IfaceSchema.array()
			),
			getHostInterfaceL3({ hostname: node }),
			getHostInterfaceL3Pending({ hostname: node })
		]);
		return { zen: true as const, hostname: node, denied: false, interfaces, fresh, l3, pending };
	}

	const [interfaces, jails, vms, switches, wgClients, l3, pending] = await Promise.all([
		cachedFetch('network-interfaces', async () => await getInterfaces(), SEVEN_DAYS),
		cachedFetch('jail-list', async () => await getJails(), SEVEN_DAYS),
		cachedFetch('vm-list', async () => await getVMs(), SEVEN_DAYS),
		cachedFetch('network-switches', async () => await getSwitches(), SEVEN_DAYS),
		cachedFetch(
			'network-vpn-wireguard-clients',
			async () => await getWireGuardClients(),
			SEVEN_DAYS
		),
		getHostInterfaceL3(),
		getHostInterfaceL3Pending()
	]);

	return {
		zen: false as const,
		interfaces,
		jails,
		vms,
		switches,
		wgClients,
		l3,
		pending
	};
}) satisfies PageLoad;
