<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/DataCenter/Replication/Events.svelte';
	import Events from '$lib/components/zen/Datacenter/Replication/Events/Events.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Events cached={data.cached} />
	{:else}
		<Classic {data} />
	{/if}
{/if}
