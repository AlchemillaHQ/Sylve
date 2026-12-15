<script lang="ts">
	import Classic from '$lib/components/custom/System/Updates/AuditPage.svelte';
	import Audit from '$lib/components/zen/System/Updates/Audit.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

{#if data.zen}
	{#key data.node}
		<Audit hostname={data.node} />
	{/key}
{:else}
	<Classic />
{/if}
