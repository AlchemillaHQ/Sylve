<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/VM/Console/Page.svelte';
	import Console from '$lib/components/zen/VMs/VM/Console.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Console />
	{:else}
		<Classic {data} />
	{/if}
{/if}
