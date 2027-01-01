<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { NodeResource } from '$lib/types/cluster/cluster';
	import { plural } from '$lib/utils';
	import { choosesPropagation, place, type Access, type AccessEntry } from './access.svelte';

	const hereOnly = (entry: AccessEntry) => !entry.propagate && choosesPropagation(entry.path);

	let {
		access,
		nodes,
		resources = [],
		none
	}: {
		access: Access | null;
		nodes: Record<string, string>;
		resources?: NodeResource[];
		none: { label: string; detail: string };
	} = $props();
</script>

{#if access === null}
	<span class="bg-muted block h-4 w-28 animate-pulse rounded-md" aria-hidden="true"></span>
{:else if access.superuser}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">Superuser</span>
		<span class="text-muted-foreground truncate text-xs">Can do everything</span>
	</div>
{:else if access.none}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="text-muted-foreground truncate">{none.label}</span>
		<span class="text-muted-foreground truncate text-xs">{none.detail}</span>
	</div>
{:else if access.entries.length === 1}
	{@const entry = access.entries[0]}
	{@const where = place(entry.path, nodes, resources)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{entry.role}</span>
		<span class="text-muted-foreground truncate text-xs">
			{#if hereOnly(entry) && entry.group}
				{where} only · via {entry.group}
			{:else if hereOnly(entry)}
				{where} only
			{:else if entry.group}
				{where} · via {entry.group}
			{:else}
				{where}
			{/if}
		</span>
	</div>
{:else}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<Tooltip.Root delayDuration={150}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<button
						{...props}
						type="button"
						class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
					>
						{plural(access.entries.length, ['# Grant', '# Grants'])}
					</button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
				<ul class="grid gap-2 px-3 py-2.5 text-left">
					{#each access.entries as entry, index (index)}
						<li class="grid">
							<span class="font-medium">{entry.role} · {place(entry.path, nodes, resources)}</span>
							{#if hereOnly(entry) || entry.group}
								<span class="opacity-70">
									{[
										hereOnly(entry) ? 'This level only' : '',
										entry.group ? `Via ${entry.group}` : ''
									]
										.filter(Boolean)
										.join(' · ')}
								</span>
							{/if}
						</li>
					{/each}
				</ul>
			</Tooltip.Content>
		</Tooltip.Root>
		<span class="text-muted-foreground max-w-full truncate text-xs">
			{[...new Set(access.entries.map((entry) => entry.role))].join(', ')}
		</span>
	</div>
{/if}
