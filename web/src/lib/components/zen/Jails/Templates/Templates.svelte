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
		deleteJailTemplate,
		getJailsResult,
		getJailTemplateById,
		getSimpleJailTemplates
	} from '$lib/api/jail/jail';
	import { getSwitches } from '$lib/api/network/switch';
	import { getActiveLifecycleTasks } from '$lib/api/task/lifecycle';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { Jail, JailTemplate } from '$lib/types/jail/jail';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import { failure, type Outcome } from '../../Datacenter/Backups/shared';
	import ServiceNotice from '../../Shares/iSCSI/ServiceNotice.svelte';
	import { pendingOf, type Pending } from '../../Templates/tasks.svelte';
	import { liveStates, TYPES, type Live } from '../jails';
	import CreateJails from './CreateJails.svelte';
	import Details from './Details.svelte';
	import MakeTemplate from './MakeTemplate.svelte';
	import { jailTemplateTasks } from './tasks.svelte';
	import { createBlock, deleteError, limitsLabel, networkLabels } from './templates';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'make' } | { kind: 'details' | 'create' | 'delete'; id: number };

	let templates = $state.raw<JailTemplate[] | null>(null);
	let jails = $state.raw<Jail[]>([]);
	let states = $state.raw<Map<number, Live>>(new Map());
	let switches = $state.raw<SwitchList | null>(null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;
	const lifetime = new AbortController();

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('jails'));
	let pending = $derived(jailTemplateTasks.on(hostname));
	let captures = $derived(pending.filter((task) => task.kind === 'capture'));
	let canMake = $derived(allowed('Guest.Allocate', '/jail/*'));
	let canDelete = $derived(allowed('Guest.Allocate', '/jail'));
	let makeBlock = $derived(
		!canMake ? 'You can’t make templates' : !jails.length ? 'There are no jails on this node' : ''
	);
	let current = $derived(
		dialog && dialog.kind !== 'make'
			? (templates?.find((entry) => entry.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, all, live, network, active] = await Promise.all([
				getSimpleJailTemplates(hostname).catch(() => null),
				getJailsResult({ hostname }).catch(() => null),
				liveStates(hostname, lifetime.signal).catch(() => null),
				getSwitches(hostname).catch(() => null),
				getActiveLifecycleTasks('jail-template', undefined, hostname).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (Array.isArray(all)) jails = all;
			if (live) states = live;
			if (isSwitchList(network)) switches = network;
			if (Array.isArray(active)) {
				for (const task of active) {
					const entry = pendingOf(task, hostname);
					if (entry) jailTemplateTasks.add(entry);
				}
			}
			if (!list) {
				failed = true;
				return;
			}
			const full = await Promise.all(
				list.map((entry) => getJailTemplateById(entry.id, hostname).catch(() => null))
			);
			if (closed || mine !== round) return;
			templates = full.filter((entry): entry is JailTemplate => !!entry && !isAPIResponse(entry));
			failed = full.some((entry) => !entry || isAPIResponse(entry));
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(() => (pending.length ? 10_000 : 60_000), {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	onMount(() =>
		jailTemplateTasks.listen((task: Pending) => {
			if (task.hostname === hostname) void load();
		})
	);
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	function creating(template: JailTemplate): Pending | undefined {
		return pending.find((task) => task.kind === 'create' && task.guestId === template.id);
	}

	function deleteBlock(template: JailTemplate): string {
		if (!canDelete) return 'You can’t delete templates';
		if (creating(template)) return 'Wait until its jails are created';
		return '';
	}

	function sourceOf(template: JailTemplate): string {
		return `${template.sourceJailName || 'a jail'} · Jail ${template.sourceJailCtid}`;
	}

	async function remove(template: JailTemplate): Promise<Outcome> {
		const response = await deleteJailTemplate(template.id, hostname).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`Template “${template.name}” deleted`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		return failure(response, deleteError, 'It couldn’t be deleted.');
	}

	const helper = createColumnHelper<DataTableFeatures, JailTemplate>();
	const columns = helper.columns([
		helper.accessor((template) => `${template.name} ${template.sourceJailName}`, {
			id: 'name',
			header: 'Template',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((template) => `${template.type} ${limitsLabel(template)}`, {
			id: 'system',
			header: 'System',
			cell: ({ row }) => renderSnippet(systemCell, row.original)
		}),
		helper.accessor((template) => template.pool, {
			id: 'pool',
			header: 'Pool',
			cell: ({ row }) => renderSnippet(poolCell, row.original)
		}),
		helper.accessor((template) => networkLabels(template, switches).join(' '), {
			id: 'network',
			header: 'Network',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(networkCell, row.original)
		}),
		helper.accessor((template) => template.createdAt, {
			id: 'created',
			header: 'Created',
			cell: ({ row }) => renderSnippet(createdCell, row.original)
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

{#snippet nameCell(template: JailTemplate)}
	{@const task = creating(template)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-haspopup="dialog"
			onclick={() => (dialog = { kind: 'details', id: template.id })}
		>
			{template.name}
		</button>
		{#if task}
			<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-2 text-xs">
				<Dot tone="warning" busy />
				<span class="truncate">
					Creating {task.count === 1 ? task.first || '1 jail' : `${task.count} jails`}…
				</span>
			</span>
		{:else}
			<span class="text-muted-foreground max-w-full truncate text-xs">
				From {sourceOf(template)}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet systemCell(template: JailTemplate)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{TYPES[template.type] ?? template.type}</span>
		<span class="text-muted-foreground truncate text-xs">{limitsLabel(template)}</span>
	</div>
{/snippet}

{#snippet poolCell(template: JailTemplate)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{template.pool}</span>
		<span class="text-muted-foreground truncate font-mono text-xs" title={template.rootDataset}>
			{template.rootDataset}
		</span>
	</div>
{/snippet}

{#snippet networkCell(template: JailTemplate)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each networkLabels(template, switches) as label, index (index)}
			<span class="truncate text-sm" title={label}>{label}</span>
		{:else}
			<span class="text-muted-foreground truncate text-sm">None</span>
		{/each}
	</div>
{/snippet}

{#snippet createdCell(template: JailTemplate)}
	<span class="whitespace-nowrap" title={new Date(template.createdAt).toLocaleString()}>
		{dateToAgo(template.createdAt)}
	</span>
{/snippet}

{#snippet rowActions(template: JailTemplate)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {template.name}"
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
					label="Create Jails…"
					icon="icon-[lucide--copy-plus]"
					blocked={createBlock(template, pending)}
					onSelect={() => (dialog = { kind: 'create', id: template.id })}
				/>
				<MenuAction
					label="Details"
					icon="icon-[lucide--info]"
					onSelect={() => (dialog = { kind: 'details', id: template.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(template)}
					onSelect={() => (dialog = { kind: 'delete', id: template.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, JailTemplate>)}
	{@const template = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(template)}
			<p class="text-muted-foreground truncate text-xs">
				{TYPES[template.type] ?? template.type} · {limitsLabel(template)} · {template.pool}
			</p>
		</div>
		{@render rowActions(template)}
	</div>
{/snippet}

<svelte:head><title>Templates · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--layout-template] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Jails</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Templates</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if serviceOn}
				<BlockedButton
					label="New Template"
					icon="icon-[lucide--plus]"
					reason={makeBlock}
					onclick={() => (dialog = { kind: 'make' })}
				/>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh templates"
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
					{templates?.length
						? 'Some templates couldn’t be loaded.'
						: 'The templates couldn’t be loaded.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}
		{#each captures as task (task.id)}
			{@const source = jails.find((jail) => jail.ctId === task.guestId)}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<Dot tone="warning" busy />
				<p class="min-w-0 flex-1">
					Making <span class="font-medium">{task.name}</span> from {source?.name ?? 'jail'}
					{task.guestId}…
				</p>
			</div>
		{/each}
		<DataTable
			data={templates ?? []}
			{columns}
			getRowId={(template) => String(template.id)}
			getRowLabel={(template) => template.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ created: '9rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			loading={templates === null && !failed}
			searchPlaceholder="Search templates or source jails…"
			fullWidthSearch
			emptyMessage="There are no jail templates on this node yet. Make one from a stopped jail."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'make'}
	<MakeTemplate {hostname} {jails} {states} onClose={() => (dialog = null)} />
{:else if dialog && current}
	{@const template = current}
	{#if dialog.kind === 'details'}
		<Details
			{template}
			{switches}
			block={createBlock(template, pending)}
			onCreate={() => (dialog = { kind: 'create', id: template.id })}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'create'}
		<CreateJails {hostname} {template} {jails} onClose={() => (dialog = null)} />
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete {template.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Template"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(template)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-all">{template.name}</span> and its stored copy
				of the jail’s files are deleted.
			</span>
			<span class="block">Jails already made from it, and {sourceOf(template)}, are kept.</span>
		</Confirm>
	{/if}
{/if}
