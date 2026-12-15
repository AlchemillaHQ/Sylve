<script lang="ts">
	import Classic from '$lib/components/custom/System/Updates/PackagesPage.svelte';
	import Packages from '$lib/components/zen/System/Updates/Packages.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#if data.zen}
	{#key data.node}
		<Packages hostname={data.node} />
	{/key}
{:else}
	<Classic />
{/if}
