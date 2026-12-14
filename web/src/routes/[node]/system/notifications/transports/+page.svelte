<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Notifications/TransportsPage.svelte';
	import Transports from '$lib/components/zen/System/Notifications/Transports.svelte';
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
			<Transports hostname={data.node} />
		{/key}
	{:else}
		<Classic {data} />
	{/if}
{/if}
