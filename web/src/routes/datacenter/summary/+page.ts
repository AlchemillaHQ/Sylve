import { getDetailsData, getNodes } from '$lib/api/cluster/cluster';
import { getCPUInfo } from '$lib/api/info/cpu';
import { getRAMInfo } from '$lib/api/info/ram';
import { getPoolsDiskUsageFull } from '$lib/api/zfs/pool';
import { isDemoMode } from '$lib/demo/runtime';
import { ui } from '$lib/stores/interface.svelte';
import { storage } from '$lib';
import { can, loadPermissions, nodePath, permissions } from '$lib/stores/permissions.svelte';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';

export async function load() {
	if (!isDemoMode) await loadPermissions();
	// Everyone lands here after login, so users without host access get a pointer to the tree.
	const localHost = storage.localHostname || storage.hostname;
	const readsLocalNode =
		!localHost || !permissions.data?.nodes[localHost] || can('Sys.Audit', nodePath(localHost));
	if (permissions.data && (!can('Sys.Audit', '/') || !readsLocalNode)) {
		return { zen: ui.zen, limited: true as const };
	}
	if (ui.zen) {
		const cached = await cachedFetch<unknown>(
			'datacenter-overview',
			async () => null,
			SEVEN_DAYS,
			true
		).catch(() => null);
		return { zen: true as const, limited: false as const, cached };
	}

	const cacheDuration = SEVEN_DAYS;
	const [nodes, details, cpu, ram, disk] = await Promise.all([
		cachedFetch('cluster-nodes', async () => getNodes(), cacheDuration),
		cachedFetch('cluster-details', async () => getDetailsData(), cacheDuration),
		cachedFetch('cpu-info', async () => getCPUInfo(), cacheDuration),
		cachedFetch('ram-info', async () => getRAMInfo(), cacheDuration),
		cachedFetch('total-disk-usage', async () => getPoolsDiskUsageFull(), cacheDuration)
	]);

	return {
		zen: false as const,
		limited: false as const,
		nodes: nodes,
		details: details,
		cpu: cpu,
		ram: ram,
		disk: disk
	};
}
