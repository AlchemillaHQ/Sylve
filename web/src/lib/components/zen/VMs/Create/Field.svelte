<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Snippet } from 'svelte';

	let {
		id,
		label,
		help = '',
		error = '',
		note = '',
		labelFor = true,
		class: className = '',
		extra,
		children
	}: {
		id: string;
		label: string;
		help?: string;
		error?: string;
		note?: string;
		labelFor?: boolean;
		class?: string;
		extra?: Snippet;
		children: Snippet;
	} = $props();
</script>

<div class="min-w-0 space-y-2 {className}">
	<div class="flex min-h-6 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			{#if labelFor}
				<Label for={id}>{label}</Label>
			{:else}
				<span id="{id}-heading" class="text-sm leading-none font-medium">{label}</span>
			{/if}
			{#if note}
				<span class="text-muted-foreground font-mono text-xs">({note})</span>
			{/if}
			{#if error}
				<span id="{id}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		<div class="flex items-center gap-1">
			{@render extra?.()}
			{#if help}
				<span id="{id}-help" class="sr-only">{help}</span>
				<Tooltip.Root delayDuration={150}>
					<Tooltip.Trigger
						type="button"
						aria-label="Help for {label}"
						aria-describedby="{id}-help"
						class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
					>
						<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
					</Tooltip.Trigger>
					<Tooltip.Content
						side="top"
						align="end"
						sideOffset={6}
						class="z-60 max-w-72 text-left leading-5"
					>
						{help}
					</Tooltip.Content>
				</Tooltip.Root>
			{/if}
		</div>
	</div>
	{@render children()}
</div>
