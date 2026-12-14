<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import Classic from '$lib/components/custom/Container/Layout.svelte';
	import Container from '$lib/components/zen/Containers/Container/Container.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { Snippet } from 'svelte';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children?: Snippet } = $props();

	$effect(() => {
		if (!ui.zen && data.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key `${page.params.node}:${page.params.ocid}`}
		<Container>{@render children?.()}</Container>
	{/key}
{:else if !data.zen}
	<Classic {data}>{@render children?.()}</Classic>
{/if}
