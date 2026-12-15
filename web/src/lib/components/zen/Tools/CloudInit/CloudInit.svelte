<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteTemplate, getTemplates } from '$lib/api/utilities/cloud-init';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { CloudInitTemplate } from '$lib/types/utilities/cloud-init';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row as TableRow } from '@tanstack/svelte-table';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import { technicalDetail, type Outcome } from '../../Datacenter/Backups/shared';
	import Editor from './Editor.svelte';
	import { buildRows, searchText, templateReason, type Mode, type Row } from './templates';

	type Dialog = Mode | { kind: 'delete'; template: CloudInitTemplate };

	let { hostname }: { hostname: string } = $props();

	const host = untrack(() => hostname);
	const lifetime = new AbortController();

	let templates = $state.raw<CloudInitTemplate[] | null>(null);
	let loadError = $state(false);
	let loading = $state(false);
	let dialog = $state.raw<Dialog | null>(null);
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let changeBlock = $derived(canModify ? '' : 'You can’t change templates');
	let rows = $derived(templates ? buildRows(templates) : []);

	onDestroy(() => lifetime.abort());

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const result = await getTemplates({ hostname: host, signal: lifetime.signal }).catch(
				() => null
			);
			if (lifetime.signal.aborted || mine !== round) return;
			if (!result || isAPIResponse(result)) {
				loadError = true;
				return;
			}
			templates = result;
			loadError = false;
		} finally {
			if (!lifetime.signal.aborted && mine === round) loading = false;
		}
	}

	void load();

	async function remove(template: CloudInitTemplate): Promise<Outcome> {
		const result = await deleteTemplate(template.id, { hostname: host }).catch(() => null);
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		if (isAPIResponse(result)) {
			void load();
			return {
				error: templateReason(result, 'The template couldn’t be deleted.'),
				detail: technicalDetail(result)
			};
		}
		toast.success(`Deleted ${template.name}`, { position: 'bottom-center' });
		void load();
		return { error: '' };
	}

	const helper = createColumnHelper<DataTableFeatures, Row>();
	const columns = helper.columns([
		helper.accessor((row) => row.template.name, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((row) => row.users.join(', '), {
			id: 'users',
			header: 'Users',
			cell: ({ row }) => renderSnippet(usersCell, row.original)
		}),
		helper.accessor((row) => row.network, {
			id: 'network',
			header: 'Network',
			cell: ({ row }) => renderSnippet(networkCell, row.original)
		}),
		helper.accessor((row) => row.updated, {
			id: 'updated',
			header: 'Updated',
			sortFn: 'basic',
			cell: ({ row }) => renderSnippet(updatedCell, row.original)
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

{#snippet nameCell(row: Row)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-medium" title={row.template.name}>{row.template.name}</span>
		{#if row.hostname}
			<span class="text-muted-foreground truncate font-mono text-xs" title={row.hostname}>
				{row.hostname}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet usersCell(row: Row)}
	{#if row.users.length}
		<span class="block truncate" title={row.users.join(', ')}>{row.users.join(', ')}</span>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet networkCell(row: Row)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{row.network}</span>
		{#if row.address}
			<span class="text-muted-foreground truncate font-mono text-xs" title={row.address}
				>{row.address}</span
			>
		{/if}
	</div>
{/snippet}

{#snippet updatedCell(row: Row)}
	{#if row.updated}
		<span class="block truncate" title={new Date(row.updated).toLocaleString()}>
			{dateToAgo(row.template.updatedAt)}
		</span>
	{/if}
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
						aria-label="Actions for {row.template.name}"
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
					label="Edit…"
					icon="icon-[lucide--pencil]"
					blocked={changeBlock}
					onSelect={() => (dialog = { kind: 'edit', template: row.template })}
				/>
				<MenuAction
					label="Duplicate…"
					icon="icon-[lucide--copy]"
					blocked={changeBlock}
					onSelect={() => (dialog = { kind: 'copy', template: row.template })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete…"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={changeBlock}
					onSelect={() => (dialog = { kind: 'delete', template: row.template })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(tableRow: TableRow<DataTableFeatures, Row>)}
	{@const row = tableRow.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(row)}
			<p class="text-muted-foreground truncate text-xs">
				{[
					row.users.join(', '),
					row.address ? `${row.network} ${row.address}` : row.network,
					row.updated ? `Updated ${dateToAgo(row.template.updatedAt)}` : ''
				]
					.filter(Boolean)
					.join(' · ')}
			</p>
		</div>
		{@render rowActions(row)}
	</div>
{/snippet}

<svelte:head><title>Cloud Init Templates · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--cloud-upload-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Tools</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Cloud Init Templates</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Template"
				icon="icon-[lucide--plus]"
				reason={changeBlock}
				onclick={() => (dialog = { kind: 'new' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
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
				{templates ? 'The templates couldn’t be refreshed.' : 'The templates couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	<DataTable
		data={rows}
		{columns}
		getRowId={(row) => String(row.template.id)}
		getRowLabel={(row) => row.template.name}
		globalFilterFn={(row, _columnId, value) =>
			searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		loading={templates === null && !loadError}
		searchPlaceholder="Search names, hostnames or users…"
		fullWidthSearch
		columnWidths={{ name: '34%', users: '24%', network: '20%', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage="No templates yet. Templates fill in Cloud-Init when you create a VM or edit its Cloud-Init."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'delete'}
	{@const template = dialog.template}
	<Confirm
		title="Delete {template.name}?"
		icon="icon-[lucide--trash-2]"
		action="Delete"
		busy="Deleting…"
		destructive
		onConfirm={() => remove(template)}
		onClose={() => (dialog = null)}
	>
		<span class="block">VMs that used it keep their Cloud-Init data.</span>
	</Confirm>
{:else if dialog}
	<Editor
		hostname={host}
		mode={dialog}
		templates={templates ?? []}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{/if}
