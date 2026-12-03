<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getDHCPRanges, getLeases } from '$lib/api/network/dhcp';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { emptyLeases, type DHCPRange } from '$lib/types/network/dhcp';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { cn } from '$lib/utils.js';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import {
		dhcpSwitches,
		expiryText,
		FAMILY_LABEL,
		leaseRows,
		rangeMode,
		rangeSwitchKey,
		reserveDraft,
		type DHCPData,
		type LeaseDraft,
		type LeaseRow
	} from '../dhcp';
	import { isLeases, isList, nodeResource } from '../resources.svelte';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';

	let { data }: { data: DHCPData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(!isLeases(initial.leases));

	const leases = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: async (options) => {
			const result = await getLeases(options);
			if (isLeases(result)) initialFailure = false;
			return result;
		},
		valid: isLeases,
		initial: initial.leases,
		fallback: emptyLeases(),
		fresh: initial.fresh.leases
	});
	const ranges = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getDHCPRanges,
		valid: isList<DHCPRange>,
		initial: initial.ranges,
		fallback: [],
		fresh: initial.fresh.ranges
	});
	const interfaces = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getInterfaces,
		valid: isList<Iface>,
		initial: initial.interfaces,
		fallback: [],
		fresh: initial.fresh.interfaces,
		cache: 'network-interfaces'
	});
	const switches = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: (options) => getSwitches(options.hostname, options.signal),
		valid: isSwitchList,
		initial: initial.switches,
		fallback: emptySwitchList(),
		fresh: initial.fresh.switches,
		cache: 'network-switches'
	});

	let objects = $state<NetworkObject[]>([]);
	let now = $state(Date.now());
	let failed = $derived(initialFailure || Boolean(leases.error));
	let loading = $derived(
		leases.loading || ranges.loading || interfaces.loading || switches.loading
	);
	let list = $derived(dhcpSwitches(switches.current, interfaces.current));
	let byKey = $derived(new Map(list.map((sw) => [sw.key, sw])));
	let rows = $derived(leaseRows(leases.current, ranges.current));
	let serving = $derived(ranges.current.filter((range) => rangeMode(range) !== 'slaac'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let deleting = $state<LeaseRow | null>(null);
	let editor = $state<{ session: number; id?: number; preset?: LeaseDraft } | null>(null);
	let editing = $derived(
		editor?.id === undefined
			? undefined
			: leases.current.db.find((lease) => lease.id === editor?.id)
	);
	let editorSession = 0;

	function openEditor(id?: number, preset?: LeaseDraft) {
		editor = { session: ++editorSession, id, preset };
	}

	function switchName(range: DHCPRange | undefined): string {
		if (!range) return '';
		return (
			byKey.get(rangeSwitchKey(range))?.name ??
			range.standardSwitch?.name ??
			range.manualSwitch?.name ??
			''
		);
	}

	function reserveBlocked(row: LeaseRow): string {
		return serving.some((range) => range.type === row.family)
			? ''
			: `No ${FAMILY_LABEL[row.family]} range hands out addresses`;
	}

	async function loadObjects() {
		const result = await getNetworkObjectsResult({ hostname, signal: lifetime.signal }).catch(
			() => null
		);
		if (!lifetime.signal.aborted && Array.isArray(result)) objects = result;
	}

	function refresh() {
		now = Date.now();
		for (const item of [leases, ranges, interfaces, switches]) {
			if (!item.loading) void item.refetch();
		}
	}

	function reload() {
		refresh();
		void loadObjects();
	}

	void loadObjects();
	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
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

	function identityKind(row: LeaseRow): string {
		return row.family === 'ipv4' ? 'MAC' : 'DUID';
	}

	function searchText(row: LeaseRow): string {
		return [
			row.hostname,
			row.lease?.comments ?? '',
			row.ip,
			row.identity,
			row.identityObject?.name ?? '',
			switchName(row.range)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function expiryValue(row: LeaseRow): number {
		if (row.kind === 'reserved' || !row.active || row.active.expiry === 0) {
			return Number.MAX_SAFE_INTEGER;
		}
		return row.active.expiry;
	}

	const helper = createColumnHelper<DataTableFeatures, LeaseRow>();
	const columns = helper.columns([
		helper.accessor((row) => row.hostname, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((row) => row.ip, {
			id: 'address',
			header: 'Address',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(addressCell, row.original)
		}),
		helper.accessor((row) => row.identity, {
			id: 'client',
			header: 'Client ID',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(clientCell, row.original)
		}),
		helper.accessor((row) => row.kind, {
			id: 'type',
			header: 'Type',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.accessor(expiryValue, {
			id: 'expires',
			header: 'Expires',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(expiresCell, row.original)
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

{#snippet rowActions(row: LeaseRow)}
	<div class="flex justify-end">
		{#if row.lease || canModify}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							aria-label="Actions for {row.hostname || row.ip}"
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
						if (editor || deleting) event.preventDefault();
					}}
				>
					{#if row.lease}
						{@const lease = row.lease}
						<MenuAction
							label={canModify ? 'Edit' : 'View Details'}
							icon={canModify ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
							onSelect={() => openEditor(lease.id)}
						/>
						{#if canModify}
							<DropdownMenu.Separator />
							<MenuAction
								label="Delete"
								icon="icon-[lucide--trash-2]"
								destructive
								onSelect={() => (deleting = row)}
							/>
						{/if}
					{:else if canModify}
						<MenuAction
							label="Reserve"
							icon="icon-[lucide--lock]"
							blocked={reserveBlocked(row)}
							onSelect={() => openEditor(undefined, reserveDraft(row, serving, list))}
						/>
						<DropdownMenu.Separator />
						<MenuAction
							label="Release"
							icon="icon-[lucide--unplug]"
							destructive
							onSelect={() => (deleting = row)}
						/>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		{/if}
	</div>
{/snippet}

{#snippet nameCell(row: LeaseRow)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if row.lease}
			{@const lease = row.lease}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="{canModify ? 'Edit' : 'View'} {row.hostname}"
				aria-haspopup="dialog"
				onclick={() => openEditor(lease.id)}
			>
				{row.hostname}
			</button>
			{#if lease.comments}
				<span class="text-muted-foreground max-w-full truncate text-xs" title={lease.comments}>
					{lease.comments}
				</span>
			{/if}
		{:else if row.hostname}
			<span class="max-w-full truncate font-medium">{row.hostname}</span>
		{:else}
			<span class="text-muted-foreground max-w-full truncate">Unnamed</span>
		{/if}
	</div>
{/snippet}

{#snippet addressCell(row: LeaseRow)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-sm" title={row.ip}>{row.ip}</span>
		<span class="text-muted-foreground truncate text-xs">
			{[
				switchName(row.range) || (row.kind === 'dynamic' ? 'Outside every pool' : ''),
				row.ipObject?.name
			]
				.filter(Boolean)
				.join(' · ')}
		</span>
	</div>
{/snippet}

{#snippet clientCell(row: LeaseRow)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-sm" title={row.identity}>{row.identity || '—'}</span>
		<span class="text-muted-foreground truncate text-xs">
			{[identityKind(row), row.identityObject?.name].filter(Boolean).join(' · ')}
		</span>
	</div>
{/snippet}

{#snippet typeCell(row: LeaseRow)}
	<span class="flex min-w-0 items-center gap-2">
		<span
			class="size-2 shrink-0 self-center rounded-full {row.active
				? 'bg-emerald-500'
				: 'bg-muted-foreground/50'}"
			aria-hidden="true"
		></span>
		<span class="grid min-w-0">
			<span class="truncate">{row.kind === 'reserved' ? 'Reserved' : 'Dynamic'}</span>
			<span class="text-muted-foreground truncate text-xs">
				{row.active ? 'In use' : 'Not in use'}
			</span>
		</span>
	</span>
{/snippet}

{#snippet expiresCell(row: LeaseRow)}
	<span class="truncate">
		{row.kind === 'reserved' || !row.active ? 'Never' : expiryText(row.active.expiry, now)}
	</span>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, LeaseRow>)}
	{@const lease = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(lease)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(lease)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Address</dt>
			<dd class="mt-1">{@render addressCell(lease)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Client ID</dt>
			<dd class="mt-1">{@render clientCell(lease)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Type</dt>
			<dd class="mt-1">{@render typeCell(lease)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Expires</dt>
			<dd class="mt-1">{@render expiresCell(lease)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>DHCP Leases · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--clipboard-list] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">DHCP & DNS</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Leases</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				{#if serving.length}
					<Button class="h-9 gap-2" onclick={() => openEditor()}>
						<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Reservation
					</Button>
				{:else}
					<Tooltip.Root delayDuration={500}>
						<Tooltip.Trigger
							type="button"
							aria-disabled="true"
							class={cn(
								buttonVariants(),
								'h-9 cursor-help gap-2 opacity-50 aria-disabled:pointer-events-auto'
							)}
						>
							<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Reservation
							<span class="sr-only">: No range hands out addresses yet</span>
						</Tooltip.Trigger>
						<Tooltip.Content side="bottom" sideOffset={6} class="max-w-64 text-left">
							No range hands out addresses yet. Add one in Ranges first.
						</Tooltip.Content>
					</Tooltip.Root>
				{/if}
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={reload}
				aria-label="Refresh leases"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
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
					? 'Leases could not be refreshed. Showing the last successful list.'
					: 'Leases could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={(row) => row.key}
			getRowLabel={(row) => row.hostname || row.ip}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '22%',
				address: '22%',
				client: '24%',
				type: '13%',
				expires: '12%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search names, addresses or client IDs…"
			fullWidthSearch
			emptyMessage="No client has an address from this node and nothing is reserved."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			{hostname}
			lease={editing}
			preset={editor.preset}
			ranges={ranges.current}
			switches={list}
			{objects}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete {hostname} row={deleting} onClose={() => (deleting = null)} onDone={refresh} />
{/if}
