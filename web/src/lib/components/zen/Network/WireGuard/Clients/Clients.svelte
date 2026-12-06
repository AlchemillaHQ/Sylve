<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getStaticRouteFIBs } from '$lib/api/network/route';
	import { getWireGuardClients, wireGuardClients } from '$lib/api/network/wireguard';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { WireGuardClient } from '$lib/types/network/wireguard';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { errorCode } from '../../../Shares/shared';
	import { inUseReason } from '../../Switches/switches';
	import Remove from '../Remove.svelte';
	import { SERVICE_OFF } from '../Server/server';
	import { clientStatus, NOT_FOUND, requestError, type ClientsData } from './clients';
	import Editor from './Editor.svelte';

	let { data }: { data: ClientsData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let result = $state.raw<WireGuardClient[] | APIResponse>(initial.clients);
	let clients = $state.raw<WireGuardClient[]>(
		Array.isArray(initial.clients) ? initial.clients : []
	);
	let fibs = $state(1);
	let loading = $state(false);
	let busy = new SvelteSet<number>();
	let editor = $state<{ session: number; client?: WireGuardClient } | null>(null);
	let removing = $state.raw<WireGuardClient | null>(null);
	let session = 0;

	let code = $derived(isAPIResponse(result) ? errorCode(result) : '');
	let serviceOff = $derived(code === SERVICE_OFF);
	let failed = $derived(isAPIResponse(result) && !serviceOff);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const next = await getWireGuardClients({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			result = next;
			if (Array.isArray(next)) clients = next;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			result = { status: 'error', message: 'wireguard_clients_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	onMount(async () => {
		const count = await getStaticRouteFIBs({ hostname, signal: lifetime.signal }).catch(() => null);
		if (!lifetime.signal.aborted && typeof count === 'number') fibs = count;
	});

	const interval = useInterval(() => (storage.idle ? 30_000 : 5_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	async function toggle(client: WireGuardClient) {
		if (busy.has(client.id)) return;
		busy.add(client.id);
		const enabled = !client.enabled;
		const fallback = enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.';
		try {
			const response = await wireGuardClients.setEnabled(client.id, enabled, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${client.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
			await load();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			busy.delete(client.id);
		}
	}

	function openEditor(client?: WireGuardClient) {
		editor = { session: ++session, client };
	}

	const helper = createColumnHelper<DataTableFeatures, WireGuardClient>();
	const columns = helper.columns([
		helper.accessor('name', {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((client) => `${client.endpointHost}:${client.endpointPort}`, {
			id: 'endpoint',
			header: 'Remote',
			cell: ({ row }) => renderSnippet(endpointCell, row.original)
		}),
		helper.accessor((client) => client.addresses.join(' '), {
			id: 'addresses',
			header: 'Addresses',
			cell: ({ row }) => renderSnippet(networksCell, row.original.addresses)
		}),
		helper.accessor((client) => client.allowedIPs.join(' '), {
			id: 'allowed',
			header: 'Allowed IPs',
			cell: ({ row }) => renderSnippet(allowedCell, row.original)
		}),
		helper.accessor((client) => client.rx + client.tx, {
			id: 'transfer',
			header: 'Transfer',
			sortDescFirst: true,
			cell: ({ row }) => renderSnippet(transferCell, row.original)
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

{#snippet dot(tone: 'good' | 'idle' | 'bad' | 'off')}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'idle'
				? 'bg-amber-500'
				: tone === 'bad'
					? 'bg-destructive'
					: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet nameCell(client: WireGuardClient)}
	{@const status = clientStatus(client)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-baseline">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="{canModify ? 'Edit' : 'View'} {client.name}"
				aria-haspopup="dialog"
				onclick={() => openEditor(client)}
			>
				{client.name}
			</button>
			<span class="text-muted-foreground shrink-0 font-mono text-xs">&nbsp;(wgc{client.id})</span>
		</span>
		<span class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs">
			{@render dot(status.tone)}
			<span class="truncate">{status.label}</span>
		</span>
	</div>
{/snippet}

{#snippet endpointCell(client: WireGuardClient)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-xs" title="{client.endpointHost}:{client.endpointPort}">
			{client.endpointHost.includes(':')
				? `[${client.endpointHost}]`
				: client.endpointHost}:{client.endpointPort}
		</span>
	</div>
{/snippet}

{#snippet networksCell(values: string[])}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each values as value (value)}
			<span class="truncate font-mono text-xs" title={value}>{value}</span>
		{/each}
	</div>
{/snippet}

{#snippet allowedCell(client: WireGuardClient)}
	<div class="grid grid-cols-[minmax(0,1fr)] gap-0.5">
		{@render networksCell(client.allowedIPs)}
		{#if !client.routeAllowedIPs}
			<span class="text-muted-foreground text-xs">No routes added</span>
		{:else if client.fib > 0}
			<span class="text-muted-foreground text-xs">Routes in FIB {client.fib}</span>
		{/if}
	</div>
{/snippet}

{#snippet transferCell(client: WireGuardClient)}
	<div class="grid text-xs tabular-nums">
		<span title="Received from {client.name}"
			>↓ {formatBytesBinary(client.rx, { fallback: '0 B' })}</span
		>
		<span class="text-muted-foreground" title="Sent to {client.name}"
			>↑ {formatBytesBinary(client.tx, { fallback: '0 B' })}</span
		>
	</div>
{/snippet}

{#snippet rowActions(client: WireGuardClient)}
	{@const changing = busy.has(client.id) ? 'It’s being changed' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {client.name}"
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
					if (editor || removing) event.preventDefault();
				}}
			>
				<MenuAction
					label={canModify ? 'Edit' : 'View Details'}
					icon={canModify ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					blocked={changing}
					onSelect={() => openEditor(client)}
				/>
				{#if canModify}
					<MenuAction
						label={client.enabled ? 'Disable' : 'Enable'}
						icon={client.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
						blocked={changing}
						onSelect={() => void toggle(client)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={changing || inUseReason(client.usedBy ?? [])}
						onSelect={() => (removing = client)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, WireGuardClient>)}
	{@const client = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(client)}
			<p class="text-muted-foreground truncate font-mono text-xs">
				{client.endpointHost}:{client.endpointPort}
			</p>
		</div>
		{@render rowActions(client)}
	</div>
{/snippet}

<svelte:head><title>WireGuard Clients · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[simple-icons--wireguard] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">WireGuard</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Clients</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify && !serviceOff}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Client
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh WireGuard clients"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if serviceOff}
		<ServiceNotice message="WireGuard is off on this node." />
	{:else}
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
					{clients.length
						? 'The clients could not be refreshed. Showing the last loaded state.'
						: 'The clients could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
					>Try Again</Button
				>
			</div>
		{/if}
		<DataTable
			data={clients}
			{columns}
			getRowId={(client) => String(client.id)}
			getRowLabel={(client) => client.name}
			getRowClass={(client) =>
				client.enabled ? undefined : '[&>td:not(:first-child):not(:last-child)]:opacity-60'}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ transfer: '8rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search client names, hosts or networks…"
			fullWidthSearch
			emptyMessage="No clients yet. Add one for each remote WireGuard server this node connects to."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor}
	{#key editor.session}
		<Editor
			{hostname}
			client={editor.client}
			{clients}
			{fibs}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={() => void load()}
		/>
	{/key}
{/if}

{#if removing}
	{@const client = removing}
	<Remove
		{hostname}
		title="Delete Client"
		subject={client.name}
		effect={client.enabled
			? 'Its tunnel closes, and routes through it go away.'
			: 'It’s disabled, so nothing that’s connected changes.'}
		action={(options) => wireGuardClients.remove(client.id, options)}
		missing={NOT_FOUND}
		done="{client.name} deleted"
		describeError={requestError}
		onClose={() => (removing = null)}
		onDone={() => void load()}
	/>
{/if}
