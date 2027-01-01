<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { getJWTClaims } from '$lib/api/auth';
	import { deleteGrant } from '$lib/api/auth/permissions';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import Confirm from '$lib/components/zen/Datacenter/Backups/Confirm.svelte';
	import { failure, type Outcome } from '$lib/components/zen/Datacenter/Backups/shared';
	import {
		cutOff,
		displayName,
		grantKey,
		isSelf,
		isSuperuserAccount,
		place,
		placeKind,
		reachOn,
		roleSummary,
		userError,
		type Reach
	} from '$lib/components/zen/Datacenter/Permissions/access.svelte';
	import AreaList from '$lib/components/zen/Datacenter/Permissions/AreaList.svelte';
	import {
		useAccessData,
		type AccessSeeds
	} from '$lib/components/zen/Datacenter/Permissions/data.svelte';
	import Editor from '$lib/components/zen/Datacenter/Permissions/Grants/Editor.svelte';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, loadPermissions, permissions } from '$lib/stores/permissions.svelte';
	import { subjectOf, type ACLGrant } from '$lib/types/auth';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { onMount, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';

	let {
		cached,
		path,
		host
	}: {
		cached: AccessSeeds;
		path: string;
		host: {
			setToolbar(toolbar: Snippet): () => void;
			onRefresh(listener: () => unknown): () => void;
		};
	} = $props();

	type Dialog =
		| { kind: 'create'; preset?: Pick<ACLGrant, 'subjectType' | 'subject'> }
		| { kind: 'edit' | 'delete'; key: string };

	const data = useAccessData(untrack(() => cached));
	const claims = getJWTClaims();
	let dialog = $state<Dialog | null>(null);

	let nodes = $derived(permissions.data?.nodes ?? {});
	let resources = $derived(data.resources ?? []);
	let grants = $derived(data.grants);
	let rows = $derived(
		data.users && grants && data.groups
			? reachOn(path, data.users, grants, data.groups, data.realms ?? [])
			: null
	);
	let kind = $derived(placeKind(path));
	let texts = $derived(
		kind === 'vm'
			? {
					block: 'You can’t manage permissions on this VM',
					here: 'This VM',
					empty: 'Nobody can reach this VM.'
				}
			: kind === 'jail'
				? {
						block: 'You can’t manage permissions on this jail',
						here: 'This jail',
						empty: 'Nobody can reach this jail.'
					}
				: {
						block: 'You can’t manage permissions on this container',
						here: 'This container',
						empty: 'Nobody can reach this container.'
					}
	);
	let block = $derived(allowed('Permissions.Modify', path) ? '' : texts.block);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (grants?.find((grant) => grantKey(grant) === (dialog as { key: string }).key) ?? null)
			: null
	);
	let self = $derived(data.users?.find((user) => isSelf(user, claims)) ?? null);

	onMount(() => {
		const toolbar = host.setToolbar(addButton);
		const refresh = host.onRefresh(() => data.refresh());
		return () => {
			toolbar();
			refresh();
		};
	});

	function privilegesOf(names: string[]): string[] {
		return [
			...new Set(
				names.flatMap((name) => data.roles?.find((entry) => entry.name === name)?.privileges ?? [])
			)
		];
	}

	function source(entry: Reach): string {
		if (entry.superuser) return 'Built-in admin';
		const where = entry.level === path ? texts.here : place(entry.level, nodes, resources);
		if (!entry.groups.length || entry.kind !== 'user') return where;
		const groups = entry.groups.join(', ');
		// @wc-include
		return `${where} · via ${groups}`;
	}

	function blockedBy(entry: Reach): string {
		if (entry.level === path) return 'Blocked by a grant here';
		if (entry.level === '/') return 'Blocked by a grant everywhere';
		return `Blocked by a grant on ${place(entry.level, nodes, resources)}`;
	}

	function direct(entry: Reach): ACLGrant[] {
		return entry.level === path ? entry.grants : [];
	}

	function grantLabel(grant: ACLGrant, entry: Reach, edit: boolean): string {
		const several = direct(entry).length > 1;
		if (grant.subjectType === 'group' && entry.kind === 'user') {
			if (several) {
				return edit
					? `Edit ${grant.subject}’s ${grant.role}`
					: `Remove ${grant.subject}’s ${grant.role}`;
			}
			return edit ? `Edit ${grant.subject}’s Grant` : `Remove ${grant.subject}’s Grant`;
		}
		if (several) return edit ? `Edit ${grant.role}` : `Remove ${grant.role}`;
		return edit ? 'Edit' : 'Remove';
	}

	function affected(grant: ACLGrant): string[] {
		if (grant.subjectType === 'user') return [grant.subject];
		const members = data.groups?.find((group) => group.name === grant.subject)?.members ?? [];
		const mapped = (data.users ?? [])
			.filter((user) => user.mappedGroups.includes(grant.subject))
			.map(subjectOf);
		return [...new Set([...members, ...mapped])];
	}

	function afterRemoving(grant: ACLGrant) {
		const remaining = (grants ?? []).filter((entry) => grantKey(entry) !== grantKey(grant));
		const after = reachOn(path, data.users ?? [], remaining, data.groups ?? [], data.realms ?? []);
		const subjects = affected(grant);
		const kept = after.filter(
			(entry) => entry.kind === 'user' && subjects.includes(entry.subject) && !entry.blocked
		);
		const lost = subjects.filter((subject) => !kept.some((entry) => entry.subject === subject));
		const signIn = cutOff(
			data.users ?? [],
			{ grants: grants ?? [], groups: data.groups ?? [] },
			{ grants: remaining, groups: data.groups ?? [] }
		);
		return { kept, lost, signIn };
	}

	function nameOf(subject: string): string {
		return (
			rows?.find((entry) => entry.kind === 'user' && entry.subject === subject)?.name ?? subject
		);
	}

	function appliesToSelf(grant: ACLGrant): boolean {
		if (!self || isSuperuserAccount(self)) return false;
		return affected(grant).includes(subjectOf(self));
	}

	async function remove(grant: ACLGrant): Promise<Outcome> {
		const response = await deleteGrant(grant).catch(() => null);
		if (response?.status === 'success') {
			toast.success('Access removed', { position: 'bottom-center' });
			void data.loadGrants();
			void loadPermissions(true);
			return { error: '' };
		}
		return failure(response, userError, 'It couldn’t be removed.');
	}

	const helper = createColumnHelper<DataTableFeatures, Reach>();
	const columns = helper.columns([
		helper.accessor((entry) => entry.name, {
			id: 'who',
			header: 'Who',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(whoCell, row.original)
		}),
		helper.accessor(
			(entry) =>
				entry.superuser ? 'Full Access' : entry.blocked ? 'No Access' : entry.roles.join(', '),
			{
				id: 'access',
				header: 'Access Here',
				sortFn: 'text',
				cell: ({ row }) => renderSnippet(accessCell, row.original)
			}
		),
		helper.accessor((entry) => source(entry), {
			id: 'from',
			header: 'From',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(fromCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false
		})
	]);
</script>

{#snippet addButton()}
	{@const blocked = block || (rows === null ? 'Loading…' : '')}
	<div
		class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
	>
		{#if blocked}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							aria-disabled="true"
							class="text-foreground dark:text-muted-foreground inline-flex cursor-help items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap opacity-50 @xl:px-3"
						>
							<span class="icon-[lucide--user-plus] text-muted-foreground size-4" aria-hidden="true"
							></span>
							Add Access
							<span class="sr-only">: {blocked}</span>
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty">
					{blocked}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			<button
				type="button"
				class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 @xl:px-3"
				onclick={() => (dialog = { kind: 'create' })}
			>
				<span class="icon-[lucide--user-plus] text-muted-foreground size-4" aria-hidden="true"
				></span>
				Add Access
			</button>
		{/if}
	</div>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(entry: Reach)}
	{@const own = direct(entry)}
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
				class="w-60"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				{#if entry.superuser}
					<MenuAction
						label="Change Access Here…"
						icon="icon-[lucide--pencil]"
						blocked="Built-in admins always have full access"
						onSelect={() => {}}
					/>
				{:else if own.length}
					{#each own as grant (grantKey(grant))}
						<MenuAction
							label={grantLabel(grant, entry, true)}
							icon="icon-[lucide--pencil]"
							blocked={block}
							onSelect={() => (dialog = { kind: 'edit', key: grantKey(grant) })}
						/>
					{/each}
					<DropdownMenu.Separator />
					{#each own as grant (grantKey(grant))}
						<MenuAction
							label={grantLabel(grant, entry, false)}
							icon="icon-[lucide--trash-2]"
							destructive
							blocked={block}
							onSelect={() => (dialog = { kind: 'delete', key: grantKey(grant) })}
						/>
					{/each}
				{:else}
					<MenuAction
						label="Change Access Here…"
						icon="icon-[lucide--pencil]"
						blocked={block}
						onSelect={() =>
							(dialog = {
								kind: 'create',
								preset: { subjectType: entry.kind, subject: entry.subject }
							})}
					/>
					<MenuAction
						label="Open Grants"
						icon="icon-[mdi--account-key]"
						onSelect={() => void goto(resolve('/datacenter/permissions/grants'))}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet whoCell(entry: Reach)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			<span
				class="{entry.kind === 'group'
					? 'icon-[lucide--users]'
					: 'icon-[lucide--user]'} text-muted-foreground size-4 shrink-0"
				aria-hidden="true"
			></span>
			<span class="truncate font-medium" title={entry.name}>{entry.name}</span>
		</span>
		<span class="text-muted-foreground max-w-full truncate pl-6 text-xs">
			{#if entry.kind === 'group'}
				Group · no members yet
			{:else}
				<span class="font-mono">{entry.subject}</span>{#if entry.user?.locked}<span
						class="text-amber-600 dark:text-amber-400"
					>
						· Locked</span
					>{/if}
			{/if}
		</span>
	</div>
{/snippet}

{#snippet accessCell(entry: Reach)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if entry.superuser}
			<span class="truncate">Full Access</span>
			<span class="text-muted-foreground max-w-full truncate text-xs">Always, everywhere</span>
		{:else if entry.blocked}
			<span class="truncate text-amber-600 dark:text-amber-400">No Access</span>
			<span class="text-muted-foreground max-w-full truncate text-xs">
				{blockedBy(entry)}
			</span>
		{:else}
			{@const privileges = privilegesOf(entry.roles)}
			{#if data.roles === null}
				<span class="truncate">{entry.roles.join(', ')}</span>
			{:else}
				<Tooltip.Root delayDuration={150}>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<button
								{...props}
								type="button"
								class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
							>
								{entry.roles.join(', ')}
							</button>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
						<AreaList {privileges} />
					</Tooltip.Content>
				</Tooltip.Root>
				<span class="text-muted-foreground max-w-full truncate text-xs">
					{roleSummary(privileges)}
				</span>
			{/if}
		{/if}
	</div>
{/snippet}

{#snippet fromCell(entry: Reach)}
	<span class="block truncate" title={source(entry)}>{source(entry)}</span>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Reach>)}
	{@const entry = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render whoCell(entry)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(entry)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Access Here</dt>
			<dd class="mt-1">{@render accessCell(entry)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">From</dt>
			<dd class="mt-1">{@render fromCell(entry)}</dd>
		</div>
	</dl>
{/snippet}

{#if (data.failed.grants && !grants) || (data.failed.users && !data.users)}
	<div
		class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
		role="status"
	>
		<span
			class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">Who has access couldn’t be loaded.</p>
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
		getRowId={(entry) => entry.key}
		getRowLabel={(entry) => entry.name}
		initialSorting={[{ id: 'who', desc: false }]}
		initialPageSize={100}
		loading={rows === null}
		columnWidths={{ access: '30%', from: '26%', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage={texts.empty}
		compact
		{mobileRow}
	/>
{/if}

{#if dialog?.kind === 'create'}
	<Editor
		{data}
		{nodes}
		fixed={path}
		preset={dialog.preset}
		onClose={() => (dialog = null)}
		onDone={() => void data.loadGrants()}
	/>
{:else if dialog && current}
	{@const grant = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{grant}
			{data}
			{nodes}
			fixed={path}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadGrants()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const outcome = afterRemoving(grant)}
		<Confirm
			title="Remove This Access?"
			icon="icon-[lucide--trash-2]"
			action="Remove Access"
			busy="Removing…"
			destructive
			onConfirm={() => remove(grant)}
			onClose={() => (dialog = null)}
		>
			{@const who = grant.subjectType === 'group' ? grant.subject : nameOf(grant.subject)}
			<span class="block">
				{#if grant.subjectType === 'group'}
					{#if kind === 'vm'}
						The group <span class="text-foreground font-semibold break-all">{who}</span> no longer
						gets
						<span class="text-foreground font-medium">{grant.role}</span> on this VM.
					{:else if kind === 'jail'}
						The group <span class="text-foreground font-semibold break-all">{who}</span> no longer
						gets
						<span class="text-foreground font-medium">{grant.role}</span> on this jail.
					{:else}
						The group <span class="text-foreground font-semibold break-all">{who}</span> no longer
						gets
						<span class="text-foreground font-medium">{grant.role}</span> on this container.
					{/if}
				{:else if kind === 'vm'}
					<span class="text-foreground font-semibold break-all">{who}</span> no longer gets
					<span class="text-foreground font-medium">{grant.role}</span> on this VM.
				{:else if kind === 'jail'}
					<span class="text-foreground font-semibold break-all">{who}</span> no longer gets
					<span class="text-foreground font-medium">{grant.role}</span> on this jail.
				{:else}
					<span class="text-foreground font-semibold break-all">{who}</span> no longer gets
					<span class="text-foreground font-medium">{grant.role}</span> on this container.
				{/if}
			</span>
			{#each outcome.kept as entry (entry.key)}
				<span class="block">
					<span class="text-foreground font-medium">{entry.name}</span> keeps
					<span class="text-foreground font-medium">{entry.roles.join(', ')}</span> from {source(
						entry
					)}.
				</span>
			{/each}
			{#if outcome.lost.length}
				{@const lost = outcome.lost.map(nameOf).join(', ')}
				<span class="block">
					{#if kind === 'vm'}
						<span class="text-foreground font-medium">{lost}</span> can’t reach this VM anymore.
					{:else if kind === 'jail'}
						<span class="text-foreground font-medium">{lost}</span> can’t reach this jail anymore.
					{:else}
						<span class="text-foreground font-medium">{lost}</span> can’t reach this container anymore.
					{/if}
				</span>
			{/if}
			{#if outcome.signIn.length}
				<span class="block">
					{#if outcome.signIn.length === 1}
						<span class="text-foreground font-medium">{displayName(outcome.signIn[0])}</span> has no other
						grant, so they can’t sign in anymore.
					{:else}
						<span class="text-foreground font-medium"
							>{outcome.signIn.map(displayName).join(', ')}</span
						> have no other grant, so none of them can sign in anymore.
					{/if}
				</span>
			{/if}
			{#if appliesToSelf(grant)}
				<span class="block text-amber-600 dark:text-amber-400">
					This applies to you, so you may lose some of your own access.
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
