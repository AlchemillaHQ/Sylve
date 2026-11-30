<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getStaticRouteFIBs, getStaticRoutes, updateStaticRoute } from '$lib/api/network/route';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { StaticRoute } from '$lib/types/network/route';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import {
		APIRequestError,
		isAPIResponse,
		isRequestCancellation,
		updateCache
	} from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';
	import {
		interfaceChoices,
		isDefaultRoute,
		requestError,
		routeRequest,
		routeStatus,
		type RoutesData,
		type Status
	} from './routes';

	let { data }: { data: RoutesData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(!Array.isArray(initial.routes));

	const routes = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getStaticRoutes({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure = false;
			return result;
		},
		{
			initialValue: Array.isArray(initial.routes) ? initial.routes : [],
			lazy: initial.fresh.routes
		}
	);
	const interfaces = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getInterfaces({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			void updateCache('network-interfaces', result, node);
			return result;
		},
		{
			initialValue: Array.isArray(initial.interfaces) ? initial.interfaces : [],
			lazy: initial.fresh.interfaces
		}
	);
	const switches = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getSwitches(node, requestSignal);
			requestSignal.throwIfAborted();
			if (!isSwitchList(result)) throw new APIRequestError(result);
			void updateCache('network-switches', result, node);
			return result;
		},
		{
			initialValue: isSwitchList(initial.switches) ? initial.switches : emptySwitchList(),
			lazy: initial.fresh.switches
		}
	);

	let objects = $state<NetworkObject[]>([]);
	let fibs = $state(1);
	let failed = $derived(initialFailure || Boolean(routes.error));
	let loading = $derived(routes.loading || interfaces.loading || switches.loading);
	let objectsById = $derived(new Map(objects.map((object) => [object.id, object])));
	let labels = $derived(
		new Map(
			interfaceChoices(interfaces.current, switches.current, []).map((choice) => [
				choice.value,
				choice.label
			])
		)
	);
	let rows = $derived(
		[...routes.current].sort((a, b) => a.name.localeCompare(b.name) || a.id - b.id)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let toggling = new SvelteSet<number>();
	let deleting = $state<StaticRoute | null>(null);
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : rows.find((route) => route.id === editor?.id)
	);
	let editorSession = 0;

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	async function loadContext() {
		const options = { hostname, signal: lifetime.signal };
		const [objectList, fibCount] = await Promise.all([
			getNetworkObjectsResult(options).catch(() => null),
			getStaticRouteFIBs(options).catch(() => null)
		]);
		if (lifetime.signal.aborted) return;
		if (Array.isArray(objectList)) objects = objectList;
		if (typeof fibCount === 'number') fibs = fibCount;
	}

	function refresh() {
		if (!routes.loading) void routes.refetch();
		if (!interfaces.loading) void interfaces.refetch();
		if (!switches.loading) void switches.refetch();
	}

	function reload() {
		refresh();
		void loadContext();
	}

	async function toggle(route: StaticRoute) {
		if (toggling.has(route.id)) return;
		toggling.add(route.id);
		const enabled = !route.enabled;
		const fallback = enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.';
		try {
			const response = await updateStaticRoute(route.id, routeRequest(route, enabled), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${route.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) toggling.delete(route.id);
		}
		refresh();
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

	function nextHopText(route: StaticRoute): string {
		return route.nextHopMode === 'gateway'
			? `${route.gateway}${route.gatewayZone ? `%${route.gatewayZone}` : ''}`
			: route.interface;
	}

	function searchText(route: StaticRoute): string {
		return [
			route.name,
			route.description,
			route.destination,
			nextHopText(route),
			labels.get(route.interface) ?? '',
			objectsById.get(route.destinationObjId ?? 0)?.name ?? '',
			objectsById.get(route.gatewayObjId ?? 0)?.name ?? ''
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, StaticRoute>();
	const columns = helper.columns([
		helper.accessor((route) => route.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((route) => route.destination, {
			id: 'destination',
			header: 'Destination',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(destinationCell, row.original)
		}),
		helper.accessor(nextHopText, {
			id: 'nextHop',
			header: 'Next Hop',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nextHopCell, row.original)
		}),
		helper.accessor((route) => route.fib, {
			id: 'fib',
			header: 'FIB',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(fibCell, row.original)
		}),
		helper.accessor((route) => routeStatus(route).label, {
			id: 'status',
			header: 'Status',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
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

{#snippet rowActions(route: StaticRoute)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {route.name}"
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
					onSelect={() => openEditor(route.id)}
				/>
				{#if canModify}
					<MenuAction
						label={route.enabled ? 'Disable' : 'Enable'}
						icon={route.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
						blocked={toggling.has(route.id) ? 'It’s being changed' : ''}
						onSelect={() => void toggle(route)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={toggling.has(route.id) ? 'It’s being changed' : ''}
						onSelect={() => (deleting = route)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(route: StaticRoute)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} {route.name}"
			aria-haspopup="dialog"
			onclick={() => openEditor(route.id)}
		>
			{route.name}
		</button>
		{#if route.description}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={route.description}>
				{route.description}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet destinationCell(route: StaticRoute)}
	{@const object = objectsById.get(route.destinationObjId ?? 0)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-sm" title={route.destination}>{route.destination}</span>
		<span class="text-muted-foreground truncate text-xs">
			{[
				isDefaultRoute(route)
					? 'Default route'
					: route.destinationType === 'host'
						? 'Host'
						: 'Network',
				object?.name
			]
				.filter(Boolean)
				.join(' · ')}
		</span>
	</div>
{/snippet}

{#snippet nextHopCell(route: StaticRoute)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if route.nextHopMode === 'gateway'}
			{@const object = objectsById.get(route.gatewayObjId ?? 0)}
			<span class="truncate font-mono text-sm" title={nextHopText(route)}>
				{route.gateway}{#if route.gatewayZone}<span class="text-muted-foreground"
						>%{route.gatewayZone}</span
					>{/if}
			</span>
			<span class="text-muted-foreground truncate text-xs">
				{object ? `Gateway · ${object.name}` : 'Gateway'}
			</span>
		{:else}
			{@const label = labels.get(route.interface)}
			{#if label && label !== route.interface}
				<span class="truncate text-sm">{label}</span>
				<span class="text-muted-foreground truncate font-mono text-xs">{route.interface}</span>
			{:else}
				<span class="truncate font-mono text-sm">{route.interface}</span>
				<span class="text-muted-foreground truncate text-xs">Interface</span>
			{/if}
		{/if}
	</div>
{/snippet}

{#snippet fibCell(route: StaticRoute)}
	<span class="tabular-nums">{route.fib}</span>
{/snippet}

{#snippet dot(tone: Status['tone'])}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'warning'
				? 'bg-amber-500'
				: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet statusCell(route: StaticRoute)}
	{@const state = routeStatus(route)}
	<span class="flex min-w-0 items-center gap-2">
		{@render dot(state.tone)}
		{#if state.tone === 'warning'}
			<Tooltip.Root delayDuration={500}>
				<Tooltip.Trigger
					type="button"
					class="focus-visible:ring-ring cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
				>
					{state.label}<span class="sr-only">: {state.detail}</span>
				</Tooltip.Trigger>
				<Tooltip.Content side="top" sideOffset={6} class="max-w-72 text-left break-words">
					{state.detail}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			<span class="truncate" title={state.detail || undefined}>{state.label}</span>
		{/if}
	</span>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, StaticRoute>)}
	{@const route = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(route)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(route)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Destination</dt>
			<dd class="mt-1">{@render destinationCell(route)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Next Hop</dt>
			<dd class="mt-1">{@render nextHopCell(route)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">FIB</dt>
			<dd class="mt-1">{@render fibCell(route)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(route)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Routes · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--routes] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Network</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Routes</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Route
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={reload}
				aria-label="Refresh routes"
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
					? 'Routes could not be refreshed. Showing the last successful list.'
					: 'Routes could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={(route) => String(route.id)}
			getRowLabel={(route) => route.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '24%',
				destination: '22%',
				nextHop: '26%',
				fib: '7%',
				status: '15%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search names, destinations or next hops…"
			fullWidthSearch
			emptyMessage="There are no static routes on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			{hostname}
			route={editing}
			interfaces={interfaces.current}
			switches={switches.current}
			{objects}
			{fibs}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete {hostname} route={deleting} onClose={() => (deleting = null)} onDone={refresh} />
{/if}
