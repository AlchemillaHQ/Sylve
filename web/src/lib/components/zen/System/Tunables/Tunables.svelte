<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { listTunables, removeTunable } from '$lib/api/system/tunables';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { Tunable } from '$lib/types/system/tunables';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type SortingState
	} from '@tanstack/svelte-table';
	import { Debounced, watch } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import Edit from './Edit.svelte';
	import { SORT_FIELDS, tunableReason } from './tunables';
	import Value from './Value.svelte';

	type Filter = 'all' | 'configured';
	type Dialog = { kind: 'edit' | 'view' | 'release'; tunable: Tunable };

	let { hostname }: { hostname: string } = $props();

	const host = untrack(() => hostname);
	const lifetime = new AbortController();

	let filter = $state<Filter>('all');
	let sorting = $state<SortingState>([{ id: 'name', desc: false }]);
	let searchText = $state('');
	let pageOffset = $state(0);
	let pageSize = $state(25);
	const search = new Debounced(() => searchText, 300);

	let rows = $state.raw<Tunable[] | null>(null);
	let total = $state(0);
	let everything = $state<number | null>(null);
	let configured = $state.raw<Set<string> | null>(null);
	let loadError = $state('');
	let loading = $state(false);
	let dialog = $state.raw<Dialog | null>(null);
	let round = 0;
	let configuredRound = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(host)));
	let block = $derived(canModify ? '' : 'You can’t change tunables on this node');
	let query = $derived(search.current.trim());
	let request = $derived(JSON.stringify({ filter, query, sorting, pageOffset, pageSize }));

	onDestroy(() => lifetime.abort());

	async function load() {
		const mine = ++round;
		const signal = lifetime.signal;
		loading = true;
		try {
			const page = await listTunables(
				{
					page: Math.floor(pageOffset / pageSize) + 1,
					size: pageSize,
					sortField: SORT_FIELDS[sorting[0]?.id ?? 'name'] ?? 'name',
					sortDir: sorting[0]?.desc ? 'desc' : 'asc',
					search: query,
					configuredOnly: filter === 'configured'
				},
				{ hostname: host, signal }
			);
			if (signal.aborted || mine !== round) return;
			if (isAPIResponse(page)) {
				loadError = tunableReason(page, 'The tunables couldn’t be loaded.');
				return;
			}
			rows = page.data;
			total = page.total ?? page.last_page * pageSize;
			if (filter === 'all' && !query) everything = total;
			loadError = '';
		} catch (error) {
			if (!signal.aborted && !isRequestCancellation(error) && mine === round) {
				loadError = 'The tunables couldn’t be loaded.';
			}
		} finally {
			if (!signal.aborted && mine === round) loading = false;
		}
	}

	async function loadConfigured() {
		const mine = ++configuredRound;
		const signal = lifetime.signal;
		const names: string[] = [];
		try {
			for (let page = 1; page <= 20; page++) {
				const result = await listTunables(
					{
						page,
						size: 100,
						sortField: 'name',
						sortDir: 'asc',
						search: '',
						configuredOnly: true
					},
					{ hostname: host, signal }
				);
				if (signal.aborted || mine !== configuredRound || isAPIResponse(result)) return;
				names.push(...result.data.map((tunable) => tunable.name));
				if (page >= result.last_page) break;
			}
			configured = new Set(names);
		} catch {
			return;
		}
	}

	watch(
		() => request,
		() => void load()
	);
	void loadConfigured();

	function refresh() {
		void load();
		void loadConfigured();
	}

	function editBlock(tunable: Tunable): string {
		return block || (tunable.writable ? '' : 'It’s read-only');
	}

	function managed(tunable: Tunable): boolean {
		return configured?.has(tunable.name) ?? false;
	}

	async function release(tunable: Tunable): Promise<Outcome> {
		const response = await removeTunable(tunable.name, { hostname: host }).catch(() => null);
		if (!response) return { error: 'Sylve couldn’t be reached.' };
		if (response.status !== 'success') {
			return { error: tunableReason(response, 'Sylve couldn’t stop managing it.') };
		}
		toast.success(`Sylve no longer manages ${tunable.name}`, { position: 'bottom-center' });
		refresh();
		return { error: '' };
	}

	const helper = createColumnHelper<DataTableFeatures, Tunable>();
	const columns = helper.columns([
		helper.accessor((tunable) => tunable.name, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((tunable) => tunable.value, {
			id: 'value',
			header: 'Value',
			cell: ({ row }) => renderSnippet(valueCell, row.original)
		}),
		helper.accessor((tunable) => tunable.type, {
			id: 'type',
			header: 'Type',
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.accessor((tunable) => tunable.writable, {
			id: 'status',
			header: 'Status',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(tunable: Tunable)}
	{#if editBlock(tunable)}
		<span class="block truncate font-mono text-sm" title={tunable.name}>{tunable.name}</span>
	{:else}
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground block max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-mono text-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			aria-label="Edit {tunable.name}"
			title={tunable.name}
			onclick={() => (dialog = { kind: 'edit', tunable })}
		>
			{tunable.name}
		</button>
	{/if}
{/snippet}

{#snippet valueCell(tunable: Tunable)}
	{#if tunable.value}
		<span class="block truncate font-mono text-xs" title={tunable.value.slice(0, 400)}>
			{tunable.value}
		</span>
	{:else}
		<span class="text-muted-foreground text-xs">Empty</span>
	{/if}
{/snippet}

{#snippet typeCell(tunable: Tunable)}
	<span class="text-muted-foreground font-mono text-xs">{tunable.type || '—'}</span>
{/snippet}

{#snippet statusCell(tunable: Tunable)}
	{#if managed(tunable)}
		<span
			class="bg-zen-highlight text-zen-highlight-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
		>
			Set by Sylve
		</span>
	{:else if tunable.writable}
		<span class="text-muted-foreground text-xs">Writable</span>
	{:else}
		<span class="text-muted-foreground flex items-center gap-1.5 text-xs">
			<span class="icon-[lucide--lock] size-3.5 shrink-0" aria-hidden="true"></span>
			Read-Only
		</span>
	{/if}
{/snippet}

{#snippet rowActions(tunable: Tunable)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {tunable.name}"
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
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label="Edit Value…"
					icon="icon-[lucide--pencil]"
					blocked={editBlock(tunable)}
					onSelect={() => (dialog = { kind: 'edit', tunable })}
				/>
				<MenuAction
					label="View Value"
					icon="icon-[lucide--eye]"
					blocked={tunable.value ? '' : 'It’s empty'}
					onSelect={() => (dialog = { kind: 'view', tunable })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Stop Managing…"
					icon="icon-[lucide--unlink]"
					blocked={block || (managed(tunable) ? '' : 'Sylve doesn’t manage it')}
					onSelect={() => (dialog = { kind: 'release', tunable })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Tunable>)}
	{@const tunable = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(tunable)}
			{@render valueCell(tunable)}
			<div class="flex min-w-0 items-center gap-3">
				{@render typeCell(tunable)}
				{@render statusCell(tunable)}
			</div>
		</div>
		{@render rowActions(tunable)}
	</div>
{/snippet}

{#snippet toolbar()}
	<div
		class="bg-muted flex h-9 w-full items-center rounded-md p-0.5 @2xl:inline-flex @2xl:w-auto"
		role="radiogroup"
		aria-label="Show"
	>
		{#each [['all', 'All', everything], ['configured', 'Set by Sylve', configured?.size ?? null]] as const as [value, label, count] (value)}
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
				{#if count !== null}
					<span class="text-muted-foreground ml-1 tabular-nums">{count.toLocaleString()}</span>
				{/if}
			</button>
		{/each}
	</div>
{/snippet}

<svelte:head><title>Tunables · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--tune-variant] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">System</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Tunables</Breadcrumb.Page>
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
			onclick={refresh}
			aria-label="Refresh tunables"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>

	{#if loadError}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="alert"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{rows ? 'The tunables couldn’t be refreshed.' : loadError}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}

	<DataTable
		data={rows ?? []}
		{columns}
		getRowId={(tunable) => tunable.name}
		getRowLabel={(tunable) => tunable.name}
		serverRowCount={total}
		bind:sorting
		bind:searchText
		bind:pageOffset
		bind:pageSize
		pageResetKey={JSON.stringify([filter, query])}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={25}
		pageSizeOptions={[25, 50, 100]}
		loading={rows === null && !loadError}
		searchPlaceholder="Search tunable names…"
		fullWidthSearch
		columnWidths={{ type: '6rem', status: '9rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage={filter === 'configured'
			? query
				? 'No tunable set by Sylve matches that name.'
				: 'Sylve hasn’t set any tunables. Edit one and Sylve applies it at every boot.'
			: query
				? 'No tunable matches that name.'
				: 'No tunables found.'}
		{toolbar}
		toolbarRow="mobile"
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'edit'}
	<Edit
		hostname={host}
		tunable={dialog.tunable}
		onClose={() => (dialog = null)}
		onSaved={refresh}
	/>
{:else if dialog?.kind === 'view'}
	<Value tunable={dialog.tunable} onClose={() => (dialog = null)} />
{:else if dialog?.kind === 'release'}
	{@const tunable = dialog.tunable}
	<Confirm
		title="Stop managing {tunable.name}?"
		icon="icon-[lucide--unlink]"
		action="Stop Managing"
		busy="Stopping…"
		onConfirm={() => release(tunable)}
		onClose={() => (dialog = null)}
	>
		<span class="block">
			Sylve stops applying it at boot. The current value stays until the next reboot, then FreeBSD’s
			default or /etc/sysctl.conf applies.
		</span>
	</Confirm>
{/if}
