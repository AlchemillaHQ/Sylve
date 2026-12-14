<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import Classic from '$lib/components/custom/DirectoryServices/KerberosSettingsPage.svelte';
	import Settings from '$lib/components/zen/Directory/Kerberos/Settings.svelte';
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
			<Settings hostname={data.node} />
		{/key}
	{:else}
		<Classic {data} />
	{/if}
{/if}
