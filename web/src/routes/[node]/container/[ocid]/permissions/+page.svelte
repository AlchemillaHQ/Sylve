<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import GuestGrants from '$lib/components/custom/Permissions/GuestGrants.svelte';
	import Permissions from '$lib/components/zen/Containers/Container/Permissions.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Permissions cached={data.cached} />
	{:else}
		<GuestGrants path={`/container/${page.params.ocid}`} />
	{/if}
{/if}
