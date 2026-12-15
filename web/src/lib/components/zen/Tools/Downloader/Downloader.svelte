<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		bulkDeleteDownloads,
		deleteDownload,
		getDownloadStorageChoices,
		getDownloadsResult,
		getSignedURL
	} from '$lib/api/utilities/downloader';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Progress } from '$lib/components/ui/progress/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type {
		Download,
		DownloadDeleteResult,
		DownloadStorageChoices
	} from '$lib/types/utilities/downloader';
	import { getAPIErrorText, isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type RowSelectionState
	} from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import {
		buildEntries,
		DEFAULT_CHOICES,
		deleteFailure,
		downloaderReason,
		isActive,
		kindLabel,
		kindOf,
		KINDS,
		linkOf,
		originOf,
		searchText,
		sizeText,
		statusOf,
		titleOf,
		type Entry,
		type Filter
	} from './downloader';
	import Edit from './Edit.svelte';
	import New from './New.svelte';
	import Upload from './Upload.svelte';

	type Dialog =
		| { kind: 'new' }
		| { kind: 'upload' }
		| { kind: 'edit'; download: Download }
		| { kind: 'delete'; targets: Download[] };

	const EMPTY: Record<Filter, string> = {
		all: 'Nothing downloaded yet. Start a download or upload files to use them for VMs and jails.',
		uncategorized: 'No general downloads yet.',
		'base-rootfs': 'No jail bases yet. Download a base.txz as a Jail Base to create jails from it.',
		'cloud-init': 'No cloud images yet. Download one as a Cloud Image to create cloud-init VMs.'
	};

	let { hostname }: { hostname: string } = $props();

	const host = untrack(() => hostname);
	const lifetime = new AbortController();

	let downloads = $state.raw<Download[] | null>(null);
	let choices = $state.raw<DownloadStorageChoices>(DEFAULT_CHOICES);
	let loadError = $state(false);
	let loading = $state(false);
	let filter = $state<Filter>('all');
	let selection = $state<RowSelectionState>({});
	let dialog = $state.raw<Dialog | null>(null);
	let linking = $state(false);
	let inflight = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let canLink = $derived(allowed('Sys.Audit', '/'));
	let changeBlock = $derived(canModify ? '' : 'You can’t change downloads');
	let entries = $derived(downloads ? buildEntries(downloads) : []);
	let shown = $derived(
		filter === 'all' ? entries : entries.filter((entry) => kindOf(entry.download) === filter)
	);
	let selected = $derived(entries.filter((entry) => selection[entry.key]));
	let active = $derived((downloads ?? []).some(isActive));
	let several = $derived(
		choices.choices.length > 1 || (downloads ?? []).some((download) => download.storagePool)
	);
	let filters = $derived<{ value: Filter; label: string; count: number }[]>([
		{ value: 'all', label: 'All', count: entries.length },
		...KINDS.map((entry) => ({
			value: entry.value,
			label: entry.plural,
			count: entries.filter((row) => kindOf(row.download) === entry.value).length
		}))
	]);

	async function load(quiet = false) {
		const mine = ++round;
		inflight = true;
		if (!quiet) loading = true;
		try {
			const result = await getDownloadsResult({ hostname: host, signal: lifetime.signal }).catch(
				() => null
			);
			if (lifetime.signal.aborted || mine !== round) return;
			if (!result || isAPIResponse(result)) {
				loadError = true;
				return;
			}
			downloads = result;
			loadError = false;
		} finally {
			if (!lifetime.signal.aborted && mine === round) {
				inflight = false;
				loading = false;
			}
		}
	}

	async function loadChoices() {
		const result = await getDownloadStorageChoices({
			hostname: host,
			signal: lifetime.signal
		}).catch(() => null);
		if (lifetime.signal.aborted) return;
		choices =
			result && !isAPIResponse(result)
				? result
				: {
						...DEFAULT_CHOICES,
						error: result ? getAPIErrorText(result, 'request_failed') : 'request_failed'
					};
	}

	void load();
	void loadChoices();

	const interval = useInterval(() => (storage.idle ? 60_000 : active ? 2_000 : 30_000), {
		callback: () => {
			if (storage.visible && !inflight) void load(true);
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && !inflight) void load(true);
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function open(next: Dialog) {
		if (next.kind === 'new' || next.kind === 'upload') void loadChoices();
		dialog = next;
	}

	async function link(entry: Entry): Promise<{ url: string; name: string } | null> {
		const target = linkOf(entry);
		if (linking || !target.name) return null;
		linking = true;
		try {
			const result = await getSignedURL(target.name, entry.download.uuid, host).catch(() => null);
			if (lifetime.signal.aborted) return null;
			if (!result || isAPIResponse(result)) {
				toast.error(
					result
						? downloaderReason(result, 'The link couldn’t be created.')
						: 'Sylve couldn’t be reached.',
					{ position: 'bottom-center' }
				);
				return null;
			}
			return { url: result.url, name: target.name.split('/').pop() || target.name };
		} finally {
			linking = false;
		}
	}

	async function save(entry: Entry) {
		const target = await link(entry);
		if (!target) return;
		const anchor = document.createElement('a');
		anchor.href = target.url;
		anchor.download = target.name;
		document.body.appendChild(anchor);
		try {
			anchor.click();
		} finally {
			anchor.remove();
		}
	}

	async function copy(entry: Entry) {
		const target = await link(entry);
		if (!target) return;
		try {
			await navigator.clipboard.writeText(new URL(target.url, window.location.origin).toString());
			toast.success('Link copied. It works for 2 hours', { position: 'bottom-center' });
		} catch {
			toast.error('The link couldn’t be copied', { position: 'bottom-center' });
		}
	}

	async function remove(targets: Download[]): Promise<Outcome> {
		let result: DownloadDeleteResult | APIResponse | null = null;
		try {
			result =
				targets.length === 1
					? await deleteDownload(targets[0].id, host)
					: await bulkDeleteDownloads(
							targets.map((download) => download.id),
							host
						);
		} catch {
			result = null;
		}
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		void load();
		if (isAPIResponse(result)) {
			return deleteFailure(
				result,
				targets,
				targets.length === 1 ? 'It couldn’t be deleted.' : 'They couldn’t be deleted.'
			);
		}
		selection = {};
		toast.success(
			targets.length === 1
				? `Deleted ${titleOf(targets[0])}`
				: `Deleted ${targets.length} downloads`,
			{ position: 'bottom-center' }
		);
		return { error: '' };
	}

	function editBlock(download: Download): string {
		if (changeBlock) return changeBlock;
		return isActive(download) ? 'Wait until it finishes' : '';
	}

	function linkBlock(entry: Entry): string {
		if (!canLink) return 'You can’t save files from the downloader';
		return linkOf(entry).blocked;
	}

	function iconOf(entry: Entry): string {
		if (entry.file) return 'icon-[lucide--file]';
		if (entry.download.type === 'torrent') return 'icon-[lucide--magnet]';
		if (entry.download.type === 'http') return 'icon-[lucide--globe]';
		return entry.download.isUpload ? 'icon-[lucide--upload]' : 'icon-[lucide--hard-drive]';
	}

	function deleteNote(targets: Download[]): string {
		const running = targets.some(isActive) ? ' Unfinished downloads stop first.' : '';
		if (targets.length > 1) {
			const listed = targets.slice(0, 4).map(titleOf);
			const more = targets.length - listed.length;
			return `Sylve deletes ${listed.join(', ')}${more ? ` and ${more} more` : ''} from this node, with anything extracted from them.${running}`;
		}
		const download = targets[0];
		const what =
			download.type === 'torrent'
				? 'the torrent and its files'
				: download.extractedPath
					? 'the file and what was extracted from it'
					: 'the file';
		const original =
			download.type === 'path' && !download.isUpload && download.url !== download.path
				? ` The original at ${download.url} stays.`
				: '';
		return `Sylve deletes ${what} from this node.${original}${running}`;
	}

	const helper = createColumnHelper<DataTableFeatures, Entry>();
	const all = helper.columns([
		helper.accessor((entry) => entry.name, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row)
		}),
		helper.accessor((entry) => (entry.file ? '' : kindLabel(kindOf(entry.download))), {
			id: 'type',
			header: 'Type',
			cell: ({ row }) => renderSnippet(typeCell, row.original)
		}),
		helper.accessor((entry) => (entry.file ? '' : statusOf(entry.download).label), {
			id: 'status',
			header: 'Status',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.accessor((entry) => entry.size, {
			id: 'size',
			header: 'Size',
			sortFn: 'basic',
			cell: ({ row }) => renderSnippet(sizeCell, row.original)
		}),
		helper.accessor((entry) => entry.download.storagePool || 'Default', {
			id: 'storage',
			header: 'Storage',
			cell: ({ row }) => renderSnippet(storageCell, row.original)
		}),
		helper.accessor((entry) => entry.added, {
			id: 'added',
			header: 'Added',
			sortFn: 'basic',
			cell: ({ row }) => renderSnippet(addedCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
	let columns = $derived(all.filter((column) => column.id !== 'storage' || several));
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(row: Row<DataTableFeatures, Entry>)}
	{@const entry = row.original}
	{@const origin = originOf(entry)}
	{@const open = row.getIsExpanded()}
	<div class="flex min-w-0 items-start gap-2.5 {row.depth > 0 ? 'pl-6' : ''}">
		<span class="{iconOf(entry)} text-muted-foreground mt-0.5 size-4 shrink-0" aria-hidden="true"
		></span>
		<div class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] justify-items-start">
			{#if row.getCanExpand()}
				<button
					type="button"
					class="group focus-visible:ring-ring flex max-w-full min-w-0 items-center gap-1.5 rounded-sm text-left focus-visible:ring-2 focus-visible:outline-none"
					aria-expanded={open}
					onclick={row.getToggleExpandedHandler()}
				>
					<span
						class="text-zen-highlight-foreground min-w-0 truncate font-medium underline-offset-4 group-hover:underline"
						title={entry.name}>{entry.name}</span
					>
					<span
						class="icon-[lucide--chevron-right] text-muted-foreground group-hover:text-foreground size-4 shrink-0 transition-transform {open
							? 'rotate-90'
							: ''}"
						aria-hidden="true"
					></span>
				</button>
			{:else}
				<span class="max-w-full truncate font-medium" title={entry.name}>{entry.name}</span>
			{/if}
			{#if origin}
				<span class="text-muted-foreground max-w-full truncate text-xs" title={origin}
					>{origin}</span
				>
			{/if}
		</div>
	</div>
{/snippet}

{#snippet typeCell(entry: Entry)}
	{#if !entry.file}
		<span class="block truncate">{kindLabel(kindOf(entry.download))}</span>
	{/if}
{/snippet}

{#snippet statusCell(entry: Entry)}
	{#if !entry.file}
		{@const status = statusOf(entry.download)}
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1">
			<span class="flex min-w-0 items-center gap-2">
				<Dot tone={status.tone} busy={status.busy} />
				<span class="truncate">{status.label}</span>
				{#if status.phase === 'downloading'}
					<span class="text-muted-foreground ml-auto shrink-0 text-xs tabular-nums">
						{status.note}
					</span>
				{/if}
			</span>
			{#if status.phase === 'downloading'}
				<Progress
					value={Math.min(99, entry.download.progress)}
					max={100}
					class="h-1.5"
					aria-label="Progress of {entry.name}"
				/>
			{:else if status.note}
				<span
					class="truncate text-xs {status.tone === 'danger'
						? 'text-destructive'
						: 'text-muted-foreground'}"
					title={status.detail || status.note}>{status.note}</span
				>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet sizeCell(entry: Entry)}
	<span class="block truncate tabular-nums">{sizeText(entry)}</span>
{/snippet}

{#snippet storageCell(entry: Entry)}
	{#if !entry.file}
		<span class="block truncate">{entry.download.storagePool || 'Default'}</span>
	{/if}
{/snippet}

{#snippet addedCell(entry: Entry)}
	{#if !entry.file && entry.added}
		<span class="block truncate" title={new Date(entry.added).toLocaleString()}>
			{dateToAgo(entry.download.createdAt)}
		</span>
	{/if}
{/snippet}

{#snippet rowActions(entry: Entry)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {entry.name}"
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
					label="Save to Computer"
					icon="icon-[lucide--download]"
					blocked={linkBlock(entry)}
					onSelect={() => void save(entry)}
				/>
				<MenuAction
					label="Copy Link"
					icon="icon-[lucide--link]"
					blocked={linkBlock(entry)}
					onSelect={() => void copy(entry)}
				/>
				{#if !entry.file}
					<DropdownMenu.Separator />
					<MenuAction
						label="Edit…"
						icon="icon-[lucide--pencil]"
						blocked={editBlock(entry.download)}
						onSelect={() => open({ kind: 'edit', download: entry.download })}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete…"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={changeBlock}
						onSelect={() => open({ kind: 'delete', targets: [entry.download] })}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Entry>)}
	{@const entry = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1.5">
			{@render nameCell(row)}
			{#if !entry.file}
				<div class="pl-6.5">{@render statusCell(entry)}</div>
			{/if}
			<p class="text-muted-foreground truncate text-xs {row.depth > 0 ? 'pl-12.5' : 'pl-6.5'}">
				{(entry.file
					? [sizeText(entry)]
					: [
							kindLabel(kindOf(entry.download)),
							sizeText(entry),
							several ? entry.download.storagePool || 'Default' : '',
							entry.added ? dateToAgo(entry.download.createdAt) : ''
						]
				)
					.filter(Boolean)
					.join(' · ')}
			</p>
		</div>
		{@render rowActions(entry)}
	</div>
{/snippet}

{#snippet toolbar()}
	{#if canModify && selected.length}
		<Button
			variant="outline"
			class="text-destructive h-9 gap-2"
			onclick={() => open({ kind: 'delete', targets: selected.map((entry) => entry.download) })}
		>
			<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
			Delete Selected ({selected.length})
		</Button>
	{/if}
	<div
		class="bg-muted flex h-9 w-full items-center overflow-x-auto rounded-md p-0.5 @2xl:inline-flex @2xl:w-auto"
		role="radiogroup"
		aria-label="Type"
	>
		{#each filters as option (option.value)}
			<button
				type="button"
				role="radio"
				aria-checked={filter === option.value}
				class="h-8 flex-1 rounded px-3 text-sm whitespace-nowrap transition-colors @2xl:flex-none {filter ===
				option.value
					? 'bg-background font-medium shadow-sm'
					: 'text-muted-foreground hover:text-foreground'}"
				onclick={() => (filter = option.value)}
			>
				{option.label}
				<span class="text-muted-foreground ml-1 tabular-nums">{option.count}</span>
			</button>
		{/each}
	</div>
{/snippet}

<svelte:head><title>Downloader · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[material-symbols--download] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Tools</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Downloader</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Download"
				icon="icon-[lucide--plus]"
				reason={changeBlock}
				onclick={() => open({ kind: 'new' })}
			/>
			<BlockedButton
				label="Upload"
				icon="icon-[lucide--upload]"
				variant="outline"
				reason={changeBlock}
				onclick={() => open({ kind: 'upload' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh downloads"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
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
				{downloads ? 'The downloads couldn’t be refreshed.' : 'The downloads couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	<DataTable
		data={shown}
		{columns}
		getRowId={(entry) => entry.key}
		getRowLabel={(entry) => entry.name}
		getSubRows={(entry) => entry.children}
		globalFilterFn={(row, _columnId, value) =>
			searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialSorting={[{ id: 'added', desc: true }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		bind:selection
		selectable={canModify}
		selectionBlock={(entry) =>
			entry.file ? 'Files go with their torrent. Select the torrent' : ''}
		loading={downloads === null && !loadError}
		searchPlaceholder="Search names, sources or types…"
		fullWidthSearch
		columnWidths={{ name: '30%', status: '24%', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage={EMPTY[filter]}
		{toolbar}
		toolbarRow="mobile"
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'new'}
	<New hostname={host} {choices} onClose={() => (dialog = null)} onStarted={() => void load()} />
{:else if dialog?.kind === 'upload'}
	<Upload hostname={host} {choices} onClose={() => (dialog = null)} onAdded={() => void load()} />
{:else if dialog?.kind === 'edit'}
	<Edit
		hostname={host}
		download={dialog.download}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog?.kind === 'delete'}
	{@const targets = dialog.targets}
	<Confirm
		title={targets.length === 1
			? `Delete ${titleOf(targets[0])}?`
			: `Delete ${targets.length} Downloads?`}
		icon="icon-[lucide--trash-2]"
		action={targets.length === 1 ? 'Delete' : `Delete ${targets.length} Downloads`}
		busy="Deleting…"
		destructive
		onConfirm={() => remove(targets)}
		onClose={() => (dialog = null)}
	>
		<span class="block">{deleteNote(targets)}</span>
	</Confirm>
{/if}
