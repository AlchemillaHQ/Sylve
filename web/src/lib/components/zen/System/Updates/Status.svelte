<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import type { UpdatesData } from './data.svelte';
	import { jobTitle, phaseLabel } from './updates';

	let { data }: { data: UpdatesData } = $props();
</script>

{#if data.loadError}
	<div
		class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
		role="alert"
	>
		<span
			class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">
			{data.view ? 'The update status couldn’t be refreshed.' : data.loadError}
		</p>
		<Button variant="outline" size="sm" disabled={data.loading} onclick={() => void data.load()}>
			Try Again
		</Button>
	</div>
{/if}

{#if data.active}
	{@const active = data.active}
	<button
		type="button"
		class="bg-card hover:bg-muted/40 flex w-full items-center gap-3 rounded-lg border px-4 py-3 text-left text-sm transition-colors"
		onclick={() => (data.task = active.id)}
	>
		<span class="icon-[lucide--loader-circle] size-4 shrink-0 animate-spin" aria-hidden="true"
		></span>
		<span class="min-w-0 flex-1 truncate">
			<span class="font-medium">{jobTitle(active.action)}</span>
			<span class="text-muted-foreground"> · {phaseLabel(active)}…</span>
		</span>
		<span class="text-zen-highlight-foreground shrink-0 text-xs font-medium">View Progress</span>
	</button>
{/if}
