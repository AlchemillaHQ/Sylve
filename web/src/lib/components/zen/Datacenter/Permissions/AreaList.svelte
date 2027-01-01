<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { roleAreas } from './access.svelte';

	let { privileges }: { privileges: string[] } = $props();
</script>

{#if privileges.length === 0}
	<p class="px-3 py-2.5 text-left">
		Removes access where it’s granted, even when a grant above gives it.
	</p>
{:else}
	<dl class="grid gap-1.5 px-3 py-2.5 text-left">
		{#each roleAreas(privileges) as entry (entry.area)}
			<div class="grid">
				<dt class="font-medium">{entry.name}</dt>
				<dd class="opacity-70">{entry.all ? 'Everything' : entry.labels.join(', ')}</dd>
			</div>
		{/each}
	</dl>
{/if}
