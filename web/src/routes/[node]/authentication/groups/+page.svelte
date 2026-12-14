<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/Authentication/GroupsPage.svelte';
	import Groups from '$lib/components/zen/System/Authentication/Groups/Groups.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		{#key data.node}
			<Groups hostname={data.node} />
		{/key}
	{:else}
		<Classic {data} />
	{/if}
{/if}
