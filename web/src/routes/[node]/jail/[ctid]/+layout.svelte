<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { page } from '$app/state';
	import Classic from '$lib/components/custom/Jail/Layout.svelte';
	import Jail from '$lib/components/zen/Jails/Jail/Jail.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { Snippet } from 'svelte';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children?: Snippet } = $props();

	$effect(() => {
		if (!ui.zen && data.zen) void invalidateAll();
	});
</script>

{#if ui.zen}
	{#key `${page.params.node}:${page.params.ctid}`}
		<Jail>{@render children?.()}</Jail>
	{/key}
{:else if !data.zen}
	<Classic>{@render children?.()}</Classic>
{/if}
