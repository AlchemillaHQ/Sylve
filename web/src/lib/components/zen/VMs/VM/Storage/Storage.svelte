<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getBasicSettings } from '$lib/api/system/settings';
	import { getDownloadsResult } from '$lib/api/utilities/downloader';
	import { getVMsResult } from '$lib/api/vm/vm';
	import { storageUpdate } from '$lib/api/vm/storage';
	import { getDatasetsResult } from '$lib/api/zfs/datasets';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { VM, VMStorage } from '$lib/types/vm/vm';
	import type { Dataset } from '$lib/types/zfs/dataset';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { getISOs, type DownloadImageOption } from '$lib/utils/utilities/downloader';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { editBlock } from '../../vms';
	import { getVMPage } from '../context';
	import Add from './Add.svelte';
	import Detach from './Detach.svelte';
	import Edit from './Edit.svelte';
	import {
		EMULATIONS,
		isDisk,
		KINDS,
		sourceOf,
		storageProblem,
		TYPES,
		type Kind,
		type PoolChoice
	} from './storage';

	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));
	const lifetime = new AbortController();

	let pools = $state.raw<PoolChoice[]>([]);
	let images = $state.raw<DownloadImageOption[] | null>(null);
	let filesystems = $state.raw<Dataset[]>([]);
	let volumes = $state.raw<Dataset[]>([]);
	let others = $state.raw<VM[]>([]);
	let adding = $state<Kind | null>(null);
	let editing = $state.raw<VMStorage | null>(null);
	let detaching = $state.raw<VMStorage | null>(null);
	let flipping = $state<number | null>(null);

	let vm = $derived(page.vm);
	let block = $derived(vm ? editBlock(vm, allowed('Guest.Config.Disk', path)) : 'Loading');
	let usable = $derived(pools.filter((pool) => !pool.blocked));
	let addBlocks = $derived<Record<Kind, string>>({
		empty: block || poolBlock(),
		image:
			block ||
			poolBlock() ||
			(images?.some((image) => image.kind === 'disk')
				? ''
				: 'Download a disk image in Utilities › Downloader first'),
		media: block || (images?.length ? '' : 'Download an ISO in Utilities › Downloader first'),
		folder: block || (hostAdmin ? '' : 'Only host administrators can share folders'),
		import: block || (hostAdmin ? '' : 'Only host administrators can import storage')
	});

	function poolBlock(): string {
		if (pools.length === 0) return 'This node has no pools Sylve can use';
		return usable.length ? '' : 'You can’t use space on any pool';
	}

	async function load() {
		const options = { hostname, signal: lifetime.signal };
		const [settings, poolList, downloads, fsList, volumeList, list] = await Promise.all([
			asResult(getBasicSettings(hostname)),
			hostDetail(hostname, () => asResult(getPoolsResult(false, options)), []),
			asResult(getDownloadsResult(options)),
			hostAdmin ? asResult(getDatasetsResult('FILESYSTEM', hostname, lifetime.signal)) : [],
			hostAdmin ? asResult(getDatasetsResult('VOLUME', hostname, lifetime.signal)) : [],
			asResult(getVMsResult(options))
		]);
		if (lifetime.signal.aborted) return;
		const free = new Map(
			Array.isArray(poolList) ? poolList.map((pool) => [pool.name, pool.free]) : []
		);
		const names = settings && !isAPIResponse(settings) ? settings.pools : [];
		pools = names.map((name) => ({
			name,
			free: free.get(name) ?? null,
			blocked: allowed('Datastore.AllocateSpace', `/storage/${name}`)
				? ''
				: 'You can’t use space on this pool'
		}));
		images = Array.isArray(downloads) ? getISOs(downloads, true) : [];
		filesystems = Array.isArray(fsList) ? fsList : [];
		volumes = Array.isArray(volumeList) ? volumeList : [];
		if (Array.isArray(list)) others = list.filter((entry) => entry.rid !== rid);
	}

	void load().catch(() => undefined);
	onMount(() => {
		const toolbar = page.setToolbar(addMenu);
		const refresh = page.onRefresh(load);
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	async function flip(storage: VMStorage) {
		if (flipping !== null) return;
		const name = storage.name || 'The device';
		flipping = storage.id;
		try {
			const result = await storageUpdate(
				rid,
				storage.id,
				{ enable: !storage.enable },
				{ hostname }
			);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(storageProblem(result, `${name} couldn’t be changed.`).message, {
					position: 'bottom-center'
				});
			} else {
				toast.success(`${name} turned ${storage.enable ? 'off' : 'on'}`, {
					position: 'bottom-center'
				});
				await page.refresh();
			}
		} catch {
			if (!lifetime.signal.aborted) {
				toast.error(`${name} couldn’t be changed.`, { position: 'bottom-center' });
			}
		} finally {
			if (!lifetime.signal.aborted) flipping = null;
		}
	}

	function summaryOf(storage: VMStorage): string {
		const parts = [EMULATIONS[storage.emulation]];
		if (isDisk(storage)) parts.push(formatBytesBinary(storage.size));
		if (storage.type === 'filesystem') parts.push(`Tag ${storage.filesystemTarget}`);
		else parts.push(`Boot ${storage.bootOrder ?? 0}`);
		return parts.join(' · ');
	}

	function sizeOf(storage: VMStorage): string {
		return isDisk(storage) ? formatBytesBinary(storage.size) : '—';
	}

	const helper = createColumnHelper<DataTableFeatures, VMStorage>();
	const columns = helper.columns([
		helper.accessor((storage) => storage.name ?? '', {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((storage) => EMULATIONS[storage.emulation], {
			id: 'emulation',
			header: 'Emulation'
		}),
		helper.accessor((storage) => (isDisk(storage) ? storage.size : -1), {
			id: 'size',
			header: 'Size',
			cell: ({ row }) => sizeOf(row.original)
		}),
		helper.accessor(
			(storage) =>
				storage.type === 'filesystem' ? Number.MAX_SAFE_INTEGER : (storage.bootOrder ?? 0),
			{
				id: 'bootOrder',
				header: 'Boot Order',
				cell: ({ row }) =>
					row.original.type === 'filesystem' ? '—' : String(row.original.bootOrder ?? 0)
			}
		),
		helper.accessor((storage) => sourceOf(storage, images), {
			id: 'source',
			header: 'Source',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(sourceCell, row.original)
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

{#snippet addMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<div
					class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
				>
					<button
						type="button"
						class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 @xl:px-3"
						{...props}
					>
						<span class="icon-[lucide--plus] text-muted-foreground size-4" aria-hidden="true"
						></span>
						Add Storage
						<span
							class="icon-[lucide--chevron-down] text-muted-foreground size-4"
							aria-hidden="true"
						></span>
					</button>
				</div>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-60">
			{#each ['empty', 'image', 'media'] as const as kind (kind)}
				<MenuAction
					label={KINDS[kind].label}
					icon={KINDS[kind].icon}
					blocked={addBlocks[kind]}
					onSelect={() => (adding = kind)}
				/>
			{/each}
			<DropdownMenu.Separator />
			{#each ['folder', 'import'] as const as kind (kind)}
				<MenuAction
					label={KINDS[kind].label}
					icon={KINDS[kind].icon}
					blocked={addBlocks[kind]}
					onSelect={() => (adding = kind)}
				/>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(storage: VMStorage)}
	<div class="flex min-w-0 items-center gap-2.5">
		<span
			class="{TYPES[storage.type].icon} text-muted-foreground size-4 shrink-0"
			aria-hidden="true"
		></span>
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
			<span class="flex min-w-0 items-center gap-2">
				<span class="truncate font-medium {storage.enable ? '' : 'text-muted-foreground'}">
					{storage.name || 'Unnamed'}
				</span>
				{#if !storage.enable}
					<span
						class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
						>Off</span
					>
				{/if}
			</span>
			<span class="text-muted-foreground truncate text-xs">
				{TYPES[storage.type].label}{storage.type === 'filesystem' && storage.readOnly
					? ' · Read-Only'
					: ''}
			</span>
		</div>
	</div>
{/snippet}

{#snippet sourceCell(storage: VMStorage)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span
			class="truncate text-left font-mono text-xs [direction:rtl]"
			title={sourceOf(storage, images)}><bdi>{sourceOf(storage, images)}</bdi></span
		>
		{#if storage.type === 'filesystem'}
			<span class="text-muted-foreground truncate text-xs">Tag {storage.filesystemTarget}</span>
		{/if}
	</div>
{/snippet}

{#snippet rowActions(storage: VMStorage)}
	{@const waiting = flipping !== null ? 'Wait for the last change to finish' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {storage.name || 'this device'}"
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
					onSelect={() => (editing = storage)}
				/>
				<MenuAction
					label={storage.enable ? 'Turn Off' : 'Turn On'}
					icon={storage.enable ? 'icon-[lucide--circle-off]' : 'icon-[lucide--circle-check]'}
					blocked={block || waiting}
					onSelect={() => void flip(storage)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Detach"
					icon="icon-[lucide--unplug]"
					destructive
					blocked={block}
					onSelect={() => (detaching = storage)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, VMStorage>)}
	{@const storage = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(storage)}
			<p class="text-muted-foreground truncate pl-6.5 text-xs">{summaryOf(storage)}</p>
		</div>
		{@render rowActions(storage)}
	</div>
{/snippet}

{#if vm}
	<DataTable
		data={vm.storages}
		{columns}
		getRowId={(storage) => String(storage.id)}
		getRowLabel={(storage) => storage.name || 'Unnamed'}
		initialSorting={[{ id: 'bootOrder', desc: false }]}
		initialPageSize={100}
		columnWidths={{ emulation: '9rem', size: '6.5rem', bootOrder: '8rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage="No storage is attached to this VM."
		compact
		{mobileRow}
	/>

	{#if adding}
		<Add
			{hostname}
			{vm}
			kind={adding}
			{pools}
			images={images ?? []}
			{filesystems}
			{volumes}
			{others}
			onClose={() => (adding = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}

	{#if editing}
		<Edit
			{hostname}
			{vm}
			storage={editing}
			{pools}
			{hostAdmin}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}

	{#if detaching}
		<Detach
			{hostname}
			{vm}
			storage={detaching}
			onClose={() => (detaching = null)}
			onDone={() => void page.refresh()}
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
