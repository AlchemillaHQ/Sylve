<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import BackupJobsPage from '$lib/components/custom/DataCenter/Backups/Jobs/Page.svelte';
	import Jobs from '$lib/components/zen/Datacenter/Backups/Jobs/Jobs.svelte';
	import { ui } from '$lib/stores/interface.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	$effect(() => {
		if (ui.zen !== data.zen) void invalidateAll();
	});
</script>

{#if ui.zen === data.zen}
	{#if data.zen}
		<Jobs cached={data.cached} />
	{:else}
		<BackupJobsPage {data} />
	{/if}
{/if}
