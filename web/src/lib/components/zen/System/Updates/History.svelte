<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getHostUpdateHistory } from '$lib/api/system/updates';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import { hostUpdateReason, type HostUpdateOperation } from '$lib/types/system/updates';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { untrack } from 'svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Tone } from '../../Datacenter/Backups/shared';
	import { useUpdatesData } from './data.svelte';
	import Operation from './Operation.svelte';
	import Status from './Status.svelte';
	import { actorLabel, codeOf, jobIcon, jobTitle, reasonOf } from './updates';

	const ALL = 'all';
	const ACTIONS: { value: string; label: string; actions: string[] }[] = [
		{ value: ALL, label: 'All Actions', actions: [] },
		{
			value: 'installs',
			label: 'Upgrades and Updates',
			actions: ['packages-apply', 'sylve-apply']
		},
		{ value: 'previews', label: 'Previews', actions: ['packages-preview', 'sylve-preview'] },
		{ value: 'checks', label: 'Checks and Audits', actions: ['check', 'audit'] }
	];
	const RESULTS = [
		{ value: ALL, label: 'All Results' },
		{ value: 'success', label: 'Completed' },
		{ value: 'failed', label: 'Failed' },
		{ value: 'interrupted', label: 'Interrupted' },
		{ value: 'cancelled', label: 'Stopped' }
	];

	let { hostname }: { hostname: string } = $props();

	let rows = $state.raw<HostUpdateOperation[] | null>(null);
	let historyError = $state('');
	let historyLoading = $state(false);
	let action = $state(ALL);
	let result = $state(ALL);
	let round = 0;

	const { data } = useUpdatesData(untrack(() => hostname));

	let actions = $derived(ACTIONS.find((entry) => entry.value === action)?.actions ?? []);
	let filtered = $derived(action !== ALL || result !== ALL);
	let shown = $derived(
		(rows ?? []).filter(
			(op) =>
				(!actions.length || actions.includes(op.action)) && (result === ALL || op.status === result)
		)
	);

	async function loadHistory() {
		const mine = ++round;
		const signal = data.lifetime.signal;
		historyLoading = true;
		try {
			const all: HostUpdateOperation[] = [];
			for (let page = 1; page <= 10; page++) {
				const response = await getHostUpdateHistory(page, 500, {
					hostname: data.hostname,
					signal
				});
				if (signal.aborted || mine !== round) return;
				if (isAPIResponse(response)) {
					historyError = reasonOf(response.message, 'The history isn’t available.');
					return;
				}
				all.push(...response.data);
				if (page >= response.last_page) break;
			}
			rows = all;
			historyError = '';
		} catch (error) {
			if (!signal.aborted && !isRequestCancellation(error) && mine === round) {
				historyError = 'The history isn’t available.';
			}
		} finally {
			if (!signal.aborted && mine === round) historyLoading = false;
		}
	}

	void loadHistory();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && !data.task) void loadHistory();
		}
	});
	watch(
		() => storage.visible,
		(visible) => {
			if (visible && !data.task) void loadHistory();
		},
		{ lazy: true }
	);
	watch(
		() => data.view?.activeJob?.id ?? 0,
		(id, previous) => {
			if (previous && !id) void loadHistory();
		},
		{ lazy: true }
	);

	function refresh() {
		void data.load();
		void loadHistory();
	}

	function clear() {
		action = ALL;
		result = ALL;
	}

	function statusOf(op: HostUpdateOperation): { label: string; tone: Tone } {
		if (op.status === 'success') return { label: 'Completed', tone: 'good' };
		if (op.status === 'cancelled') return { label: 'Stopped', tone: 'muted' };
		if (op.status === 'interrupted') return { label: 'Interrupted', tone: 'warning' };
		if (codeOf(op.error) === 'host_update_plan_changed_after_pkg') {
			return { label: 'Stopped After pkg', tone: 'warning' };
		}
		return { label: 'Failed', tone: 'danger' };
	}

	function detail(op: HostUpdateOperation): string {
		if (op.status === 'cancelled') return '';
		if (op.error) return hostUpdateReason(op.error);
		if (op.warnings.length === 1) return hostUpdateReason(op.warnings[0]);
		if (op.warnings.length > 1) return `${op.warnings.length} warnings`;
		if (op.action === 'packages-preview' && !op.planId) return 'Nothing to upgrade';
		if (op.result.includes('Host reboot recommended.')) return 'Reboot recommended';
		return '';
	}

	function seconds(op: HostUpdateOperation): number {
		if (!op.finishedAt) return 0;
		return Math.max(0, Math.round((Date.parse(op.finishedAt) - Date.parse(op.createdAt)) / 1000));
	}

	function duration(op: HostUpdateOperation): string {
		if (!op.finishedAt) return '—';
		const total = seconds(op);
		if (total < 60) return `${total}s`;
		const minutes = Math.floor(total / 60);
		if (minutes < 60) return `${minutes}m ${total % 60}s`;
		return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
	}

	function searchable(op: HostUpdateOperation): string {
		return [
			jobTitle(op.action),
			`#${op.id}`,
			actorLabel(op.actor),
			statusOf(op).label,
			detail(op),
			op.result
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, HostUpdateOperation>();
	const columns = helper.columns([
		helper.accessor((op) => jobTitle(op.action), {
			id: 'job',
			header: 'Job',
			cell: ({ row }) => renderSnippet(jobCell, row.original)
		}),
		helper.accessor((op) => Date.parse(op.createdAt), {
			id: 'started',
			header: 'Started',
			cell: ({ row }) => renderSnippet(startedCell, row.original)
		}),
		helper.accessor((op) => seconds(op), {
			id: 'duration',
			header: 'Duration',
			cell: ({ row }) => renderSnippet(textCell, duration(row.original))
		}),
		helper.accessor((op) => statusOf(op).label, {
			id: 'status',
			header: 'Result',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		})
	]);
</script>

{#snippet textCell(value: string)}
	<span class="block truncate tabular-nums" title={value}>{value}</span>
{/snippet}

{#snippet jobCell(op: HostUpdateOperation)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			onclick={() => (data.task = op.id)}
		>
			<span class="{jobIcon(op.action)} size-4 shrink-0" aria-hidden="true"></span>
			<span class="truncate">{jobTitle(op.action)}</span>
			<span class="text-muted-foreground shrink-0 font-mono text-xs font-normal">#{op.id}</span>
		</button>
		<span class="text-muted-foreground max-w-full truncate text-xs">{actorLabel(op.actor)}</span>
	</div>
{/snippet}

{#snippet startedCell(op: HostUpdateOperation)}
	<span class="whitespace-nowrap" title={new Date(op.createdAt).toLocaleString()}>
		{dateToAgo(op.createdAt)}
	</span>
{/snippet}

{#snippet statusCell(op: HostUpdateOperation)}
	{@const state = statusOf(op)}
	{@const note = detail(op)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={state.tone} />
			<span class="truncate">{state.label}</span>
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
				class="bg-background h-9 min-w-0 flex-1 @2xl:w-48 @2xl:flex-none dark:hover:bg-input/30"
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
							if (filtered) clear();
							else event.preventDefault();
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

{#snippet mobileRow(row: Row<DataTableFeatures, HostUpdateOperation>)}
	{@const op = row.original}
	<div class="mb-2 flex min-w-0 items-start justify-between gap-3">
		{@render jobCell(op)}
		<span class="text-muted-foreground shrink-0 text-xs">{@render startedCell(op)}</span>
	</div>
	<div class="flex min-w-0 items-center justify-between gap-3 text-xs">
		{@render statusCell(op)}
		<span class="text-muted-foreground shrink-0 tabular-nums">{duration(op)}</span>
	</div>
{/snippet}

<svelte:head><title>History · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">Updates</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">History</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={data.loading || historyLoading}
			onclick={refresh}
			aria-label="Refresh history"
		>
			<span
				class="icon-[lucide--refresh-cw] size-4"
				class:animate-spin={data.loading || historyLoading}
				aria-hidden="true"
			></span>
		</Button>
	</header>

	<div class="grid gap-4">
		<Status {data} />

		{#if historyError}
			<div
				class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="alert"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{rows ? 'The history couldn’t be refreshed.' : historyError}
				</p>
				<Button
					variant="outline"
					size="sm"
					disabled={historyLoading}
					onclick={() => void loadHistory()}
				>
					Try Again
				</Button>
			</div>
		{/if}

		<DataTable
			data={shown}
			{columns}
			getRowId={(op) => String(op.id)}
			getRowLabel={(op) => `${jobTitle(op.action)} ${op.id}`}
			globalFilterFn={(row, _columnId, value) =>
				searchable(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'started', desc: true }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ started: '10rem', duration: '7rem', status: '34%' }}
			loading={rows === null && !historyError}
			searchPlaceholder="Search jobs, people or errors…"
			fullWidthSearch
			emptyMessage={filtered
				? 'No jobs match these filters.'
				: 'No update jobs in the last 30 days.'}
			{toolbar}
			toolbarRow="mobile"
			{mobileRow}
		/>
	</div>
</div>

{#key data.task}
	{#if data.task > 0}
		<Operation
			hostname={data.hostname}
			jobId={data.task}
			canChange={data.canChange}
			bootEnvironmentSupported={data.view?.bootEnvironmentSupported ?? false}
			executable={data.view?.sylve.path ?? ''}
			onChanged={data.load}
			onClose={() => {
				data.task = 0;
				void data.load();
				void loadHistory();
			}}
		/>
	{/if}
{/key}
