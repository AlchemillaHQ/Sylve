<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { NetworkObject } from '$lib/types/network/object';
	import { APIRequestError, isAPIResponse, updateCache } from '$lib/utils/http';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type RowSelectionState
	} from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';
	import {
		addresses,
		inUseReason,
		isDynamic,
		objectValues,
		refreshState,
		typeChoice,
		usageIcon,
		usageKind,
		usageName,
		type ObjectsData,
		type State
	} from './objects';
	import Resolved from './Resolved.svelte';

	let { data }: { data: ObjectsData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const lifetime = new AbortController();
	const PREVIEW = 3;
	const CHIPS = 2;
	let initialFailure = $state(isAPIResponse(initial.objects));
	let now = $state(Date.now());

	const objects = resource(
		() => initial.hostname,
		async (hostname, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getNetworkObjectsResult({ hostname, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure = false;
			now = Date.now();
			void updateCache('network-objects', result, hostname);
			return result;
		},
		{
			initialValue: Array.isArray(initial.objects) ? initial.objects : [],
			lazy: initial.fresh
		}
	);

	let failed = $derived(initialFailure || Boolean(objects.error));
	let rows = $derived(
		[...objects.current].sort((a, b) => a.name.localeCompare(b.name) || a.id - b.id)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(initial.hostname)));
	let selection = $state<RowSelectionState>({});
	let selectedRows = $derived(rows.filter((object) => selection[rowId(object)]));
	let deleteItems = $state<NetworkObject[] | null>(null);
	let viewingId = $state<number | null>(null);
	let viewing = $derived(rows.find((object) => object.id === viewingId));
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : rows.find((object) => object.id === editor?.id)
	);
	let editorSession = 0;

	function rowId(object: NetworkObject): string {
		return String(object.id);
	}

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	function refresh() {
		if (!objects.loading) void objects.refetch();
	}

	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			now = Date.now();
			if (storage.visible) refresh();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) refresh();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function searchText(object: NetworkObject): string {
		return [
			object.name,
			typeChoice(object.type).label,
			...objectValues(object),
			...object.usedBy.map(usageName)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, NetworkObject>();
	const columns = helper.columns([
		helper.accessor((object) => object.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((object) => typeChoice(object.type).label, {
			id: 'type',
			header: 'Type',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.display({
			id: 'values',
			header: 'Values',
			cell: ({ row }) => renderSnippet(valuesCell, row.original),
			enableSorting: false
		}),
		helper.accessor((object) => object.usedBy.length, {
			id: 'usedBy',
			header: 'Used By',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(usedByCell, row.original)
		}),
		helper.accessor(
			(object) => (isDynamic(object.type) ? Date.parse(object.lastRefreshAt ?? '') || 0 : -1),
			{
				id: 'refreshed',
				header: 'Refreshed',
				enableGlobalFilter: false,
				cell: ({ row }) => renderSnippet(refreshedCell, row.original)
			}
		),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(object: NetworkObject)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {object.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-56"
				onCloseAutoFocus={(event) => {
					if (editor || deleteItems || viewingId !== null) event.preventDefault();
				}}
			>
				<MenuAction
					label={canModify ? 'Edit' : 'View Settings'}
					icon={canModify ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					onSelect={() => openEditor(object.id)}
				/>
				<MenuAction
					label={isDynamic(object.type) ? 'View Addresses' : 'View Values'}
					icon="icon-[lucide--list]"
					onSelect={() => (viewingId = object.id)}
				/>
				{#if canModify}
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={inUseReason(object)}
						onSelect={() => (deleteItems = [object])}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(object: NetworkObject)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} {object.name}"
			aria-haspopup="dialog"
			onclick={() => openEditor(object.id)}
		>
			{object.name}
		</button>
	</div>
{/snippet}

{#snippet typeCell(object: NetworkObject)}
	{@const choice = typeChoice(object.type)}
	<span class="flex items-center gap-2 whitespace-nowrap">
		<span class="{choice.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"></span>
		{choice.label}
	</span>
{/snippet}

{#snippet valuesCell(object: NetworkObject)}
	{@const values = objectValues(object)}
	{@const dynamic = isDynamic(object.type)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="max-w-full truncate font-mono text-xs leading-5">
			{values.slice(0, PREVIEW).join(', ')}
		</span>
		{#if dynamic || values.length > PREVIEW}
			<button
				type="button"
				class="focus-visible:ring-ring text-muted-foreground hover:text-foreground max-w-full cursor-pointer truncate rounded-sm text-left text-xs underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-haspopup="dialog"
				onclick={() => (viewingId = object.id)}
			>
				{#if dynamic}
					{values.length > PREVIEW
						? `+${values.length - PREVIEW} more · `
						: ''}{object.resolvedCount === undefined
						? 'View addresses'
						: `Resolves to ${addresses(object.resolvedCount)}`}
				{:else}
					+{(values.length - PREVIEW).toLocaleString()} more
				{/if}
			</button>
		{/if}
	</div>
{/snippet}

{#snippet usedByCell(object: NetworkObject)}
	{#if object.usedBy.length}
		{@const rest = object.usedBy.slice(CHIPS)}
		<ul class="flex min-w-0 flex-wrap items-center gap-1" aria-label="Used by">
			{#each object.usedBy.slice(0, CHIPS) as usage (`${usage.type}-${usage.id}`)}
				<li
					class="bg-muted inline-flex max-w-40 min-w-0 items-center gap-1 rounded border px-1.5 py-0.5 text-xs"
					title="{usageKind(usage)}: {usageName(usage)}"
				>
					<span
						class="{usageIcon(usage)} text-muted-foreground size-3.5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="sr-only">{usageKind(usage)}:</span>
					<span class="truncate">{usageName(usage)}</span>
				</li>
			{/each}
			{#if rest.length}
				<li>
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger
							type="button"
							class="focus-visible:ring-ring text-muted-foreground hover:text-foreground cursor-help rounded-sm px-1 text-xs whitespace-nowrap focus-visible:ring-2 focus-visible:outline-none"
						>
							+{rest.length} more
						</Tooltip.Trigger>
						<Tooltip.Content side="top" sideOffset={6} class="max-w-72 text-left">
							<ul class="space-y-0.5">
								{#each rest.slice(0, 20) as usage (`${usage.type}-${usage.id}`)}
									<li class="truncate">{usageKind(usage)}: {usageName(usage)}</li>
								{/each}
								{#if rest.length > 20}
									<li>and {rest.length - 20} more</li>
								{/if}
							</ul>
						</Tooltip.Content>
					</Tooltip.Root>
				</li>
			{/if}
		</ul>
	{:else if object.isUsed}
		<span class="text-muted-foreground">In use</span>
	{:else}
		<span class="text-muted-foreground">Not used</span>
	{/if}
{/snippet}

{#snippet stateLabel(state: State)}
	<span class="flex items-center gap-2 whitespace-nowrap">
		<span
			class="size-2 shrink-0 rounded-full {state.tone === 'good'
				? 'bg-emerald-500'
				: state.tone === 'warning'
					? 'bg-amber-500'
					: 'bg-muted-foreground/50'}"
			aria-hidden="true"
		></span>
		<Tooltip.Root delayDuration={500}>
			<Tooltip.Trigger
				type="button"
				class="focus-visible:ring-ring cursor-help rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
			>
				{state.label}<span class="sr-only">: {state.detail}</span>
			</Tooltip.Trigger>
			<Tooltip.Content side="top" sideOffset={6} class="max-w-72 text-left break-words">
				{state.detail}
			</Tooltip.Content>
		</Tooltip.Root>
	</span>
{/snippet}

{#snippet refreshedCell(object: NetworkObject)}
	{@const state = refreshState(object, now)}
	{#if state}
		{@render stateLabel(state)}
	{:else}
		<span class="text-muted-foreground" aria-label="Doesn’t refresh">—</span>
	{/if}
{/snippet}

{#snippet bulkActions()}
	<Button
		variant="outline"
		size="sm"
		class="text-destructive h-9 gap-2"
		onclick={() => (deleteItems = selectedRows)}
	>
		<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
		Delete Selected ({selectedRows.length})
	</Button>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, NetworkObject>)}
	{@const object = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(object)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(object)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Type</dt>
			<dd class="mt-1">{@render typeCell(object)}</dd>
		</div>
		{#if isDynamic(object.type)}
			<div class="min-w-0">
				<dt class="text-muted-foreground">Refreshed</dt>
				<dd class="mt-1">{@render refreshedCell(object)}</dd>
			</div>
		{/if}
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Values</dt>
			<dd class="mt-1">{@render valuesCell(object)}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Used By</dt>
			<dd class="mt-1">{@render usedByCell(object)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Network Objects · {initial.hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[clarity--objects-solid] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Network</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Objects</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Object
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={objects.loading}
				onclick={refresh}
				aria-label="Refresh objects"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={objects.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if failed}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{rows.length > 0
					? 'Objects could not be refreshed. Showing the last successful list.'
					: 'Objects could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={objects.loading} onclick={refresh}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={rowId}
			getRowLabel={(object) => object.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			bind:selection
			selectable={canModify}
			selectionBlock={inUseReason}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnClasses={{
				name: 'min-w-40 max-w-64',
				type: 'w-28',
				values: 'min-w-48 max-w-80',
				usedBy: 'min-w-40 max-w-72',
				refreshed: 'w-36',
				actions: 'w-14 pr-3'
			}}
			loading={objects.loading}
			searchPlaceholder="Search names, values or usage…"
			fullWidthSearch
			emptyMessage="There are no network objects on this node yet."
			toolbar={canModify && selectedRows.length > 0 ? bulkActions : undefined}
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			hostname={initial.hostname}
			object={editing}
			objects={rows}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if viewing}
	<Resolved hostname={initial.hostname} object={viewing} onClose={() => (viewingId = null)} />
{/if}

{#if deleteItems}
	<Delete
		hostname={initial.hostname}
		items={deleteItems}
		onClose={() => (deleteItems = null)}
		onDone={(deleted) => {
			selection = Object.fromEntries(
				Object.entries(selection).filter(([id]) => !deleted.includes(Number(id)))
			);
			refresh();
		}}
	/>
{/if}
