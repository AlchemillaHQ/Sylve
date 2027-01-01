<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getJWTClaims } from '$lib/api/auth';
	import { deleteGrant } from '$lib/api/auth/permissions';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, loadPermissions, permissions } from '$lib/stores/permissions.svelte';
	import { subjectOf, type ACLGrant } from '$lib/types/auth';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import {
		choosesPropagation,
		cutOff,
		displayName,
		grantKey,
		groupsOf,
		isSelf,
		isSuperuserAccount,
		passesDown,
		place,
		placeKind,
		roleSummary,
		subjectLabel,
		userError,
		type PlaceKind
	} from '../access.svelte';
	import AreaList from '../AreaList.svelte';
	import { useAccessData, type AccessSeeds } from '../data.svelte';
	import Editor from './Editor.svelte';

	let { cached }: { cached: AccessSeeds } = $props();

	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; key: string };

	const ALL = 'all';
	const KIND_FILTERS: { value: PlaceKind | typeof ALL; label: string }[] = [
		{ value: ALL, label: 'All Places' },
		{ value: 'root', label: 'Everywhere' },
		{ value: 'nodes', label: 'Nodes' },
		{ value: 'vm', label: 'VMs' },
		{ value: 'jail', label: 'Jails' },
		{ value: 'container', label: 'Containers' },
		{ value: 'storage', label: 'Storage' },
		{ value: 'switch', label: 'Switches' },
		{ value: 'access', label: 'Users and Permissions' }
	];
	const WHO_FILTERS = [
		{ value: ALL, label: 'Users and Groups' },
		{ value: 'user', label: 'Users' },
		{ value: 'group', label: 'Groups' }
	];

	const data = useAccessData(untrack(() => cached));
	const claims = getJWTClaims();
	let dialog = $state<Dialog | null>(null);
	let who = $state(ALL);
	let role = $state(ALL);
	let kind = $state(ALL);

	let grants = $derived(data.grants);
	let nodes = $derived(permissions.data?.nodes ?? {});
	let resources = $derived(data.resources ?? []);
	let roleNames = $derived([...new Set((grants ?? []).map((grant) => grant.role))].sort());
	let filtered = $derived(who !== ALL || role !== ALL || kind !== ALL);
	let rows = $derived(
		grants?.filter(
			(grant) =>
				(who === ALL || grant.subjectType === who) &&
				(role === ALL || grant.role === role) &&
				(kind === ALL || placeKind(grant.path) === kind)
		) ?? null
	);
	let canGrantAnywhere = $derived(
		!permissions.data ||
			permissions.data.superuser ||
			Object.values(permissions.data.paths).some(
				(entry) =>
					entry.privileges.includes('Permissions.Modify') ||
					entry.below.includes('Permissions.Modify')
			)
	);
	let block = $derived(canGrantAnywhere ? '' : 'You don’t have permission to change grants');
	let self = $derived(data.users?.find((user) => isSelf(user, claims)) ?? null);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (grants?.find((grant) => grantKey(grant) === (dialog as { key: string }).key) ?? null)
			: null
	);

	function blocked(grant: ACLGrant): string {
		if (block) return block;
		if (!allowed('Permissions.Modify', grant.path)) {
			return `You can’t manage permissions on ${place(grant.path, nodes, resources)}`;
		}
		return '';
	}

	function whoOf(grant: ACLGrant) {
		return subjectLabel(grant, data.users ?? [], data.groups, data.realms ?? []);
	}

	function privilegesOf(name: string): string[] {
		return data.roles?.find((entry) => entry.name === name)?.privileges ?? [];
	}

	function appliesToSelf(grant: ACLGrant): boolean {
		if (!self || isSuperuserAccount(self)) return false;
		const subject = subjectOf(self);
		if (grant.subjectType === 'user') return grant.subject === subject;
		return groupsOf(subject, self, data.groups ?? []).includes(grant.subject);
	}

	async function remove(grant: ACLGrant): Promise<Outcome> {
		const response = await deleteGrant(grant).catch(() => null);
		if (response?.status === 'success') {
			toast.success('Grant removed', { position: 'bottom-center' });
			void data.loadGrants();
			void loadPermissions(true);
			return { error: '' };
		}
		return failure(response, userError, 'It couldn’t be removed.');
	}

	function clear() {
		who = ALL;
		role = ALL;
		kind = ALL;
	}

	function searchText(grant: ACLGrant): string {
		const owner = whoOf(grant);
		return [owner.name, grant.subject, grant.role, place(grant.path, nodes, resources), grant.path]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, ACLGrant>();
	const columns = helper.columns([
		helper.accessor((grant) => whoOf(grant).name, {
			id: 'who',
			header: 'Who',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(whoCell, row.original)
		}),
		helper.accessor((grant) => grant.role, {
			id: 'role',
			header: 'Role',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(roleCell, row.original)
		}),
		helper.accessor((grant) => place(grant.path, nodes, resources), {
			id: 'where',
			header: 'Where',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(whereCell, row.original)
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

{#snippet rowActions(grant: ACLGrant)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {grant.role} on {place(grant.path, nodes, resources)}"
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
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={blocked(grant)}
					onSelect={() => (dialog = { kind: 'edit', key: grantKey(grant) })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Remove"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={blocked(grant)}
					onSelect={() => (dialog = { kind: 'delete', key: grantKey(grant) })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet whoCell(grant: ACLGrant)}
	{@const owner = whoOf(grant)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			<span class="{owner.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"></span>
			{#if blocked(grant)}
				<span class="truncate font-medium" title={owner.name}>{owner.name}</span>
			{:else}
				<button
					type="button"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					aria-label="Edit {grant.role} for {owner.name} on {place(grant.path, nodes, resources)}"
					aria-haspopup="dialog"
					onclick={() => (dialog = { kind: 'edit', key: grantKey(grant) })}
				>
					{owner.name}
				</button>
			{/if}
		</span>
		<span
			class="max-w-full truncate pl-6 text-xs {owner.missing
				? 'text-amber-600 dark:text-amber-400'
				: 'text-muted-foreground'} {grant.subjectType === 'user' ? 'font-mono' : ''}"
		>
			{owner.detail}
		</span>
	</div>
{/snippet}

{#snippet roleCell(grant: ACLGrant)}
	{@const privileges = privilegesOf(grant.role)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if data.roles === null}
			<span class="truncate">{grant.role}</span>
		{:else}
			<Tooltip.Root delayDuration={150}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
						>
							{grant.role}
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
					<AreaList {privileges} />
				</Tooltip.Content>
			</Tooltip.Root>
		{/if}
		<span class="text-muted-foreground max-w-full truncate text-xs">
			{data.roles === null ? '' : roleSummary(privileges)}
		</span>
	</div>
{/snippet}

{#snippet whereCell(grant: ACLGrant)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate" title={place(grant.path, nodes, resources)}>
			{place(grant.path, nodes, resources)}
		</span>
		<span class="text-muted-foreground truncate text-xs">
			<span class="font-mono">{grant.path}</span>{grant.propagate || !passesDown(grant.path)
				? ''
				: choosesPropagation(grant.path)
					? ' · this level only'
					: ' · covers nothing'}
		</span>
	</div>
{/snippet}

{#snippet choice(
	value: string,
	label: string,
	options: { value: string; label: string }[],
	onChange: (value: string) => void
)}
	<Select.Root type="single" {value} onValueChange={onChange}>
		<Select.Trigger class="bg-background h-9 w-full dark:hover:bg-input/30" aria-label={label}>
			<span class="truncate">{options.find((option) => option.value === value)?.label}</span>
		</Select.Trigger>
		<Select.Content>
			{#each options as option (option.value)}
				<Select.Item value={option.value} label={option.label} />
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet filters()}
	<div class="grid grid-cols-2 gap-2 @3xl:grid-cols-[repeat(3,minmax(0,1fr))_auto]">
		{@render choice(who, 'Filter by user or group', WHO_FILTERS, (value) => (who = value))}
		{@render choice(
			role,
			'Filter by role',
			[
				{ value: ALL, label: 'All Roles' },
				...roleNames.map((name) => ({ value: name, label: name }))
			],
			(value) => (role = value)
		)}
		{@render choice(kind, 'Filter by place', KIND_FILTERS, (value) => (kind = value))}
		{#if filtered}
			<Button variant="outline" class="h-9 gap-2" onclick={clear}>
				<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
				<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
			</Button>
		{:else}
			<Tooltip.Root delayDuration={500}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="outline"
							class="h-9 cursor-help gap-2 opacity-50"
							aria-disabled="true"
							onclick={(event: MouseEvent) => event.preventDefault()}
						>
							<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
							<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
							<span class="sr-only">: No filters are set</span>
						</Button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="end" sideOffset={6}
					>No filters are set</Tooltip.Content
				>
			</Tooltip.Root>
		{/if}
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, ACLGrant>)}
	{@const grant = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render whoCell(grant)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(grant)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Role</dt>
			<dd class="mt-1">{@render roleCell(grant)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Where</dt>
			<dd class="mt-1">{@render whereCell(grant)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Grants · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--account-key] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Permissions</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Grants</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Grant"
				icon="icon-[lucide--plus]"
				reason={block ||
					(grants !== null
						? ''
						: !data.failed.grants
							? 'Loading the grants…'
							: allowed('Sys.Audit', '/access')
								? 'The grants couldn’t be loaded'
								: 'Changing grants also needs View on Users and Permissions, to see the grants')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh grants"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.failed.grants && !grants}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The grants couldn’t be loaded.</p>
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
			data={rows ?? []}
			{columns}
			getRowId={grantKey}
			getRowLabel={(grant) => `Role ${grant.role} for ${grant.subject} on ${grant.path}`}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'who', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ who: '34%', role: '26%', where: '34%', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			loading={rows === null}
			searchPlaceholder="Search users, groups, roles or places…"
			fullWidthSearch
			emptyMessage={filtered
				? 'No grants match these filters.'
				: 'There are no grants yet. Give a user or group a role somewhere to let them in.'}
			{filters}
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor {data} {nodes} onClose={() => (dialog = null)} onDone={() => void data.loadGrants()} />
{:else if dialog && current}
	{@const grant = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{grant}
			{data}
			{nodes}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadGrants()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const owner = whoOf(grant)}
		{@const losing = cutOff(
			data.users ?? [],
			{ grants: grants ?? [], groups: data.groups ?? [] },
			{
				grants: (grants ?? []).filter((entry) => grantKey(entry) !== grantKey(grant)),
				groups: data.groups ?? []
			}
		)}
		<Confirm
			title="Remove This Grant?"
			icon="icon-[lucide--trash-2]"
			action="Remove Grant"
			busy="Removing…"
			destructive
			onConfirm={() => remove(grant)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if grant.subjectType === 'group'}
					The group <span class="text-foreground font-semibold break-all">{owner.name}</span> no
					longer gets
					<span class="text-foreground font-medium">{grant.role}</span> on
					<span class="text-foreground font-medium">{place(grant.path, nodes, resources)}</span>.
				{:else}
					<span class="text-foreground font-semibold break-all">{owner.name}</span> no longer gets
					<span class="text-foreground font-medium">{grant.role}</span> on
					<span class="text-foreground font-medium">{place(grant.path, nodes, resources)}</span>.
				{/if}
			</span>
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
			{#if appliesToSelf(grant)}
				<span class="block text-amber-600 dark:text-amber-400">
					This grant applies to you, so you may lose some of your own access.
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
