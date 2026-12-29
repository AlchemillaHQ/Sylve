<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { capacityTone, type Tone } from '$lib/components/custom/ZFS/Dashboard/dashboard';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { formatDistanceToNowStrict } from 'date-fns';
	import Panel from '../Dashboard/Panel.svelte';
	import type { NodeRow } from './overview';

	let { rows, clustered }: { rows: NodeRow[]; clustered: boolean } = $props();

	const columns =
		'@3xl:grid-cols-[minmax(0,1.6fr)_0.8fr_1.1fr_1.1fr_1.1fr_0.6fr_0.6fr_1fr] @3xl:items-center';

	const meterStyle: Record<Tone, string> = {
		success: 'bg-zen-accent',
		neutral: 'bg-zen-accent',
		warning: 'bg-amber-500',
		danger: 'bg-red-600 dark:bg-red-500'
	};

	const trackStyle: Record<Tone, string> = {
		success: 'bg-zen-accent/15',
		neutral: 'bg-zen-accent/15',
		warning: 'bg-amber-500/20',
		danger: 'bg-red-600/20'
	};

	let online = $derived(rows.filter((row) => row.online).length);

	function used(size: number | null, percent: number | null): string {
		if (size === null || percent === null) return '';
		return `${formatBytesBinary((size * percent) / 100)} of ${formatBytesBinary(size)}`;
	}

	function seenLabel(value: string): string {
		const date = new Date(value);
		if (Number.isNaN(date.getTime())) return '—';
		return Date.now() - date.getTime() < 60_000
			? 'Just now'
			: formatDistanceToNowStrict(date, { addSuffix: true });
	}
</script>

{#snippet meter(label: string, percent: number | null, detail: string, show: boolean)}
	<div class="col-span-2 min-w-0 @3xl:col-span-1" title={show && detail ? detail : undefined}>
		<p class="text-muted-foreground text-xs @3xl:hidden">{label}</p>
		{#if show && percent !== null}
			{@const tone = capacityTone(percent)}
			<div class="flex items-center gap-2">
				<span class="w-9 shrink-0 tabular-nums">{percent.toFixed(0)}%</span>
				<div
					class="h-1.5 min-w-8 flex-1 overflow-hidden rounded-full {trackStyle[tone]}"
					role="meter"
					aria-valuemin="0"
					aria-valuemax="100"
					aria-valuenow={Math.round(percent)}
					aria-label={label}
				>
					<div
						class="h-full rounded-full {meterStyle[tone]}"
						style:width="{Math.min(100, percent)}%"
					></div>
				</div>
			</div>
		{:else}
			<span class="text-muted-foreground">—</span>
		{/if}
	</div>
{/snippet}

{#snippet cells(row: NodeRow)}
	<div class="col-span-4 min-w-0 @3xl:col-span-1">
		<p class="flex min-w-0 items-center gap-2">
			<span class="truncate font-medium">{row.hostname}</span>
			{#if row.local}
				<span
					class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
					>This Node</span
				>
			{/if}
			{#if row.leader}
				<span
					class="bg-zen-highlight text-zen-highlight-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
					>Leader</span
				>
			{/if}
		</p>
		{#if clustered}
			<p class="text-muted-foreground truncate font-mono text-xs" title={row.id}>{row.id}</p>
		{/if}
	</div>

	<div
		class="col-span-2 flex items-center gap-1.5 justify-self-end @3xl:col-span-1 @3xl:justify-self-auto"
	>
		<span
			class="size-2 shrink-0 rounded-full {row.online
				? 'bg-green-600 dark:bg-green-500'
				: 'bg-red-600 dark:bg-red-500'}"
			aria-hidden="true"
		></span>
		<span>{row.online ? 'Online' : 'Offline'}</span>
	</div>

	{@render meter('CPU', row.cpu, row.cpus === null ? '' : `${row.cpus} vCPUs`, row.online)}
	{@render meter('Memory', row.memoryUsed, used(row.memory, row.memoryUsed), row.online)}
	{@render meter('Storage', row.diskUsed, used(row.disk, row.diskUsed), row.online)}

	<div class="col-span-2 @3xl:col-span-1 @3xl:text-right">
		<p class="text-muted-foreground text-xs @3xl:hidden">Guests</p>
		<p class="tabular-nums">{row.guests ?? '—'}</p>
	</div>

	<div class="col-span-2 min-w-0 @3xl:col-span-1">
		<p class="text-muted-foreground text-xs @3xl:hidden">Version</p>
		<p class="truncate">{row.version || '—'}</p>
	</div>

	<div class="col-span-2 min-w-0 @3xl:col-span-1 @3xl:text-right">
		<p class="text-muted-foreground text-xs @3xl:hidden">Last Seen</p>
		<p
			class="truncate whitespace-nowrap"
			title={row.seen ? new Date(row.seen).toLocaleString() : undefined}
		>
			{row.seen ? seenLabel(row.seen) : row.local ? 'Now' : '—'}
		</p>
	</div>
{/snippet}

<Panel title="Nodes" icon="icon-[lucide--server]">
	{#snippet aside()}
		{#if clustered}
			<span><span class="text-foreground tabular-nums">{online}</span> of {rows.length} Online</span
			>
		{:else}
			Standalone
		{/if}
	{/snippet}

	{#if rows.length === 0}
		<p class="text-muted-foreground text-sm">No nodes have reported yet.</p>
	{:else}
		<div class="@container">
			<div
				class="text-muted-foreground hidden gap-x-4 border-b pb-2 text-xs @3xl:grid {columns}"
				aria-hidden="true"
			>
				<span>Node</span>
				<span>Status</span>
				<span>CPU</span>
				<span>Memory</span>
				<span>Storage</span>
				<span class="text-right">Guests</span>
				<span>Version</span>
				<span class="text-right">Last Seen</span>
			</div>
			<ul class="divide-y">
				{#each rows as row (row.id)}
					<li>
						{#if row.online}
							<a
								href="/{row.hostname}/summary"
								class="hover:bg-muted/50 focus-visible:ring-ring -mx-2 grid grid-cols-6 gap-x-4 gap-y-2.5 rounded-md px-2 py-2.5 text-sm focus-visible:ring-2 focus-visible:outline-none {columns}"
							>
								{@render cells(row)}
							</a>
						{:else}
							<div class="grid grid-cols-6 gap-x-4 gap-y-2.5 py-2.5 text-sm {columns}">
								{@render cells(row)}
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</Panel>
