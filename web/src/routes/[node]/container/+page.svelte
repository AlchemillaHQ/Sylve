<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Containers from '$lib/components/zen/Containers/Containers.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (!ui.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key data.hostname}
		<Containers {data} />
	{/key}
{/if}
