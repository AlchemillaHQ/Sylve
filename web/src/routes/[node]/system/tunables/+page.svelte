<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/System/TunablesPage.svelte';
	import Tunables from '$lib/components/zen/System/Tunables/Tunables.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		{#key data.node}
			<Tunables hostname={data.node} />
		{/key}
	{:else}
		<Classic />
	{/if}
{/if}
