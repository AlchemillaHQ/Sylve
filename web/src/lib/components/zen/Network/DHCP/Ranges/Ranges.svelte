<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getDHCPConfig, getDHCPRanges, getLeases } from '$lib/api/network/dhcp';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { cn } from '$lib/utils.js';
	import { emptyLeases, isDHCPConfig, type DHCPRange } from '$lib/types/network/dhcp';
	import type { Iface } from '$lib/types/network/iface';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import {
		dhcpSwitches,
		enabledSwitchKeys,
		FAMILY_LABEL,
		formatLeaseTime,
		modeLabel,
		rangeHealth,
		rangeMode,
		rangeSwitchKey,
		type DHCPData,
		type Health
	} from '../dhcp';
	import { isLeases, isList, nodeResource } from '../resources.svelte';
	import Delete from './Delete.svelte';
	import Editor from './Editor.svelte';

	let { data }: { data: DHCPData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(!Array.isArray(initial.ranges));

	const ranges = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: async (options) => {
			const result = await getDHCPRanges(options);
			if (Array.isArray(result)) initialFailure = false;
			return result;
		},
		valid: isList<DHCPRange>,
		initial: initial.ranges,
		fallback: [],
		fresh: initial.fresh.ranges
	});
	const config = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getDHCPConfig,
		valid: isDHCPConfig,
		initial: initial.config,
		fallback: null,
		fresh: initial.fresh.config
	});
	const leases = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getLeases,
		valid: isLeases,
		initial: initial.leases,
		fallback: emptyLeases(),
		fresh: initial.fresh.leases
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

	let failed = $derived(initialFailure || Boolean(ranges.error));
	let loading = $derived(
		ranges.loading || config.loading || leases.loading || interfaces.loading || switches.loading
	);
	let list = $derived(dhcpSwitches(switches.current, interfaces.current));
	let byKey = $derived(new Map(list.map((sw) => [sw.key, sw])));
	let enabled = $derived(enabledSwitchKeys(config.current));
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('dhcp-server'));
	let addressesKnown = $derived(!interfaces.error && interfaces.current.length > 0);
	let switchesKnown = $derived(list.length > 0 || (!switches.error && !switches.loading));
	let reservations = $derived(
		leases.current.db.reduce(
			(counts, lease) => counts.set(lease.dhcpRangeId, (counts.get(lease.dhcpRangeId) ?? 0) + 1),
			new Map<number, number>()
		)
	);
	let rows = $derived(
		[...ranges.current].sort(
			(a, b) =>
				switchName(a).localeCompare(switchName(b), undefined, { numeric: true }) ||
				a.type.localeCompare(b.type)
		)
	);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let newBlocked = $derived(
		config.current && enabled.size === 0 ? 'Turn DHCP on for a switch in DHCP Settings first' : ''
	);
	let deleting = $state<DHCPRange | null>(null);
	let editor = $state<{ session: number; id?: number } | null>(null);
	let editing = $derived(
		editor?.id === undefined ? undefined : rows.find((range) => range.id === editor?.id)
	);
	let editorSession = 0;

	function openEditor(id?: number) {
		editor = { session: ++editorSession, id };
	}

	function switchName(range: DHCPRange): string {
		return (
			byKey.get(rangeSwitchKey(range))?.name ??
			range.standardSwitch?.name ??
			range.manualSwitch?.name ??
			'Missing Switch'
		);
	}

	function health(range: DHCPRange): Health {
		return rangeHealth(range, byKey.get(rangeSwitchKey(range)), {
			serviceOn,
			addressesKnown,
			switchesKnown
		});
	}

	function refresh() {
		for (const item of [ranges, config, leases, interfaces, switches]) {
			if (!item.loading) void item.refetch();
		}
	}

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

	function poolText(range: DHCPRange): string {
		return range.startIp && range.endIp ? `${range.startIp} – ${range.endIp}` : '';
	}

	function searchText(range: DHCPRange): string {
		const sw = byKey.get(rangeSwitchKey(range));
		return [
			switchName(range),
			sw?.iface ?? '',
			FAMILY_LABEL[range.type],
			modeLabel(range),
			poolText(range)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, DHCPRange>();
	const columns = helper.columns([
		helper.accessor(switchName, {
			id: 'switch',
			header: 'Switch',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(switchCell, row.original)
		}),
		helper.accessor((range) => range.type, {
			id: 'family',
			header: 'Family',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(familyCell, row.original)
		}),
		helper.accessor(poolText, {
			id: 'pool',
			header: 'Pool',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(poolCell, row.original)
		}),
		helper.accessor((range) => range.expiry || Number.MAX_SAFE_INTEGER, {
			id: 'leaseTime',
			header: 'Lease Time',
			enableGlobalFilter: false,
			cell: ({ row }) => formatLeaseTime(row.original.expiry)
		}),
		helper.accessor((range) => reservations.get(range.id) ?? 0, {
			id: 'reservations',
			header: 'Reservations',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(reservationsCell, row.original)
		}),
		helper.accessor((range) => health(range).label, {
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

{#snippet rowActions(range: DHCPRange)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for the {FAMILY_LABEL[range.type]} range on {switchName(range)}"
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
					onSelect={() => openEditor(range.id)}
				/>
				{#if canModify}
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						onSelect={() => (deleting = range)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet switchCell(range: DHCPRange)}
	{@const sw = byKey.get(rangeSwitchKey(range))}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} the {FAMILY_LABEL[range.type]} range on {switchName(
				range
			)}"
			aria-haspopup="dialog"
			onclick={() => openEditor(range.id)}
		>
			{switchName(range)}
		</button>
		{#if sw?.iface}
			<span class="text-muted-foreground max-w-full truncate font-mono text-xs">{sw.iface}</span>
		{/if}
	</div>
{/snippet}

{#snippet familyCell(range: DHCPRange)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{FAMILY_LABEL[range.type]}</span>
		<span class="text-muted-foreground truncate text-xs">{modeLabel(range)}</span>
	</div>
{/snippet}

{#snippet poolCell(range: DHCPRange)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if poolText(range)}
			<span class="truncate font-mono text-sm" title={poolText(range)}>{poolText(range)}</span>
		{:else}
			<span class="text-muted-foreground truncate text-sm">
				{rangeMode(range) === 'slaac' ? 'None, SLAAC only' : 'Whole prefix'}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet reservationsCell(range: DHCPRange)}
	<span class="tabular-nums">{reservations.get(range.id) ?? 0}</span>
{/snippet}

{#snippet dot(tone: Health['tone'])}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'warning'
				? 'bg-amber-500'
				: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet statusCell(range: DHCPRange)}
	{@const state = health(range)}
	<span class="flex min-w-0 items-center gap-2">
		{@render dot(state.tone)}
		{#if state.detail}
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
			<span class="truncate">{state.label}</span>
		{/if}
	</span>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, DHCPRange>)}
	{@const range = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render switchCell(range)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(range)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Family</dt>
			<dd class="mt-1">{@render familyCell(range)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Pool</dt>
			<dd class="mt-1">{@render poolCell(range)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Lease Time</dt>
			<dd class="mt-1">{formatLeaseTime(range.expiry)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(range)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>DHCP Ranges · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[memory--range] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">DHCP & DNS</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Ranges</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				{#if newBlocked}
					<Tooltip.Root delayDuration={500}>
						<Tooltip.Trigger
							type="button"
							aria-disabled="true"
							class={cn(
								buttonVariants(),
								'h-9 cursor-help gap-2 opacity-50 aria-disabled:pointer-events-auto'
							)}
						>
							<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Range
							<span class="sr-only">: {newBlocked}</span>
						</Tooltip.Trigger>
						<Tooltip.Content side="bottom" sideOffset={6} class="max-w-64 text-left">
							{newBlocked}
						</Tooltip.Content>
					</Tooltip.Root>
				{:else}
					<Button class="h-9 gap-2" onclick={() => openEditor()}>
						<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Range
					</Button>
				{/if}
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={refresh}
				aria-label="Refresh ranges"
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
					? 'Ranges could not be refreshed. Showing the last successful list.'
					: 'Ranges could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={(range) => String(range.id)}
			getRowLabel={(range) => `${FAMILY_LABEL[range.type]} range on ${switchName(range)}`}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'switch', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				switch: '22%',
				family: '14%',
				pool: '26%',
				leaseTime: '12%',
				reservations: '10%',
				status: '13%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search switches or addresses…"
			fullWidthSearch
			emptyMessage="There are no DHCP ranges on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor && (editor.id === undefined || editing)}
	{#key editor.session}
		<Editor
			{hostname}
			range={editing}
			switches={list}
			{enabled}
			ranges={ranges.current}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={refresh}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete
		{hostname}
		range={deleting}
		switchName={switchName(deleting)}
		reservations={reservations.get(deleting.id) ?? 0}
		onClose={() => (deleting = null)}
		onDone={refresh}
	/>
{/if}
