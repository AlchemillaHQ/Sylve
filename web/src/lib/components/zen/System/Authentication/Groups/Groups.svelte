<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { deleteGroup, listGroups } from '$lib/api/auth/groups';
	import { listUsers } from '$lib/api/auth/local';
	import { getSambaShares } from '$lib/api/samba/share';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { Group, User } from '$lib/types/auth';
	import type { SambaShare } from '$lib/types/samba/shares';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../../Datacenter/Backups/shared';
	import Editor from './Editor.svelte';
	import {
		builtIn,
		deleteReason,
		membersOf,
		primaryFor,
		problemOf,
		recallGroups,
		rememberGroups,
		sharesUsing
	} from './groups';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recallGroups(host);

	let groups = $state.raw<Group[] | null>(remembered?.groups ?? null);
	let users = $state.raw<User[]>(remembered?.users ?? []);
	let shares = $state.raw<SambaShare[] | null>(remembered?.shares ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let block = $derived(canModify ? '' : 'You can’t change groups');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (groups?.find((group) => group.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [groupList, userList, shareList] = await Promise.all([
				listGroups({ hostname: host }).catch(() => null),
				listUsers(undefined, { hostname: host }).catch(() => null),
				getSambaShares({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !groupList || isAPIResponse(groupList);
			if (groupList && !isAPIResponse(groupList)) groups = groupList;
			if (userList && !isAPIResponse(userList)) users = userList;
			if (shareList) shares = shareList;
			if (groups) rememberGroups(host, { groups, users, shares });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && !dialog) void load();
		}
	});
	onDestroy(() => (closed = true));

	function editBlock(group: Group): string {
		return block || (group.externallyManaged ? 'Managed outside Sylve' : '');
	}

	function removeBlock(group: Group): string {
		return block || deleteReason(group, users, shares);
	}

	async function remove(group: Group): Promise<Outcome> {
		const fallback = `The ${group.name} group couldn’t be deleted.`;
		const response = await deleteGroup(group.id, { hostname: host }).catch(() => null);
		if (response && !isAPIResponse(response)) {
			toast.success(`Deleted the ${group.name} group`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!response) return { error: fallback };
		const found = problemOf(response, fallback);
		return { error: found.message, detail: found.detail };
	}

	function searchText(group: Group): string {
		return [group.name, ...membersOf(group), ...sharesUsing(group, shares)]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, Group>();
	const columns = helper.columns([
		helper.accessor((group) => group.name, {
			id: 'name',
			header: 'Group',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((group) => membersOf(group).length, {
			id: 'members',
			header: 'Members',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(namesCell, membersOf(row.original))
		}),
		helper.accessor((group) => primaryFor(group, users).length, {
			id: 'primary',
			header: 'Primary For',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(namesCell, primaryFor(row.original, users))
		}),
		helper.accessor((group) => sharesUsing(group, shares).join(' '), {
			id: 'used',
			header: 'Used By',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(usedCell, row.original)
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

{#snippet nameCell(group: Group)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			{#if editBlock(group)}
				<span class="truncate font-medium">{group.name}</span>
			{:else}
				<button
					type="button"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					aria-haspopup="dialog"
					aria-label="Edit the members of {group.name}"
					onclick={() => (dialog = { kind: 'edit', id: group.id })}
				>
					{group.name}
				</button>
			{/if}
			{#if builtIn(group)}
				<span
					class="text-muted-foreground shrink-0 rounded border px-1.5 text-[11px] leading-4 font-medium"
				>
					Built-In
				</span>
			{/if}
			{#if group.externallyManaged}
				<span
					class="bg-muted shrink-0 rounded px-1.5 text-[11px] leading-4 font-medium"
					title="Managed outside Sylve"
				>
					External
				</span>
			{/if}
		</span>
		{#if group.name === 'sylve_g'}
			<span class="text-muted-foreground text-xs">Sylve’s shared group</span>
		{/if}
	</div>
{/snippet}

{#snippet namesCell(names: string[])}
	{#if names.length}
		<span class="flex min-w-0 items-baseline gap-1.5" title={names.join(', ')}>
			<span class="truncate">{names.slice(0, 3).join(', ')}</span>
			{#if names.length > 3}
				<span class="text-muted-foreground shrink-0 text-xs">+{names.length - 3}</span>
			{/if}
		</span>
	{:else}
		<span class="text-muted-foreground">None</span>
	{/if}
{/snippet}

{#snippet usedCell(group: Group)}
	{@const used = sharesUsing(group, shares)}
	{#if shares === null}
		<span class="text-muted-foreground">—</span>
	{:else if used.length}
		<a
			href="/{hostname}/storage/samba/shares"
			class="focus-visible:ring-ring text-zen-highlight-foreground flex max-w-full min-w-0 items-baseline gap-1.5 rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			title={used.join(', ')}
		>
			<span class="truncate">{used.slice(0, 2).join(', ')}</span>
			{#if used.length > 2}
				<span class="text-muted-foreground shrink-0 text-xs">+{used.length - 2}</span>
			{/if}
		</a>
	{:else}
		<span class="text-muted-foreground">Unused</span>
	{/if}
{/snippet}

{#snippet rowActions(group: Group)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {group.name}"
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
					label="Edit Members…"
					icon="icon-[lucide--users]"
					blocked={editBlock(group)}
					onSelect={() => (dialog = { kind: 'edit', id: group.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete…"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={removeBlock(group)}
					onSelect={() => (dialog = { kind: 'delete', id: group.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Group>)}
	{@const group = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(group)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(group)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Members</dt>
			<dd class="mt-1">{@render namesCell(membersOf(group))}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Primary For</dt>
			<dd class="mt-1">{@render namesCell(primaryFor(group, users))}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Used By</dt>
			<dd class="mt-1">{@render usedCell(group)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Unix Groups · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--account-group] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Authentication</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Unix Groups</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Group"
				icon="icon-[lucide--plus]"
				reason={block || (groups === null ? 'Loading…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh groups"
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
				{groups ? 'The groups couldn’t be refreshed.' : 'The groups couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	<DataTable
		data={groups ?? []}
		{columns}
		getRowId={(group) => String(group.id)}
		getRowLabel={(group) => group.name}
		globalFilterFn={(row, _columnId, value) =>
			searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={25}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{
			members: '24%',
			primary: '18%',
			used: '18%',
			actions: '3.5rem'
		}}
		columnClasses={{ actions: 'pr-3' }}
		loading={groups === null && !failed}
		searchPlaceholder="Search groups, members or shares…"
		fullWidthSearch
		emptyMessage="No Unix groups yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && groups}
	<Editor
		hostname={host}
		{groups}
		{users}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog && current && groups}
	{@const group = current}
	{#if dialog.kind === 'edit'}
		<Editor
			hostname={host}
			{group}
			{groups}
			{users}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete the {group.name} group?"
			icon="icon-[lucide--trash-2]"
			action="Delete Group"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(group)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve removes the Unix group
				<span class="text-foreground font-semibold break-all">{group.name}</span>.
				{membersOf(group).length
					? 'Its members stay, but lose anything it gave them access to.'
					: ''}
			</span>
		</Confirm>
	{/if}
{/if}
