<script lang="ts">
	import Classic from '$lib/components/custom/DataCenter/Cluster.svelte';
	import Cluster from '$lib/components/zen/Datacenter/Cluster/Cluster.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { ClusterDetails } from '$lib/types/cluster/cluster';
	import { isAPIResponse } from '$lib/utils/http';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#if ui.zen}
	<Cluster initial={isAPIResponse(data.cluster) ? null : data.cluster} cachedNodes={data.nodes} />
{:else}
	<Classic data={data as { cluster: ClusterDetails }} />
{/if}
