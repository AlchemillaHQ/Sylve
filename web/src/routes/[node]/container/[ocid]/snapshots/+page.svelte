<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Container/Snapshots/Page.svelte';
	import Snapshots from '$lib/components/zen/Containers/Container/Snapshots/Snapshots.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Snapshots />
	{:else}
		<Classic {data} />
	{/if}
{/if}
