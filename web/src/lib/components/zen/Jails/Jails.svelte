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
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Jail, JailLifecycleAction } from '$lib/types/jail/jail';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import ServiceNotice from '../Shares/iSCSI/ServiceNotice.svelte';
	import type { Tone } from '../VMs/vms';
	import Create from './Create/Create.svelte';
	import Delete from './Delete.svelte';
	import {
		confirmPower,
		deleteBlock,
		isRunning,
		jailStatus,
		liveStates,
		networkLabels,
		powerBlock,
		rootPool,
		sendPower,
		TYPES,
		type JailsData,
		type Live
	} from './jails';
	import MakeTemplate from './Templates/MakeTemplate.svelte';
	import { jailTemplateTasks } from './Templates/tasks.svelte';
	import { captureBlock } from './Templates/templates';

	let { data }: { data: JailsData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let fetched = $state.raw<Jail[] | APIResponse>(initial.jails);
	let jails = $state.raw<Jail[]>(Array.isArray(initial.jails) ? initial.jails : []);
	let live = $state.raw<Map<number, Live>>(new Map());
	let checked = $state(false);
	let loading = $state(false);
	let now = $state(Date.now());
	let removing = $state.raw<Jail | null>(null);
	let templating = $state.raw<Jail | null>(null);
	let creating = $state(0);
	const acting = new SvelteSet<number>();
	let generation = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('jails'));
	let canCreate = $derived(allowed('Guest.Allocate', '/jail/*'));
	let failed = $derived(!Array.isArray(fetched));
	let busy = $derived(acting.size > 0 || [...live.values()].some((entry) => entry.pending));

	async function load(force = false) {
		if (loading && !force) return;
		const current = ++generation;
		loading = true;
		try {
			const [next, states] = await Promise.all([
				asResult(getJailsResult({ hostname, signal: lifetime.signal })),
				liveStates(hostname, lifetime.signal)
			]);
			if (lifetime.signal.aborted || current !== generation) return;
			fetched = next;
			if (Array.isArray(next)) jails = next;
			if (states) live = states;
			now = Date.now();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || current !== generation) return;
			fetched = { status: 'error', message: 'jails_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted && current === generation) {
				loading = false;
				checked = true;
			}
		}
	}

	void load(true);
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

	async function power(jail: Jail, action: JailLifecycleAction) {
		if (acting.has(jail.ctId)) return;
		if (!(await confirmPower(jail, action, hostname)) || lifetime.signal.aborted) return;
		acting.add(jail.ctId);
		await sendPower(jail, action, hostname);
		if (!lifetime.signal.aborted) {
			acting.delete(jail.ctId);
			void load(true);
		}
	}

	function limited(jail: Jail): boolean {
		return jail.resourceLimits;
	}

	const helper = createColumnHelper<DataTableFeatures, Jail>();
	const columns = helper.columns([
		helper.accessor((jail) => `${jail.name} ${jail.ctId}`, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((jail) => `${TYPES[jail.type] ?? jail.type} ${rootPool(jail)}`, {
			id: 'system',
			header: 'System',
			cell: ({ row }) => renderSnippet(systemCell, row.original)
		}),
		helper.accessor((jail) => (limited(jail) ? jail.cores : Number.MAX_SAFE_INTEGER), {
			id: 'cpu',
			header: 'CPU',
			cell: ({ row }) => renderSnippet(cpuCell, row.original)
		}),
		helper.accessor((jail) => (limited(jail) ? jail.memory : Number.MAX_SAFE_INTEGER), {
			id: 'memory',
			header: 'Memory',
			cell: ({ row }) => renderSnippet(memoryCell, row.original)
		}),
		helper.accessor((jail) => networkLabels(jail).join(' '), {
			id: 'network',
			header: 'Network',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(networkCell, row.original)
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

{#snippet nameCell(jail: Jail)}
	{@const status = jailStatus(jail, live.get(jail.ctId), now)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-baseline gap-1.5">
			<a
				href="/{hostname}/jail/{jail.ctId}/summary"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 truncate rounded-sm font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			>
				{jail.name}
			</a>
			<span class="text-muted-foreground shrink-0 font-mono text-xs">{jail.ctId}</span>
		</span>
		{#if checked}
			<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-2 text-xs">
				{@render dot(status.tone)}
				<span class="truncate" title={status.label}>{status.label}</span>
			</span>
		{:else}
			<span class="bg-muted my-0.5 block h-3 w-20 animate-pulse rounded" aria-hidden="true"></span>
			<span class="sr-only">Checking its state…</span>
		{/if}
	</div>
{/snippet}

{#snippet systemCell(jail: Jail)}
	{@const pool = rootPool(jail)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{TYPES[jail.type] ?? jail.type}</span>
		{#if pool}
			<span class="text-muted-foreground truncate text-xs">on {pool}</span>
		{/if}
	</div>
{/snippet}

{#snippet cpuCell(jail: Jail)}
	{@const state = live.get(jail.ctId)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">
			{#if limited(jail) && jail.cores}
				{jail.cores} {jail.cores === 1 ? 'core' : 'cores'}
			{:else}
				No Limit
			{/if}
		</span>
		{#if isRunning(state) && state?.pcpu !== null && state?.pcpu !== undefined}
			<span class="text-muted-foreground truncate text-xs tabular-nums">
				{Math.round(state.pcpu)}% used
			</span>
		{/if}
	</div>
{/snippet}

{#snippet memoryCell(jail: Jail)}
	{@const state = live.get(jail.ctId)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">
			{limited(jail) && jail.memory
				? formatBytesBinary(jail.memory, { fallback: '0 B' })
				: 'No Limit'}
		</span>
		{#if isRunning(state) && state?.memory}
			<span class="text-muted-foreground truncate text-xs tabular-nums">
				{formatBytesBinary(state.memory, { fallback: '0 B' })} used
			</span>
		{/if}
	</div>
{/snippet}

{#snippet networkCell(jail: Jail)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each networkLabels(jail) as label, index (index)}
			<span class="truncate text-sm" title={label}>{label}</span>
		{:else}
			<span class="text-muted-foreground truncate text-sm">None</span>
		{/each}
	</div>
{/snippet}

{#snippet rowActions(jail: Jail)}
	{@const state = live.get(jail.ctId)}
	{@const canPower = allowed('Guest.PowerMgmt', `/jail/${jail.ctId}`)}
	{@const canAllocate = allowed('Guest.Allocate', `/jail/${jail.ctId}`)}
	{@const waiting = !checked
		? 'Checking its state…'
		: acting.has(jail.ctId)
			? 'Wait for the last request to finish'
			: ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {jail.name}"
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
					if (removing || templating) event.preventDefault();
				}}
			>
				<MenuAction
					label="Start"
					icon="icon-[lucide--play]"
					blocked={waiting || powerBlock(state, 'start', canPower)}
					onSelect={() => void power(jail, 'start')}
				/>
				<MenuAction
					label="Stop"
					icon="icon-[lucide--square]"
					blocked={waiting || powerBlock(state, 'stop', canPower)}
					onSelect={() => void power(jail, 'stop')}
				/>
				<MenuAction
					label="Restart"
					icon="icon-[lucide--rotate-ccw]"
					blocked={waiting || powerBlock(state, 'restart', canPower)}
					onSelect={() => void power(jail, 'restart')}
				/>
				<MenuAction
					label="Make Template…"
					icon="icon-[lucide--layout-template]"
					blocked={waiting ||
						captureBlock(jail, state, canAllocate, jailTemplateTasks.on(hostname))}
					onSelect={() => (templating = jail)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={waiting || deleteBlock(state, canAllocate)}
					onSelect={() => (removing = jail)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Jail>)}
	{@const jail = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(jail)}
			<p class="text-muted-foreground truncate text-xs">
				{TYPES[jail.type] ?? jail.type} · {limited(jail) && jail.cores
					? `${jail.cores} ${jail.cores === 1 ? 'core' : 'cores'}`
					: 'No CPU limit'}
			</p>
		</div>
		{@render rowActions(jail)}
	</div>
{/snippet}

<svelte:head><title>Jails · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[hugeicons--prison] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Jails</span>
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
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Jail
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load(true)}
				aria-label="Refresh jails"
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
		<ServiceNotice message="Jails are off on this node." />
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
					{jails.length
						? 'The jails could not be refreshed. Showing the last loaded state.'
						: 'The jails could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load(true)}
					>Try Again</Button
				>
			</div>
		{/if}
		<DataTable
			data={jails}
			{columns}
			getRowId={(jail) => String(jail.ctId)}
			getRowLabel={(jail) => jail.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search names, IDs or switches…"
			fullWidthSearch
			emptyMessage="There are no jails on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if removing}
	{@const target = removing}
	{#key target.ctId}
		<Delete
			{hostname}
			jail={target}
			running={isRunning(live.get(target.ctId))}
			onClose={() => (removing = null)}
			onDone={() => void load(true)}
		/>
	{/key}
{/if}

{#if templating}
	{@const target = templating}
	{#key target.ctId}
		<MakeTemplate
			{hostname}
			jails={[target]}
			states={live}
			jail={target}
			onClose={() => (templating = null)}
		/>
	{/key}
{/if}

{#if creating}
	{#key creating}
		<Create {hostname} {jails} onClose={() => (creating = 0)} onCreated={() => void load(true)} />
	{/key}
{/if}
