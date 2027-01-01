<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getJWTClaims } from '$lib/api/auth';
	import { deleteUser, editUser } from '$lib/api/auth/local';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import { isDemoMode } from '$lib/demo/runtime';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { isSuperuser, permissions } from '$lib/stores/permissions.svelte';
	import type { User } from '$lib/types/auth';
	import { sleep } from '$lib/utils';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { errorText, failure, type Outcome } from '../../Backups/shared';
	import {
		accessOf,
		displayName,
		isAdmin,
		isSelf,
		place,
		realmName,
		signedIn,
		userError,
		type Access
	} from '../access.svelte';
	import AccessCell from '../AccessCell.svelte';
	import { useAccessData, type AccessSeeds } from '../data.svelte';
	import Editor from './Editor.svelte';
	import Passkeys from './Passkeys.svelte';

	let { cached }: { cached: AccessSeeds } = $props();

	type Dialog =
		| { kind: 'create' }
		| { kind: 'edit' | 'passkeys' | 'delete' | 'lock' | 'twoFactor' | 'ownTwoFactor'; id: number };

	const data = useAccessData(untrack(() => cached));
	const claims = getJWTClaims();
	const busy = new SvelteMap<number, string>();
	let dialog = $state<Dialog | null>(null);

	let users = $derived(data.users?.filter((user) => user.source !== 'pam') ?? null);
	let nodes = $derived(permissions.data?.nodes ?? {});
	let clustered = $derived(Object.keys(nodes).length > 1);
	let node = $derived(data.node || 'this node');
	let block = $derived(data.canModify ? '' : 'You don’t have permission to change users');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (users?.find((user) => user.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	function access(user: User): Access {
		if (user.nameTaken) return { superuser: false, entries: [], none: true };
		return accessOf(user, data.grants ?? [], data.groups ?? []);
	}

	function blocked(user: User, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(user.id)) return 'Wait until the current change finishes';
		if (isAdmin(user) && !isSuperuser()) return 'Only a superuser can change admin';
		return reasons.find(Boolean) ?? '';
	}

	function passkeysBlock(user: User): string {
		if (user.source === 'oidc') return 'Realm users sign in through their provider';
		if (isSelf(user, claims))
			return busy.has(user.id) ? 'Wait until the current change finishes' : '';
		return blocked(user);
	}

	function ownTwoFactor(user: User): boolean {
		return (
			!isDemoMode &&
			user.source !== 'oidc' &&
			isSelf(user, claims) &&
			(user.shared || data.node === storage.localHostname)
		);
	}

	function twoFactorBlock(user: User): string {
		if (isSelf(user, claims) && isDemoMode) {
			return 'Two-factor authentication for your own account isn’t available in the demo';
		}
		if (isSelf(user, claims)) {
			return `Sign in to ${node} to change two-factor authentication for this account`;
		}
		return blocked(user);
	}

	function deleteBlock(user: User): string {
		return blocked(
			user,
			isAdmin(user) ? 'Each node needs its admin account' : '',
			isSelf(user, claims) ? 'You can’t delete the account you’re signed in with' : ''
		);
	}

	function lockBlock(user: User): string {
		return blocked(
			user,
			isAdmin(user) ? 'The admin account can’t be locked' : '',
			isSelf(user, claims) ? 'You can’t lock the account you’re signed in with' : ''
		);
	}

	function scope(user: User): { label: string; reason: string } {
		if (user.source === 'oidc' || user.shared) return { label: 'All Nodes', reason: '' };
		const label = `Only on ${node}`;
		if (isAdmin(user)) return { label, reason: 'Each node has its own admin account.' };
		if (user.nameTaken) {
			return {
				label,
				reason: `Another account named ${user.username} is shared across the cluster, so this one stays on ${node} and can’t sign in. Rename it to use it.`
			};
		}
		return { label, reason: 'This account isn’t shared with the cluster yet.' };
	}

	async function setLocked(user: User, locked: boolean): Promise<Outcome> {
		const fallback = locked ? 'They couldn’t be locked.' : 'They couldn’t be unlocked.';
		busy.set(user.id, locked ? 'Locking…' : 'Unlocking…');
		try {
			const [response] = await Promise.all([
				editUser(
					user.id,
					{
						username: user.username,
						fullName: user.fullName,
						email: user.email,
						locked,
						confirmGuestActions: user.confirmGuestActions
					},
					{ hostname: data.node }
				).catch(() => null),
				sleep(1000)
			]);
			if (!data.destroyed) await data.loadUsers();
			if (response && !isAPIResponse(response)) {
				toast.success(locked ? `Locked ${displayName(user)}` : `Unlocked ${displayName(user)}`, {
					position: 'bottom-center'
				});
				return { error: '' };
			}
			return failure(response, userError, fallback);
		} finally {
			busy.delete(user.id);
		}
	}

	function toggleLock(user: User) {
		if (!user.locked) {
			dialog = { kind: 'lock', id: user.id };
			return;
		}
		void setLocked(user, false).then((outcome) => {
			if (outcome.error && !data.destroyed) {
				toast.error(`User ${displayName(user)}: ${outcome.error}`, { position: 'bottom-center' });
			}
		});
	}

	async function remove(user: User): Promise<Outcome> {
		const response = await deleteUser(user.id, false, { hostname: data.node }).catch(() => null);
		const gone =
			response !== null &&
			isAPIResponse(response) &&
			errorText(response).includes('user_not_found');
		if ((response && !isAPIResponse(response)) || gone) {
			toast.success(`Deleted ${displayName(user)}`, { position: 'bottom-center' });
			void data.refresh();
			return { error: '' };
		}
		return failure(response, userError, 'They couldn’t be deleted.');
	}

	function accessText(user: User): string {
		const state = access(user);
		if (state.superuser) return 'Superuser';
		if (state.none) return 'No Access';
		return state.entries
			.map((entry) => `${entry.role} ${place(entry.path, nodes, data.resources ?? [])}`)
			.join(' ');
	}

	function searchText(user: User): string {
		return [
			user.fullName,
			user.username,
			user.email,
			realmName(user, data.realms ?? []),
			data.grants ? accessText(user) : '',
			user.locked ? 'locked' : 'active'
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, User>();
	const all = helper.columns([
		helper.accessor((user) => displayName(user), {
			id: 'name',
			header: 'User',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((user) => (user.source === 'oidc' ? realmName(user, data.realms ?? []) : ''), {
			id: 'signin',
			header: 'Sign-In',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(signInCell, row.original)
		}),
		helper.accessor((user) => accessText(user), {
			id: 'access',
			header: 'Access',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(accessCell, row.original)
		}),
		helper.accessor((user) => scope(user).label, {
			id: 'scope',
			header: 'Available On',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(scopeCell, row.original)
		}),
		helper.accessor((user) => signedIn(user)?.getTime() ?? 0, {
			id: 'last',
			header: 'Last Sign-In',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(lastCell, row.original)
		}),
		helper.accessor((user) => (user.locked ? 1 : 0), {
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
	let columns = $derived(all.filter((column) => column.id !== 'scope' || clustered));
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(user: User)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {displayName(user)}"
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
					blocked={blocked(user)}
					onSelect={() => (dialog = { kind: 'edit', id: user.id })}
				/>
				<MenuAction
					label="Passkeys…"
					icon="icon-[mdi--fingerprint]"
					blocked={passkeysBlock(user)}
					onSelect={() => (dialog = { kind: 'passkeys', id: user.id })}
				/>
				{#if ownTwoFactor(user)}
					<MenuAction
						label="2FA…"
						icon="icon-[lucide--shield-check]"
						onSelect={() => (dialog = { kind: 'ownTwoFactor', id: user.id })}
					/>
				{:else if user.source !== 'oidc'}
					<MenuAction
						label="2FA…"
						icon="icon-[lucide--shield-check]"
						blocked={twoFactorBlock(user)}
						onSelect={() => (dialog = { kind: 'twoFactor', id: user.id })}
					/>
				{/if}
				<MenuAction
					label={user.locked ? 'Unlock' : 'Lock…'}
					icon={user.locked ? 'icon-[lucide--lock-open]' : 'icon-[lucide--lock]'}
					blocked={lockBlock(user)}
					onSelect={() => toggleLock(user)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(user)}
					onSelect={() => (dialog = { kind: 'delete', id: user.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(user: User)}
	{@const details = [user.fullName.trim() ? user.username : '', user.email].filter(Boolean)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			{#if blocked(user)}
				<span class="truncate font-medium" title={displayName(user)}>{displayName(user)}</span>
			{:else}
				<button
					type="button"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					aria-label="Edit {displayName(user)}"
					aria-haspopup="dialog"
					onclick={() => (dialog = { kind: 'edit', id: user.id })}
				>
					{displayName(user)}
				</button>
			{/if}
			{#if isSelf(user, claims)}
				<span
					class="text-muted-foreground shrink-0 rounded border px-1.5 text-[11px] leading-4 font-medium"
				>
					You
				</span>
			{/if}
		</span>
		{#if details.length}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={details.join(' · ')}>
				{#if user.fullName.trim()}
					<span class="font-mono">{user.username}</span>{user.email ? ' · ' : ''}
				{/if}{user.email}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet signInCell(user: User)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if user.source === 'oidc'}
			<span class="truncate">{realmName(user, data.realms ?? [])}</span>
			<span class="text-muted-foreground truncate text-xs">Realm account</span>
		{:else}
			<span class="truncate">{user.twoFactorEnabled ? 'Password + 2FA' : 'Password'}</span>
			<span class="text-muted-foreground truncate text-xs">Sylve account</span>
		{/if}
	</div>
{/snippet}

{#snippet accessCell(user: User)}
	<AccessCell
		access={data.grants === null || data.groups === null ? null : access(user)}
		{nodes}
		resources={data.resources ?? []}
		none={{ label: 'No Access', detail: signedIn(user) ? 'Can’t sign in' : 'Can’t sign in yet' }}
	/>
{/snippet}

{#snippet scopeCell(user: User)}
	{@const state = scope(user)}
	{#if state.reason}
		<Tooltip.Root delayDuration={150}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<button
						{...props}
						type="button"
						class="focus-visible:ring-ring max-w-full cursor-help truncate rounded-sm text-left underline decoration-dotted underline-offset-4 focus-visible:ring-2 focus-visible:outline-none"
					>
						{state.label}
					</button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-72 text-left">
				{state.reason}
			</Tooltip.Content>
		</Tooltip.Root>
	{:else}
		<span class="block truncate">{state.label}</span>
	{/if}
{/snippet}

{#snippet lastCell(user: User)}
	{@const date = signedIn(user)}
	{#if date}
		<span class="whitespace-nowrap" title={date.toLocaleString()}>{dateToAgo(date)}</span>
	{:else}
		<span class="text-muted-foreground">Never</span>
	{/if}
{/snippet}

{#snippet statusCell(user: User)}
	{@const state = busy.get(user.id)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={user.locked ? 'danger' : 'good'} />
			{user.locked ? 'Locked' : 'Active'}
		</span>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, User>)}
	{@const user = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(user)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(user)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Sign-In</dt>
			<dd class="mt-1">{@render signInCell(user)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Access</dt>
			<dd class="mt-1">{@render accessCell(user)}</dd>
		</div>
		{#if clustered}
			<div class="min-w-0">
				<dt class="text-muted-foreground">Available On</dt>
				<dd class="mt-1">{@render scopeCell(user)}</dd>
			</div>
		{/if}
		<div class="min-w-0">
			<dt class="text-muted-foreground">Last Sign-In</dt>
			<dd class="mt-1">{@render lastCell(user)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(user)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Users · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--account] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Permissions</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Users</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New User"
				icon="icon-[lucide--plus]"
				reason={block || (users === null ? 'Loading the users…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh users"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.failed.users && !users}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The users couldn’t be loaded.</p>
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
			data={users ?? []}
			{columns}
			getRowId={(user) => String(user.id)}
			getRowLabel={(user) => displayName(user)}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '24%',
				signin: '13%',
				access: '19%',
				scope: '12%',
				last: '11rem',
				status: '8rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={users === null}
			searchPlaceholder="Search names, usernames, emails or roles…"
			fullWidthSearch
			emptyMessage="There are no users yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor
		users={data.users ?? []}
		node={data.node}
		{clustered}
		onClose={() => (dialog = null)}
		onDone={() => void data.loadUsers()}
	/>
{:else if dialog && current}
	{@const user = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{user}
			users={data.users ?? []}
			node={data.node}
			{clustered}
			self={isSelf(user, claims)}
			realm={realmName(user, data.realms ?? [])}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadUsers()}
		/>
	{:else if dialog.kind === 'passkeys'}
		<Passkeys
			{user}
			node={data.node}
			self={isSelf(user, claims)}
			noAccess={data.grants !== null && access(user).none}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'ownTwoFactor'}
		<TwoFactor
			onClose={() => {
				dialog = null;
				void data.loadUsers();
			}}
		/>
	{:else if dialog.kind === 'twoFactor'}
		<TwoFactor
			target={{ id: user.id, name: displayName(user), node: data.node }}
			onClose={() => {
				dialog = null;
				void data.loadUsers();
			}}
		/>
	{:else if dialog.kind === 'lock'}
		<Confirm
			title="Lock {displayName(user)}?"
			icon="icon-[lucide--lock]"
			action="Lock User"
			busy="Locking…"
			destructive
			onConfirm={() => setLocked(user, true)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if user.source === 'oidc'}
					<span class="text-foreground font-semibold break-all">{user.username}</span> is signed out
					right away and can’t sign in until you unlock them, even if {realmName(
						user,
						data.realms ?? []
					)} still lets them in. Their grants are kept.
				{:else}
					<span class="text-foreground font-semibold break-all">{user.username}</span> is signed out right
					away and can’t sign in with a password or a passkey until you unlock them. Their grants are
					kept.
				{/if}
			</span>
		</Confirm>
	{:else if dialog.kind === 'delete'}
		{@const autoCreate = data.realms?.find(
			(realm) => realm.name === user.username.slice(user.username.lastIndexOf('@') + 1)
		)?.autoCreate}
		<Confirm
			title="Delete {displayName(user)}?"
			icon="icon-[lucide--trash-2]"
			action="Delete User"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(user)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				{#if user.nameTaken}
					<span class="text-foreground font-semibold break-all">{user.username}</span> is removed, along
					with their passkeys.
				{:else if clustered && (user.source === 'oidc' || user.shared)}
					<span class="text-foreground font-semibold break-all">{user.username}</span> is removed from
					every node, along with their passkeys, grants and group memberships.
				{:else}
					<span class="text-foreground font-semibold break-all">{user.username}</span> is removed, along
					with their passkeys, grants and group memberships.
				{/if}
			</span>
			{#if user.nameTaken}
				<span class="block">
					Grants for {user.username}@sylve belong to the cluster-wide account with the same name, so
					they’re kept. That account can then sign in on {node}.
				</span>
			{/if}
			{#if user.source === 'oidc' && autoCreate}
				<span class="block">
					{realmName(user, data.realms ?? [])} creates accounts on sign-in, so they get a new one with
					no access the next time they sign in. Lock them instead to keep them out.
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
