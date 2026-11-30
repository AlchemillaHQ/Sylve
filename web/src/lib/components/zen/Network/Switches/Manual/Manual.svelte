<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getJailsResult } from '$lib/api/jail/jail';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import { getVMsResult } from '$lib/api/vm/vm';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { APIRequestError, isAPIResponse, updateCache } from '$lib/utils/http';
	import { cn } from '$lib/utils.js';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import type { Owners } from '../../Interfaces/interfaces';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';
	import {
		bridgeMembers,
		freeBridges,
		vlanState,
		type Item,
		type ManualData,
		type Member,
		type VLANState
	} from './manual';
	import { inUseReason, usageChips, usageName } from '../switches';

	let { data }: { data: ManualData } = $props();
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

	let owners = $state<Owners>({ switches: null, vms: [], jails: [], wireguard: [] });
	let interfacesReady = $derived(!initialFailure.interfaces && !interfaces.error);
	let failed = $derived(initialFailure.switches || Boolean(switches.error) || !interfacesReady);
	let loading = $derived(switches.loading || interfaces.loading);
	let byName = $derived(new Map(interfaces.current.map((iface) => [iface.name, iface])));
	let items = $derived(
		[...switches.current.manual]
			.sort((a, b) => a.name.localeCompare(b.name) || a.id - b.id)
			.map(
				(sw): Item => ({
					sw,
					bridge: byName.get(sw.bridge) ?? null,
					members: membersOf(sw.bridge) ?? []
				})
			)
	);
	let free = $derived(freeBridges(interfaces.current, switches.current));
	let taken = $derived([
		...switches.current.manual.map((sw) => sw.name),
		...switches.current.standard.map((sw) => sw.name)
	]);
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

	function membersOf(bridge: string): Member[] | null {
		const iface = byName.get(bridge);
		return iface ? bridgeMembers(iface, byName, owners) : null;
	}

	async function loadGuests() {
		const options = { hostname, signal: lifetime.signal };
		const [vms, jails] = await Promise.all([
			getVMsResult(options).catch(() => null),
			getJailsResult(options).catch(() => null)
		]);
		if (lifetime.signal.aborted) return;
		owners = {
			switches: null,
			vms: Array.isArray(vms) ? vms : [],
			jails: Array.isArray(jails) ? jails : [],
			wireguard: []
		};
	}

	function refresh() {
		if (!switches.loading) void switches.refetch();
		if (!interfaces.loading) void interfaces.refetch();
	}

	void loadGuests();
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
			item.sw.bridge,
			...item.members.flatMap((member) => [member.key, member.label]),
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
		helper.accessor((item) => item.members.length, {
			id: 'members',
			header: 'Members',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(membersCell, row.original)
		}),
		helper.accessor((item) => vlanState(item).label, {
			id: 'vlan',
			header: 'VLAN Filtering',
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
	{@const used = inUseReason(item.sw.usedBy)}
	{@const editable = canModify && !used}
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
					label={editable ? 'Edit' : 'View Details'}
					icon={editable ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					onSelect={() => openEditor(item.sw.id)}
				/>
				{#if canModify}
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={used}
						onSelect={() => (deleting = item)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(item: Item)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify && !inUseReason(item.sw.usedBy) ? 'Edit' : 'View'} {item.sw.name}"
			aria-haspopup="dialog"
			onclick={() => openEditor(item.sw.id)}
		>
			{item.sw.name}
		</button>
		<span class="text-muted-foreground max-w-full truncate font-mono text-xs">
			{item.sw.bridge}
			{#if !item.bridge && interfacesReady && !loading}
				<span class="font-sans text-amber-600 dark:text-amber-400">· not found</span>
			{/if}
		</span>
	</div>
{/snippet}

{#snippet chipList(label: string, entries: Member[])}
	{@const rest = entries.slice(CHIPS)}
	<ul class="flex min-w-0 flex-wrap items-center gap-1" aria-label={label}>
		{#each entries.slice(0, CHIPS) as entry (entry.key)}
			<li
				class="bg-muted inline-flex max-w-40 min-w-0 items-center gap-1 rounded border px-1.5 py-0.5 text-xs"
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

{#snippet membersCell(item: Item)}
	{#if !item.bridge}
		<span class="text-muted-foreground">—</span>
	{:else if item.members.length}
		{@render chipList('Members', item.members)}
	{:else}
		<span class="text-muted-foreground">No members</span>
	{/if}
{/snippet}

{#snippet dot(tone: VLANState['tone'])}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'warning'
				? 'bg-amber-500'
				: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet vlanCell(item: Item)}
	{@const state = vlanState(item)}
	<span class="flex min-w-0 items-start gap-2">
		<span class="mt-1.5 flex shrink-0">{@render dot(state.tone)}</span>
		<span class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
			{#if state.tone === 'warning'}
				<Tooltip.Root delayDuration={500}>
					<Tooltip.Trigger
						type="button"
						class="focus-visible:ring-ring cursor-help justify-self-start rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
					>
						{state.label}<span class="sr-only">: {state.detail}</span>
					</Tooltip.Trigger>
					<Tooltip.Content side="top" sideOffset={6} class="max-w-72 text-left break-words">
						{state.detail}
					</Tooltip.Content>
				</Tooltip.Root>
			{:else}
				<span class="truncate">{state.label}</span>
				{#if state.detail}
					<span class="text-muted-foreground truncate text-xs">{state.detail}</span>
				{/if}
			{/if}
		</span>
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
		<div class="min-w-0">
			<dt class="text-muted-foreground">VLAN Filtering</dt>
			<dd class="mt-1">{@render vlanCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Used By</dt>
			<dd class="mt-1">{@render usedByCell(item)}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Members</dt>
			<dd class="mt-1">{@render membersCell(item)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Manual Switches · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[streamline-sharp--router-wifi-network-solid] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Switches</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Manual</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				{#if free.length}
					<Button class="h-9 gap-2" onclick={() => openEditor()}>
						<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Switch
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
							<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Switch
							<span class="sr-only">: There are no unused bridges on this node</span>
						</Tooltip.Trigger>
						<Tooltip.Content side="bottom" sideOffset={6} class="max-w-64 text-left">
							There are no unused bridges on this node. Create one on the host first.
						</Tooltip.Content>
					</Tooltip.Root>
				{/if}
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => {
					refresh();
					void loadGuests();
				}}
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
				name: '22%',
				members: '30%',
				vlan: '17%',
				usedBy: '31%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search switches, bridges, members or usage…"
			fullWidthSearch
			emptyMessage="There are no manual switches on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			{hostname}
			item={editing}
			bridges={editing
				? freeBridges(interfaces.current, switches.current, editing.sw.bridge)
				: free}
			{taken}
			{membersOf}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete {hostname} sw={deleting.sw} onClose={() => (deleting = null)} onDone={refresh} />
{/if}
