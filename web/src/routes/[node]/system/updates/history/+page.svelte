<script lang="ts">
	import Classic from '$lib/components/custom/System/Updates/HistoryPage.svelte';
	import History from '$lib/components/zen/System/Updates/History.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#if data.zen}
	{#key data.node}
		<History hostname={data.node} />
	{/key}
{:else}
	<Classic />
{/if}
