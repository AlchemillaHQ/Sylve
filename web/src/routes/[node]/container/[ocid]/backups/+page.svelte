<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import BackupJobsPage from '$lib/components/custom/DataCenter/Backups/Jobs/Page.svelte';
	import Backups from '$lib/components/zen/Containers/Container/Backups/Backups.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Backups cached={data.cached} />
	{:else}
		{#key `${data.guestScope.kind}:${data.guestScope.id}:${data.guestScope.hostname}`}
			<BackupJobsPage {data} guestScope={data.guestScope} />
		{/key}
	{/if}
{/if}
