<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		deleteISCSITarget,
		getTargetSessionsResult,
		getTargetsResult,
		type TargetSessions
	} from '$lib/api/iscsi/target';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ISCSITarget } from '$lib/types/iscsi/target';
	import { cn } from '$lib/utils.js';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { APIRequestError, isAPIResponse, updateCache } from '$lib/utils/http';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type RowSelectionState
	} from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { cachedStatus } from '../shared';
	import Delete from './Delete.svelte';
	import {
		authLabel,
		formatPortal,
		sessionCount,
		targetState,
		type State,
		type TargetsData
	} from './iscsi';
	import ServiceNotice from './ServiceNotice.svelte';
	import TargetEditor from './TargetEditor.svelte';

	let { data }: { data: TargetsData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const lifetime = new AbortController();
	let initialFailure = $state(isAPIResponse(initial.targets));

	const targets = resource(
		() => initial.hostname,
		async (hostname, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getTargetsResult(hostname, requestSignal);
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure = false;
			void updateCache('iscsi-targets', result, hostname);
			return result;
		},
		{
			initialValue: Array.isArray(initial.targets) ? initial.targets : [],
			lazy: initial.fresh
		}
	);

	const sessions = resource(
		() => initial.hostname,
		async (hostname, _previous, { signal }): Promise<TargetSessions | undefined> => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getTargetSessionsResult({ hostname, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			void updateCache('iscsi-target-sessions', result, hostname);
			return result;
		},
		{
			initialValue: cachedStatus(initial.sessions),
			lazy: initial.sessionsFresh && Boolean(cachedStatus(initial.sessions))
		}
	);

	let failed = $derived(initialFailure || Boolean(targets.error));
	let rows = $derived(
		[...targets.current].sort((a, b) => a.targetName.localeCompare(b.targetName) || a.id - b.id)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(initial.hostname)));
	let serviceOn = $derived(getEnabledServicesForHostname(initial.hostname).includes('iscsi'));
	let selection = $state<RowSelectionState>({});
	let selectedRows = $derived(rows.filter((target) => selection[rowId(target)]));
	let deleteTargets = $state<ISCSITarget[] | null>(null);
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : rows.find((target) => target.id === editor?.id)
	);
	let editorSession = 0;

	function rowId(target: ISCSITarget): string {
		return String(target.id);
	}

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	function refresh() {
		if (!targets.loading) void targets.refetch();
		if (!sessions.loading) void sessions.refetch();
	}

	function connected(target: ISCSITarget): number {
		return sessionCount(target, sessions.current);
	}

	function deleteBlock(target: ISCSITarget): string {
		const count = connected(target);
		return count
			? `${count === 1 ? 'An initiator is' : 'Initiators are'} connected to it. Disconnect ${count === 1 ? 'it' : 'them'} first.`
			: '';
	}

	const interval = useInterval(() => (storage.idle ? 60_000 : 15_000), {
		callback: () => {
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

	const helper = createColumnHelper<DataTableFeatures, ISCSITarget>();
	const columns = helper.columns([
		helper.accessor((target) => targetState(target, sessions.current, serviceOn).label, {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.accessor((target) => target.targetName, {
			id: 'target',
			header: 'Target',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(targetCell, row.original)
		}),
		helper.accessor((target) => target.portals.length, {
			id: 'portals',
			header: 'Portals',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(portalsCell, row.original)
		}),
		helper.accessor((target) => target.luns.length, {
			id: 'volumes',
			header: 'Volumes',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(volumesCell, row.original)
		}),
		helper.accessor((target) => authLabel(target.authMethod), {
			id: 'auth',
			header: 'Authentication',
			enableGlobalFilter: false
		}),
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

{#snippet rowActions(target: ISCSITarget)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {target.targetName}"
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
					if (editor || deleteTargets) event.preventDefault();
				}}
			>
				{#if canModify}
					<MenuAction
						label="Edit"
						icon="icon-[lucide--pencil]"
						onSelect={() => openEditor(target.id)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={deleteBlock(target)}
						onSelect={() => (deleteTargets = [target])}
					/>
				{:else}
					<MenuAction
						label="View Settings"
						icon="icon-[lucide--eye]"
						onSelect={() => openEditor(target.id)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet targetCell(target: ISCSITarget)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-mono text-sm font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} {target.targetName}"
			aria-haspopup="dialog"
			onclick={() => openEditor(target.id)}
		>
			{target.targetName}
		</button>
		{#if target.alias}
			<span class="text-muted-foreground max-w-full truncate text-xs">{target.alias}</span>
		{/if}
	</div>
{/snippet}

{#snippet listCell(items: string[], empty: string, label: string)}
	{#if items.length === 0}
		<span class="text-muted-foreground">{empty}</span>
	{:else if items.length === 1}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate font-mono text-xs">{items[0]}</span>
		</div>
	{:else}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<Tooltip.Root delayDuration={500}>
				<Tooltip.Trigger
					type="button"
					class="focus-visible:ring-ring min-w-0 cursor-default truncate rounded-sm text-left font-mono text-xs focus-visible:ring-2 focus-visible:outline-none"
					aria-label="{label}: {items.join(', ')}"
				>
					{items[0]}, +{items.length - 1} more
				</Tooltip.Trigger>
				<Tooltip.Content side="top" align="start" sideOffset={6} class="max-w-80 text-left">
					<ul class="space-y-0.5 font-mono">
						{#each items as item (item)}<li>{item}</li>{/each}
					</ul>
				</Tooltip.Content>
			</Tooltip.Root>
		</div>
	{/if}
{/snippet}

{#snippet portalsCell(target: ISCSITarget)}
	{@render listCell(
		target.portals.map((portal) => formatPortal(portal.address, portal.port)),
		'None',
		'Portals'
	)}
{/snippet}

{#snippet volumesCell(target: ISCSITarget)}
	{@render listCell(
		[...target.luns]
			.sort((a, b) => a.lunNumber - b.lunNumber)
			.map((lun) => `${lun.lunNumber}: ${lun.zvol}`),
		'None',
		'Volumes'
	)}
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
		{#if state.detail}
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
		{:else}
			{state.label}
		{/if}
	</span>
{/snippet}

{#snippet statusCell(target: ISCSITarget)}
	{@render stateLabel(targetState(target, sessions.current, serviceOn))}
{/snippet}

{#snippet bulkActions()}
	{@const blocked = selectedRows.some((target) => connected(target) > 0)}
	{#if blocked}
		<Tooltip.Root delayDuration={500}>
			<Tooltip.Trigger
				type="button"
				aria-disabled="true"
				class={cn(
					buttonVariants({ variant: 'outline', size: 'sm' }),
					'text-destructive h-9 cursor-help gap-2 opacity-50 aria-disabled:pointer-events-auto'
				)}
			>
				<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
				Delete Selected ({selectedRows.length})
				<span class="sr-only">: Some selected targets have connected initiators</span>
			</Tooltip.Trigger>
			<Tooltip.Content side="top" sideOffset={6} class="max-w-64 text-left">
				Some selected targets have connected initiators. Disconnect them first.
			</Tooltip.Content>
		</Tooltip.Root>
	{:else}
		<Button
			variant="outline"
			size="sm"
			class="text-destructive h-9 gap-2"
			onclick={() => (deleteTargets = selectedRows)}
		>
			<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
			Delete Selected ({selectedRows.length})
		</Button>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, ISCSITarget>)}
	{@const target = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render targetCell(target)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(target)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Portals</dt>
			<dd class="mt-1">{@render portalsCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Volumes</dt>
			<dd class="mt-1">{@render volumesCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Authentication</dt>
			<dd class="mt-1">{authLabel(target.authMethod)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>iSCSI Targets · {initial.hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[carbon--block-storage-alt] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">iSCSI</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Targets</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Target
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={targets.loading}
				onclick={refresh}
				aria-label="Refresh targets"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={targets.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if !serviceOn}
		<ServiceNotice message="The iSCSI service is turned off, so targets aren’t shared." />
	{/if}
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
					? 'Targets could not be refreshed. Showing the last successful list.'
					: 'Targets could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={targets.loading} onclick={refresh}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={rowId}
			getRowLabel={(target) => target.targetName}
			globalFilterFn={(row, _columnId, value) =>
				[
					row.original.targetName,
					row.original.alias,
					...row.original.luns.map((lun) => lun.zvol),
					...row.original.portals.map((portal) => portal.address)
				]
					.join(' ')
					.toLocaleLowerCase()
					.includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'target', desc: false }]}
			bind:selection
			selectable={canModify}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnClasses={{
				target: 'min-w-56 max-w-96',
				portals: 'min-w-36 max-w-56',
				volumes: 'min-w-36 max-w-64',
				actions: 'w-14 pr-3'
			}}
			loading={targets.loading}
			searchPlaceholder="Search targets, aliases, volumes or portals…"
			fullWidthSearch
			emptyMessage="No iSCSI targets on this node."
			toolbar={canModify && selectedRows.length > 0 ? bulkActions : undefined}
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<TargetEditor
			hostname={initial.hostname}
			target={editing}
			targets={rows}
			sessions={editing ? connected(editing) : 0}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if deleteTargets}
	<Delete
		hostname={initial.hostname}
		kind="target"
		items={deleteTargets.map((target) => ({
			id: target.id,
			name: target.targetName,
			detail: target.alias
		}))}
		remove={(id, options) => deleteISCSITarget(id, options)}
		onClose={() => (deleteTargets = null)}
		onDone={(deleted) => {
			selection = Object.fromEntries(
				Object.entries(selection).filter(([id]) => !deleted.includes(Number(id)))
			);
			refresh();
		}}
	/>
{/if}
