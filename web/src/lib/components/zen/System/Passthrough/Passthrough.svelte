<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		addPPTDevice,
		cancelPreparedPPTDevice,
		getPCIDevices,
		getPPTDevices,
		getPreparedPPTDevices,
		importPPTDevice,
		preparePPTDevice,
		removePPTDevice
	} from '$lib/api/system/pci';
	import { getVMsResult } from '$lib/api/vm/vm';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { PCIDevice, PPTDevice } from '$lib/types/system/pci';
	import type { VM } from '$lib/types/vm/vm';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import {
		addressOf,
		buildRows,
		hostImpact,
		passthroughReason,
		STATES,
		type DeviceRow
	} from './passthrough';

	type Filter = 'all' | 'passthrough';
	type Action = 'enable' | 'prepare' | 'import' | 'disable' | 'cancel';

	const FAILED: Record<Action, string> = {
		enable: 'Passthrough couldn’t be enabled.',
		prepare: 'It couldn’t be prepared.',
		import: 'It couldn’t be imported.',
		disable: 'Passthrough couldn’t be disabled.',
		cancel: 'The prepare couldn’t be cancelled.'
	};

	let { hostname }: { hostname: string } = $props();

	const host = untrack(() => hostname);

	let devices = $state.raw<PCIDevice[] | null>(null);
	let mappings = $state.raw<PPTDevice[]>([]);
	let prepared = $state.raw<string[]>([]);
	let vms = $state.raw<VM[]>([]);
	let loadError = $state('');
	let loading = $state(false);
	let filter = $state<Filter>('all');
	let dialog = $state.raw<{ action: Action; row: DeviceRow } | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(host)));
	let block = $derived(canModify ? '' : 'You can’t change passthrough on this node');
	let rows = $derived(devices ? buildRows(devices, mappings, prepared, vms) : []);
	let passed = $derived(rows.filter((row) => row.state !== 'host' && row.state !== 'unsupported'));
	let waiting = $derived(rows.filter((row) => row.state === 'waiting').length);
	let shown = $derived(filter === 'passthrough' ? passed : rows);

	onDestroy(() => (closed = true));

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [pci, ppt, ready, guests] = await Promise.all([
				getPCIDevices(host).catch(() => null),
				getPPTDevices(host).catch(() => null),
				getPreparedPPTDevices(host).catch(() => null),
				getVMsResult({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (!pci || isAPIResponse(pci) || !ppt || isAPIResponse(ppt)) {
				loadError = 'The PCI devices couldn’t be loaded.';
				return;
			}
			devices = pci;
			mappings = ppt;
			prepared = ready && !isAPIResponse(ready) ? ready : [];
			vms = guests && !isAPIResponse(guests) ? guests : [];
			loadError = '';
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();

	function primaryOf(row: DeviceRow): {
		action: Action;
		label: string;
		icon: string;
		blocked: string;
	} {
		if (row.state === 'ready' || row.state === 'detached') {
			const users = row.users.join(', ');
			return {
				action: 'disable',
				label: 'Disable Passthrough…',
				icon: 'icon-[lucide--unplug]',
				blocked:
					block ||
					(users
						? `${users} ${row.users.length === 1 ? 'uses' : 'use'} it. Remove it from the VM first`
						: '')
			};
		}
		if (row.state === 'unmanaged') {
			return { action: 'import', label: 'Import…', icon: 'icon-[lucide--import]', blocked: block };
		}
		return {
			action: 'enable',
			label: 'Enable Passthrough…',
			icon: 'icon-[lucide--plug-zap]',
			blocked: block || (row.state === 'unsupported' ? STATES.unsupported.hint : '')
		};
	}

	function prepareBlock(row: DeviceRow): string {
		if (block) return block;
		switch (row.state) {
			case 'host':
				return '';
			case 'waiting':
				return 'It’s already waiting for a reboot';
			case 'unmanaged':
				return 'It’s already on ppt';
			case 'unsupported':
				return STATES.unsupported.hint;
			default:
				return 'Sylve already manages it';
		}
	}

	function rebootRequired(response: APIResponse): boolean {
		const data = response.data as { rebootRequired?: unknown } | null | undefined;
		return data?.rebootRequired === true;
	}

	function done(action: Action, row: DeviceRow, response: APIResponse): string {
		switch (action) {
			case 'enable':
				return `${row.name} is ready for VMs`;
			case 'prepare':
				return `${row.name} switches to passthrough at the next reboot`;
			case 'import':
				return response.message === 'device_already_managed'
					? `Sylve already manages ${row.name}`
					: `Imported ${row.name}`;
			case 'disable':
				return rebootRequired(response)
					? `Reboot to give ${row.name} back to the host`
					: `${row.name} is back with the host`;
			case 'cancel':
				return `${row.name} stays with the host after the next reboot`;
		}
	}

	async function run(action: Action, row: DeviceRow): Promise<Outcome> {
		const domain = String(row.device.domain);
		const id = addressOf(row.device);
		let response: APIResponse | null = null;
		try {
			switch (action) {
				case 'enable':
					response = await addPPTDevice(domain, id, host);
					break;
				case 'prepare':
					response = await preparePPTDevice(domain, id, host);
					break;
				case 'import':
					response = await importPPTDevice(domain, id, host);
					break;
				case 'cancel':
					response = await cancelPreparedPPTDevice(id, host);
					break;
				case 'disable':
					if (row.mapping) response = await removePPTDevice(row.mapping.id, host);
					break;
			}
		} catch {
			response = null;
		}
		if (!response) return { error: 'Sylve couldn’t be reached.' };
		if (response.status !== 'success')
			return { error: passthroughReason(response, FAILED[action]) };
		toast.success(done(action, row, response), { position: 'bottom-center' });
		void load();
		return { error: '' };
	}

	function searchable(row: DeviceRow): string {
		return [
			row.name,
			row.vendor,
			row.address,
			row.driver,
			row.device.names.class,
			row.device.names.subclass,
			STATES[row.state].label,
			...row.users
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, DeviceRow>();
	const columns = helper.columns([
		helper.accessor((row) => row.name, {
			id: 'device',
			header: 'Device',
			cell: ({ row }) => renderSnippet(deviceCell, row.original)
		}),
		helper.accessor((row) => row.address, {
			id: 'address',
			header: 'Address',
			sortFn: 'alphanumeric',
			cell: ({ row }) => renderSnippet(addressCell, row.original)
		}),
		helper.accessor((row) => row.device.names.class, {
			id: 'class',
			header: 'Class',
			cell: ({ row }) => renderSnippet(classCell, row.original)
		}),
		helper.accessor((row) => row.driver, {
			id: 'driver',
			header: 'Driver',
			cell: ({ row }) => renderSnippet(driverCell, row.original)
		}),
		helper.accessor((row) => STATES[row.state].label, {
			id: 'status',
			header: 'Status',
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

{#snippet deviceCell(row: DeviceRow)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-medium" title={row.name}>{row.name}</span>
		<span class="text-muted-foreground truncate text-xs" title={row.vendor}>{row.vendor}</span>
	</div>
{/snippet}

{#snippet addressCell(row: DeviceRow)}
	<span class="font-mono text-xs">{row.address}</span>
{/snippet}

{#snippet classCell(row: DeviceRow)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate capitalize">{row.device.names.class || '—'}</span>
		{#if row.device.names.subclass}
			<span class="text-muted-foreground truncate text-xs">{row.device.names.subclass}</span>
		{/if}
	</div>
{/snippet}

{#snippet driverCell(row: DeviceRow)}
	{#if row.driver}
		<span class="font-mono text-xs">{row.driver}</span>
	{:else}
		<span class="text-muted-foreground text-xs">None</span>
	{/if}
{/snippet}

{#snippet statusCell(row: DeviceRow)}
	{@const state = STATES[row.state]}
	{@const note = row.users.length ? `Used by ${row.users.join(', ')}` : state.hint}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={state.tone} />
			<span class="truncate">{state.label}</span>
		</span>
		<span class="text-muted-foreground truncate text-xs" title={note}>{note}</span>
	</div>
{/snippet}

{#snippet rowActions(row: DeviceRow)}
	{@const primary = primaryOf(row)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {row.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-60"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label={primary.label}
					icon={primary.icon}
					blocked={primary.blocked}
					onSelect={() => (dialog = { action: primary.action, row })}
				/>
				<MenuAction
					label="Prepare for Next Boot…"
					icon="icon-[lucide--clock]"
					blocked={prepareBlock(row)}
					onSelect={() => (dialog = { action: 'prepare', row })}
				/>
				<MenuAction
					label="Cancel Prepare…"
					icon="icon-[lucide--undo-2]"
					blocked={block || (row.state === 'waiting' ? '' : 'It isn’t waiting for a reboot')}
					onSelect={() => (dialog = { action: 'cancel', row })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(tableRow: Row<DataTableFeatures, DeviceRow>)}
	{@const row = tableRow.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render deviceCell(row)}
			<p class="text-muted-foreground truncate font-mono text-xs">
				{row.address}{row.driver ? ` · ${row.driver}` : ''}
			</p>
			{@render statusCell(row)}
		</div>
		{@render rowActions(row)}
	</div>
{/snippet}

{#snippet toolbar()}
	<div
		class="bg-muted flex h-9 w-full items-center rounded-md p-0.5 @2xl:inline-flex @2xl:w-auto"
		role="radiogroup"
		aria-label="Show"
	>
		{#each [['all', 'All', rows.length], ['passthrough', 'Passthrough', passed.length]] as const as [value, label, count] (value)}
			<button
				type="button"
				role="radio"
				aria-checked={filter === value}
				class="h-8 flex-1 rounded px-3 text-sm whitespace-nowrap transition-colors @2xl:flex-none {filter ===
				value
					? 'bg-background font-medium shadow-sm'
					: 'text-muted-foreground hover:text-foreground'}"
				onclick={() => (filter = value)}
			>
				{label}
				<span class="text-muted-foreground ml-1 tabular-nums">{count}</span>
			</button>
		{/each}
	</div>
{/snippet}

<svelte:head><title>PCI Passthrough · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[eos-icons--hardware-circuit] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">System</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">PCI Passthrough</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={loading}
			onclick={() => void load()}
			aria-label="Refresh devices"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>

	<div class="grid gap-4">
		{#if loadError}
			<div
				class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="alert"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{devices ? 'The PCI devices couldn’t be refreshed.' : loadError}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}

		{#if waiting}
			<div
				class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--clock] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{waiting === 1 ? '1 device switches' : `${waiting} devices switch`} to passthrough at the next
					reboot.
				</p>
			</div>
		{/if}

		<DataTable
			data={shown}
			{columns}
			getRowId={(row) => row.key}
			getRowLabel={(row) => row.name}
			globalFilterFn={(row, _columnId, value) =>
				searchable(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'address', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			loading={devices === null && !loadError}
			searchPlaceholder="Search devices, vendors or VMs…"
			fullWidthSearch
			columnWidths={{ address: '7rem', driver: '7rem', status: '15rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			emptyMessage={filter === 'passthrough'
				? 'No device is passed through yet.'
				: 'No PCI devices found.'}
			{toolbar}
			toolbarRow="mobile"
			{mobileRow}
		/>
	</div>
</div>

{#if dialog}
	{@const { action, row } = dialog}
	{@const impact = hostImpact(row.device)}
	{#if action === 'enable'}
		<Confirm
			title="Pass Through {row.name}?"
			icon="icon-[lucide--plug-zap]"
			action="Enable Passthrough"
			busy="Enabling…"
			destructive
			onConfirm={() => run('enable', row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve detaches it from {row.driver || 'its driver'} now and hands it to ppt, so VMs can use it.
				The host can’t use it until you disable passthrough.{impact ? ` ${impact}` : ''}
			</span>
		</Confirm>
	{:else if action === 'prepare'}
		<Confirm
			title="Prepare {row.name}?"
			icon="icon-[lucide--clock]"
			action="Prepare"
			busy="Preparing…"
			onConfirm={() => run('prepare', row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve adds it to /boot/loader.conf. It switches to ppt at the next reboot, and the host
				keeps it until then. Use this when it can’t be detached while the host runs.{impact
					? ` After the reboot: ${impact.charAt(0).toLowerCase()}${impact.slice(1)}`
					: ''}
			</span>
		</Confirm>
	{:else if action === 'import'}
		<Confirm
			title="Import {row.name}?"
			icon="icon-[lucide--import]"
			action="Import"
			busy="Importing…"
			onConfirm={() => run('import', row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				It’s already on ppt. Sylve starts managing it so you can give it to VMs. Nothing changes on
				the device.
			</span>
		</Confirm>
	{:else if action === 'disable'}
		<Confirm
			title="Disable Passthrough for {row.name}?"
			icon="icon-[lucide--unplug]"
			action="Disable Passthrough"
			busy="Disabling…"
			onConfirm={() => run('disable', row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve gives it back to the host{row.mapping?.oldDriver ? ` (${row.mapping.oldDriver})` : ''}
				and removes it from /boot/loader.conf. If the driver can’t take it back now, it returns after
				a reboot.
			</span>
		</Confirm>
	{:else}
		<Confirm
			title="Cancel Passthrough for {row.name}?"
			icon="icon-[lucide--undo-2]"
			action="Cancel Prepare"
			busy="Cancelling…"
			onConfirm={() => run('cancel', row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve removes it from /boot/loader.conf, so it stays with the host after the next reboot.
			</span>
		</Confirm>
	{/if}
{/if}
