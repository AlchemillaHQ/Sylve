<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Services/Certificates/Page.svelte';
	import Certificates from '$lib/components/zen/Services/Certificates/Certificates.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		{#key data.hostname}
			<Certificates hostname={data.hostname} />
		{/key}
	{:else}
		<Classic {data} />
	{/if}
{/if}
