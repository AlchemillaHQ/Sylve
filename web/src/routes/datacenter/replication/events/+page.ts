import { getNodes } from '$lib/api/cluster/cluster';
import { listReplicationEvents, listReplicationPolicies } from '$lib/api/cluster/replication';
import { replicationSeeds } from '$lib/components/zen/Datacenter/Replication/data.svelte';
import { ui } from '$lib/stores/interface.svelte';
import type { ClusterNode } from '$lib/types/cluster/cluster';
import type { ReplicationEvent, ReplicationPolicy } from '$lib/types/cluster/replication';
import { cachedFetch } from '$lib/utils/http';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await replicationSeeds() };

	const [policies, events, nodes] = await Promise.all([
		cachedFetch('replication-policies', async () => listReplicationPolicies(), 1000),
		cachedFetch('replication-events', async () => listReplicationEvents(200), 1000),
		cachedFetch('cluster-nodes', async () => getNodes(), 1000)
	]);

	return {
		zen: false as const,
		policies: policies as ReplicationPolicy[],
		events: events as ReplicationEvent[],
		nodes: nodes as ClusterNode[]
	};
}
