<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { page } from '$app/state';
	import { storage } from '$lib';
	import { getJailsResult } from '$lib/api/jail/jail';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getHostInterfaceL3, getHostInterfaceL3Pending } from '$lib/api/network/ifaceL3';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import { getVMsResult } from '$lib/api/vm/vm';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { isHostInterfaceL3List } from '$lib/types/network/ifaceL3';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { APIRequestError, isAPIResponse, updateCache } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { inUseReason, usageChips, usageName, type Chip } from '../switches';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';
	import {
		familySummary,
		hostInterfaceName,
		portChips,
		switchConnection,
		vlanSummary,
		type Context,
		type FamilySummary,
		type Item,
		type StandardData
	} from './standard';

	let { data }: { data: StandardData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const CHIPS = 2;
	let initialFailure = $state({
		switches: !isSwitchList(initial.switches),
		interfaces: !Array.isArray(initial.interfaces)
	});

	const switches = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getSwitches(node, requestSignal);
			requestSignal.throwIfAborted();
			if (!isSwitchList(result)) throw new APIRequestError(result);
			initialFailure.switches = false;
			void updateCache('network-switches', result, node);
			return result;
		},
		{
			initialValue: isSwitchList(initial.switches) ? initial.switches : emptySwitchList(),
			lazy: initial.fresh.switches
		}
	);
	const interfaces = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getInterfaces({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure.interfaces = false;
			void updateCache('network-interfaces', result, node);
			return result;
		},
		{
			initialValue: Array.isArray(initial.interfaces) ? initial.interfaces : [],
			lazy: initial.fresh.interfaces
		}
	);

	let context = $state<Context>({
		owners: { switches: null, vms: [], jails: [], wireguard: [] },
		objects: [],
		hostIP: [],
		pendingHostIP: []
	});
	let contextReady = $state(false);
	let interfacesReady = $derived(!initialFailure.interfaces && !interfaces.error);
	let failed = $derived(initialFailure.switches || Boolean(switches.error) || !interfacesReady);
	let loading = $derived(switches.loading || interfaces.loading);
	let byName = $derived(new Map(interfaces.current.map((iface) => [iface.name, iface])));
	let objectsById = $derived(new Map(context.objects.map((object) => [object.id, object])));
	let host = $derived(page.url.hostname);
	let items = $derived(
		[...switches.current.standard]
			.sort((a, b) => a.name.localeCompare(b.name) || a.id - b.id)
			.map(
				(sw): Item => ({
					sw,
					bridge: byName.get(sw.bridgeName) ?? null,
					ports: portChips(sw, byName, context.owners)
				})
			)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let deleting = $state<Item | null>(null);
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : items.find((item) => item.sw.id === editor?.id)
	);
	let editorSession = 0;

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	function connection(item: Item): string {
		return switchConnection(item.sw, byName, host);
	}

	async function loadContext() {
		const options = { hostname, signal: lifetime.signal };
		const [vms, jails, objects, hostIP, pending] = await Promise.all([
			getVMsResult(options).catch(() => null),
			getJailsResult(options).catch(() => null),
			getNetworkObjectsResult(options).catch(() => null),
			getHostInterfaceL3(options).catch(() => null),
			getHostInterfaceL3Pending(options).catch(() => null)
		]);
		if (lifetime.signal.aborted) return;
		context = {
			owners: {
				switches: null,
				vms: Array.isArray(vms) ? vms : [],
				jails: Array.isArray(jails) ? jails : [],
				wireguard: []
			},
			objects: Array.isArray(objects) ? objects : [],
			hostIP: isHostInterfaceL3List(hostIP) ? hostIP.rows.map((row) => row.interface) : [],
			pendingHostIP: Array.isArray(pending) ? pending.map((entry) => entry.interface) : []
		};
		contextReady = true;
	}

	function refresh() {
		if (!switches.loading) void switches.refetch();
		if (!interfaces.loading) void interfaces.refetch();
	}

	function reload() {
		refresh();
		void loadContext();
	}

	void loadContext();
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

	function searchText(item: Item): string {
		return [
			item.sw.name,
			item.sw.bridgeName,
			...item.sw.ports.map((port) => port.name),
			...item.ports.map((port) => port.label),
			...item.sw.addresses.map((address) => address.cidr),
			...item.sw.usedBy.map(usageName)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, Item>();
	const columns = helper.columns([
		helper.accessor((item) => item.sw.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((item) => item.sw.ports.length, {
			id: 'ports',
			header: 'Ports',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(portsCell, row.original)
		}),
		helper.display({
			id: 'addresses',
			header: 'Host Addresses',
			cell: ({ row }) => renderSnippet(addressesCell, row.original),
			enableSorting: false
		}),
		helper.accessor((item) => vlanSummary(item.sw).label, {
			id: 'vlan',
			header: 'VLANs',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(vlanCell, row.original)
		}),
		helper.accessor((item) => item.sw.usedBy.length, {
			id: 'usedBy',
			header: 'Used By',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(usedByCell, row.original)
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

{#snippet rowActions(item: Item)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {item.sw.name}"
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
				<MenuAction
					label={canModify ? 'Edit' : 'View Details'}
					icon={canModify ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					onSelect={() => openEditor(item.sw.id)}
				/>
				{#if canModify}
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={inUseReason(item.sw.usedBy)}
						onSelect={() => (deleting = item)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(item: Item)}
	{@const via = connection(item)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-1.5">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="{canModify ? 'Edit' : 'View'} {item.sw.name}"
				aria-haspopup="dialog"
				onclick={() => openEditor(item.sw.id)}
			>
				{item.sw.name}
			</button>
			{#if via}
				<Tooltip.Root delayDuration={500}>
					<Tooltip.Trigger
						type="button"
						class="focus-visible:ring-ring inline-flex shrink-0 cursor-help rounded-sm focus-visible:ring-2 focus-visible:outline-none"
					>
						<span
							class="icon-[lucide--plug-zap] size-3.5 text-amber-600 dark:text-amber-400"
							aria-hidden="true"
						></span>
						<span class="sr-only">You’re connected to Sylve through this switch</span>
					</Tooltip.Trigger>
					<Tooltip.Content side="top" sideOffset={6} class="max-w-64 text-left">
						You’re connected to Sylve through this switch ({via})
					</Tooltip.Content>
				</Tooltip.Root>
			{/if}
		</span>
		<span class="text-muted-foreground max-w-full truncate font-mono text-xs">
			{item.sw.bridgeName}
			{#if item.sw.private}
				<span class="font-sans">· Private</span>
			{/if}
			{#if !item.bridge && interfacesReady && !loading}
				<span class="font-sans text-amber-600 dark:text-amber-400">· not found</span>
			{/if}
		</span>
	</div>
{/snippet}

{#snippet chipList(label: string, entries: Chip[])}
	{@const rest = entries.slice(CHIPS)}
	<ul class="flex min-w-0 flex-wrap items-center gap-1" aria-label={label}>
		{#each entries.slice(0, CHIPS) as entry (entry.key)}
			<li
				class="bg-muted inline-flex max-w-44 min-w-0 items-center gap-1 rounded border px-1.5 py-0.5 text-xs"
				title="{entry.kind}: {entry.label}"
			>
				<span class="{entry.icon} text-muted-foreground size-3.5 shrink-0" aria-hidden="true"
				></span>
				<span class="sr-only">{entry.kind}:</span>
				<span class="truncate">{entry.label}</span>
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
							{#each rest.slice(0, 20) as entry (entry.key)}
								<li class="truncate">{entry.kind}: {entry.label}</li>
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
{/snippet}

{#snippet portsCell(item: Item)}
	{#if item.ports.length}
		{@render chipList('Ports', item.ports)}
	{:else}
		<span class="text-muted-foreground">No ports</span>
	{/if}
{/snippet}

{#snippet familyLine(label: string, summary: FamilySummary)}
	<span
		class="truncate"
		title="{label}: {[summary.main, ...summary.extra].join(', ')}{summary.detail
			? ` (${summary.detail})`
			: ''}"
	>
		<span class="sr-only">{label}:</span>
		<span class="font-mono">{summary.main}</span>
		{#if summary.extra.length}
			<span class="text-muted-foreground text-xs">+{summary.extra.length}</span>
		{/if}
		{#if summary.detail}
			<span class="text-muted-foreground text-xs">· {summary.detail}</span>
		{/if}
	</span>
{/snippet}

{#snippet addressesCell(item: Item)}
	{@const live = byName.get(hostInterfaceName(item.sw)) ?? null}
	{@const v4 = familySummary(item.sw, 4, live, objectsById)}
	{@const v6 = familySummary(item.sw, 6, live, objectsById)}
	{#if v4 || v6}
		<div class="grid grid-cols-[minmax(0,1fr)] gap-0.5">
			{#if v4}{@render familyLine('IPv4', v4)}{/if}
			{#if v6}{@render familyLine('IPv6', v6)}{/if}
		</div>
	{:else}
		<span class="text-muted-foreground">
			{item.sw.vlanFiltering && item.sw.hostVlan === null ? 'Layer 2 only' : '—'}
		</span>
	{/if}
{/snippet}

{#snippet vlanCell(item: Item)}
	{@const summary = vlanSummary(item.sw)}
	<span class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{summary.label}</span>
		{#if summary.detail}
			<span class="text-muted-foreground truncate text-xs" title={summary.detail}
				>{summary.detail}</span
			>
		{/if}
	</span>
{/snippet}

{#snippet usedByCell(item: Item)}
	{#if item.sw.usedBy.length}
		{@render chipList('Used by', usageChips(item.sw.usedBy))}
	{:else}
		<span class="text-muted-foreground">Not used</span>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Item>)}
	{@const item = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(item)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(item)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Host Addresses</dt>
			<dd class="mt-1">{@render addressesCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">VLANs</dt>
			<dd class="mt-1">{@render vlanCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Used By</dt>
			<dd class="mt-1">{@render usedByCell(item)}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Ports</dt>
			<dd class="mt-1">{@render portsCell(item)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Standard Switches · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--router-network] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Switches</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Standard</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Switch
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={reload}
				aria-label="Refresh switches"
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
				{items.length > 0
					? 'Switches could not be refreshed. Showing the last successful list.'
					: 'Switches could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || items.length > 0}
		<DataTable
			data={items}
			{columns}
			getRowId={(item) => String(item.sw.id)}
			getRowLabel={(item) => item.sw.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '17%',
				ports: '21%',
				addresses: '23%',
				vlan: '15%',
				usedBy: '24%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search switches, ports, addresses or usage…"
			fullWidthSearch
			emptyMessage="There are no standard switches on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			{hostname}
			sw={editing?.sw}
			switches={switches.current}
			interfaces={interfaces.current}
			{context}
			{contextReady}
			{host}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={reload}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete
		{hostname}
		sw={deleting.sw}
		connected={connection(deleting)}
		onClose={() => (deleting = null)}
		onDone={reload}
	/>
{/if}
