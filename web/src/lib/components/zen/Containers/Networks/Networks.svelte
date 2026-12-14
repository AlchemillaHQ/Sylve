<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getContainers } from '$lib/api/container/container';
	import { deleteContainerNetwork, getContainerNetworks } from '$lib/api/container/resources';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ContainerListItem, ContainerNetwork } from '$lib/types/container/container';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import ServiceNotice from '../../Shares/iSCSI/ServiceNotice.svelte';
	import { count } from '../Images/images';
	import Create from './Create.svelte';
	import { usedBy, usedByReason } from '../containers';
	import UsedBy from '../UsedBy.svelte';
	import { membersOf, rangeLabel, recallNetworks, rememberNetworks, switchOf } from './networks';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'create' } | { kind: 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recallNetworks(host);
	const lifetime = new AbortController();

	let networks = $state.raw<ContainerNetwork[] | null>(remembered?.networks ?? null);
	let containers = $state.raw<ContainerListItem[]>(remembered?.containers ?? []);
	let switches = $state.raw<SwitchList | null>(remembered?.switches ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('containers'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let current = $derived(
		dialog?.kind === 'delete'
			? (networks?.find((network) => network.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, all, network] = await Promise.all([
				getContainerNetworks(host).catch(() => null),
				getContainers(host, lifetime.signal).catch(() => null),
				getSwitches(host).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (Array.isArray(all)) containers = all;
			if (isSwitchList(network)) switches = network;
			failed = !list;
			if (list) networks = list;
			if (networks) rememberNetworks(host, { networks, containers, switches });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	function deleteBlock(network: ContainerNetwork): string {
		if (!canModify) return 'You can’t change container networks';
		return usedByReason(usedBy(membersOf(network, containers), hostname), 'network');
	}

	async function remove(network: ContainerNetwork): Promise<Outcome> {
		const result = await deleteContainerNetwork(network.id, host).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted ${network.name}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		const problem = describeContainerError(result);
		return { error: problem.title, detail: problem.detail };
	}

	const helper = createColumnHelper<DataTableFeatures, ContainerNetwork>();
	const columns = helper.columns([
		helper.accessor((network) => `${network.name} ${network.bridge}`, {
			id: 'name',
			header: 'Network',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor(
			(network) => (network.switchId === null ? 'NAT' : (switchOf(network, switches)?.name ?? '')),
			{
				id: 'connection',
				header: 'Connection',
				cell: ({ row }) => renderSnippet(connectionCell, row.original)
			}
		),
		helper.accessor((network) => `${network.subnet} ${network.gateway}`, {
			id: 'subnet',
			header: 'Subnet',
			cell: ({ row }) => renderSnippet(subnetCell, row.original)
		}),
		helper.accessor((network) => rangeLabel(network), {
			id: 'range',
			header: 'Addresses',
			cell: ({ row }) => renderSnippet(rangeCell, row.original)
		}),
		helper.accessor(
			(network) =>
				usedBy(membersOf(network, containers), hostname)
					.map((user) => user.label)
					.join(' '),
			{
				id: 'used',
				header: 'Used By',
				cell: ({ row }) => renderSnippet(usedCell, row.original)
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

{#snippet nameCell(network: ContainerNetwork)}
	{@const stack = containers.some((container) => container.stack === network.name)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-1.5">
			<span class="truncate font-medium" title={network.name}>{network.name}</span>
			{#if network.name === 'default'}
				<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5">Default</span>
			{:else if stack}
				<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5">Stack</span>
			{/if}
		</span>
		<span class="text-muted-foreground truncate font-mono text-xs" title={network.bridge}>
			{network.bridge}
		</span>
	</div>
{/snippet}

{#snippet connectionCell(network: ContainerNetwork)}
	{#if network.switchId === null}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">NAT</span>
			<span class="text-muted-foreground truncate text-xs">Through the node</span>
		</div>
	{:else}
		{@const entry = switchOf(network, switches)}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">{entry?.name ?? 'Missing Switch'}</span>
			<span class="text-muted-foreground truncate text-xs">
				{network.switchType === 'manual' ? 'Manual switch' : 'Standard switch'}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet subnetCell(network: ContainerNetwork)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-sm">{network.subnet}</span>
		<span class="text-muted-foreground truncate text-xs">
			Gateway <span class="font-mono">{network.gateway}</span>
		</span>
	</div>
{/snippet}

{#snippet rangeCell(network: ContainerNetwork)}
	{@const range = rangeLabel(network)}
	{#if range}
		<span class="font-mono text-sm whitespace-nowrap">{range}</span>
	{:else}
		<span class="text-muted-foreground">Whole Subnet</span>
	{/if}
{/snippet}

{#snippet usedCell(network: ContainerNetwork)}
	<UsedBy users={usedBy(membersOf(network, containers), hostname)} />
{/snippet}

{#snippet rowActions(network: ContainerNetwork)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {network.name}"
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
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(network)}
					onSelect={() => (dialog = { kind: 'delete', id: network.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, ContainerNetwork>)}
	{@const network = row.original}
	{@const total = membersOf(network, containers).length}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(network)}
			<p class="text-muted-foreground truncate text-xs">
				{[
					network.switchId === null ? 'NAT' : (switchOf(network, switches)?.name ?? 'Switch'),
					network.subnet,
					total ? count(total, 'container', 'containers') : 'Unused'
				].join(' · ')}
			</p>
		</div>
		{@render rowActions(network)}
	</div>
{/snippet}

<svelte:head><title>Networks · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--network] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Containers</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Networks</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if serviceOn}
				<BlockedButton
					label="New Network"
					icon="icon-[lucide--plus]"
					reason={networks === null
						? 'Loading…'
						: canModify
							? ''
							: 'You can’t change container networks'}
					onclick={() => (dialog = { kind: 'create' })}
				/>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh networks"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if !serviceOn}
		<ServiceNotice message="Containers are off on this node." />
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
				<p class="min-w-0 flex-1">The networks couldn’t be loaded.</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}
		<DataTable
			data={networks ?? []}
			{columns}
			getRowId={(network) => String(network.id)}
			getRowLabel={(network) => network.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				connection: '11rem',
				subnet: '11rem',
				range: '15rem',
				used: '14rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={networks === null && !failed}
			searchPlaceholder="Search networks, subnets or containers…"
			fullWidthSearch
			emptyMessage="There are no container networks yet. Sylve makes the default one when the first container needs it."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create' && networks}
	<Create
		hostname={host}
		{networks}
		{switches}
		onClose={() => (dialog = null)}
		onCreated={() => void load()}
	/>
{:else if dialog?.kind === 'delete' && current}
	{@const network = current}
	<Confirm
		title="Delete {network.name}?"
		icon="icon-[lucide--trash-2]"
		action="Delete Network"
		busy="Deleting…"
		destructive
		onConfirm={() => remove(network)}
		onClose={() => (dialog = null)}
	>
		<span class="block">
			<span class="text-foreground font-semibold break-all">{network.name}</span>
			({network.subnet}) is deleted{network.switchId === null ? ', along with its bridge' : ''}.
		</span>
		{#if network.name === 'default'}
			<span class="block">Sylve makes it again when a container needs it.</span>
		{:else if network.switchId !== null}
			<span class="block">The switch itself is kept.</span>
		{/if}
	</Confirm>
{/if}
