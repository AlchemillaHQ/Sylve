<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { listReplicationEvents } from '$lib/api/cluster/replication';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { untrack } from 'svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { useReplicationData, type ReplicationSeeds } from '../data.svelte';
	import { guestIcon, guestKind, guests, nodeName } from '../replication.svelte';
	import Event from './Event.svelte';
	import {
		busy,
		collect,
		duration,
		isMove,
		matchesStatus,
		matchesType,
		problem,
		route,
		rowKey,
		statusFilters,
		statusOf,
		typeFilters,
		typeLabel,
		type EventRow
	} from './events.svelte';
	import { informative, messageText } from '../text.svelte';

	let { cached }: { cached: ReplicationSeeds } = $props();

	const ALL = 'all';
	const MERGED = 200;
	const SINGLE = 500;

	const data = useReplicationData(untrack(() => cached));
	let node = $state(ALL);
	let policyFilter = $state(ALL);
	let type = $state(ALL);
	let status = $state(ALL);

	let events = $state.raw<EventRow[] | null>(null);
	let unreachable = $state.raw<string[]>([]);
	let loading = $state(false);
	let opened = $state.raw<EventRow | null>(null);
	let round = 0;

	let nodes = $derived(data.nodes ?? []);
	let membersUnknown = $derived(data.nodes === null && data.failed.nodes);
	let members = $derived(
		data.nodes === null
			? membersUnknown
				? ['']
				: []
			: nodes.length
				? nodes.map((entry) => entry.nodeUUID)
				: ['']
	);
	let merged = $derived(node === ALL);
	let policies = $derived([...(data.policies ?? [])].sort((a, b) => a.name.localeCompare(b.name)));
	let filtered = $derived(node !== ALL || policyFilter !== ALL || type !== ALL || status !== ALL);
	let rows = $derived(
		events?.filter((event) => matchesType(event, type) && matchesStatus(event, status)) ?? null
	);
	let request = $derived(JSON.stringify({ node, policyFilter, members }));

	function policyOf(event: EventRow): ReplicationPolicy | undefined {
		return event.policyId ? data.policies?.find((entry) => entry.id === event.policyId) : undefined;
	}

	function policyName(event: EventRow): string {
		if (!event.policyId) return 'No policy';
		return policyOf(event)?.name ?? 'Deleted policy';
	}

	function guestName(event: EventRow): string {
		const owner = policyOf(event);
		const kind = event.guestType ?? owner?.guestType;
		const id = event.guestId ?? owner?.guestId;
		if (!kind || !id) return '—';
		const found = guests(data.resources ?? []).find(
			(entry) => entry.type === kind && entry.id === id
		);
		return found ? `${found.name} · ${guestKind(kind)} ${id}` : `${guestKind(kind)} ${id}`;
	}

	function placeOf(event: EventRow): string {
		if (event.scope === 'transition') return 'Cluster';
		return event.node ? nodeName(nodes, event.node) : storage.hostname || 'This node';
	}

	async function load() {
		const current = ++round;
		const ids = merged ? members : [node];
		if (ids.length === 0) return;
		loading = true;
		const policyId = policyFilter === ALL ? undefined : Number(policyFilter);
		const results = await Promise.all(
			ids.map((id) =>
				listReplicationEvents(merged ? MERGED : SINGLE, policyId, id || undefined).catch(() => null)
			)
		);
		if (current !== round) return;
		const outcome = collect(results, ids);
		events = outcome.rows;
		unreachable = outcome.failed;
		loading = false;
	}

	watch(
		() => request,
		() => void load()
	);
	useInterval(() => (events?.some(busy) ? 5_000 : 30_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});

	function searchable(event: EventRow): string {
		const path = route(event, policyOf(event), nodes);
		return [
			policyName(event),
			guestName(event),
			typeLabel(event),
			statusOf(event).label,
			path.from,
			path.to,
			placeOf(event),
			messageText(event.message),
			problem(event, nodes),
			event.error
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function clear() {
		node = ALL;
		policyFilter = ALL;
		type = ALL;
		status = ALL;
	}

	const helper = createColumnHelper<DataTableFeatures, EventRow>();
	const all = helper.columns([
		helper.accessor((event) => policyName(event), {
			id: 'event',
			header: 'Event',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(eventCell, row.original)
		}),
		helper.accessor((event) => route(event, policyOf(event), nodes).from, {
			id: 'route',
			header: 'Route',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(routeCell, row.original)
		}),
		helper.accessor((event) => placeOf(event), {
			id: 'node',
			header: 'Node',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(textCell, placeOf(row.original))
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
		helper.accessor((event) => statusOf(event).label, {
			id: 'status',
			header: 'Status',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		})
	]);
	let columns = $derived(all.filter((column) => column.id !== 'node' || merged));
</script>

{#snippet textCell(value: string)}
	<span class="block truncate" title={value}>{value}</span>
{/snippet}

{#snippet eventCell(event: EventRow)}
	{@const owner = policyOf(event)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			onclick={() => (opened = event)}
		>
			<span
				class="{isMove(event)
					? 'icon-[mdi--swap-horizontal-bold]'
					: 'icon-[mdi--sync]'} size-4 shrink-0"
				aria-hidden="true"
			></span>
			<span class="truncate">{policyName(event)}</span>
		</button>
		<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-1.5 text-xs">
			{typeLabel(event)} ·
			{#if owner || event.guestType}
				<span
					class="{guestIcon(event.guestType ?? owner?.guestType ?? 'vm')} size-3 shrink-0"
					aria-hidden="true"
				></span>
			{/if}
			<span class="truncate">{guestName(event)}</span>
		</span>
	</div>
{/snippet}

{#snippet routeCell(event: EventRow)}
	{@const path = route(event, policyOf(event), nodes)}
	<span class="flex min-w-0 items-center gap-1.5" title="{path.from} → {path.to}">
		<span class="truncate">{path.from}</span>
		<span
			class="icon-[lucide--arrow-right] text-muted-foreground size-3.5 shrink-0"
			aria-hidden="true"
		></span>
		<span class="truncate">{path.to}</span>
	</span>
{/snippet}

{#snippet startedCell(event: EventRow)}
	<span class="whitespace-nowrap" title={new Date(event.startedAt).toLocaleString()}>
		{dateToAgo(event.startedAt)}
	</span>
{/snippet}

{#snippet statusCell(event: EventRow)}
	{@const state = statusOf(event)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={state.tone} busy={state.busy} />
			<span class="truncate">{state.label}</span>
		</span>
		{#if event.error}
			{@const why = problem(event, nodes)}
			<span class="text-muted-foreground line-clamp-2 text-xs break-words" title={why}>{why}</span>
		{:else if state.busy && informative(event.message)}
			<span class="text-muted-foreground truncate text-xs" title={messageText(event.message)}>
				{messageText(event.message)}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet choice(
	value: string,
	label: string,
	options: { value: string; label: string }[],
	onChange: (value: string) => void,
	wide: boolean
)}
	<Select.Root type="single" {value} onValueChange={onChange}>
		<Select.Trigger
			class="bg-background h-9 w-full dark:hover:bg-input/30 {wide
				? 'col-span-2 @3xl:col-span-1'
				: ''}"
			aria-label={label}
		>
			<span class="truncate"
				>{options.find((option) => option.value === value)?.label ?? value}</span
			>
		</Select.Trigger>
		<Select.Content>
			{#each options as option (option.value)}
				<Select.Item value={option.value} label={option.label} />
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet filters()}
	<div
		class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] gap-2 @3xl:grid-cols-[repeat(4,minmax(0,1fr))_auto]"
	>
		{@render choice(
			policyFilter,
			'Filter by policy',
			[
				{ value: ALL, label: 'All Policies' },
				...policies.map((entry) => ({ value: String(entry.id), label: entry.name }))
			],
			(value) => (policyFilter = value),
			false
		)}
		{@render choice(
			node,
			'Filter by node',
			[
				{ value: ALL, label: 'All Nodes' },
				...nodes.map((entry) => ({ value: entry.nodeUUID, label: entry.hostname }))
			],
			(value) => (node = value),
			true
		)}
		{@render choice(type, 'Filter by type', typeFilters(), (value) => (type = value), false)}
		{@render choice(
			status,
			'Filter by status',
			statusFilters(),
			(value) => (status = value),
			false
		)}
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
	{#if membersUnknown}
		<p class="mt-2 text-xs text-amber-600 dark:text-amber-400" role="status">
			Sylve couldn’t load the cluster members, so only this node’s events are shown.
		</p>
	{/if}
	{#if unreachable.length}
		<p class="mt-2 text-xs text-amber-600 dark:text-amber-400" role="status">
			Couldn’t reach {unreachable.map((id) => (id ? nodeName(nodes, id) : 'this node')).join(', ')}.
		</p>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, EventRow>)}
	{@const event = row.original}
	<div class="mb-2 flex min-w-0 items-start justify-between gap-3">
		{@render eventCell(event)}
		<span class="text-muted-foreground shrink-0 text-xs">{@render startedCell(event)}</span>
	</div>
	<div class="flex min-w-0 items-center justify-between gap-3 text-xs">
		{@render statusCell(event)}
		<span class="text-muted-foreground min-w-0 shrink-0">{@render routeCell(event)}</span>
	</div>
{/snippet}

<svelte:head><title>Replication Events · Data Center</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">Replication</span>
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
			onclick={() => {
				void data.refresh();
				void load();
			}}
			aria-label="Refresh events"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>
	<DataTable
		data={rows ?? []}
		{columns}
		getRowId={rowKey}
		getRowLabel={(event) => `${typeLabel(event)} ${event.id}`}
		globalFilterFn={(row, _columnId, value) =>
			searchable(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialSorting={[{ id: 'started', desc: true }]}
		initialPageSize={25}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{ route: '15%', node: '8%', started: '10rem', duration: '6rem', status: '26%' }}
		loading={rows === null}
		searchPlaceholder="Search policies, guests, nodes or errors…"
		fullWidthSearch
		emptyMessage={filtered
			? 'No events match these filters.'
			: 'Nothing has been replicated or moved yet.'}
		{filters}
		{mobileRow}
	/>
</div>

{#if opened}
	{@const path = route(opened, policyOf(opened), nodes)}
	<Event
		row={opened}
		policy={policyName(opened)}
		guest={guestName(opened)}
		from={path.from}
		to={path.to}
		node={placeOf(opened)}
		{nodes}
		onClose={() => (opened = null)}
		onFinished={() => void load()}
	/>
{/if}
