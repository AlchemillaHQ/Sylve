<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import {
		isActivePower,
		openPowerOperation,
		powerActionIcon,
		powerDuration,
		powerOperationLabel,
		powerOperationMessage,
		PowerHistoryList,
		powerReason,
		powerSourceLabel,
		powerStatusLabel,
		usePowerStatus
	} from '$lib/stores/power.svelte';
	import type { PowerOperationSummary } from '$lib/types/system/power';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { watch } from 'runed';
	import { onMount, untrack } from 'svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Tone } from '../../Datacenter/Backups/shared';
	import Banner from './Banner.svelte';
	import Menu from './Menu.svelte';

	let { node }: { node: string } = $props();

	const ALL = 'all';
	const ACTIONS = [
		{ value: ALL, label: 'All Actions' },
		{ value: 'reboot', label: 'Reboots' },
		{ value: 'poweroff', label: 'Shutdowns' },
		{ value: 'host_shutdown', label: 'Console Shutdowns' },
		{ value: 'drain', label: 'Guest Drains' },
		{ value: 'maintenance', label: 'Maintenance' }
	];
	const RESULTS = [
		{ value: ALL, label: 'All Results' },
		{ value: 'active', label: 'In Progress' },
		{ value: 'success', label: 'Done' },
		{ value: 'failed', label: 'Failed' },
		{ value: 'interrupted', label: 'Interrupted' },
		{ value: 'cancelled', label: 'Cancelled' }
	];

	const power = usePowerStatus(untrack(() => node));
	const history = new PowerHistoryList(untrack(() => node));
	let action = $state(ALL);
	let result = $state(ALL);

	const rows = $derived(history.operations);
	const filtered = $derived(action !== ALL || result !== ALL);
	const shown = $derived(
		(rows ?? []).filter(
			(op) =>
				(action === ALL || op.action === action || (action === 'maintenance' && op.maintenance)) &&
				(result === ALL || (result === 'active' ? isActivePower(op) : op.status === result))
		)
	);

	onMount(() => {
		void history.refresh();
		return () => history.dispose();
	});
	watch(
		() => power.status?.activeOperation?.id ?? 0,
		() => void history.refresh(),
		{ lazy: true }
	);

	function refresh() {
		void power.refresh();
		void history.refresh();
	}

	function toneOf(op: PowerOperationSummary): Tone {
		switch (op.status) {
			case 'success':
				return 'good';
			case 'running':
			case 'cancelled':
				return 'muted';
			case 'needs_attention':
			case 'interrupted':
				return 'warning';
			default:
				return 'danger';
		}
	}

	function detail(op: PowerOperationSummary): string {
		if (op.error) return powerReason(op.error);
		return powerOperationMessage(op);
	}

	function seconds(op: PowerOperationSummary): number {
		const start = op.startedAt ?? op.createdAt;
		if (!op.finishedAt) return 0;
		return Math.max(0, Math.round((Date.parse(op.finishedAt) - Date.parse(start)) / 1000));
	}

	function duration(op: PowerOperationSummary): string {
		return op.finishedAt ? powerDuration(seconds(op)) : '—';
	}

	function searchable(op: PowerOperationSummary): string {
		return [
			powerOperationLabel(op),
			`#${op.id}`,
			powerSourceLabel(op),
			powerStatusLabel(op.status),
			detail(op)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, PowerOperationSummary>();
	const columns = helper.columns([
		helper.accessor((op) => powerOperationLabel(op), {
			id: 'operation',
			header: 'Operation',
			cell: ({ row }) => renderSnippet(operationCell, row.original)
		}),
		helper.accessor((op) => Date.parse(op.startedAt ?? op.createdAt), {
			id: 'started',
			header: 'Started',
			cell: ({ row }) => renderSnippet(startedCell, row.original)
		}),
		helper.accessor((op) => seconds(op), {
			id: 'duration',
			header: 'Duration',
			cell: ({ row }) => renderSnippet(textCell, duration(row.original))
		}),
		helper.accessor((op) => powerStatusLabel(op.status), {
			id: 'status',
			header: 'Result',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		})
	]);
</script>

{#snippet textCell(value: string)}
	<span class="block truncate tabular-nums" title={value}>{value}</span>
{/snippet}

{#snippet operationCell(op: PowerOperationSummary)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			onclick={() => openPowerOperation(node, op.id)}
		>
			<span class="{powerActionIcon(op.action, true)} size-4 shrink-0" aria-hidden="true"></span>
			<span class="truncate">{powerOperationLabel(op)}</span>
			<span class="text-muted-foreground shrink-0 font-mono text-xs font-normal">#{op.id}</span>
		</button>
		<span class="text-muted-foreground max-w-full truncate text-xs">{powerSourceLabel(op)}</span>
	</div>
{/snippet}

{#snippet startedCell(op: PowerOperationSummary)}
	{@const start = op.startedAt ?? op.createdAt}
	<span class="whitespace-nowrap" title={new Date(start).toLocaleString()}>
		{dateToAgo(start)}
	</span>
{/snippet}

{#snippet statusCell(op: PowerOperationSummary)}
	{@const note = detail(op)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={toneOf(op)} />
			<span class="truncate">{powerStatusLabel(op.status)}</span>
		</span>
		{#if note}
			<span class="text-muted-foreground truncate text-xs" title={note}>{note}</span>
		{/if}
	</div>
{/snippet}

{#snippet toolbar()}
	<div class="flex w-full min-w-0 items-center gap-2 @2xl:w-auto">
		<Select.Root type="single" bind:value={action}>
			<Select.Trigger
				class="bg-background h-9 min-w-0 flex-1 @2xl:w-44 @2xl:flex-none dark:hover:bg-input/30"
				aria-label="Filter by action"
			>
				<span class="truncate">{ACTIONS.find((entry) => entry.value === action)?.label}</span>
			</Select.Trigger>
			<Select.Content>
				{#each ACTIONS as entry (entry.value)}
					<Select.Item value={entry.value} label={entry.label} />
				{/each}
			</Select.Content>
		</Select.Root>
		<Select.Root type="single" bind:value={result}>
			<Select.Trigger
				class="bg-background h-9 min-w-0 flex-1 @2xl:w-36 @2xl:flex-none dark:hover:bg-input/30"
				aria-label="Filter by result"
			>
				<span class="truncate">{RESULTS.find((entry) => entry.value === result)?.label}</span>
			</Select.Trigger>
			<Select.Content>
				{#each RESULTS as entry (entry.value)}
					<Select.Item value={entry.value} label={entry.label} />
				{/each}
			</Select.Content>
		</Select.Root>
		<Tooltip.Root delayDuration={500}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="outline"
						size="icon"
						class="size-9 shrink-0 {filtered ? '' : 'cursor-help opacity-50'}"
						aria-disabled={filtered ? undefined : 'true'}
						aria-label={filtered ? 'Clear filters' : 'Clear filters: No filters are set'}
						onclick={(event: MouseEvent) => {
							if (!filtered) {
								event.preventDefault();
								return;
							}
							action = ALL;
							result = ALL;
						}}
					>
						<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" align="end" sideOffset={6}>
				{filtered ? 'Clear Filters' : 'No filters are set'}
			</Tooltip.Content>
		</Tooltip.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, PowerOperationSummary>)}
	{@const op = row.original}
	<div class="mb-2 flex min-w-0 items-start justify-between gap-3">
		{@render operationCell(op)}
		<span class="text-muted-foreground shrink-0 text-xs">{@render startedCell(op)}</span>
	</div>
	<div class="flex min-w-0 items-center justify-between gap-3 text-xs">
		{@render statusCell(op)}
		<span class="text-muted-foreground shrink-0 tabular-nums">{duration(op)}</span>
	</div>
{/snippet}

<svelte:head><title>Power · {node}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--power] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">System</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Power</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<Menu {node} watch={power} />
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={history.loading}
				onclick={refresh}
				aria-label="Refresh history"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={history.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	<div class="grid gap-4">
		<Banner {node} watch={power} />

		{#if history.error}
			<div
				class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="alert"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{rows ? 'The history couldn’t be refreshed.' : history.error}
				</p>
				<Button
					variant="outline"
					size="sm"
					disabled={history.loading}
					onclick={() => void history.refresh()}
				>
					Try Again
				</Button>
			</div>
		{/if}

		<DataTable
			data={shown}
			{columns}
			getRowId={(op) => String(op.id)}
			getRowLabel={(op) => `${powerOperationLabel(op)} ${op.id}`}
			globalFilterFn={(row, _columnId, value) =>
				searchable(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'started', desc: true }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ started: '10rem', duration: '7rem', status: '40%' }}
			loading={rows === null && !history.error}
			searchPlaceholder="Search operations, people or results…"
			fullWidthSearch
			emptyMessage={filtered
				? 'No operations match these filters.'
				: 'This node hasn’t been rebooted or shut down from Sylve yet.'}
			{toolbar}
			toolbarRow="mobile"
			{mobileRow}
		/>
	</div>
</div>
