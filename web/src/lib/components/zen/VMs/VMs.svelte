<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { actionVm, getVMsResult } from '$lib/api/vm/vm';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { confirmGuestAction } from '$lib/stores/guest-actions.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { VM } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../Shares/iSCSI/ServiceNotice.svelte';
	import Create from './Create/Create.svelte';
	import Delete from './Delete.svelte';
	import Reregister from './Reregister.svelte';
	import {
		deleteBlock,
		networkLabels,
		orphanBlock,
		powerBlock,
		requestError,
		storageSummary,
		vcpus,
		vmStatus,
		type PowerAction,
		type Tone,
		type VMsData
	} from './vms';

	let { data }: { data: VMsData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let fetched = $state.raw<VM[] | APIResponse>(initial.vms);
	let vms = $state.raw<VM[]>(Array.isArray(initial.vms) ? initial.vms : []);
	let loading = $state(false);
	let now = $state(Date.now());
	let removing = $state.raw<{ vm: VM; stale: boolean } | null>(null);
	let reregistering = $state.raw<VM | null>(null);
	let creating = $state(0);
	const acting = new SvelteSet<number>();
	let generation = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('virtualization'));
	let canCreate = $derived(allowed('Guest.Allocate', '/vm/*'));
	let failed = $derived(!Array.isArray(fetched));
	let busy = $derived(acting.size > 0 || vms.some((vm) => vm.pendingAction));

	async function load(force = false) {
		if (loading && !force) return;
		const current = ++generation;
		loading = true;
		try {
			const next = await asResult(getVMsResult({ hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== generation) return;
			fetched = next;
			if (Array.isArray(next)) vms = next;
			now = Date.now();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || current !== generation) return;
			fetched = { status: 'error', message: 'vms_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted && current === generation) loading = false;
		}
	}

	const interval = useInterval(() => (storage.idle ? 60_000 : busy ? 2_000 : 10_000), {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && serviceOn) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	const PROMPT = {
		start: 'start',
		shutdown: 'shutdown',
		reboot: 'reboot',
		stop: 'force-stop'
	} as const;
	const STARTED: Record<PowerAction, string> = {
		start: 'Starting',
		shutdown: 'Shutting down',
		reboot: 'Rebooting',
		stop: 'Force stopping'
	};
	const FAILED: Record<PowerAction, string> = {
		start: 'started',
		shutdown: 'shut down',
		reboot: 'rebooted',
		stop: 'force stopped'
	};

	async function power(vm: VM, action: PowerAction) {
		if (acting.has(vm.rid)) return;
		const confirmed = await confirmGuestAction({
			guestType: 'vm',
			guestId: vm.rid,
			name: vm.name,
			hostname,
			action: PROMPT[action]
		});
		if (!confirmed || lifetime.signal.aborted) return;
		acting.add(vm.rid);
		const fallback = `${vm.name} couldn’t be ${FAILED[action]}.`;
		try {
			const result = await actionVm(vm.rid, action, hostname);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(requestError(result, fallback), { position: 'bottom-center' });
			} else if (result.outcome === 'force_stop_requested') {
				toast.warning(`${vm.name} is being forced off`, { position: 'bottom-center' });
			} else {
				toast.success(`${STARTED[action]} ${vm.name}`, { position: 'bottom-center' });
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) {
				acting.delete(vm.rid);
				void load(true);
			}
		}
	}

	const helper = createColumnHelper<DataTableFeatures, VM>();
	const columns = helper.columns([
		helper.accessor((vm) => `${vm.name} ${vm.rid}`, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((vm) => vcpus(vm), {
			id: 'cpu',
			header: 'CPU',
			cell: ({ row }) => renderSnippet(cpuCell, row.original)
		}),
		helper.accessor('ram', {
			id: 'memory',
			header: 'Memory',
			cell: ({ row }) => renderSnippet(memoryCell, row.original)
		}),
		helper.accessor((vm) => storageSummary(vm).size, {
			id: 'storage',
			header: 'Storage',
			cell: ({ row }) => renderSnippet(storageCell, row.original)
		}),
		helper.accessor(
			(vm) =>
				networkLabels(vm)
					.map((network) => network.label)
					.join(' '),
			{
				id: 'network',
				header: 'Network',
				enableSorting: false,
				cell: ({ row }) => renderSnippet(networkCell, row.original)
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

{#snippet dot(tone: Tone)}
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

{#snippet nameCell(vm: VM)}
	{@const status = vmStatus(vm, now)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-baseline gap-1.5">
			<a
				href="/{hostname}/vm/{vm.rid}/summary"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 truncate rounded-sm font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			>
				{vm.name}
			</a>
			<span class="text-muted-foreground shrink-0 font-mono text-xs">{vm.rid}</span>
		</span>
		<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-2 text-xs">
			{@render dot(status.tone)}
			<span class="truncate" title={status.label}>{status.label}</span>
		</span>
	</div>
{/snippet}

{#snippet cpuCell(vm: VM)}
	{@const count = vcpus(vm)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{count} {count === 1 ? 'vCPU' : 'vCPUs'}</span>
		{#if vm.usage}
			<span class="text-muted-foreground truncate text-xs tabular-nums">
				{Math.round(vm.usage.cpuUsage)}% used
			</span>
		{/if}
	</div>
{/snippet}

{#snippet memoryCell(vm: VM)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{formatBytesBinary(vm.ram, { fallback: '0 B' })}</span>
		{#if vm.usage}
			<span class="text-muted-foreground truncate text-xs tabular-nums">
				{Math.round(vm.usage.memoryUsage)}% used
			</span>
		{/if}
	</div>
{/snippet}

{#snippet storageCell(vm: VM)}
	{@const summary = storageSummary(vm)}
	{@const details = [
		summary.disks ? `${summary.disks} ${summary.disks === 1 ? 'disk' : 'disks'}` : '',
		...summary.extras
	].filter(Boolean)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if summary.disks}
			<span class="truncate">{formatBytesBinary(summary.size, { fallback: '0 B' })}</span>
		{:else}
			<span class="text-muted-foreground truncate">No Disks</span>
		{/if}
		{#if details.length}
			<span class="text-muted-foreground truncate text-xs">{details.join(', ')}</span>
		{/if}
	</div>
{/snippet}

{#snippet networkCell(vm: VM)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each networkLabels(vm) as network, index (index)}
			<span class="truncate text-sm" title={network.label}>
				{network.label}
				{#if network.off}
					<span class="text-muted-foreground text-xs">(Off)</span>
				{/if}
			</span>
		{:else}
			<span class="text-muted-foreground truncate text-sm">None</span>
		{/each}
	</div>
{/snippet}

{#snippet rowActions(vm: VM)}
	{@const canPower = allowed('Guest.PowerMgmt', `/vm/${vm.rid}`)}
	{@const canAllocate = allowed('Guest.Allocate', `/vm/${vm.rid}`)}
	{@const waiting = acting.has(vm.rid) ? 'Wait for the last request to finish' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {vm.name}"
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
					if (removing || reregistering) event.preventDefault();
				}}
			>
				<MenuAction
					label="Start"
					icon="icon-[lucide--play]"
					blocked={waiting || powerBlock(vm, 'start', canPower)}
					onSelect={() => void power(vm, 'start')}
				/>
				<MenuAction
					label="Shut Down"
					icon="icon-[lucide--power]"
					blocked={waiting || powerBlock(vm, 'shutdown', canPower)}
					onSelect={() => void power(vm, 'shutdown')}
				/>
				<MenuAction
					label="Reboot"
					icon="icon-[lucide--rotate-ccw]"
					blocked={waiting || powerBlock(vm, 'reboot', canPower)}
					onSelect={() => void power(vm, 'reboot')}
				/>
				<MenuAction
					label="Force Stop"
					icon="icon-[lucide--octagon-x]"
					destructive
					blocked={waiting || powerBlock(vm, 'stop', canPower)}
					onSelect={() => void power(vm, 'stop')}
				/>
				<DropdownMenu.Separator />
				{#if vm.orphaned}
					<MenuAction
						label="Re-register"
						icon="icon-[lucide--file-cog]"
						blocked={waiting || orphanBlock(vm, canAllocate)}
						onSelect={() => (reregistering = vm)}
					/>
					<MenuAction
						label="Remove Stale Entry"
						icon="icon-[lucide--eraser]"
						destructive
						blocked={waiting || orphanBlock(vm, canAllocate)}
						onSelect={() => (removing = { vm, stale: true })}
					/>
				{:else}
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={waiting || deleteBlock(vm, canAllocate)}
						onSelect={() => (removing = { vm, stale: false })}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, VM>)}
	{@const vm = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(vm)}
			<p class="text-muted-foreground truncate text-xs">
				{vcpus(vm)}
				{vcpus(vm) === 1 ? 'vCPU' : 'vCPUs'} · {formatBytesBinary(vm.ram, { fallback: '0 B' })}
			</p>
		</div>
		{@render rowActions(vm)}
	</div>
{/snippet}

<svelte:head><title>Virtual Machines · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[material-symbols--monitor-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Virtual Machines</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Instances</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canCreate && serviceOn}
				<Button class="h-9 gap-2" onclick={() => (creating += 1)}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New VM
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load(true)}
				aria-label="Refresh virtual machines"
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
		<ServiceNotice message="Virtualization is off on this node." />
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
					{vms.length
						? 'The virtual machines could not be refreshed. Showing the last loaded state.'
						: 'The virtual machines could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load(true)}
					>Try Again</Button
				>
			</div>
		{:else if vms.some((vm) => vm.stateUnknown)}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					Sylve can’t reach libvirt on this node, so it doesn’t know which VMs are running.
				</p>
			</div>
		{/if}
		<DataTable
			data={vms}
			{columns}
			getRowId={(vm) => String(vm.rid)}
			getRowLabel={(vm) => vm.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search names, IDs or switches…"
			fullWidthSearch
			emptyMessage="There are no virtual machines on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if removing}
	{@const target = removing}
	{#key target.vm.rid}
		<Delete
			{hostname}
			vm={target.vm}
			stale={target.stale}
			onClose={() => (removing = null)}
			onDone={() => void load(true)}
		/>
	{/key}
{/if}

{#if creating}
	{#key creating}
		<Create {hostname} {vms} onClose={() => (creating = 0)} onCreated={() => void load(true)} />
	{/key}
{/if}

{#if reregistering}
	{@const target = reregistering}
	{#key target.rid}
		<Reregister
			{hostname}
			vm={target}
			onClose={() => (reregistering = null)}
			onDone={() => void load(true)}
		/>
	{/key}
{/if}
