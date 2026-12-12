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
	import { getSwitches } from '$lib/api/network/switch';
	import { updateNetwork } from '$lib/api/vm/network';
	import { getQGAInfo } from '$lib/api/vm/vm';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import { DomainState, type QGAInfo, type VMNetwork } from '$lib/types/vm/vm';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { switchChoices } from '../../Create/create';
	import { editBlock } from '../../vms';
	import { summaryMemory } from '../cache';
	import { getVMPage } from '../context';
	import { guestAddresses } from '../summary';
	import Detach from './Detach.svelte';
	import Edit from './Edit.svelte';
	import {
		addressesOf,
		deletableMac,
		emulationLabel,
		macOf,
		nicProblem,
		switchKind,
		switchLabel,
		vlanOf
	} from './network';

	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));
	const lifetime = new AbortController();
	const memory = summaryMemory(hostname, rid);

	let switches = $state.raw<SwitchList | null>(null);
	let objects = $state.raw<NetworkObject[]>([]);
	let agent = $state.raw<QGAInfo | null>(memory.agent);
	let agentLoading = false;
	let agentGeneration = 0;
	let adding = $state(false);
	let editing = $state.raw<VMNetwork | null>(null);
	let detaching = $state.raw<VMNetwork | null>(null);
	let flipping = $state<number | null>(null);

	let vm = $derived(page.vm);
	let block = $derived(vm ? editBlock(vm, allowed('Guest.Config.Network', path)) : 'Loading');
	let choices = $derived(
		switchChoices(switches, (name) => allowed('Network.Use', `/switch/${name}`))
	);
	let addBlock = $derived(
		block || (choices.every((choice) => choice.blocked) ? 'You can’t use any network' : '')
	);
	let agentWanted = $derived(Boolean(vm?.qemuGuestAgent && vm.state === DomainState.DomainRunning));
	let guest = $derived(vm && agent && agentWanted ? guestAddresses(agent, vm) : null);
	let filtering = $derived(Boolean(vm?.networks.some((nic) => vlanOf(nic, switches).filtering)));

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

	async function loadAgent() {
		if (!agentWanted || agentLoading) return;
		const current = ++agentGeneration;
		agentLoading = true;
		try {
			const result = await asResult(getQGAInfo(rid, { hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== agentGeneration) return;
			agent = isAPIResponse(result) ? null : result;
			memory.agent = agent;
			memory.agentSilent = agent === null;
		} catch (error) {
			if (lifetime.signal.aborted || current !== agentGeneration) return;
			if (!isRequestCancellation(error)) agent = null;
		} finally {
			if (current === agentGeneration) agentLoading = false;
		}
	}

	void loadSwitches().catch(() => undefined);
	void loadObjects().catch(() => undefined);
	onMount(() => {
		const toolbar = page.setToolbar(addButton);
		const refresh = page.onRefresh(() => Promise.all([loadSwitches(), loadObjects(), loadAgent()]));
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	watch(
		() => agentWanted,
		(wanted) => {
			agentGeneration++;
			agentLoading = false;
			if (wanted) void loadAgent();
			else if (vm) agent = null;
		}
	);
	useInterval(30_000, {
		callback: () => {
			if (storage.visible && !storage.idle) void loadAgent();
		}
	});

	function saved() {
		void page.refresh();
		void loadObjects().catch(() => undefined);
	}

	async function flip(nic: VMNetwork) {
		if (flipping !== null) return;
		const name = switchLabel(nic);
		flipping = nic.id;
		try {
			const result = await updateNetwork(rid, nic.id, { enable: !nic.enable }, { hostname });
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(nicProblem(result, `The ${name} network couldn’t be changed.`).message, {
					position: 'bottom-center'
				});
			} else {
				toast.success(`${name} network turned ${nic.enable ? 'off' : 'on'}`, {
					position: 'bottom-center'
				});
				await page.refresh();
			}
		} catch {
			if (!lifetime.signal.aborted) {
				toast.error(`The ${name} network couldn’t be changed.`, { position: 'bottom-center' });
			}
		} finally {
			if (!lifetime.signal.aborted) flipping = null;
		}
	}

	function summaryOf(nic: VMNetwork): string {
		const mac = macOf(nic);
		const vlan = vlanOf(nic, switches);
		return [
			emulationLabel(nic.emulation),
			vlan.access !== null ? `VLAN ${vlan.access}` : '',
			mac.name || mac.address
		]
			.filter(Boolean)
			.join(' · ');
	}

	const helper = createColumnHelper<DataTableFeatures, VMNetwork>();
	const all = helper.columns([
		helper.accessor((nic) => switchLabel(nic), {
			id: 'switch',
			header: 'Switch',
			cell: ({ row }) => renderSnippet(switchCell, row.original)
		}),
		helper.accessor((nic) => emulationLabel(nic.emulation), {
			id: 'emulation',
			header: 'Emulation'
		}),
		helper.accessor((nic) => vlanOf(nic, switches).access ?? -1, {
			id: 'vlan',
			header: 'VLAN',
			cell: ({ row }) => renderSnippet(vlanCell, row.original)
		}),
		helper.accessor((nic) => macOf(nic).name || macOf(nic).address, {
			id: 'mac',
			header: 'MAC Address',
			cell: ({ row }) => renderSnippet(macCell, row.original)
		}),
		helper.accessor((nic) => (guest ? (addressesOf(nic, guest) ?? []).join(' ') : ''), {
			id: 'addresses',
			header: 'Guest Addresses',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(addressCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
	let columns = $derived(
		all.filter(
			(column) =>
				(column.id !== 'vlan' || filtering) && (column.id !== 'addresses' || guest !== null)
		)
	);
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

{#snippet switchCell(nic: VMNetwork)}
	<div class="flex min-w-0 items-center gap-2.5">
		<span
			class="icon-[lucide--ethernet-port] text-muted-foreground size-4 shrink-0"
			aria-hidden="true"
		></span>
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
			<span class="flex min-w-0 items-center gap-2">
				<span class="truncate font-medium {nic.enable ? '' : 'text-muted-foreground'}">
					{switchLabel(nic)}
				</span>
				{#if !nic.enable}
					<span
						class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
						>Off</span
					>
				{/if}
			</span>
			<span class="text-muted-foreground truncate text-xs">{switchKind(nic)}</span>
		</div>
	</div>
{/snippet}

{#snippet vlanCell(nic: VMNetwork)}
	{@const vlan = vlanOf(nic, switches)}
	{#if !vlan.filtering}
		<span class="text-muted-foreground">—</span>
	{:else if vlan.access !== null}
		<span class="tabular-nums">{vlan.access}</span>
	{:else}
		<span class="inline-flex items-center gap-1">
			<span class="text-muted-foreground">Not Set</span>
			<Tooltip.Root delayDuration={150}>
				<Tooltip.Trigger
					type="button"
					aria-label="Why the VLAN isn’t set"
					class="text-muted-foreground hover:text-foreground inline-flex size-5 items-center justify-center rounded-sm"
				>
					<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
				</Tooltip.Trigger>
				<Tooltip.Content side="top" class="max-w-64 text-left text-pretty">
					{switchLabel(nic)} filters VLANs but has no default access VLAN, so the VM can’t start with
					this card on. Set one in Network › Switches.
				</Tooltip.Content>
			</Tooltip.Root>
		</span>
	{/if}
{/snippet}

{#snippet macCell(nic: VMNetwork)}
	{@const mac = macOf(nic)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		{#if mac.name}
			<span class="truncate">{mac.name}</span>
			<span class="text-muted-foreground truncate font-mono text-xs">{mac.address}</span>
		{:else}
			<span class="truncate font-mono text-xs">{mac.address || 'None'}</span>
		{/if}
	</div>
{/snippet}

{#snippet addressCell(nic: VMNetwork)}
	{@const ips = guest ? addressesOf(nic, guest) : null}
	{#if !ips || ips.length === 0}
		<span class="text-muted-foreground">—</span>
	{:else}
		<div class="flex min-w-0 items-center gap-2">
			<span class="min-w-0 truncate font-mono text-xs">{ips[0]}</span>
			{#if ips.length > 1}
				<Tooltip.Root delayDuration={150}>
					<Tooltip.Trigger
						type="button"
						class="bg-muted text-muted-foreground hover:text-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
						aria-label="All {ips.length} addresses"
					>
						+{ips.length - 1}
					</Tooltip.Trigger>
					<Tooltip.Content side="top" class="max-w-80 text-left">
						{#each ips as ip (ip)}
							<p class="font-mono text-xs leading-5 break-all">{ip}</p>
						{/each}
					</Tooltip.Content>
				</Tooltip.Root>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet rowActions(nic: VMNetwork)}
	{@const waiting = flipping !== null ? 'Wait for the last change to finish' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for the {switchLabel(nic)} network"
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
					if (editing || detaching) event.preventDefault();
				}}
			>
				<MenuAction
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={block}
					onSelect={() => (editing = nic)}
				/>
				<MenuAction
					label={nic.enable ? 'Turn Off' : 'Turn On'}
					icon={nic.enable ? 'icon-[lucide--circle-off]' : 'icon-[lucide--circle-check]'}
					blocked={block || waiting}
					onSelect={() => void flip(nic)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Detach"
					icon="icon-[lucide--unplug]"
					destructive
					blocked={block}
					onSelect={() => (detaching = nic)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, VMNetwork>)}
	{@const nic = row.original}
	{@const ips = guest ? addressesOf(nic, guest) : null}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render switchCell(nic)}
			<p class="text-muted-foreground truncate pl-6.5 text-xs">{summaryOf(nic)}</p>
			{#if ips && ips.length > 0}
				<p class="text-muted-foreground truncate pl-6.5 font-mono text-xs">{ips.join(', ')}</p>
			{/if}
		</div>
		{@render rowActions(nic)}
	</div>
{/snippet}

{#if vm}
	<DataTable
		data={vm.networks}
		{columns}
		getRowId={(nic) => String(nic.id)}
		getRowLabel={(nic) => switchLabel(nic)}
		initialPageSize={100}
		columnWidths={{ emulation: '9rem', vlan: '6.5rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage="No network is attached to this VM."
		compact
		{mobileRow}
	/>

	{#if adding}
		<Edit
			{hostname}
			{vm}
			nic={null}
			switches={choices}
			{objects}
			onClose={() => (adding = false)}
			onSaved={saved}
		/>
	{/if}

	{#if editing}
		<Edit
			{hostname}
			{vm}
			nic={editing}
			switches={choices}
			{objects}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{/if}

	{#if detaching}
		<Detach
			{hostname}
			{vm}
			nic={detaching}
			mac={hostAdmin ? deletableMac(detaching, objects, vm.id) : null}
			onClose={() => (detaching = null)}
			onDone={saved}
		/>
	{/if}
{:else}
	<div class="bg-card space-y-3 rounded-lg border p-4" role="status">
		<span class="sr-only">Loading the VM</span>
		{#each [0, 1, 2] as index (index)}
			<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
		{/each}
	</div>
{/if}
