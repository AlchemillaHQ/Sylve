<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { listVMSnapshots } from '$lib/api/vm/snapshots';
	import { getSnapshotSummariesResult } from '$lib/api/zfs/datasets';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { VMSnapshot } from '$lib/types/vm/snapshots';
	import type { SnapshotSummary } from '$lib/types/zfs/dataset';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onDestroy, onMount } from 'svelte';
	import { actionBlock } from '../../vms';
	import { getVMPage } from '../context';
	import Delete from './Delete.svelte';
	import Rollback from './Rollback.svelte';
	import { lossOf, rootsOf, sizeOf, snapshotProblem } from './snapshots';
	import Take from './Take.svelte';

	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const lifetime = new AbortController();
	const canTake = allowed('Guest.Snapshot', path);
	const canRollback = allowed('Guest.Snapshot.Rollback', path);

	let snapshots = $state.raw<VMSnapshot[] | null>(null);
	let failure = $state('');
	let zfs = $state.raw<SnapshotSummary[] | null>(null);
	let taking = $state(false);
	let rolling = $state.raw<VMSnapshot | null>(null);
	let deleting = $state.raw<VMSnapshot | null>(null);
	let generation = 0;

	let vm = $derived(page.vm);
	let roots = $derived(vm ? rootsOf(vm) : []);
	let takeBlock = $derived(
		vm
			? actionBlock(vm, canTake, 'You can’t take snapshots of this VM') ||
					(roots.length ? '' : 'It has no ZFS disks to snapshot')
			: 'Loading'
	);
	let rollbackBlock = $derived(
		vm ? actionBlock(vm, canRollback, 'You can’t roll this VM back') : 'Loading'
	);
	let deleteBlock = $derived(
		vm ? actionBlock(vm, canTake, 'You can’t delete snapshots of this VM') : 'Loading'
	);

	async function load() {
		const current = ++generation;
		const options = { hostname, signal: lifetime.signal };
		try {
			const [list, summaries] = await Promise.all([
				listVMSnapshots(rid, options),
				asResult(getSnapshotSummariesResult(hostname, lifetime.signal)).catch(() => null)
			]);
			if (lifetime.signal.aborted || current !== generation) return;
			if (isAPIResponse(list)) {
				failure = snapshotProblem(list, 'The snapshots couldn’t be loaded.').message;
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
		const toolbar = page.setToolbar(takeButton);
		const refresh = page.onRefresh(load);
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	function sizeLabel(snapshot: VMSnapshot): string {
		const size = zfs ? sizeOf(snapshot, zfs, roots) : null;
		return size === null ? '—' : formatBytesBinary(size);
	}

	function summaryOf(snapshot: VMSnapshot): string {
		const size = zfs ? sizeOf(snapshot, zfs, roots) : null;
		return [dateToAgo(snapshot.createdAt), size === null ? '' : formatBytesBinary(size)]
			.filter(Boolean)
			.join(' · ');
	}

	const helper = createColumnHelper<DataTableFeatures, VMSnapshot>();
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
	{@const blocked = takeBlock}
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
							Take Snapshot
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
				Take Snapshot
			</button>
		{/if}
	</div>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(snapshot: VMSnapshot)}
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
		</div>
	</div>
{/snippet}

{#snippet createdCell(snapshot: VMSnapshot)}
	<span class="whitespace-nowrap" title={new Date(snapshot.createdAt).toLocaleString()}>
		{dateToAgo(snapshot.createdAt)}
	</span>
{/snippet}

{#snippet rowActions(snapshot: VMSnapshot)}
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
					blocked={rollbackBlock}
					onSelect={() => (rolling = snapshot)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock}
					onSelect={() => (deleting = snapshot)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, VMSnapshot>)}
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

{#if vm && taking}
	<Take {hostname} {vm} onClose={() => (taking = false)} onSaved={() => void load()} />
{/if}

{#if vm && rolling && snapshots}
	<Rollback
		{hostname}
		{vm}
		snapshot={rolling}
		loss={lossOf(rolling, snapshots, zfs, roots)}
		onClose={() => (rolling = null)}
		onDone={() => {
			void page.refresh();
			void load();
		}}
	/>
{/if}

{#if vm && deleting}
	<Delete
		{hostname}
		{vm}
		snapshot={deleting}
		size={zfs ? sizeOf(deleting, zfs, roots) : null}
		onClose={() => (deleting = null)}
		onDone={() => void load()}
	/>
{/if}
