<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import VMs from '$lib/components/zen/VMs/VMs.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (!ui.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key data.hostname}
		<VMs {data} />
	{/key}
{/if}
