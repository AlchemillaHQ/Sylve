<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getContainers } from '$lib/api/container/container';
	import {
		deleteContainerImage,
		getContainerImagePulls,
		getContainerImages,
		pruneContainerImages
	} from '$lib/api/container/resources';
	import { getBasicSettings } from '$lib/api/system/settings';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { containerTitle, type ContainerListItem } from '$lib/types/container/container';
	import type { APIResponse } from '$lib/types/common';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row as TableRow } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import ServiceNotice from '../../Shares/iSCSI/ServiceNotice.svelte';
	import Create from '../Create/Create.svelte';
	import {
		containerStem,
		count,
		nameOf,
		newerBuild,
		osLabel,
		recallImages,
		referenceOf,
		rememberImages,
		rowsOf,
		snapshotLabels,
		untagged,
		unusedImage,
		usersOf,
		type Row
	} from './images';
	import Pull from './Pull.svelte';
	import { dismissPull, pulls, startPull, syncPulls, type Pull as Pulling } from './pulls.svelte';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'pull' | 'prune' } | { kind: 'delete' | 'create'; key: string };

	const host = untrack(() => hostname);
	const remembered = recallImages(host);
	const lifetime = new AbortController();

	let pools = $state.raw<string[] | null>(remembered?.pools ?? null);
	let rows = $state.raw<Row[] | null>(remembered?.rows ?? null);
	let containers = $state.raw<ContainerListItem[]>(remembered?.containers ?? []);
	let failedPools = $state.raw<string[]>([]);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('containers'));
	let active = $derived(pulls.running(hostname));
	let failures = $derived(pulls.failed(hostname));
	let dismissing: string[] = [];
	let several = $derived((pools?.length ?? 0) > 1);
	let canCreate = $derived(allowed('Guest.Allocate', '/container/*'));
	let choices = $derived((pools ?? []).map((name) => ({ name, blocked: manageBlock(name) })));
	let unused = $derived((rows ?? []).filter(unusedImage));
	let prunable = $derived(unused.filter((row) => !manageBlock(row.pool)));
	let pullBlock = $derived(
		pools === null
			? 'Loading…'
			: !pools.length
				? 'No pools are set up for containers'
				: choices.every((pool) => pool.blocked)
					? `You can’t pull images to ${several ? 'these pools' : 'this pool'}`
					: ''
	);
	let pruneBlock = $derived(
		rows === null
			? 'Loading…'
			: active.length
				? 'Wait until the pulls finish'
				: !unused.length
					? 'Every image is in use'
					: !prunable.length
						? `You can’t remove images from ${several ? 'these pools' : 'this pool'}`
						: ''
	);
	let current = $derived(
		dialog && 'key' in dialog
			? (rows?.find((row) => row.key === (dialog as { key: string }).key) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const settings = await getBasicSettings(host).catch(() => null);
			if (closed || mine !== round) return;
			if (!settings || isAPIResponse(settings)) {
				failed = true;
				return;
			}
			const usable = settings.pools;
			const [lists, list] = await Promise.all([
				Promise.all(
					usable.map(async (pool) => {
						const [images, pending] = await Promise.all([
							getContainerImages(pool, host).catch(() => null),
							getContainerImagePulls(pool, host).catch(() => null)
						]);
						return { pool, images, pending };
					})
				),
				getContainers(host, lifetime.signal).catch(() => null)
			]);
			if (closed || mine !== round) return;
			const previous = rows ?? [];
			failed = false;
			pools = usable;
			if (Array.isArray(list)) containers = list;
			rows = lists.flatMap(({ pool, images }) =>
				images ? rowsOf(pool, images) : previous.filter((row) => row.pool === pool)
			);
			failedPools = lists.filter((entry) => !entry.images).map((entry) => entry.pool);
			rememberImages(host, { pools: usable, rows, containers });
			for (const { pool, pending } of lists) if (pending) syncPulls(host, pool, pending);
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	onMount(() =>
		pulls.listen((pull) => {
			if (pull.hostname === host) void load();
		})
	);
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	function manageBlock(pool: string): string {
		return allowed('Datastore.AllocateTemplate', `/storage/${pool}`)
			? ''
			: 'You can’t manage images on this pool';
	}

	function labelOf(row: Row): string {
		return nameOf(row) || row.id.slice(0, 12);
	}

	function usedReason(row: Row): string {
		const { known, others } = usersOf(row, containers);
		if (known.length === 1 && !others) return `${containerTitle(known[0])} uses this image`;
		return `${count(row.containers.length, 'container uses', 'containers use')} this image`;
	}

	function deleteBlock(row: Row): string {
		if (row.containers.length) return usedReason(row);
		if (!untagged(row) && pulls.has(host, row.pool, nameOf(row)))
			return 'Wait until its pull finishes';
		return manageBlock(row.pool);
	}

	function createBlock(row: Row): string {
		if (!canCreate) return 'You can’t create containers';
		if (untagged(row)) return 'Old builds can’t be used for new containers';
		return '';
	}

	function repullBlock(row: Row): string {
		if (pulls.has(host, row.pool, nameOf(row))) return 'Already being pulled';
		return manageBlock(row.pool);
	}

	async function repull(row: Row) {
		const outcome = await startPull(host, row.pool, nameOf(row), row.os);
		if (outcome.error) {
			toast.error(`${nameOf(row)} couldn’t be pulled`, {
				description: outcome.detail || outcome.error,
				position: 'bottom-center'
			});
		}
	}

	async function dismiss(pull: Pulling) {
		if (dismissing.includes(pull.key)) return;
		dismissing = [...dismissing, pull.key];
		const outcome = await dismissPull(pull);
		dismissing = dismissing.filter((key) => key !== pull.key);
		if (outcome.error) {
			toast.error(outcome.error, {
				description: outcome.detail || undefined,
				position: 'bottom-center'
			});
		} else if (pull.status === 'running') {
			toast.success(`Stopped pulling ${pull.image}`, { position: 'bottom-center' });
		}
	}

	function outcomeOf(result: APIResponse | null): Outcome {
		const problem = result
			? describeContainerError(result)
			: { title: 'Sylve couldn’t be reached.', detail: '' };
		return { error: problem.title, detail: problem.detail };
	}

	async function remove(row: Row): Promise<Outcome> {
		const result = await deleteContainerImage(row.pool, row.id, host).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted ${labelOf(row)}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		return outcomeOf(result);
	}

	async function prune(): Promise<Outcome> {
		const total = prunable.length;
		for (const pool of new Set(prunable.map((row) => row.pool))) {
			const result = await pruneContainerImages(pool, host).catch(() => null);
			if (result?.status !== 'success') {
				void load();
				const outcome = outcomeOf(result);
				return several ? { ...outcome, error: `${pool}: ${outcome.error}` } : outcome;
			}
		}
		toast.success(`Removed ${count(total, 'unused image', 'unused images')}`, {
			position: 'bottom-center'
		});
		void load();
		return { error: '' };
	}

	const helper = createColumnHelper<DataTableFeatures, Row>();
	let columns = $derived(
		helper.columns([
			helper.accessor((row) => `${row.names.join(' ')} ${row.previous} ${row.id}`, {
				id: 'image',
				header: 'Image',
				cell: ({ row }) => renderSnippet(imageCell, row.original)
			}),
			helper.accessor((row) => referenceOf(nameOf(row)).tag, {
				id: 'tag',
				header: 'Tag',
				cell: ({ row }) => renderSnippet(tagCell, row.original)
			}),
			helper.accessor((row) => osLabel(row.os), {
				id: 'os',
				header: 'OS',
				cell: ({ row }) => renderSnippet(osCell, row.original)
			}),
			helper.accessor(
				(row) =>
					[
						...usersOf(row, containers).known.map((container) => containerTitle(container)),
						...snapshotLabels(row, containers)
					].join(' '),
				{
					id: 'used',
					header: 'Used By',
					cell: ({ row }) => renderSnippet(usedCell, row.original)
				}
			),
			...(several
				? [
						helper.accessor((row) => row.pool, {
							id: 'pool',
							header: 'Pool',
							cell: ({ row }) => renderSnippet(poolCell, row.original)
						})
					]
				: []),
			helper.accessor((row) => row.size, {
				id: 'size',
				header: 'Size',
				enableGlobalFilter: false,
				cell: ({ row }) => renderSnippet(sizeCell, row.original)
			}),
			helper.accessor((row) => new Date(row.created).getTime(), {
				id: 'created',
				header: 'Built',
				enableGlobalFilter: false,
				cell: ({ row }) => renderSnippet(builtCell, row.original)
			}),
			helper.display({
				id: 'actions',
				header: () => renderSnippet(actionsHeader, undefined),
				cell: ({ row }) => renderSnippet(rowActions, row.original),
				enableSorting: false,
				enableGlobalFilter: false
			})
		])
	);
</script>

{#snippet dismissButton(pull: Pulling, label: string)}
	<BlockedButton
		{label}
		icon="icon-[lucide--x]"
		variant="outline"
		reason={manageBlock(pull.pool)}
		onclick={() => void dismiss(pull)}
	/>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet imageCell(row: Row)}
	{@const reference = referenceOf(nameOf(row))}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-1.5">
			<span
				class="truncate font-medium {untagged(row) ? 'text-muted-foreground' : ''}"
				title={nameOf(row) || row.id}
			>
				{reference.name || row.id.slice(0, 12)}
			</span>
			{#if row.names.length > 1}
				<span
					class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5"
					title={row.names.slice(1).join('\n')}
				>
					+{row.names.length - 1}
				</span>
			{/if}
		</span>
		{#if newerBuild(row, containers)}
			<span class="text-zen-highlight-foreground flex min-w-0 items-center gap-1 text-xs">
				<span class="icon-[lucide--circle-arrow-up] size-3 shrink-0" aria-hidden="true"></span>
				<span class="truncate">Newer build available</span>
			</span>
		{:else if reference.path}
			<span class="text-muted-foreground truncate font-mono text-xs" title={reference.path}>
				{reference.path}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet tagCell(row: Row)}
	{@const tag = referenceOf(nameOf(row)).tag}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-1.5">
			<span
				class="truncate font-mono text-sm {untagged(row) ? 'text-muted-foreground' : ''}"
				title={tag}
			>
				{tag || '—'}
			</span>
			{#if untagged(row)}
				<Tooltip.Root delayDuration={300}>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<span
								{...props}
								class="text-muted-foreground shrink-0 cursor-help rounded border px-1.5 text-xs leading-5"
							>
								Old Build
							</span>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="bottom" sideOffset={6} class="max-w-72 text-left">
						A newer pull took this tag. Remove Unused deletes this build once no container or
						snapshot uses it.
					</Tooltip.Content>
				</Tooltip.Root>
			{/if}
		</span>
		<span class="text-muted-foreground max-w-full truncate font-mono text-xs" title={row.id}>
			{row.id.slice(0, 12)}
		</span>
	</div>
{/snippet}

{#snippet osCell(row: Row)}
	<span class="whitespace-nowrap">{osLabel(row.os)}</span>
{/snippet}

{#snippet snapshotsNote(row: Row)}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<span
					{...props}
					class="text-muted-foreground flex max-w-full cursor-help items-center gap-1 text-xs"
				>
					<span class="icon-[lucide--camera] size-3 shrink-0" aria-hidden="true"></span>
					<span class="truncate">
						Kept for {count(row.snapshots.length, 'snapshot', 'snapshots')}
					</span>
				</span>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="bottom" sideOffset={6} class="max-w-72 text-left">
			<span class="block">Rolling back to these runs this image again:</span>
			{#each snapshotLabels(row, containers) as label (label)}
				<span class="block truncate">{label}</span>
			{/each}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet usedCell(row: Row)}
	{@const users = usersOf(row, containers)}
	{@const shown = users.known.slice(0, 2)}
	{@const hidden = users.known.slice(2)}
	{#if unusedImage(row)}
		<span class="text-muted-foreground">Unused</span>
	{:else}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			{#if row.containers.length && !shown.length}
				<span class="whitespace-nowrap">{count(users.others, 'container', 'containers')}</span>
			{/if}
			{#each shown as container (container.ocId)}
				<a
					href="/{hostname}/container/{container.ocId}/summary"
					class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full truncate rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					title={containerTitle(container)}
				>
					{containerTitle(container)}
				</a>
			{/each}
			{#if shown.length && (hidden.length || users.others)}
				<span
					class="text-muted-foreground max-w-full truncate text-xs"
					title={hidden.map((container) => containerTitle(container)).join('\n') || undefined}
				>
					and {hidden.length + users.others} more
				</span>
			{/if}
			{#if row.snapshots.length}
				{@render snapshotsNote(row)}
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet poolCell(row: Row)}
	<span class="truncate">{row.pool}</span>
{/snippet}

{#snippet sizeCell(row: Row)}
	<span class="whitespace-nowrap tabular-nums">{formatBytesBinary(row.size)}</span>
{/snippet}

{#snippet builtCell(row: Row)}
	<span class="whitespace-nowrap" title={new Date(row.created).toLocaleString()}>
		{dateToAgo(row.created)}
	</span>
{/snippet}

{#snippet rowActions(row: Row)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {labelOf(row)}"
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
					label="New Container…"
					icon="icon-[lucide--plus]"
					blocked={createBlock(row)}
					onSelect={() => (dialog = { kind: 'create', key: row.key })}
				/>
				{#if !untagged(row)}
					<MenuAction
						label="Pull Newest Build"
						icon="icon-[lucide--download]"
						blocked={repullBlock(row)}
						onSelect={() => void repull(row)}
					/>
				{/if}
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(row)}
					onSelect={() => (dialog = { kind: 'delete', key: row.key })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: TableRow<DataTableFeatures, Row>)}
	{@const image = row.original}
	{@const tag = referenceOf(nameOf(image)).tag}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render imageCell(image)}
			<p class="text-muted-foreground truncate text-xs">
				{[
					untagged(image) ? 'Old Build' : tag,
					osLabel(image.os),
					formatBytesBinary(image.size),
					image.containers.length ? count(image.containers.length, 'container', 'containers') : '',
					image.snapshots.length
						? `kept for ${count(image.snapshots.length, 'snapshot', 'snapshots')}`
						: '',
					unusedImage(image) ? 'Unused' : ''
				]
					.filter(Boolean)
					.join(' · ')}
			</p>
		</div>
		{@render rowActions(image)}
	</div>
{/snippet}

<svelte:head><title>Images · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--layers] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Containers</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Images</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if serviceOn}
				<BlockedButton
					label="Pull Image"
					icon="icon-[lucide--download]"
					reason={pullBlock}
					onclick={() => (dialog = { kind: 'pull' })}
				/>
				<BlockedButton
					label="Remove Unused"
					icon="icon-[lucide--brush-cleaning]"
					variant="outline"
					reason={pruneBlock}
					onclick={() => (dialog = { kind: 'prune' })}
				/>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh images"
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
		<ServiceNotice message="Containers are off on this node." />
	{:else}
		{#if failed || failedPools.length}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{failed
						? 'The images couldn’t be loaded.'
						: several
							? `The images on ${failedPools.join(', ')} couldn’t be loaded.`
							: 'The images couldn’t be loaded.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}
		{#each active as pull (pull.key)}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<Dot tone="warning" busy />
				<p class="min-w-0 flex-1 break-words">
					Pulling <span class="font-medium">{pull.image}</span>{several ? ` to ${pull.pool}` : ''}…
				</p>
				{@render dismissButton(pull, 'Cancel')}
			</div>
		{/each}
		{#each failures as pull (pull.key)}
			{@const problem = describeContainerError(pull.error)}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="alert"
			>
				<span class="icon-[lucide--circle-x] text-destructive size-4 shrink-0" aria-hidden="true"
				></span>
				<div class="min-w-0 flex-1">
					<p class="break-words">
						<span class="font-medium">{pull.image}</span> couldn’t be pulled{several
							? ` to ${pull.pool}`
							: ''}.
					</p>
					<p class="text-muted-foreground text-xs break-words">
						{problem.detail || problem.title}
					</p>
				</div>
				{@render dismissButton(pull, 'Dismiss')}
			</div>
		{/each}
		<DataTable
			data={rows ?? []}
			{columns}
			getRowId={(row) => row.key}
			getRowLabel={labelOf}
			initialSorting={[{ id: 'image', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				tag: '11rem',
				os: '6rem',
				used: '12rem',
				pool: '8rem',
				size: '7rem',
				created: '8rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={rows === null && !failed}
			searchPlaceholder="Search images, tags or containers…"
			fullWidthSearch
			emptyMessage={pools && !pools.length
				? 'No pools are set up for containers on this node. Choose them under System › Services.'
				: 'There are no images on this node yet. Pull one, or create a container to pull its image.'}
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'pull'}
	<Pull hostname={host} pools={choices} rows={rows ?? []} onClose={() => (dialog = null)} />
{:else if dialog?.kind === 'prune'}
	{@const size = prunable.reduce((total, row) => total + row.size, 0)}
	<Confirm
		title="Remove Unused Images?"
		icon="icon-[lucide--brush-cleaning]"
		action="Remove {count(prunable.length, 'Image', 'Images')}"
		busy="Removing…"
		destructive
		onConfirm={prune}
		onClose={() => (dialog = null)}
	>
		<span class="block">
			{count(prunable.length, 'image', 'images')} that no container or snapshot uses
			{prunable.length === 1 ? 'is' : 'are'} deleted, freeing up to
			<span class="text-foreground font-semibold">{formatBytesBinary(size)}</span>.
		</span>
		<span class="block space-y-0.5">
			{#each prunable.slice(0, 6) as row (row.key)}
				<span class="text-foreground block truncate font-mono text-xs">
					{labelOf(row)}{untagged(row) ? ' (old build)' : ''}{several ? ` · ${row.pool}` : ''}
				</span>
			{/each}
			{#if prunable.length > 6}
				<span class="block text-xs">and {prunable.length - 6} more</span>
			{/if}
		</span>
		<span class="block"
			>Images that containers or snapshots use are kept. You can pull any of these again later.</span
		>
	</Confirm>
{:else if dialog && current}
	{@const row = current}
	{#if dialog.kind === 'create'}
		<Create
			hostname={host}
			{containers}
			start={{
				image: nameOf(row),
				os: row.os === 'freebsd' || row.os === 'linux' ? row.os : '',
				pool: row.pool,
				name: containerStem(nameOf(row))
			}}
			onClose={() => (dialog = null)}
			onCreated={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete {referenceOf(labelOf(row)).name || labelOf(row)}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Image"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(row)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-all">{labelOf(row)}</span>
				({formatBytesBinary(row.size)}) is deleted from {row.pool}.
			</span>
			<span class="block">
				{untagged(row)
					? 'It’s an old build, so it can’t be pulled again by its tag.'
					: 'You can pull it again later.'}
			</span>
			{#if row.snapshots.length}
				<span class="block">
					{count(row.snapshots.length, 'snapshot still uses', 'snapshots still use')} it. Rolling back
					to {row.snapshots.length === 1 ? 'it' : 'one'} pulls the image again, which fails if its registry
					no longer has it.
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
