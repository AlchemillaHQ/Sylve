<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { listBackupEventsPage } from '$lib/api/cluster/backups';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import type { BackupJob } from '$lib/types/cluster/backups';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type SortingState
	} from '@tanstack/svelte-table';
	import { Debounced, useInterval, watch } from 'runed';
	import { untrack } from 'svelte';
	import { useBackupData } from '../data.svelte';
	import Dot from '../Dot.svelte';
	import { nodeNameOf } from '../Jobs/jobs.svelte';
	import type { Seeds } from '../shared';
	import Event from './Event.svelte';
	import {
		actionLabel,
		active,
		duration,
		jobName,
		reason,
		STATUS_FILTERS,
		statusOf,
		subject,
		targetName,
		type EventRow
	} from './events';

	let { cached }: { cached: Seeds } = $props();

	const ALL = 'all';
	const MERGED_SIZE = 100;

	const data = useBackupData(untrack(() => cached));
	let node = $state(ALL);
	let job = $state(ALL);
	let status = $state(ALL);
	let sorting = $state<SortingState>([{ id: 'started', desc: true }]);
	let searchText = $state('');
	let pageOffset = $state(0);
	let pageSize = $state(25);
	const search = new Debounced(() => searchText, 300);

	let rows = $state.raw<EventRow[] | null>(null);
	let total = $state(0);
	let unreachable = $state.raw<string[]>([]);
	let older = $state.raw<string[]>([]);
	let capped = $state(false);
	let loading = $state(false);
	let opened = $state.raw<EventRow | null>(null);
	let round = 0;

	let localName = $derived(storage.localHostname || storage.hostname || 'This node');
	let members = $derived(
		data.details ? (data.clustered ? data.details.nodes.map((entry) => entry.id) : ['']) : []
	);
	let merged = $derived(node === ALL && members.length > 1);
	let single = $derived(node === ALL ? (members[0] ?? '') : node);
	let statuses = $derived(STATUS_FILTERS.find((entry) => entry.value === status)?.statuses ?? []);
	let jobs = $derived([...(data.jobs ?? [])].sort((a, b) => a.name.localeCompare(b.name)));
	let filtered = $derived(job !== ALL || status !== ALL || node !== ALL);
	let request = $derived(
		JSON.stringify(
			merged
				? { node, job, status, members }
				: { node: single, job, status, search: search.current, sorting, pageOffset, pageSize }
		)
	);

	function nodeName(id: string): string {
		return id ? nodeNameOf(data, localName, id) : localName;
	}

	function jobOf(event: EventRow): BackupJob | undefined {
		return event.jobId ? data.jobs?.find((entry) => entry.id === event.jobId) : undefined;
	}

	function matches(event: EventRow): boolean {
		return statuses.length === 0 || statuses.includes(event.status);
	}

	async function load() {
		const current = ++round;
		if (members.length === 0) return;
		const ids = merged ? members : [single];
		loading = true;
		const jobId = job === ALL ? undefined : Number(job);
		const sortField = sorting[0]?.id === 'status' ? 'status' : 'startedAt';
		const sortDir = sorting[0] && !sorting[0].desc ? 'asc' : 'desc';
		const results = await Promise.all(
			ids.map((id) =>
				listBackupEventsPage(
					merged
						? {
								nodeId: id,
								page: 1,
								size: MERGED_SIZE,
								sortField: 'startedAt',
								sortDir: 'desc',
								jobId,
								statuses
							}
						: {
								nodeId: id,
								page: Math.floor(pageOffset / pageSize) + 1,
								size: pageSize,
								sortField,
								sortDir,
								jobId,
								statuses,
								search: search.current
							}
				).catch(() => null)
			)
		);
		if (current !== round) return;
		const next: EventRow[] = [];
		const failed: string[] = [];
		const outdated: string[] = [];
		results.forEach((result, index) => {
			if (!result || isAPIResponse(result)) {
				failed.push(ids[index]);
				return;
			}
			if (result.total === undefined && statuses.length > 0) outdated.push(ids[index]);
			next.push(...result.data.map((event) => ({ ...event, node: ids[index] })).filter(matches));
			if (!merged) {
				total = result.total ?? result.last_page * pageSize;
			}
		});
		rows = merged ? next.sort((a, b) => b.startedAt.localeCompare(a.startedAt)) : next;
		capped =
			merged &&
			results.some(
				(result) => result && !isAPIResponse(result) && (result.total ?? 0) > result.data.length
			);
		unreachable = failed;
		older = outdated;
		loading = false;
	}

	watch(
		() => request,
		() => void load()
	);
	useInterval(() => (rows?.some((event) => active(event.status)) ? 5_000 : 30_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});

	function searchable(event: EventRow): string {
		const owner = jobOf(event);
		const what = subject(event, owner);
		return [
			what.name,
			what.id,
			jobName(event, owner),
			targetName(event, owner, data.targets ?? []),
			nodeName(event.node),
			statusOf(event.status).label,
			event.error
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function clear() {
		node = ALL;
		job = ALL;
		status = ALL;
	}

	const helper = createColumnHelper<DataTableFeatures, EventRow>();
	const all = helper.columns([
		helper.accessor(
			(event) => subject(event, jobOf(event)).name || subject(event, jobOf(event)).id,
			{
				id: 'what',
				header: 'Event',
				enableSorting: false,
				cell: ({ row }) => renderSnippet(whatCell, row.original)
			}
		),
		helper.accessor((event) => targetName(event, jobOf(event), data.targets ?? []), {
			id: 'target',
			header: 'Target',
			enableSorting: false,
			cell: ({ row }) =>
				renderSnippet(textCell, targetName(row.original, jobOf(row.original), data.targets ?? []))
		}),
		helper.accessor((event) => nodeName(event.node), {
			id: 'node',
			header: 'Node',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(textCell, nodeName(row.original.node))
		}),
		helper.accessor((event) => event.startedAt, {
			id: 'started',
			header: 'Started',
			cell: ({ row }) => renderSnippet(startedCell, row.original)
		}),
		helper.accessor((event) => duration(event), {
			id: 'duration',
			header: 'Duration',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(textCell, duration(row.original))
		}),
		helper.accessor((event) => statusOf(event.status).label, {
			id: 'status',
			header: 'Status',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		})
	]);
	let columns = $derived(
		all.filter((column) => column.id !== 'node' || (data.clustered && merged))
	);
</script>

{#snippet textCell(value: string)}
	<span class="block truncate" title={value}>{value}</span>
{/snippet}

{#snippet whatCell(event: EventRow)}
	{@const owner = jobOf(event)}
	{@const what = subject(event, owner)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			onclick={() => (opened = event)}
		>
			<span class="{what.icon} size-4 shrink-0" aria-hidden="true"></span>
			{#if what.name}
				<span class="truncate">{what.name}</span>
				<span class="text-muted-foreground shrink-0 font-mono text-xs font-normal">{what.id}</span>
			{:else}
				<span class="truncate font-mono text-sm">{what.id}</span>
			{/if}
		</button>
		<span class="text-muted-foreground max-w-full truncate text-xs">
			{actionLabel(event)} · {jobName(event, owner)}
		</span>
	</div>
{/snippet}

{#snippet startedCell(event: EventRow)}
	<span class="whitespace-nowrap" title={new Date(event.startedAt).toLocaleString()}>
		{dateToAgo(event.startedAt)}
	</span>
{/snippet}

{#snippet statusCell(event: EventRow)}
	{@const state = statusOf(event.status)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={state.tone} busy={state.busy} />
			<span class="truncate">{state.label}</span>
		</span>
		{#if event.error}
			<span class="text-muted-foreground truncate text-xs" title={event.error}>
				{reason(event.error)}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet filters()}
	<div class="grid grid-cols-2 gap-2 @3xl:grid-cols-[repeat(3,minmax(0,1fr))_auto]">
		{#if data.clustered}
			<Select.Root type="single" bind:value={node}>
				<Select.Trigger
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-label="Filter by node"
				>
					<span class="truncate">{node === ALL ? 'All Nodes' : nodeName(node)}</span>
				</Select.Trigger>
				<Select.Content>
					<Select.Item value={ALL} label="All Nodes" />
					{#each members as id (id)}
						<Select.Item value={id} label={nodeName(id)} />
					{/each}
				</Select.Content>
			</Select.Root>
		{/if}
		<Select.Root type="single" bind:value={job}>
			<Select.Trigger
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-label="Filter by job"
			>
				<span class="truncate">
					{job === ALL
						? 'All Jobs'
						: (jobs.find((entry) => String(entry.id) === job)?.name ?? 'Job')}
				</span>
			</Select.Trigger>
			<Select.Content>
				<Select.Item value={ALL} label="All Jobs" />
				{#each jobs as entry (entry.id)}
					<Select.Item value={String(entry.id)} label={entry.name} />
				{/each}
			</Select.Content>
		</Select.Root>
		<Select.Root type="single" bind:value={status}>
			<Select.Trigger
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-label="Filter by status"
			>
				<span class="truncate">{STATUS_FILTERS.find((entry) => entry.value === status)?.label}</span
				>
			</Select.Trigger>
			<Select.Content>
				{#each STATUS_FILTERS as entry (entry.value)}
					<Select.Item value={entry.value} label={entry.label} />
				{/each}
			</Select.Content>
		</Select.Root>
		{#if filtered}
			<Button variant="outline" class="h-9 gap-2" onclick={clear}>
				<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
				<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
			</Button>
		{:else}
			<Tooltip.Root delayDuration={500}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="outline"
							class="h-9 cursor-help gap-2 opacity-50"
							aria-disabled="true"
							onclick={(event: MouseEvent) => event.preventDefault()}
						>
							<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
							<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
							<span class="sr-only">: No filters are set</span>
						</Button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="end" sideOffset={6}
					>No filters are set</Tooltip.Content
				>
			</Tooltip.Root>
		{/if}
	</div>
	{#if unreachable.length || older.length}
		<p class="mt-2 text-xs text-amber-600 dark:text-amber-400" role="status">
			{#if unreachable.length}
				Couldn’t reach {unreachable.map(nodeName).join(', ')}.
			{/if}
			{#if older.length}
				{older.map(nodeName).join(', ')}
				{older.length === 1 ? 'runs' : 'run'} an older Sylve, so the status filter only narrows what’s
				already loaded there.
			{/if}
		</p>
	{/if}
	{#if capped}
		<p class="text-muted-foreground mt-2 text-xs" role="status">
			Showing the newest {MERGED_SIZE} events from each node. Pick a node to see older ones.
		</p>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, EventRow>)}
	{@const event = row.original}
	<div class="mb-2 flex min-w-0 items-start justify-between gap-3">
		{@render whatCell(event)}
		<span class="text-muted-foreground shrink-0 text-xs">{@render startedCell(event)}</span>
	</div>
	<div class="flex min-w-0 items-center justify-between gap-3 text-xs">
		{@render statusCell(event)}
		<span class="text-muted-foreground shrink-0">
			{targetName(event, jobOf(event), data.targets ?? [])}{data.clustered
				? ` · ${nodeName(event.node)}`
				: ''}
		</span>
	</div>
{/snippet}

<svelte:head><title>Backup Events · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--history] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Backups</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Events</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={loading}
			onclick={() => void load()}
			aria-label="Refresh events"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>
	{#key merged}
		{#if merged}
			<DataTable
				data={rows ?? []}
				{columns}
				getRowId={(event) => `${event.node}:${event.id}`}
				getRowLabel={(event) => `${actionLabel(event)} ${event.id}`}
				globalFilterFn={(row, _columnId, value) =>
					searchable(row.original).includes(String(value).trim().toLocaleLowerCase())}
				initialSorting={[{ id: 'started', desc: true }]}
				initialPageSize={25}
				pageSizeOptions={[25, 50, 100]}
				columnWidths={{
					target: '14%',
					node: '10%',
					started: '11rem',
					duration: '7rem',
					status: '18%'
				}}
				loading={rows === null}
				searchPlaceholder="Search guests, datasets, jobs, targets or errors…"
				fullWidthSearch
				emptyMessage={filtered
					? 'No events match these filters.'
					: 'No backups or restores have run yet.'}
				{filters}
				{mobileRow}
			/>
		{:else}
			<DataTable
				data={rows ?? []}
				{columns}
				getRowId={(event) => `${event.node}:${event.id}`}
				getRowLabel={(event) => `${actionLabel(event)} ${event.id}`}
				serverRowCount={total}
				bind:sorting
				bind:searchText
				bind:pageOffset
				bind:pageSize
				pageResetKey={JSON.stringify([node, job, status, search.current])}
				initialSorting={[{ id: 'started', desc: true }]}
				initialPageSize={25}
				pageSizeOptions={[25, 50, 100]}
				columnWidths={{ target: '16%', started: '11rem', duration: '7rem', status: '20%' }}
				loading={rows === null}
				searchPlaceholder="Search datasets, jobs, targets, statuses or errors…"
				fullWidthSearch
				emptyMessage={filtered || search.current
					? 'No events match these filters.'
					: `No backups or restores have run on ${nodeName(single)}.`}
				{filters}
				{mobileRow}
			/>
		{/if}
	{/key}
</div>

{#if opened}
	{@const owner = jobOf(opened)}
	<Event
		row={opened}
		job={owner}
		target={targetName(opened, owner, data.targets ?? [])}
		node={nodeName(opened.node)}
		clustered={data.clustered}
		onClose={() => (opened = null)}
		onFinished={() => void load()}
	/>
{/if}
