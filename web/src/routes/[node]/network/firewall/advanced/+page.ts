import { getFirewallAdvancedPending, getFirewallAdvancedSettings } from '$lib/api/network/firewall';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	const node = params.node;
	if (ui.zen) {
		if (!(await canReadHost(node))) {
			return {
				zen: true as const,
				hostname: node,
				denied: true,
				settings: { status: 'error' as const, message: 'denied', error: 'permission_denied' },
				pending: null,
				fresh: { settings: false }
			};
		}
		const [settings, pending] = await Promise.all([
			getFirewallAdvancedSettings({ hostname: node }),
			getFirewallAdvancedPending({ hostname: node })
		]);
		return {
			zen: true as const,
			hostname: node,
			denied: false,
			settings,
			pending,
			fresh: { settings: true }
		};
	}

	return {
		zen: false as const,
		advancedSettings: await getFirewallAdvancedSettings()
	};
}) satisfies PageLoad;
