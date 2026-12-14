import {
	getActiveDirectory,
	getADStatus,
	getKerberosRealms,
	getKerberosKeytabs
} from '$lib/api/directory-services';
import { ui } from '$lib/stores/interface.svelte';

export async function load({ params }) {
	if (ui.zen) return { zen: true as const, node: params.node };
	try {
		const [ad, status, realms, keytabs] = await Promise.all([
			getActiveDirectory({ hostname: params.node }),
			getADStatus({ hostname: params.node }),
			getKerberosRealms({ hostname: params.node }),
			getKerberosKeytabs({ hostname: params.node })
		]);
		return {
			zen: false as const,
			node: params.node,
			ad,
			status,
			realms,
			keytabs,
			loadFailed: false
		};
	} catch {
		return {
			zen: false as const,
			node: params.node,
			ad: null,
			status: null,
			realms: [],
			keytabs: [],
			loadFailed: true
		};
	}
}
