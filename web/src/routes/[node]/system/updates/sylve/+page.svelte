<script lang="ts">
	import Classic from '$lib/components/custom/System/Updates/SylvePage.svelte';
	import Sylve from '$lib/components/zen/System/Updates/Sylve.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#if data.zen}
	{#key data.node}
		<Sylve hostname={data.node} />
	{/key}
{:else}
	<Classic />
{/if}
