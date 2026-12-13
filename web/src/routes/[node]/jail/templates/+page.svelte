<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Templates from '$lib/components/zen/Jails/Templates/Templates.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (!ui.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key data.hostname}
		<Templates hostname={data.hostname} />
	{/key}
{/if}
