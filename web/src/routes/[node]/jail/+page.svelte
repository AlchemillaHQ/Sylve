<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Jails from '$lib/components/zen/Jails/Jails.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (!ui.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key data.hostname}
		<Jails {data} />
	{/key}
{/if}
