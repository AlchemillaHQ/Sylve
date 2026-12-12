<script lang="ts">
	import { page } from '$app/state';
	import Classic from '$lib/components/custom/VM/Layout.svelte';
	import VM from '$lib/components/zen/VMs/VM/VM.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { Snippet } from 'svelte';

	let { children }: { children?: Snippet } = $props();
</script>

{#if ui.zen}
	{#key `${page.params.node}:${page.params.rid}`}
		<VM>{@render children?.()}</VM>
	{/key}
{:else}
	<Classic>{@render children?.()}</Classic>
{/if}
