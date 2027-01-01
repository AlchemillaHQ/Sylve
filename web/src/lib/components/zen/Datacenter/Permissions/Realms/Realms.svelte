<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteRealm, setRealmState } from '$lib/api/auth/permissions';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import type { AuthRealm, User } from '$lib/types/auth';
	import { plural } from '$lib/utils';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import { displayName, userError } from '../access.svelte';
	import { useAccessData, type AccessSeeds } from '../data.svelte';
	import AddUser from './AddUser.svelte';
	import Editor from './Editor.svelte';

	let { cached }: { cached: AccessSeeds } = $props();

	type Dialog = { kind: 'create' } | { kind: 'edit' | 'user' | 'delete' | 'disable'; name: string };

	const data = useAccessData(untrack(() => cached));
	const busy = new SvelteMap<string, string>();
	let dialog = $state<Dialog | null>(null);

	let realms = $derived(data.realms);
	let block = $derived(data.canGrant ? '' : 'You don’t have permission to change realms');
	let viewOnly = $derived(!data.canGrant);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (realms?.find((realm) => realm.name === (dialog as { name: string }).name) ?? null)
			: null
	);

	function members(realm: AuthRealm): User[] {
		return (data.users ?? []).filter(
			(user) => user.source === 'oidc' && user.username.endsWith(`@${realm.name}`)
		);
	}

	function host(realm: AuthRealm): string {
		try {
			return new URL(realm.issuer).host;
		} catch {
			return realm.issuer;
		}
	}

	function blocked(realm: AuthRealm, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(realm.name)) return 'Wait until the current change finishes';
		return reasons.find(Boolean) ?? '';
	}

	async function update(
		realm: AuthRealm,
		change: { enabled?: boolean; default?: boolean },
		doing: string,
		done: string
	): Promise<Outcome> {
		busy.set(realm.name, doing);
		try {
			const response = await setRealmState(realm.name, change).catch(() => null);
			if (response?.status === 'success' && response.message === 'realm_sessions_not_ended') {
				toast.warning(
					`Disabled ${realm.label || realm.name}, but people signed in through it couldn’t be signed out. Their sessions end when they expire.`,
					{ position: 'bottom-center' }
				);
				return { error: '' };
			}
			if (response?.status === 'success') {
				toast.success(done, { position: 'bottom-center' });
				return { error: '' };
			}
			return failure(response, userError, 'The change couldn’t be saved.');
		} finally {
			busy.delete(realm.name);
			if (!data.destroyed) void data.loadRealms();
		}
	}

	function report(realm: AuthRealm, outcome: Promise<Outcome>) {
		void outcome.then((result) => {
			if (result.error && !data.destroyed) {
				toast.error(`Realm ${realm.label || realm.name}: ${result.error}`, {
					position: 'bottom-center'
				});
			}
		});
	}

	async function remove(realm: AuthRealm): Promise<Outcome> {
		const response = await deleteRealm(realm.name).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`Deleted ${realm.label || realm.name}`, { position: 'bottom-center' });
			void data.refresh();
			return { error: '' };
		}
		return failure(response, userError, 'It couldn’t be deleted.');
	}

	function searchText(realm: AuthRealm): string {
		return [
			realm.name,
			realm.label,
			realm.issuer,
			realm.clientId,
			...realm.groupMappings.flatMap((mapping) => [mapping.claim, mapping.group])
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, AuthRealm>();
	const columns = helper.columns([
		helper.accessor((realm) => realm.label || realm.name, {
			id: 'name',
			header: 'Realm',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((realm) => host(realm), {
			id: 'provider',
			header: 'Provider',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(providerCell, row.original)
		}),
		helper.accessor((realm) => members(realm).length, {
			id: 'users',
			header: 'Users',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(usersCell, row.original)
		}),
		helper.accessor((realm) => realm.groupMappings.length, {
			id: 'links',
			header: 'Group Links',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(linksCell, row.original)
		}),
		helper.accessor((realm) => (realm.enabled ? 0 : 1), {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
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

{#snippet rowActions(realm: AuthRealm)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {realm.label || realm.name}"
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
					label={viewOnly ? 'View' : 'Edit'}
					icon={viewOnly ? 'icon-[lucide--eye]' : 'icon-[lucide--pencil]'}
					blocked={viewOnly ? '' : blocked(realm)}
					onSelect={() => (dialog = { kind: 'edit', name: realm.name })}
				/>
				<MenuAction
					label="Add User…"
					icon="icon-[lucide--user-plus]"
					blocked={data.canModify ? '' : 'You don’t have permission to add users'}
					onSelect={() => (dialog = { kind: 'user', name: realm.name })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Make Default"
					icon="icon-[lucide--star]"
					blocked={blocked(
						realm,
						realm.default ? 'It’s already the default' : '',
						realm.enabled ? '' : 'Enable it first'
					)}
					onSelect={() =>
						report(
							realm,
							update(
								realm,
								{ default: true },
								'Saving…',
								`Made ${realm.label || realm.name} the default on the sign-in page`
							)
						)}
				/>
				<MenuAction
					label={realm.enabled ? 'Disable…' : 'Enable'}
					icon={realm.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
					blocked={blocked(realm)}
					onSelect={() => {
						if (realm.enabled) dialog = { kind: 'disable', name: realm.name };
						else
							report(
								realm,
								update(
									realm,
									{ enabled: true },
									'Enabling…',
									`Enabled ${realm.label || realm.name}`
								)
							);
					}}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={blocked(realm)}
					onSelect={() => (dialog = { kind: 'delete', name: realm.name })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(realm: AuthRealm)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			{#if !viewOnly && blocked(realm)}
				<span class="truncate font-medium">{realm.label || realm.name}</span>
			{:else}
				<button
					type="button"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					aria-label={viewOnly
						? `View ${realm.label || realm.name}`
						: `Edit ${realm.label || realm.name}`}
					aria-haspopup="dialog"
					onclick={() => (dialog = { kind: 'edit', name: realm.name })}
				>
					{realm.label || realm.name}
				</button>
			{/if}
			{#if realm.default}
				<span
					class="shrink-0 rounded border border-amber-500/40 px-1.5 text-[11px] leading-4 font-medium text-amber-600 dark:text-amber-400"
				>
					Default
				</span>
			{/if}
		</span>
		<span class="text-muted-foreground max-w-full truncate font-mono text-xs">@{realm.name}</span>
	</div>
{/snippet}

{#snippet providerCell(realm: AuthRealm)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate" title={realm.issuer}>{host(realm)}</span>
		<span class="text-muted-foreground truncate text-xs">
			<span class="font-mono">{realm.clientId}</span>{#if !realm.hasSecret}
				· public client{/if}
		</span>
	</div>
{/snippet}

{#snippet usersCell(realm: AuthRealm)}
	{@const list = members(realm)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if data.users === null}
			<span class="bg-muted block h-4 w-12 animate-pulse rounded-md" aria-hidden="true"></span>
		{:else}
			<span
				class="truncate {list.length ? '' : 'text-muted-foreground'}"
				title={list.map(displayName).join(', ')}
			>
				{list.length === 0 ? 'None' : plural(list.length, ['# user', '# users'])}
			</span>
		{/if}
		<span class="text-muted-foreground truncate text-xs">
			{realm.autoCreate ? 'Created on sign-in' : 'Added by hand'}
		</span>
	</div>
{/snippet}

{#snippet linksCell(realm: AuthRealm)}
	{#if realm.groupMappings.length === 0}
		<span class="text-muted-foreground">None</span>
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
							{plural(realm.groupMappings.length, ['# Link', '# Links'])}
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
					<ul class="grid gap-1 px-3 py-2.5 text-left">
						{#each realm.groupMappings as mapping (`${mapping.claim}:${mapping.group}`)}
							<li><span class="font-mono">{mapping.claim}</span> → {mapping.group}</li>
						{/each}
					</ul>
				</Tooltip.Content>
			</Tooltip.Root>
			<span class="text-muted-foreground max-w-full truncate text-xs">
				{[...new Set(realm.groupMappings.map((mapping) => mapping.group))].join(', ')}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet statusCell(realm: AuthRealm)}
	{@const state = busy.get(realm.name)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={realm.enabled ? 'good' : 'muted'} />
			{realm.enabled ? 'Enabled' : 'Disabled'}
		</span>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, AuthRealm>)}
	{@const realm = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(realm)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(realm)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Provider</dt>
			<dd class="mt-1">{@render providerCell(realm)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Users</dt>
			<dd class="mt-1">{@render usersCell(realm)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Group Links</dt>
			<dd class="mt-1">{@render linksCell(realm)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(realm)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Realms · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--login-variant] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Permissions</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Realms</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Realm"
				icon="icon-[lucide--plus]"
				reason={block || (realms === null ? 'Loading the realms…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh realms"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.failed.realms && !realms}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The realms couldn’t be loaded.</p>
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
			data={realms ?? []}
			{columns}
			getRowId={(realm) => realm.name}
			getRowLabel={(realm) => realm.label || realm.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '22%',
				provider: '24%',
				users: '16%',
				links: '18%',
				status: '9rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={realms === null}
			searchPlaceholder="Search realms, providers or group links…"
			fullWidthSearch
			emptyMessage="There are no realms yet. A realm lets people sign in with an OpenID Connect provider, like Keycloak, Authentik, Zitadel or Google."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor {data} onClose={() => (dialog = null)} onDone={() => void data.loadRealms()} />
{:else if dialog && current}
	{@const realm = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{realm}
			{data}
			readOnly={viewOnly}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadRealms()}
		/>
	{:else if dialog.kind === 'user'}
		<AddUser
			{realm}
			users={data.users ?? []}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadUsers()}
		/>
	{:else if dialog.kind === 'disable'}
		{@const list = members(realm)}
		<Confirm
			title="Disable {realm.label || realm.name}?"
			icon="icon-[lucide--circle-pause]"
			action="Disable Realm"
			busy="Disabling…"
			onConfirm={() =>
				update(realm, { enabled: false }, 'Disabling…', `Disabled ${realm.label || realm.name}`)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Nobody can sign in with {realm.label || realm.name} until you enable it again, and anyone signed
				in through it is signed out. Its users, grants and settings are kept.
			</span>
			{#if realm.default}
				<span class="block">
					It also stops being the default on the sign-in page, and stays that way when you enable it
					again.
				</span>
			{/if}
			{#if list.length}
				<span class="block">
					Affected: <span class="text-foreground font-medium"
						>{list.map(displayName).join(', ')}</span
					>.
				</span>
			{/if}
		</Confirm>
	{:else if dialog.kind === 'delete'}
		{@const list = members(realm)}
		<Confirm
			title="Delete {realm.label || realm.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Realm"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(realm)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if list.length === 1}
					<span class="text-foreground font-semibold break-all">{realm.label || realm.name}</span> is
					removed from Sylve, along with its user and their grants and group memberships:
				{:else if list.length}
					<span class="text-foreground font-semibold break-all">{realm.label || realm.name}</span>
					is removed from Sylve, along with its {list.length} users and their grants and group memberships:
				{:else}
					<span class="text-foreground font-semibold break-all">{realm.label || realm.name}</span> is
					removed from Sylve. It has no users.
				{/if}
			</span>
			{#if list.length}
				<ul class="text-foreground list-disc space-y-0.5 pl-5">
					{#each list as user (user.id)}
						<li>
							{displayName(user)}
							{#if displayName(user) !== user.username}
								<span class="text-muted-foreground font-mono text-xs">{user.username}</span>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
			<span class="block">Nothing changes at the provider.</span>
		</Confirm>
	{/if}
{/if}
