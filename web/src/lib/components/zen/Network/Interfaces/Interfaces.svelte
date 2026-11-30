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
	import {
		deleteHostInterfaceL3,
		getHostInterfaceL3,
		getHostInterfaceL3Pending,
		reapplyHostInterfaceL3,
		revertHostInterfaceL3
	} from '$lib/api/network/ifaceL3';
	import { getSwitches } from '$lib/api/network/switch';
	import { getWireGuardClients } from '$lib/api/network/wireguard';
	import { getVMsResult } from '$lib/api/vm/vm';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import InterfaceAddresses from '$lib/components/zen/Dashboard/InterfaceAddresses.svelte';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { HostInterfaceL3PendingEntry } from '$lib/types/network/ifaceL3';
	import { emptyHostInterfaceL3List, isHostInterfaceL3List } from '$lib/types/network/ifaceL3';
	import { isSwitchList } from '$lib/types/network/switch';
	import {
		APIRequestError,
		isAPIResponse,
		isRequestCancellation,
		updateCache
	} from '$lib/utils/http';
	import { hostInterfaceL3Label, hostInterfaceL3Labels } from '$lib/utils/network/ifaceL3';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Details from './Details.svelte';
	import HostIPEditor from './HostIPEditor.svelte';
	import {
		GROUPS,
		interfaceAddresses,
		interfaceKind,
		interfaceLink,
		interfaceOwner,
		MISSING_KIND,
		remainingMs,
		requestError,
		type Group,
		type InterfacesData,
		type Item,
		type Owners
	} from './interfaces';
	import PendingDialog from './PendingDialog.svelte';

	type HostIP = { label: string; tone: 'good' | 'muted' | 'warning'; detail: string };

	let { data }: { data: InterfacesData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(isAPIResponse(initial.interfaces));

	const interfaces = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getInterfaces({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			initialFailure = false;
			void updateCache('network-interfaces', result, node);
			return result;
		},
		{
			initialValue: Array.isArray(initial.interfaces) ? initial.interfaces : [],
			lazy: initial.fresh
		}
	);
	const hostIP = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getHostInterfaceL3({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (!isHostInterfaceL3List(result)) throw new APIRequestError(result);
			return result;
		},
		{
			initialValue: isHostInterfaceL3List(initial.l3) ? initial.l3 : emptyHostInterfaceL3List(),
			lazy: isHostInterfaceL3List(initial.l3)
		}
	);
	const pending = resource(
		() => hostname,
		async (node, _previous, { signal }) => {
			const requestSignal = AbortSignal.any([signal, lifetime.signal]);
			const result = await getHostInterfaceL3Pending({ hostname: node, signal: requestSignal });
			requestSignal.throwIfAborted();
			if (isAPIResponse(result)) throw new APIRequestError(result);
			return result;
		},
		{
			initialValue: Array.isArray(initial.pending) ? initial.pending : [],
			lazy: Array.isArray(initial.pending)
		}
	);

	let owners = $state<Owners>({ switches: null, vms: [], jails: [], wireguard: [] });
	let filter = $state<Group | 'all'>('all');
	let detailsName = $state<string | null>(null);
	let editor = $state<{ session: number; name: string } | null>(null);
	let removing = $state<Item | null>(null);
	let removeBusy = $state(false);
	let removeError = $state('');
	let confirming = $state<HostInterfaceL3PendingEntry | null>(null);
	let lostSave = $state<{ name: string; until: number } | null>(null);
	let reverting = $state<Record<string, boolean>>({});
	let tick = $state(performance.now());
	let editorSession = 0;
	const deadlines = new SvelteMap<string, number>();

	let failed = $derived(initialFailure || Boolean(interfaces.error));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let remoteReason = $derived.by(() => {
		const local = (storage.localHostname ?? '').trim().toLowerCase();
		return local && local !== hostname.trim().toLowerCase()
			? `Host IP settings can only be changed on ${hostname} itself`
			: '';
	});
	let pendingByName = $derived(
		new Map(pending.current.map((operation) => [operation.interface, operation]))
	);
	let items = $derived.by((): Item[] => {
		const entries = new Map(hostIP.current.rows.map((row) => [row.interface, row]));
		const targets = new Map(hostIP.current.targets.map((target) => [target.interface, target]));
		const live = interfaces.current.filter((iface) => !iface.description.startsWith('svm-vlan'));
		const present = live.map((iface): Item => {
			const kind = interfaceKind(iface);
			return {
				name: iface.name,
				iface,
				entry: entries.get(iface.name) ?? null,
				target: targets.get(iface.name) ?? null,
				kind,
				owner: interfaceOwner(iface, kind, owners),
				link: interfaceLink(iface)
			};
		});
		const names = new Set(live.map((iface) => iface.name));
		const missing = hostIP.current.rows
			.filter((row) => !names.has(row.interface))
			.map(
				(row): Item => ({
					name: row.interface,
					iface: null,
					entry: row,
					target: null,
					kind: MISSING_KIND,
					owner: '',
					link: null
				})
			);
		return [...present, ...missing].sort((a, b) => a.name.localeCompare(b.name));
	});
	let counts = $derived(
		Object.fromEntries(
			GROUPS.map((group) => [
				group.value,
				items.filter((item) => item.kind.group === group.value).length
			])
		) as Record<Group, number>
	);
	let rows = $derived(
		filter === 'all' ? items : items.filter((item) => item.kind.group === filter)
	);
	let details = $derived(items.find((item) => item.name === detailsName));
	let editing = $derived(items.find((item) => item.name === editor?.name));
	let waiting = $derived(pending.current.filter((operation) => operation.id !== confirming?.id));

	$effect(() => {
		for (const operation of pending.current) {
			if (!deadlines.has(operation.id)) {
				deadlines.set(operation.id, performance.now() + remainingMs(operation));
			}
		}
		if (lostSave) {
			const name = lostSave.name;
			const found = pending.current.find(
				(operation) => operation.interface === name && operation.phase === 'applied'
			);
			if (found && !confirming) {
				confirming = found;
				lostSave = null;
			}
		}
	});

	function forget(id: string | undefined) {
		pending.mutate(pending.current.filter((operation) => operation.id !== id));
	}

	function secondsLeft(operation: HostInterfaceL3PendingEntry): number {
		const end = deadlines.get(operation.id) ?? tick;
		return Math.max(0, Math.ceil((end - tick) / 1000));
	}

	async function loadOwners() {
		const options = { hostname, signal: lifetime.signal };
		const [switches, vms, jails, wireguard] = await Promise.all([
			getSwitches(hostname).catch(() => null),
			getVMsResult(options).catch(() => null),
			getJailsResult(options).catch(() => null),
			getWireGuardClients(lifetime.signal).catch(() => null)
		]);
		if (lifetime.signal.aborted) return;
		owners = {
			switches: isSwitchList(switches) ? switches : null,
			vms: Array.isArray(vms) ? vms : [],
			jails: Array.isArray(jails) ? jails : [],
			wireguard: Array.isArray(wireguard) ? wireguard : []
		};
	}

	function refreshState() {
		if (!hostIP.loading) void hostIP.refetch();
		if (!pending.loading) void pending.refetch();
	}

	function refresh() {
		if (!interfaces.loading) void interfaces.refetch();
		refreshState();
	}

	void loadOwners();

	const interval = useInterval(
		() => (pending.current.length || lostSave ? 2_000 : storage.idle ? 60_000 : 15_000),
		{
			callback: () => {
				if (lostSave && Date.now() > lostSave.until) lostSave = null;
				if (!storage.visible) return;
				if (pending.current.length || lostSave) refreshState();
				else refresh();
			}
		}
	);
	const clock = useInterval(1_000, { callback: () => (tick = performance.now()) });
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
		clock.pause();
	});

	function hostIPState(item: Item): HostIP | null {
		const operation = pendingByName.get(item.name);
		if (operation) {
			return operation.phase === 'applied'
				? {
						label: 'Waiting',
						tone: 'warning',
						detail: 'A change is waiting for confirmation.'
					}
				: {
						label: 'Stuck',
						tone: 'warning',
						detail: 'A change couldn’t be applied or undone. Revert it from the notice above.'
					};
		}
		if (!item.entry) return null;
		if (!item.iface) {
			return {
				label: 'Missing',
				tone: 'warning',
				detail: 'The interface is gone. Its Host IP settings are kept so they can be removed.'
			};
		}
		if (item.entry.conflicts.length) {
			return {
				label: 'Problem',
				tone: 'warning',
				detail: `${hostInterfaceL3Labels(item.entry.conflicts).join('. ')}.`
			};
		}
		return {
			label: 'Managed',
			tone: 'good',
			detail: 'Sylve manages its addresses and keeps them applied.'
		};
	}

	function editBlock(item: Item): string {
		const blocked = changeBlock(item);
		if (blocked || item.entry || item.target?.eligible) return blocked;
		return (
			hostInterfaceL3Label(item.target?.reason ?? '') || 'Host IP can’t be set on this interface'
		);
	}

	function changeBlock(item: Item): string {
		if (remoteReason) return remoteReason;
		if (pendingByName.has(item.name)) return 'A change to it is waiting for confirmation';
		return '';
	}

	function openEditor(item: Item) {
		editor = { session: ++editorSession, name: item.name };
	}

	async function reapply(item: Item) {
		const fallback = 'The settings couldn’t be applied again.';
		try {
			const response = await reapplyHostInterfaceL3(item.name, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${item.name}: settings applied again`, { position: 'bottom-center' });
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		}
		refresh();
	}

	async function remove() {
		const item = removing;
		if (!item?.entry || removeBusy) return;
		removeBusy = true;
		removeError = '';
		try {
			const response = await deleteHostInterfaceL3(item.name, item.entry.revision, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(response)) {
				removeError = requestError(response, 'The settings couldn’t be removed.');
			} else {
				removing = null;
				confirming = response;
			}
			refreshState();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			removeError = 'The settings couldn’t be removed.';
		} finally {
			if (!lifetime.signal.aborted) removeBusy = false;
		}
	}

	async function revertStuck(operation: HostInterfaceL3PendingEntry) {
		reverting[operation.id] = true;
		try {
			const response = await revertHostInterfaceL3(operation.id, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				forget(operation.id);
				toast.success(`${operation.interface}: the change was undone`, {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, 'It couldn’t be undone.'), {
					position: 'bottom-center'
				});
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error('It couldn’t be undone.', { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) delete reverting[operation.id];
		}
		refresh();
	}

	const helper = createColumnHelper<DataTableFeatures, Item>();
	const columns = helper.columns([
		helper.accessor((item) => item.owner || item.name, {
			id: 'name',
			header: 'Interface',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((item) => item.kind.label, {
			id: 'type',
			header: 'Type',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.accessor((item) => item.link?.label ?? '', {
			id: 'link',
			header: 'Link',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(linkCell, row.original)
		}),
		helper.display({
			id: 'addresses',
			header: 'Addresses',
			cell: ({ row }) => renderSnippet(addressesCell, row.original),
			enableSorting: false
		}),
		helper.accessor((item) => item.iface?.ether ?? '', {
			id: 'mac',
			header: 'MAC Address',
			cell: ({ row }) => renderSnippet(macCell, row.original)
		}),
		helper.accessor((item) => item.iface?.mtu ?? item.entry?.mtu ?? 0, {
			id: 'mtu',
			header: 'MTU',
			enableGlobalFilter: false
		}),
		helper.accessor((item) => hostIPState(item)?.label ?? '', {
			id: 'hostIP',
			header: 'Host IP',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(hostIPCell, row.original)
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
						aria-label="Actions for {item.name}"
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
					if (editor || removing || detailsName) event.preventDefault();
				}}
			>
				<MenuAction
					label="View Details"
					icon="icon-[lucide--info]"
					onSelect={() => (detailsName = item.name)}
				/>
				{#if item.iface}
					{#if canModify && !(remoteReason && item.entry)}
						<MenuAction
							label={item.entry ? 'Edit Host IP' : 'Set Host IP'}
							icon="icon-[lucide--globe-lock]"
							blocked={editBlock(item)}
							onSelect={() => openEditor(item)}
						/>
					{:else if item.entry}
						<MenuAction
							label="View Host IP"
							icon="icon-[lucide--eye]"
							onSelect={() => openEditor(item)}
						/>
					{/if}
				{/if}
				{#if canModify && item.entry}
					{#if item.iface}
						<MenuAction
							label="Apply Again"
							icon="icon-[lucide--rotate-ccw]"
							blocked={changeBlock(item)}
							onSelect={() => void reapply(item)}
						/>
					{/if}
					<DropdownMenu.Separator />
					<MenuAction
						label="Remove Host IP"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={changeBlock(item)}
						onSelect={() => {
							removeError = '';
							removing = item;
						}}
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
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none {item.owner
				? ''
				: 'font-mono'}"
			aria-haspopup="dialog"
			onclick={() => (detailsName = item.name)}
		>
			{item.owner || item.name}
		</button>
		{#if item.owner}
			<span class="text-muted-foreground max-w-full truncate font-mono text-xs">{item.name}</span>
		{/if}
	</div>
{/snippet}

{#snippet typeCell(item: Item)}
	<span class="flex items-center gap-2 whitespace-nowrap">
		<span class="{item.kind.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"></span>
		{item.kind.label}
	</span>
{/snippet}

{#snippet dot(tone: 'good' | 'muted' | 'warning')}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'warning'
				? 'bg-amber-500'
				: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet linkCell(item: Item)}
	{#if item.link}
		<span class="flex min-w-0 items-start gap-2">
			<span class="mt-1.5 flex shrink-0">{@render dot(item.link.tone)}</span>
			<span class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
				<span class="truncate">{item.link.label}</span>
				{#if item.link.speed}
					<span class="text-muted-foreground truncate text-xs">{item.link.speed}</span>
				{/if}
			</span>
		</span>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet addressesCell(item: Item)}
	{@const addresses = item.iface ? interfaceAddresses(item.iface) : []}
	{#if addresses.length}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			<InterfaceAddresses name={item.name} {addresses} />
		</div>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet macCell(item: Item)}
	{#if item.iface?.ether}
		<span class="font-mono text-xs">{item.iface.ether}</span>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet hostIPCell(item: Item)}
	{@const state = hostIPState(item)}
	{#if state}
		<span class="flex items-center gap-2 whitespace-nowrap">
			{@render dot(state.tone)}
			<Tooltip.Root delayDuration={500}>
				<Tooltip.Trigger
					type="button"
					class="focus-visible:ring-ring cursor-help rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
				>
					{state.label}<span class="sr-only">: {state.detail}</span>
				</Tooltip.Trigger>
				<Tooltip.Content side="top" sideOffset={6} class="max-w-72 text-left break-words">
					{state.detail}
				</Tooltip.Content>
			</Tooltip.Root>
		</span>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet groupFilter()}
	<div
		class="bg-background flex h-9 w-max max-w-full items-center gap-0.5 overflow-x-auto rounded-md border p-0.5"
		role="group"
		aria-label="Interface type"
	>
		{#each [{ value: 'all' as const, label: 'All' }, ...GROUPS] as option (option.value)}
			{@const count = option.value === 'all' ? items.length : counts[option.value]}
			{#if option.value === 'all' || count}
				<button
					type="button"
					class="focus-visible:ring-ring flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-sm px-2.5 text-sm whitespace-nowrap focus-visible:ring-2 focus-visible:outline-none {filter ===
					option.value
						? 'bg-accent text-foreground'
						: 'text-muted-foreground hover:text-foreground'}"
					aria-pressed={filter === option.value}
					onclick={() => (filter = option.value)}
				>
					{option.label}
					<span class="text-muted-foreground text-xs tabular-nums">{count}</span>
				</button>
			{/if}
		{/each}
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Item>)}
	{@const item = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(item)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(item)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Type</dt>
			<dd class="mt-1">{@render typeCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Link</dt>
			<dd class="mt-1">{@render linkCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Addresses</dt>
			<dd class="mt-1">{@render addressesCell(item)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Host IP</dt>
			<dd class="mt-1">{@render hostIPCell(item)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Network Interfaces · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[carbon--network-interface] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Network</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Interfaces</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={interfaces.loading}
			onclick={() => {
				refresh();
				void loadOwners();
			}}
			aria-label="Refresh interfaces"
		>
			<span
				class="icon-[lucide--refresh-cw] size-4"
				class:animate-spin={interfaces.loading}
				aria-hidden="true"
			></span>
		</Button>
	</header>
	{#if waiting.length}
		<ul class="mb-4 space-y-2" aria-label="Host IP changes waiting">
			{#each waiting as operation (operation.id)}
				<li
					class="bg-card flex flex-wrap items-center gap-3 rounded-lg border border-amber-500/40 px-4 py-3 text-sm"
				>
					<span
						class="icon-[lucide--timer] size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					<p class="min-w-0 flex-1 text-pretty">
						{#if operation.phase === 'applied'}
							{operation.kind === 'delete'
								? 'Removing the Host IP settings from'
								: 'New Host IP settings on'}
							<span class="font-mono font-medium">{operation.interface}</span>
							{operation.kind === 'delete' ? 'needs' : 'need'}
							{#if remoteReason}
								confirming on <span class="font-medium">{hostname}</span>.
							{:else}
								confirming.
							{/if}
							<span class="text-muted-foreground tabular-nums"
								>Undone in {secondsLeft(operation)} s</span
							>
						{:else}
							A change to <span class="font-mono font-medium">{operation.interface}</span> couldn’t be
							applied or undone.
						{/if}
					</p>
					{#if canModify && !remoteReason}
						{#if operation.phase === 'applied'}
							<Button
								variant="outline"
								size="sm"
								disabled={Boolean(confirming)}
								onclick={() => (confirming = operation)}
							>
								Review
							</Button>
						{:else}
							<Button
								variant="outline"
								size="sm"
								class="gap-2"
								disabled={reverting[operation.id]}
								onclick={() => void revertStuck(operation)}
							>
								{#if reverting[operation.id]}
									<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
									></span>
								{/if}
								Revert
							</Button>
						{/if}
					{/if}
				</li>
			{/each}
		</ul>
	{/if}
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
					? 'Interfaces could not be refreshed. Showing the last successful list.'
					: 'Interfaces could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={interfaces.loading} onclick={refresh}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if !failed || items.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={(item) => item.name}
			getRowLabel={(item) => item.name}
			globalFilterFn={(row, _columnId, value) =>
				[
					row.original.name,
					row.original.owner,
					row.original.kind.label,
					row.original.iface?.ether ?? '',
					...(row.original.iface ? interfaceAddresses(row.original.iface) : []).map(
						(address) => address.cidr
					)
				]
					.join(' ')
					.toLocaleLowerCase()
					.includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '19%',
				type: '11%',
				link: '12%',
				addresses: '17%',
				mac: '15%',
				mtu: '7%',
				hostIP: '12%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={interfaces.loading}
			searchPlaceholder="Search names, owners or addresses…"
			fullWidthSearch
			emptyMessage={filter === 'all'
				? 'This node reports no interfaces.'
				: 'No interfaces of this type.'}
			filters={groupFilter}
			{mobileRow}
		/>
	{/if}
</div>

{#if details}
	<Details item={details} onClose={() => (detailsName = null)} />
{/if}

{#if editor && editing?.iface}
	{#key editor.session}
		<HostIPEditor
			{hostname}
			iface={editing.iface}
			entry={editing.entry}
			interfaces={interfaces.current}
			rows={hostIP.current.rows}
			readOnly={!canModify
				? 'You can view these settings but not change them.'
				: remoteReason
					? `${remoteReason}.`
					: ''}
			onClose={() => (editor = null)}
			onPending={(operation) => {
				confirming = operation;
				refreshState();
			}}
			onLost={(name) => {
				lostSave = { name, until: Date.now() + 75_000 };
				refreshState();
			}}
		/>
	{/key}
{/if}

{#if confirming}
	{#key confirming.id}
		<PendingDialog
			{hostname}
			entry={confirming}
			onDone={() => {
				forget(confirming?.id);
				confirming = null;
				refresh();
			}}
		/>
	{/key}
{/if}

{#if removing}
	{@const live =
		Boolean(removing.iface) &&
		!removing.entry?.conflicts.some((code) => code.includes('identity_mismatch'))}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open && !removeBusy) removing = null;
		}}
	>
		<AlertDialog.Content escapeKeydownBehavior={removeBusy ? 'ignore' : 'close'}>
			<AlertDialog.Header class="text-left">
				<AlertDialog.Title>Remove Host IP Settings?</AlertDialog.Title>
				<AlertDialog.Description class="text-pretty">
					{#if live}
						Sylve stops managing
						<span class="text-foreground font-mono font-semibold">{removing.name}</span>: its
						addresses are removed and its MTU and metric go back to what they were. You’ll have a
						minute to keep or undo this.
					{:else}
						<span class="text-foreground font-mono font-semibold">{removing.name}</span>
						is missing or was replaced, so only Sylve’s saved settings are removed. The interface itself
						isn’t touched.
					{/if}
				</AlertDialog.Description>
			</AlertDialog.Header>
			{#if removeError}
				<p class="text-destructive text-sm break-words" role="alert">{removeError}</p>
			{/if}
			<AlertDialog.Footer>
				<AlertDialog.Cancel disabled={removeBusy}>Cancel</AlertDialog.Cancel>
				<Button variant="destructive" class="gap-2" disabled={removeBusy} onclick={remove}>
					{#if removeBusy}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Removing…
					{:else}
						Remove
					{/if}
				</Button>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
