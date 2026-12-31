<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { formatDistanceToNow } from 'date-fns';
	import Panel from '../Dashboard/Panel.svelte';
	import type { ProtectionLine } from './overview';

	let {
		loading = false,
		backups,
		replication,
		targets,
		class: className = ''
	}: {
		loading?: boolean;
		backups: ProtectionLine | null;
		replication: ProtectionLine | null;
		targets: number | null;
		class?: string;
	} = $props();

	let lines = $derived(
		[
			{
				label: 'Backups',
				icon: 'icon-[lucide--archive]',
				unit: ['Job', 'Jobs'],
				line: backups,
				empty: targets === 0 ? 'No targets or jobs yet' : 'No jobs yet'
			},
			{
				label: 'Replication',
				icon: 'icon-[lucide--copy]',
				unit: ['Policy', 'Policies'],
				line: replication,
				empty: 'No policies yet'
			}
		].filter((entry) => entry.line !== null)
	);
	let problems = $derived(
		lines.reduce(
			(sum, entry) =>
				sum +
				(entry.line?.failed.length ?? 0) +
				(entry.line?.blocked.length ?? 0) +
				(entry.line?.degraded.length ?? 0),
			0
		)
	);
	let configured = $derived(lines.some((entry) => (entry.line?.count ?? 0) > 0));
</script>

<Panel title="Data Protection" icon="icon-[lucide--shield-check]" class={className}>
	{#snippet aside()}
		{#if loading}{:else if problems > 0}
			<span class="text-amber-600 dark:text-amber-500">
				{problems}
				{problems === 1 ? 'Needs' : 'Need'} Attention
			</span>
		{:else if lines.length > 0}
			{configured ? 'No Failures' : 'Not Set Up'}
		{/if}
	{/snippet}
	{#if loading}
		<div class="space-y-3" role="status">
			<span class="sr-only">Loading backup and replication status</span>
			{#each [0, 1] as index (index)}
				<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
			{/each}
		</div>
	{:else if lines.length === 0}
		<p class="text-muted-foreground text-sm">Backup and replication status couldn’t be loaded.</p>
	{:else}
		<ul class="divide-y text-[13px]">
			{#each lines as entry (entry.label)}
				{@const line = entry.line}
				{#if line}
					<li class="grid gap-1 py-2.5 last:pb-0">
						<p class="flex items-center gap-2.5">
							<span class="{entry.icon} text-muted-foreground size-4 shrink-0"></span>
							<span>{entry.label}</span>
							<span class="text-muted-foreground ml-auto shrink-0 tabular-nums">
								<span class="text-foreground font-medium">{line.count}</span>
								{line.count === 1 ? entry.unit[0] : entry.unit[1]}
							</span>
						</p>
						<div class="grid min-w-0 gap-0.5 pl-6.5 text-xs">
							{#if line.failed.length > 0}
								<p class="truncate text-red-600 dark:text-red-500" title={line.failed.join(', ')}>
									Last run failed: {line.failed.join(', ')}
								</p>
							{/if}
							{#if line.blocked.length > 0}
								<p
									class="truncate text-amber-600 dark:text-amber-500"
									title={line.blocked.join(', ')}
								>
									Blocked: {line.blocked.join(', ')}
								</p>
							{/if}
							{#if line.degraded.length > 0}
								<p
									class="truncate text-amber-600 dark:text-amber-500"
									title={line.degraded.join(', ')}
								>
									Not fully protected: {line.degraded.join(', ')}
								</p>
							{/if}
							{#if line.count === 0}
								<p class="text-muted-foreground">{entry.empty}</p>
							{:else if line.running > 0}
								<p class="text-muted-foreground">{line.running} running now</p>
							{:else if line.next}
								<p class="text-muted-foreground truncate" title={line.next.at.toLocaleString()}>
									Next: {line.next.name}
									{formatDistanceToNow(line.next.at, { addSuffix: true })}
								</p>
							{:else if line.failed.length === 0 && line.blocked.length === 0 && line.degraded.length === 0}
								<p class="text-muted-foreground">Nothing scheduled</p>
							{/if}
						</div>
					</li>
				{/if}
			{/each}
		</ul>
	{/if}
</Panel>
