<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { JailNetwork } from '$lib/types/jail/jail';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import { asResult } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onDestroy, onMount } from 'svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import { switchChoices } from '../../Create/create';
	import { editBlock, isRunning } from '../../jails';
	import { getJailPage } from '../context';
	import Edit from './Edit.svelte';
	import {
		addressOf,
		attachmentKind,
		attachmentLabel,
		filters,
		hostInterface,
		macOf,
		vlanText,
		type Address
	} from './network';
	import Remove from './Remove.svelte';
	import Share from './Share.svelte';

	const page = getJailPage();
	const { hostname, ctId } = page;
	const path = `/jail/${ctId}`;
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));
	const lifetime = new AbortController();

	let switches = $state.raw<SwitchList | null>(null);
	let objects = $state.raw<NetworkObject[]>([]);
	let adding = $state(false);
	let editing = $state.raw<JailNetwork | null>(null);
	let removing = $state.raw<JailNetwork | null>(null);
	let sharing = $state.raw<{ ipv4: boolean; ipv6: boolean } | null>(null);

	let jail = $derived(page.jail);
	let live = $derived(page.live ?? undefined);
	let inherited = $derived(Boolean(jail?.inheritIPv4 || jail?.inheritIPv6));
	let running = $derived(isRunning(live));
	let baseBlock = $derived(editBlock(live, allowed('Guest.Config.Network', path)));
	let block = $derived(baseBlock || (running ? 'Stop the jail first' : ''));
	let choices = $derived(
		switchChoices(switches, (name) => allowed('Network.Use', `/switch/${name}`))
	);
	let addBlock = $derived(
		block ||
			(inherited ? 'It shares the host network. Stop sharing it first.' : '') ||
			(!hostAdmin && choices.every((choice) => choice.blocked) ? 'You can’t use any network' : '')
	);
	let shareBlock = $derived(hostAdmin ? block : 'Only host administrators can change this');
	let filtering = $derived(Boolean(jail?.networks.some((entry) => filters(entry, switches))));

	async function loadSwitches() {
		const result = await asResult(getSwitches(hostname));
		if (lifetime.signal.aborted) return;
		if (isSwitchList(result)) switches = result;
	}

	async function loadObjects() {
		const result = await hostDetail(
			hostname,
			() => asResult(getNetworkObjectsResult({ hostname, signal: lifetime.signal })),
			[]
		);
		if (lifetime.signal.aborted) return;
		if (Array.isArray(result)) objects = result;
	}

	void loadSwitches().catch(() => undefined);
	void loadObjects().catch(() => undefined);
	onMount(() => {
		const toolbar = page.setToolbar(addButton);
		const refresh = page.onRefresh(() => Promise.all([loadSwitches(), loadObjects()]));
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	function saved() {
		void page.refresh();
		void loadObjects().catch(() => undefined);
	}

	function rowBlock(network: JailNetwork): string {
		if (baseBlock) return baseBlock;
		if (hostInterface(network)) {
			if (running) return 'Stop the jail first';
			if (!hostAdmin) return 'Only host administrators can change host interfaces';
		}
		return '';
	}

	const helper = createColumnHelper<DataTableFeatures, JailNetwork>();
	const all = helper.columns([
		helper.accessor((network) => network.name, {
			id: 'name',
			header: 'Network',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((network) => addressOf(network, 4).label, {
			id: 'ipv4',
			header: 'IPv4',
			cell: ({ row }) => renderSnippet(addressCell, addressOf(row.original, 4))
		}),
		helper.accessor((network) => addressOf(network, 6).label, {
			id: 'ipv6',
			header: 'IPv6',
			cell: ({ row }) => renderSnippet(addressCell, addressOf(row.original, 6))
		}),
		helper.accessor((network) => vlanText(network), {
			id: 'vlan',
			header: 'VLAN'
		}),
		helper.accessor((network) => macOf(network).name || macOf(network).address, {
			id: 'mac',
			header: 'MAC Address',
			cell: ({ row }) => renderSnippet(macCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
	let columns = $derived(all.filter((column) => column.id !== 'vlan' || filtering));
</script>

{#snippet addButton()}
	{@const blocked = addBlock}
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
							<span class="icon-[lucide--plus] text-muted-foreground size-4" aria-hidden="true"
							></span>
							Add Network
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
				onclick={() => (adding = true)}
			>
				<span class="icon-[lucide--plus] text-muted-foreground size-4" aria-hidden="true"></span>
				Add Network
			</button>
		{/if}
	</div>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(network: JailNetwork)}
	<div class="flex min-w-0 items-center gap-2.5">
		<span
			class="{hostInterface(network)
				? 'icon-[lucide--ethernet-port]'
				: 'icon-[lucide--network]'} text-muted-foreground size-4 shrink-0"
			aria-hidden="true"
		></span>
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
			<span class="flex min-w-0 items-center gap-2">
				<span class="truncate font-medium">{network.name}</span>
				{#if network.defaultGateway}
					<span
						class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
						>Default Route</span
					>
				{/if}
			</span>
			<span class="text-muted-foreground truncate text-xs">
				{attachmentLabel(network)} · {attachmentKind(network)}
			</span>
		</div>
	</div>
{/snippet}

{#snippet addressCell(address: Address)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span
			class="truncate {address.mode === 'static'
				? 'font-mono text-xs leading-5'
				: ''} {address.mode === 'off' ? 'text-muted-foreground' : ''}">{address.label}</span
		>
		{#if address.detail}
			<span class="text-muted-foreground truncate font-mono text-xs">{address.detail}</span>
		{/if}
	</div>
{/snippet}

{#snippet macCell(network: JailNetwork)}
	{@const mac = macOf(network)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		{#if hostInterface(network)}
			<span class="text-muted-foreground truncate">The Port’s Own</span>
		{:else if mac.name}
			<span class="truncate">{mac.name}</span>
			<span class="text-muted-foreground truncate font-mono text-xs">{mac.address}</span>
		{:else}
			<span class="truncate font-mono text-xs">{mac.address || 'None'}</span>
		{/if}
	</div>
{/snippet}

{#snippet rowActions(network: JailNetwork)}
	{@const blocked = rowBlock(network)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for the {network.name} network"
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
					if (editing || removing) event.preventDefault();
				}}
			>
				<MenuAction
					label="Edit"
					icon="icon-[lucide--pencil]"
					{blocked}
					onSelect={() => (editing = network)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Remove"
					icon="icon-[lucide--unplug]"
					destructive
					blocked={block}
					onSelect={() => (removing = network)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, JailNetwork>)}
	{@const network = row.original}
	{@const v4 = addressOf(network, 4)}
	{@const v6 = addressOf(network, 6)}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(network)}
			<p class="text-muted-foreground truncate pl-6.5 text-xs">
				IPv4 {v4.label} · IPv6 {v6.label}
			</p>
		</div>
		{@render rowActions(network)}
	</div>
{/snippet}

{#if jail}
	<div class="grid gap-4">
		<div class="bg-card grid gap-2 rounded-md sm:grid-cols-2">
			<Toggle
				id="jail-{ctId}-share4"
				label="Share Host IPv4"
				help="The jail uses this node’s IPv4 addresses instead of its own network. Turning it on removes the jail’s networks."
				checked={sharing ? sharing.ipv4 : jail.inheritIPv4}
				disabled={sharing !== null}
				blocked={shareBlock}
				onChange={(value) => (sharing = { ipv4: value, ipv6: jail?.inheritIPv6 ?? false })}
			/>
			<Toggle
				id="jail-{ctId}-share6"
				label="Share Host IPv6"
				help="The jail uses this node’s IPv6 addresses instead of its own network. Turning it on removes the jail’s networks."
				checked={sharing ? sharing.ipv6 : jail.inheritIPv6}
				disabled={sharing !== null}
				blocked={shareBlock}
				onChange={(value) => (sharing = { ipv4: jail?.inheritIPv4 ?? false, ipv6: value })}
			/>
		</div>

		<DataTable
			data={jail.networks}
			{columns}
			getRowId={(network) => String(network.id)}
			getRowLabel={(network) => network.name}
			initialPageSize={100}
			columnWidths={{ vlan: '8rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			emptyMessage={inherited
				? 'It shares the host network, so it has no networks of its own.'
				: 'No network is attached to this jail.'}
			compact
			{mobileRow}
		/>
	</div>

	{#if adding || editing}
		<Edit
			{hostname}
			{jail}
			network={editing}
			switches={choices}
			{objects}
			{hostAdmin}
			{running}
			onClose={() => {
				adding = false;
				editing = null;
			}}
			onSaved={saved}
		/>
	{/if}

	{#if removing}
		<Remove {hostname} {jail} network={removing} onClose={() => (removing = null)} onDone={saved} />
	{/if}

	{#if sharing}
		<Share
			{hostname}
			{jail}
			ipv4={sharing.ipv4}
			ipv6={sharing.ipv6}
			onClose={() => (sharing = null)}
			onDone={saved}
		/>
	{/if}
{:else}
	<div class="bg-card space-y-3 rounded-lg border p-4" role="status">
		<span class="sr-only">Loading the jail</span>
		{#each [0, 1, 2] as index (index)}
			<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
		{/each}
	</div>
{/if}
