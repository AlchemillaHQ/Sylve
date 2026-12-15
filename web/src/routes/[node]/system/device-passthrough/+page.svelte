<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/System/PassthroughPage.svelte';
	import Passthrough from '$lib/components/zen/System/Passthrough/Passthrough.svelte';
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
			<Passthrough hostname={data.node} />
		{/key}
	{:else}
		<Classic {data} />
	{/if}
{/if}
