<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Jail/Packages/Page.svelte';
	import Packages from '$lib/components/zen/Jails/Jail/Packages/Packages.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Packages />
	{:else}
		<Classic {data} />
	{/if}
{/if}
