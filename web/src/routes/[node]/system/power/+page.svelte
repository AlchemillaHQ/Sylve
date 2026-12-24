<script lang="ts">
	import Classic from '$lib/components/custom/System/Power/HistoryPage.svelte';
	import History from '$lib/components/zen/System/Power/History.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#key data.node}
	{#if ui.zen}
		<History node={data.node} />
	{:else}
		<Classic node={data.node} />
	{/if}
{/key}
