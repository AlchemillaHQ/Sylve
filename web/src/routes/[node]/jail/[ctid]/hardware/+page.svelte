<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Jail/Hardware/Page.svelte';
	import Hardware from '$lib/components/zen/Jails/Jail/Hardware/Hardware.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Hardware />
	{:else}
		<Classic {data} />
	{/if}
{/if}
