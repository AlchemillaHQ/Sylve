<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteRole } from '$lib/api/auth/permissions';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { loadPermissions, permissions } from '$lib/stores/permissions.svelte';
	import type { ACLGrant, Role } from '$lib/types/auth';
	import { plural } from '$lib/utils';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import AreaList from '../AreaList.svelte';
	import {
		cutOff,
		displayName,
		place,
		roleGuide,
		roleSummary,
		subjectLabel,
		userError
	} from '../access.svelte';
	import { useAccessData, type AccessSeeds } from '../data.svelte';
	import Editor from './Editor.svelte';

	let { cached }: { cached: AccessSeeds } = $props();

	type Dialog = { kind: 'create'; from?: string } | { kind: 'edit' | 'delete'; name: string };

	const data = useAccessData(untrack(() => cached));
	let dialog = $state<Dialog | null>(null);

	let roles = $derived(data.roles);
	let nodes = $derived(permissions.data?.nodes ?? {});
	let resources = $derived(data.resources ?? []);
	let block = $derived(data.canGrant ? '' : 'You don’t have permission to change roles');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (roles?.find((role) => role.name === (dialog as { name: string }).name) ?? null)
			: null
	);

	function uses(role: Role): ACLGrant[] {
		return (data.grants ?? []).filter((grant) => grant.role === role.name);
	}

	function useLine(grant: ACLGrant): string {
		const owner = subjectLabel(grant, data.users ?? [], data.groups, data.realms ?? []);
		return `${owner.name} · ${place(grant.path, nodes, resources)}`;
	}

	function changeBlock(role: Role): string {
		return (
			block ||
			(role.builtin ? 'Built-in roles can’t be changed. Copy it to a new role instead' : '')
		);
	}

	async function remove(role: Role): Promise<Outcome> {
		const response = await deleteRole(role.name).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`Deleted ${role.name}`, { position: 'bottom-center' });
			void data.loadRoles();
			void data.loadGrants();
			void loadPermissions(true);
			return { error: '' };
		}
		return failure(response, userError, 'It couldn’t be deleted.');
	}

	function searchText(role: Role): string {
		return [
			role.name,
			roleGuide()[role.name] ?? '',
			...role.privileges,
			roleSummary(role.privileges)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, Role>();
	const columns = helper.columns([
		helper.accessor((role) => role.name, {
			id: 'name',
			header: 'Role',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((role) => role.privileges.length, {
			id: 'allows',
			header: 'Allows',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(allowsCell, row.original)
		}),
		helper.accessor((role) => uses(role).length, {
			id: 'uses',
			header: 'Used By',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(usesCell, row.original)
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

{#snippet rowActions(role: Role)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {role.name}"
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
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={changeBlock(role)}
					onSelect={() => (dialog = { kind: 'edit', name: role.name })}
				/>
				<MenuAction
					label="Copy to New Role"
					icon="icon-[lucide--copy]"
					blocked={block}
					onSelect={() => (dialog = { kind: 'create', from: role.name })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={block || (role.builtin ? 'Built-in roles can’t be deleted' : '')}
					onSelect={() => (dialog = { kind: 'delete', name: role.name })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(role: Role)}
	{@const guide = roleGuide()[role.name]}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			{#if changeBlock(role)}
				<span class="truncate font-medium" title={role.name}>{role.name}</span>
			{:else}
				<button
					type="button"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					aria-label="Edit {role.name}"
					aria-haspopup="dialog"
					onclick={() => (dialog = { kind: 'edit', name: role.name })}
				>
					{role.name}
				</button>
			{/if}
			<span
				class="text-muted-foreground shrink-0 rounded border px-1.5 text-[11px] leading-4 font-medium"
			>
				{role.builtin ? 'Built-in' : 'Custom'}
			</span>
		</span>
		{#if guide}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={guide}>{guide}</span>
		{/if}
	</div>
{/snippet}

{#snippet allowsCell(role: Role)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<Tooltip.Root delayDuration={150}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<button
						{...props}
						type="button"
						class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
					>
						{roleSummary(role.privileges)}
					</button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
				<AreaList privileges={role.privileges} />
			</Tooltip.Content>
		</Tooltip.Root>
		<span class="text-muted-foreground max-w-full truncate text-xs">
			{role.privileges.length === 0
				? 'No privileges'
				: plural(role.privileges.length, ['# privilege', '# privileges'])}
		</span>
	</div>
{/snippet}

{#snippet usesCell(role: Role)}
	{@const list = uses(role)}
	{#if data.grants === null && data.failed.grants}
		<span class="text-muted-foreground">Unknown</span>
	{:else if data.grants === null}
		<span class="bg-muted block h-4 w-16 animate-pulse rounded-md" aria-hidden="true"></span>
	{:else if list.length === 0}
		<span class="text-muted-foreground">Unused</span>
	{:else}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			<Tooltip.Root delayDuration={150}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
						>
							{plural(list.length, ['# Grant', '# Grants'])}
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
					<ul class="grid gap-1 px-3 py-2.5 text-left">
						{#each list as grant (`${grant.path}:${grant.subjectType}:${grant.subject}`)}
							<li>{useLine(grant)}</li>
						{/each}
					</ul>
				</Tooltip.Content>
			</Tooltip.Root>
			<span class="text-muted-foreground max-w-full truncate text-xs">
				{[
					...new Set(
						list.map(
							(grant) => subjectLabel(grant, data.users ?? [], data.groups, data.realms ?? []).name
						)
					)
				].join(', ')}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Role>)}
	{@const role = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(role)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(role)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Allows</dt>
			<dd class="mt-1">{@render allowsCell(role)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Used By</dt>
			<dd class="mt-1">{@render usesCell(role)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Roles · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[mdi--card-account-details-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Permissions</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Roles</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Role"
				icon="icon-[lucide--plus]"
				reason={block || (roles === null ? 'Loading the roles…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh roles"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.failed.roles && !roles}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The roles couldn’t be loaded.</p>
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
			data={roles ?? []}
			{columns}
			getRowId={(role) => role.name}
			getRowLabel={(role) => role.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ name: '46%', allows: '24%', uses: '22%', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			loading={roles === null}
			searchPlaceholder="Search roles or privileges…"
			fullWidthSearch
			emptyMessage="There are no roles."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor
		{data}
		from={roles?.find((role) => role.name === (dialog as { from?: string }).from)}
		onClose={() => (dialog = null)}
		onDone={() => void data.loadRoles()}
	/>
{:else if dialog && current}
	{@const role = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{role}
			{data}
			uses={uses(role).map(useLine)}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadRoles()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const list = uses(role)}
		{@const losing = cutOff(
			data.users ?? [],
			{ grants: data.grants ?? [], groups: data.groups ?? [] },
			{
				grants: (data.grants ?? []).filter((grant) => grant.role !== role.name),
				groups: data.groups ?? []
			}
		)}
		<Confirm
			title="Delete {role.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Role"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(role)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if data.grants === null}
					<span class="text-foreground font-semibold break-all">{role.name}</span> is deleted, along with
					every grant that uses it. The grants couldn’t be loaded, so they aren’t listed here.
				{:else if list.length === 1}
					<span class="text-foreground font-semibold break-all">{role.name}</span> is deleted, along with
					the grant that uses it:
				{:else if list.length}
					<span class="text-foreground font-semibold break-all">{role.name}</span> is deleted, along
					with the {list.length} grants that use it:
				{:else}
					<span class="text-foreground font-semibold break-all">{role.name}</span> is deleted. No grants
					use it.
				{/if}
			</span>
			{#if list.length}
				<ul class="text-foreground list-disc space-y-0.5 pl-5">
					{#each list as grant (`${grant.path}:${grant.subjectType}:${grant.subject}`)}
						<li>{useLine(grant)}</li>
					{/each}
				</ul>
			{/if}
			{#if losing.length}
				<span class="block">
					{#if losing.length === 1}
						<span class="text-foreground font-medium">{displayName(losing[0])}</span> has no other grant,
						so they can’t sign in anymore.
					{:else}
						<span class="text-foreground font-medium">{losing.map(displayName).join(', ')}</span> have
						no other grant, so none of them can sign in anymore.
					{/if}
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
