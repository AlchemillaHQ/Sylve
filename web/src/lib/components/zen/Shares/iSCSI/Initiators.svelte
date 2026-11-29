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
		connectISCSIInitiator,
		deleteISCSIInitiator,
		getInitiatorsResult,
		getISCSIStatusResult
	} from '$lib/api/iscsi/initiator';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ISCSIInitiator, ISCSIStatus } from '$lib/types/iscsi/initiator';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import {
		APIRequestError,
		isAPIResponse,
		isRequestCancellation,
		updateCache
	} from '$lib/utils/http';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type RowSelectionState
	} from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { cachedStatus } from '../shared';
	import Delete from './Delete.svelte';
	import InitiatorEditor from './InitiatorEditor.svelte';
	import {
		authLabel,
		initiatorSession,
		initiatorState,
		requestError,
		type InitiatorsData,
		type State
	} from './iscsi';
	import ServiceNotice from './ServiceNotice.svelte';

	let { data }: { data: InitiatorsData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const lifetime = new AbortController();
	let initialFailure = $state(isAPIResponse(initial.initiators));

	const initiators = resource(
		() => initial.hostname,
		async (hostname, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getInitiatorsResult({ hostname, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure = false;
			void updateCache('iscsi-initiators', result, hostname);
			return result;
		},
		{
			initialValue: Array.isArray(initial.initiators) ? initial.initiators : [],
			lazy: initial.fresh
		}
	);

	const status = resource(
		() => initial.hostname,
		async (hostname, _previous, { signal }): Promise<ISCSIStatus | undefined> => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getISCSIStatusResult({ hostname, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			void updateCache('iscsi-status', result, hostname);
			return result;
		},
		{
			initialValue: cachedStatus(initial.status),
			lazy: initial.statusFresh && Boolean(cachedStatus(initial.status))
		}
	);

	let failed = $derived(initialFailure || Boolean(initiators.error));
	let rows = $derived(
		[...initiators.current].sort((a, b) => a.nickname.localeCompare(b.nickname) || a.id - b.id)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(initial.hostname)));
	let serviceOn = $derived(getEnabledServicesForHostname(initial.hostname).includes('iscsi'));
	let selection = $state<RowSelectionState>({});
	let selectedRows = $derived(rows.filter((initiator) => selection[rowId(initiator)]));
	let deleteItems = $state<ISCSIInitiator[] | null>(null);
	let connecting = $state<Record<number, boolean>>({});
	let watchUntil = $state(0);
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : rows.find((initiator) => initiator.id === editor?.id)
	);
	let editorSession = 0;

	function rowId(initiator: ISCSIInitiator): string {
		return String(initiator.id);
	}

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	function refresh() {
		if (!initiators.loading) void initiators.refetch();
		if (!status.loading) void status.refetch();
	}

	function isConnected(initiator: ISCSIInitiator): boolean {
		return initiatorSession(initiator, status.current) === 'Connected';
	}

	async function connect(initiator: ISCSIInitiator) {
		connecting[initiator.id] = true;
		try {
			const response = await connectISCSIInitiator(initiator.id, {
				hostname: initial.hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`Connecting ${initiator.nickname}`, { position: 'bottom-center' });
				watchUntil = Date.now() + 30_000;
			} else {
				toast.error(requestError(response, 'It couldn’t be connected.'), {
					position: 'bottom-center'
				});
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error('It couldn’t be connected.', { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) {
				delete connecting[initiator.id];
				refresh();
			}
		}
	}

	const interval = useInterval(
		() => (Date.now() < watchUntil ? 3_000 : storage.idle ? 60_000 : 15_000),
		{
			callback: () => {
				if (watchUntil && Date.now() >= watchUntil) watchUntil = 0;
				if (!storage.visible) return;
				if (watchUntil) {
					if (!status.loading) void status.refetch();
				} else {
					refresh();
				}
			}
		}
	);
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

	const helper = createColumnHelper<DataTableFeatures, ISCSIInitiator>();
	const columns = helper.columns([
		helper.accessor((initiator) => initiatorState(initiator, status.current).label, {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.accessor((initiator) => initiator.nickname, {
			id: 'nickname',
			header: 'Nickname',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nicknameCell, row.original)
		}),
		helper.accessor((initiator) => initiator.targetName, {
			id: 'target',
			header: 'Target',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(targetCell, row.original)
		}),
		helper.accessor((initiator) => authLabel(initiator.authMethod), {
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

{#snippet rowActions(initiator: ISCSIInitiator)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {initiator.nickname}"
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
					if (editor || deleteItems) event.preventDefault();
				}}
			>
				{#if canModify}
					<MenuAction
						label={isConnected(initiator) ? 'Reconnect' : 'Connect'}
						icon={isConnected(initiator)
							? 'icon-[lucide--refresh-ccw-dot]'
							: 'icon-[lucide--plug-zap]'}
						blocked={connecting[initiator.id] ? 'It’s connecting' : ''}
						onSelect={() => void connect(initiator)}
					/>
					<MenuAction
						label="Edit"
						icon="icon-[lucide--pencil]"
						onSelect={() => openEditor(initiator.id)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						onSelect={() => (deleteItems = [initiator])}
					/>
				{:else}
					<MenuAction
						label="View Settings"
						icon="icon-[lucide--eye]"
						onSelect={() => openEditor(initiator.id)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nicknameCell(initiator: ISCSIInitiator)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} {initiator.nickname}"
			aria-haspopup="dialog"
			onclick={() => openEditor(initiator.id)}
		>
			{initiator.nickname}
		</button>
		{#if initiator.initiatorName}
			<span class="text-muted-foreground max-w-full truncate font-mono text-xs"
				>{initiator.initiatorName}</span
			>
		{/if}
	</div>
{/snippet}

{#snippet targetCell(initiator: ISCSIInitiator)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-xs">{initiator.targetName}</span>
		<span class="text-muted-foreground truncate font-mono text-xs">{initiator.targetAddress}</span>
	</div>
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

{#snippet statusCell(initiator: ISCSIInitiator)}
	{#if connecting[initiator.id]}
		<span class="flex items-center gap-2 whitespace-nowrap">
			<span
				class="icon-[lucide--loader-circle] text-muted-foreground size-3.5 shrink-0 animate-spin"
				aria-hidden="true"
			></span>
			Connecting
		</span>
	{:else}
		{@render stateLabel(initiatorState(initiator, status.current))}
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

{#snippet mobileRow(row: Row<DataTableFeatures, ISCSIInitiator>)}
	{@const initiator = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nicknameCell(initiator)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(initiator)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(initiator)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Authentication</dt>
			<dd class="mt-1">{authLabel(initiator.authMethod)}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Target</dt>
			<dd class="mt-1">{@render targetCell(initiator)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>iSCSI Initiators · {initial.hostname}</title></svelte:head>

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
							<Breadcrumb.Page class="font-semibold">Initiators</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Initiator
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={initiators.loading}
				onclick={refresh}
				aria-label="Refresh initiators"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={initiators.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if !serviceOn}
		<ServiceNotice
			message="The iSCSI service is turned off, so initiators don’t reconnect when this node starts."
		/>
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
					? 'Initiators could not be refreshed. Showing the last successful list.'
					: 'Initiators could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={initiators.loading} onclick={refresh}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={rowId}
			getRowLabel={(initiator) => initiator.nickname}
			globalFilterFn={(row, _columnId, value) =>
				[
					row.original.nickname,
					row.original.targetName,
					row.original.targetAddress,
					row.original.initiatorName
				]
					.join(' ')
					.toLocaleLowerCase()
					.includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'nickname', desc: false }]}
			bind:selection
			selectable={canModify}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnClasses={{
				nickname: 'min-w-40 max-w-64',
				target: 'min-w-56 max-w-96',
				actions: 'w-14 pr-3'
			}}
			loading={initiators.loading}
			searchPlaceholder="Search nicknames, targets or addresses…"
			fullWidthSearch
			emptyMessage="This node isn’t connected to any iSCSI targets."
			toolbar={canModify && selectedRows.length > 0 ? bulkActions : undefined}
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<InitiatorEditor
			hostname={initial.hostname}
			initiator={editing}
			initiators={rows}
			connected={editing ? isConnected(editing) : false}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={() => {
				watchUntil = Date.now() + 30_000;
				refresh();
			}}
		/>
	{/key}
{/if}

{#if deleteItems}
	<Delete
		hostname={initial.hostname}
		kind="initiator"
		items={deleteItems.map((initiator) => ({
			id: initiator.id,
			name: initiator.nickname,
			detail: initiator.targetName
		}))}
		remove={(id, options) => deleteISCSIInitiator(id, options)}
		onClose={() => (deleteItems = null)}
		onDone={(deleted) => {
			selection = Object.fromEntries(
				Object.entries(selection).filter(([id]) => !deleted.includes(Number(id)))
			);
			refresh();
		}}
	/>
{/if}
