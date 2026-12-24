<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getSnapshotSummariesResult } from '$lib/api/zfs/datasets';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import type { SnapshotSummary } from '$lib/types/zfs/dataset';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onDestroy, onMount } from 'svelte';
	import Delete from './Delete.svelte';
	import Rollback from './Rollback.svelte';
	import { lossOf, sizeOf, type Snapshot, type SnapshotGuest } from './snapshots';
	import Take from './Take.svelte';

	let { guest }: { guest: SnapshotGuest } = $props();

	const lifetime = new AbortController();

	let snapshots = $state.raw<Snapshot[] | null>(null);
	let zfs = $state.raw<SnapshotSummary[] | null>(null);
	let failure = $state('');
	let taking = $state(false);
	let rolling = $state.raw<Snapshot | null>(null);
	let deleting = $state.raw<Snapshot | null>(null);
	let generation = 0;

	let roots = $derived(guest.roots);

	async function load() {
		const current = ++generation;
		try {
			const [list, summaries] = await Promise.all([
				guest.list(lifetime.signal),
				asResult(getSnapshotSummariesResult(guest.hostname, lifetime.signal)).catch(() => null)
			]);
			if (lifetime.signal.aborted || current !== generation) return;
			if (isAPIResponse(list)) {
				failure = guest.problem(list, 'The snapshots couldn’t be loaded.').message;
			} else {
				snapshots = list;
				failure = '';
			}
			zfs = Array.isArray(summaries) ? summaries : null;
		} catch (error) {
			if (lifetime.signal.aborted || current !== generation || isRequestCancellation(error)) return;
			failure = 'The snapshots couldn’t be loaded.';
		}
	}

	void load();
	onMount(() => {
		const toolbar = guest.setToolbar(takeButton);
		const refresh = guest.onRefresh(load);
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	function sizeLabel(snapshot: Snapshot): string {
		const size = zfs ? sizeOf(snapshot, zfs, roots) : null;
		return size === null ? '—' : formatBytesBinary(size);
	}

	function summaryOf(snapshot: Snapshot): string {
		const size = zfs ? sizeOf(snapshot, zfs, roots) : null;
		return [dateToAgo(snapshot.createdAt), size === null ? '' : formatBytesBinary(size)]
			.filter(Boolean)
			.join(' · ');
	}

	const helper = createColumnHelper<DataTableFeatures, Snapshot>();
	const all = helper.columns([
		helper.accessor((snapshot) => snapshot.name, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((snapshot) => new Date(snapshot.createdAt).getTime() * 1000 + snapshot.id, {
			id: 'created',
			header: 'Created',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(createdCell, row.original)
		}),
		helper.accessor((snapshot) => (zfs ? (sizeOf(snapshot, zfs, roots) ?? -1) : -1), {
			id: 'size',
			header: 'Size',
			enableGlobalFilter: false,
			cell: ({ row }) => sizeLabel(row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
	let columns = $derived(all.filter((column) => column.id !== 'size' || zfs !== null));
</script>

{#snippet takeButton()}
	{@const blocked = guest.blocks.take}
	<div
		class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
	>
		{#if blocked}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							aria-disabled="true"
							class="text-foreground dark:text-muted-foreground inline-flex cursor-help items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap opacity-50 @xl:px-3"
						>
							<span class="icon-[lucide--camera] text-muted-foreground size-4" aria-hidden="true"
							></span>
							{guest.takeLabel ?? 'Take Snapshot'}
							<span class="sr-only">: {blocked}</span>
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty">
					{blocked}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			<button
				type="button"
				class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 @xl:px-3"
				onclick={() => (taking = true)}
			>
				<span class="icon-[lucide--camera] text-muted-foreground size-4" aria-hidden="true"></span>
				{guest.takeLabel ?? 'Take Snapshot'}
			</button>
		{/if}
	</div>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(snapshot: Snapshot)}
	<div class="flex min-w-0 items-center gap-2.5">
		<span class="icon-[lucide--camera] text-muted-foreground size-4 shrink-0" aria-hidden="true"
		></span>
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
			<span class="truncate font-medium">{snapshot.name}</span>
			{#if snapshot.description}
				<span class="text-muted-foreground truncate text-xs" title={snapshot.description}>
					{snapshot.description}
				</span>
			{/if}
			{#if snapshot.origin}
				<span class="text-muted-foreground truncate text-xs">{snapshot.origin}</span>
			{/if}
		</div>
	</div>
{/snippet}

{#snippet createdCell(snapshot: Snapshot)}
	<span class="whitespace-nowrap" title={new Date(snapshot.createdAt).toLocaleString()}>
		{dateToAgo(snapshot.createdAt)}
	</span>
{/snippet}

{#snippet rowActions(snapshot: Snapshot)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {snapshot.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-52"
				onCloseAutoFocus={(event) => {
					if (rolling || deleting) event.preventDefault();
				}}
			>
				<MenuAction
					label="Roll Back"
					icon="icon-[lucide--history]"
					blocked={guest.blocks.rollback}
					onSelect={() => (rolling = snapshot)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={guest.blocks.remove}
					onSelect={() => (deleting = snapshot)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Snapshot>)}
	{@const snapshot = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(snapshot)}
			<p class="text-muted-foreground truncate pl-6.5 text-xs">{summaryOf(snapshot)}</p>
		</div>
		{@render rowActions(snapshot)}
	</div>
{/snippet}

{#if failure && !snapshots}
	<div class="bg-card flex items-center justify-between gap-3 rounded-lg border p-4" role="alert">
		<p class="text-sm">{failure}</p>
		<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
	</div>
{:else}
	{#if guest.notice}
		<div
			class="bg-card text-muted-foreground mb-4 flex items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span class="icon-[lucide--layers] size-4 shrink-0" aria-hidden="true"></span>
			<p class="min-w-0 flex-1">{guest.notice}</p>
		</div>
	{/if}
	<DataTable
		data={snapshots ?? []}
		{columns}
		getRowId={(snapshot) => String(snapshot.id)}
		getRowLabel={(snapshot) => snapshot.name}
		initialSorting={[{ id: 'created', desc: true }]}
		initialPageSize={100}
		loading={snapshots === null}
		columnWidths={{ created: '10rem', size: '7rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage="No snapshots yet."
		compact
		{mobileRow}
	/>
{/if}

{#if guest.name && taking}
	<Take {guest} onClose={() => (taking = false)} onSaved={() => void load()} />
{/if}

{#if guest.name && rolling && snapshots}
	<Rollback
		{guest}
		snapshot={rolling}
		loss={lossOf(rolling, snapshots, zfs, roots)}
		onClose={() => (rolling = null)}
		onDone={() => {
			guest.refresh();
			void load();
		}}
	/>
{/if}

{#if guest.name && deleting}
	<Delete
		{guest}
		snapshot={deleting}
		size={zfs ? sizeOf(deleting, zfs, roots) : null}
		onClose={() => (deleting = null)}
		onDone={() => void load()}
	/>
{/if}
