<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteACLGroup } from '$lib/api/auth/permissions';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { loadPermissions, permissions } from '$lib/stores/permissions.svelte';
	import type { ACLGroup } from '$lib/types/auth';
	import { plural } from '$lib/utils';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import AccessCell from '../AccessCell.svelte';
	import {
		choosesPropagation,
		displayName,
		groupAccess,
		losingAccess,
		mappingsOf,
		memberCount,
		membersOf,
		place,
		userError,
		type Member
	} from '../access.svelte';
	import { useAccessData, type AccessSeeds } from '../data.svelte';
	import Editor from './Editor.svelte';

	let { cached }: { cached: AccessSeeds } = $props();

	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; name: string };

	const SHOWN = 3;

	const data = useAccessData(untrack(() => cached));
	let dialog = $state<Dialog | null>(null);

	let groups = $derived(data.groups);
	let nodes = $derived(permissions.data?.nodes ?? {});
	let block = $derived(data.canGrant ? '' : 'You don’t have permission to change groups');
	let linked = $derived((data.realms ?? []).some((realm) => realm.groupMappings.length > 0));
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (groups?.find((group) => group.name === (dialog as { name: string }).name) ?? null)
			: null
	);

	function members(group: ACLGroup): (Member & { linked: boolean })[] {
		return membersOf(group, data.users ?? [], data.realms ?? []).sort((a, b) =>
			a.name.localeCompare(b.name)
		);
	}

	function count(n: number): string {
		return n === 0 ? 'No members' : plural(n, ['# member', '# members']);
	}

	async function remove(group: ACLGroup): Promise<Outcome> {
		const response = await deleteACLGroup(group.name).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`Deleted ${group.name}`, { position: 'bottom-center' });
			void data.refresh();
			void loadPermissions(true);
			return { error: '' };
		}
		return failure(response, userError, 'It couldn’t be deleted.');
	}

	function searchText(group: ACLGroup): string {
		return [
			group.name,
			...members(group).flatMap((member) => [member.name, member.subject]),
			...groupAccess(group.name, data.grants ?? []).entries.map((entry) => entry.role),
			...mappingsOf(group.name, data.realms ?? []).flatMap((link) => [link.realm, link.claim])
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, ACLGroup>();
	const all = helper.columns([
		helper.accessor((group) => group.name, {
			id: 'name',
			header: 'Group',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((group) => memberCount(group, data.users ?? []), {
			id: 'members',
			header: 'Members',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(membersCell, row.original)
		}),
		helper.accessor((group) => groupAccess(group.name, data.grants ?? []).entries.length, {
			id: 'access',
			header: 'Access',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(accessCell, row.original)
		}),
		helper.accessor((group) => mappingsOf(group.name, data.realms ?? []).length, {
			id: 'links',
			header: 'Realm Links',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(linksCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
	let columns = $derived(all.filter((column) => column.id !== 'links' || linked));
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(group: ACLGroup)}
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
					label="Edit Members"
					icon="icon-[lucide--users]"
					blocked={block}
					onSelect={() => (dialog = { kind: 'edit', name: group.name })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={block}
					onSelect={() => (dialog = { kind: 'delete', name: group.name })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(group: ACLGroup)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if block}
			<span class="max-w-full truncate font-medium" title={group.name}>{group.name}</span>
		{:else}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="Edit members of {group.name}"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'edit', name: group.name })}
			>
				{group.name}
			</button>
		{/if}
		<span class="text-muted-foreground max-w-full truncate text-xs">
			{count(memberCount(group, data.users ?? []))}
		</span>
	</div>
{/snippet}

{#snippet membersCell(group: ACLGroup)}
	{@const list = members(group)}
	{#if list.length === 0}
		<span class="text-muted-foreground">None</span>
	{:else}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			<Tooltip.Root delayDuration={150}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						{@const shown = list
							.slice(0, SHOWN)
							.map((member) => member.name)
							.join(', ')}
						<button
							{...props}
							type="button"
							class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
						>
							{#if list.length > SHOWN}
								{shown} +{list.length - SHOWN} more
							{:else}
								{shown}
							{/if}
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
					<ul class="grid gap-1.5 px-3 py-2.5 text-left">
						{#each list as member (member.subject)}
							<li class="grid">
								<span class="font-medium">{member.name}</span>
								<span class="font-mono opacity-70">{member.subject}</span>
								{#if member.linked}
									<span class="opacity-70">Through a realm link</span>
								{/if}
							</li>
						{/each}
					</ul>
				</Tooltip.Content>
			</Tooltip.Root>
			<span class="text-muted-foreground max-w-full truncate text-xs">
				{[...new Set(list.map((member) => member.source))].join(', ')}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet accessCell(group: ACLGroup)}
	<AccessCell
		access={data.grants === null ? null : groupAccess(group.name, data.grants)}
		{nodes}
		resources={data.resources ?? []}
		none={{ label: 'No Grants', detail: 'Gives no access' }}
	/>
{/snippet}

{#snippet linksCell(group: ACLGroup)}
	{@const links = mappingsOf(group.name, data.realms ?? [])}
	{#if links.length === 0}
		<span class="text-muted-foreground">None</span>
	{:else}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			{#each links as link (`${link.realm}:${link.claim}`)}
				<span class="truncate" title="{link.realm} users in its {link.claim} group">
					{link.realm} <span class="text-muted-foreground">›</span>
					<span class="font-mono text-xs">{link.claim}</span>
				</span>
			{/each}
		</div>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, ACLGroup>)}
	{@const group = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(group)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(group)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Members</dt>
			<dd class="mt-1">{@render membersCell(group)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Access</dt>
			<dd class="mt-1">{@render accessCell(group)}</dd>
		</div>
		{#if linked}
			<div class="min-w-0">
				<dt class="text-muted-foreground">Realm Links</dt>
				<dd class="mt-1">{@render linksCell(group)}</dd>
			</div>
		{/if}
	</dl>
{/snippet}

<svelte:head><title>Groups · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--account-multiple] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Permissions</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Groups</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Group"
				icon="icon-[lucide--plus]"
				reason={block || (groups === null ? 'Loading the groups…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh groups"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.failed.groups && !groups}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The groups couldn’t be loaded.</p>
			<Button
				variant="outline"
				size="sm"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
			>
				Try Again
			</Button>
		</div>
	{:else}
		<DataTable
			data={groups ?? []}
			{columns}
			getRowId={(group) => group.name}
			getRowLabel={(group) => group.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '22%',
				members: linked ? '30%' : '40%',
				access: '24%',
				links: '18%',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={groups === null}
			searchPlaceholder="Search groups, members or roles…"
			fullWidthSearch
			emptyMessage="There are no groups yet. Groups let you give several users the same grants."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor
		groups={groups ?? []}
		users={data.users ?? []}
		realms={data.realms ?? []}
		node={data.node}
		onClose={() => (dialog = null)}
		onDone={() => void data.loadGroups()}
	/>
{:else if dialog && current}
	{@const group = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{group}
			groups={groups ?? []}
			users={data.users ?? []}
			realms={data.realms ?? []}
			node={data.node}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadGroups()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const grants = groupAccess(group.name, data.grants ?? []).entries}
		{@const links = mappingsOf(group.name, data.realms ?? [])}
		{@const losing = losingAccess(group, data.users ?? [], data.grants ?? [], groups ?? [])}
		<Confirm
			title="Delete {group.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Group"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(group)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if grants.length}
					<span class="text-foreground font-semibold break-all">{group.name}</span> is deleted. Its members
					keep their accounts but lose what the group gave them.
				{:else}
					<span class="text-foreground font-semibold break-all">{group.name}</span> is deleted. Its members
					keep their accounts.
				{/if}
			</span>
			{#if grants.length}
				<span class="block">
					{plural(grants.length, ['This grant is removed:', 'These # grants are removed:'])}
				</span>
				<ul class="text-foreground list-disc space-y-0.5 pl-5">
					{#each grants as entry, index (index)}
						<li>
							{entry.role} · {place(entry.path, nodes, data.resources ?? [])}
							{#if !entry.propagate && choosesPropagation(entry.path)}(this level only){/if}
						</li>
					{/each}
				</ul>
			{/if}
			{#if links.length}
				{@const from = links.map((link) => `${link.realm} (${link.claim})`).join(', ')}
				<span class="block">
					{#if links.length === 1}
						Its group link from {from} is removed from the realm.
					{:else}
						Its group links from {from} are removed from their realms.
					{/if}
				</span>
			{/if}
			{#if losing.length}
				<span class="block">
					{#if losing.length === 1}
						<span class="text-foreground font-medium">{displayName(losing[0])}</span> loses all access,
						because this group was their only way in.
					{:else}
						<span class="text-foreground font-medium">{losing.map(displayName).join(', ')}</span> lose
						all access, because this group was their only way in.
					{/if}
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
