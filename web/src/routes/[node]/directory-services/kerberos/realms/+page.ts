import { getKerberosRealms } from '$lib/api/directory-services';
import { ui } from '$lib/stores/interface.svelte';

export async function load({ params }) {
	if (ui.zen) return { zen: true as const, node: params.node };
	try {
		return {
			zen: false as const,
			node: params.node,
			realms: await getKerberosRealms({ hostname: params.node }),
			loadFailed: false
		};
	} catch {
		return { zen: false as const, node: params.node, realms: [], loadFailed: true };
	}
}
