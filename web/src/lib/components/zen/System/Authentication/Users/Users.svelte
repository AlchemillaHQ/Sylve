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
	import { listGroups } from '$lib/api/auth/groups';
	import { deleteUser, editUser, getUserCapabilities, listUsers } from '$lib/api/auth/local';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import { isDemoMode } from '$lib/demo/runtime';
	import { listACLGroups, listGrants } from '$lib/api/auth/permissions';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { ACLGrant, ACLGroup, Group, User } from '$lib/types/auth';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../../Datacenter/Backups/shared';
	import {
		accessOf,
		displayName,
		isSelf,
		signedIn
	} from '../../../Datacenter/Permissions/access.svelte';
	import Passkeys from '../../../Datacenter/Permissions/Users/Passkeys.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import Details from './Details.svelte';
	import Editor from './Editor.svelte';
	import Import from './Import.svelte';
	import {
		groupNames,
		NO_HOME,
		payloadOf,
		problemOf,
		recallUsers,
		rememberUsers,
		statusOf,
		type Action
	} from './users';

	let { hostname }: { hostname: string } = $props();

	type Dialog =
		| { kind: 'create' | 'import' }
		| {
				kind: 'details' | 'edit' | 'passkeys' | 'twoFactor' | 'ownTwoFactor' | 'lock' | 'delete';
				id: number;
		  };

	const host = untrack(() => hostname);
	const remembered = recallUsers(host);
	const claims = getJWTClaims();
	const busy = new SvelteMap<number, string>();

	let all = $state.raw<User[] | null>(remembered?.users ?? null);
	let groups = $state.raw<Group[]>(remembered?.groups ?? []);
	let doas = $state(remembered?.doas ?? false);
	let grants = $state.raw<ACLGrant[] | null>(remembered?.grants ?? null);
	let aclGroups = $state.raw<ACLGroup[] | null>(remembered?.aclGroups ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let removeHome = $state(false);
	let closed = false;
	let round = 0;

	let users = $derived(all?.filter((user) => user.source === 'pam') ?? null);
	let canModify = $derived(allowed('User.Modify', '/access'));
	let block = $derived(canModify ? '' : 'You can’t change users');
	let samba = $derived(getEnabledServicesForHostname(hostname).includes('samba-server'));
	let current = $derived(
		dialog && 'id' in dialog
			? (users?.find((user) => user.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, groupList, capabilities, grantList, aclList] = await Promise.all([
				listUsers(undefined, { hostname: host }).catch(() => null),
				listGroups({ hostname: host }).catch(() => null),
				getUserCapabilities({ hostname: host }).catch(() => null),
				listGrants().catch(() => null),
				listACLGroups().catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !list || isAPIResponse(list);
			if (list && !isAPIResponse(list)) all = list;
			if (groupList && !isAPIResponse(groupList)) groups = groupList;
			if (capabilities && !isAPIResponse(capabilities)) doas = capabilities.doasAvailable;
			if (grantList && !isAPIResponse(grantList)) grants = grantList;
			if (aclList && !isAPIResponse(aclList)) aclGroups = aclList;
			if (all) rememberUsers(host, { users: all, groups, doas, grants, aclGroups });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && !dialog && !busy.size) void load();
		}
	});
	onDestroy(() => (closed = true));

	function blocked(user: User, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(user.id)) return 'Wait until the current change finishes';
		return reasons.find(Boolean) ?? '';
	}

	function passkeysBlock(user: User): string {
		if (isSelf(user, claims))
			return busy.has(user.id) ? 'Wait until the current change finishes' : '';
		return blocked(user);
	}

	function lockBlock(user: User): string {
		return blocked(
			user,
			isSelf(user, claims) && !user.locked ? 'You can’t lock the account you’re signed in with' : ''
		);
	}

	function deleteBlock(user: User): string {
		return blocked(
			user,
			user.username === 'root' ? 'root can’t be deleted' : '',
			isSelf(user, claims) ? 'You can’t delete the account you’re signed in with' : ''
		);
	}

	function ownTwoFactor(user: User): boolean {
		return !isDemoMode && isSelf(user, claims) && host === storage.localHostname;
	}

	function twoFactorBlock(user: User): string {
		if (isSelf(user, claims) && isDemoMode) {
			return 'Two-factor authentication for your own account isn’t available in the demo';
		}
		if (isSelf(user, claims)) {
			return `Sign in to ${host} to change two-factor authentication for this account`;
		}
		return blocked(user);
	}

	function actionsOf(user: User): Action[] {
		const own = ownTwoFactor(user);
		const twoFactor: Action[] = [
			{
				id: 'two-factor',
				label: '2FA…',
				icon: 'icon-[lucide--shield-check]',
				blocked: own ? '' : twoFactorBlock(user),
				run: () => (dialog = { kind: own ? 'ownTwoFactor' : 'twoFactor', id: user.id })
			}
		];
		return [
			{
				id: 'delete',
				label: user.externallyManaged ? 'Remove…' : 'Delete…',
				icon: 'icon-[lucide--trash-2]',
				destructive: true,
				blocked: deleteBlock(user),
				run: () => openDelete(user)
			},
			...twoFactor,
			{
				id: 'passkeys',
				label: 'Passkeys…',
				icon: 'icon-[mdi--fingerprint]',
				blocked: passkeysBlock(user),
				run: () => (dialog = { kind: 'passkeys', id: user.id })
			},
			{
				id: 'edit',
				label: 'Edit…',
				icon: 'icon-[lucide--pencil]',
				blocked: blocked(user),
				run: () => (dialog = { kind: 'edit', id: user.id })
			}
		];
	}

	function openDelete(user: User) {
		removeHome = false;
		dialog = { kind: 'delete', id: user.id };
	}

	async function setLocked(user: User, locked: boolean): Promise<Outcome> {
		const fallback = locked ? 'They couldn’t be locked.' : 'They couldn’t be unlocked.';
		busy.set(user.id, locked ? 'Locking…' : 'Unlocking…');
		try {
			const response = await editUser(user.id, payloadOf(user, { locked }), {
				hostname: host
			}).catch(() => null);
			if (closed) return { error: '' };
			if (response && !isAPIResponse(response)) {
				toast.success(`${locked ? 'Locked' : 'Unlocked'} ${displayName(user)}`, {
					position: 'bottom-center'
				});
				void load();
				return { error: '' };
			}
			if (!response) return { error: fallback };
			const found = problemOf(response, fallback);
			return { error: found.message, detail: found.detail };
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
			if (outcome.error && !closed) {
				toast.error(`${displayName(user)}: ${outcome.error}`, { position: 'bottom-center' });
			}
		});
	}

	async function remove(user: User): Promise<Outcome> {
		const fallback = user.externallyManaged
			? 'They couldn’t be removed.'
			: 'They couldn’t be deleted.';
		const response = await deleteUser(user.id, removeHome && !user.externallyManaged, {
			hostname: host
		}).catch(() => null);
		if (response && !isAPIResponse(response)) {
			toast.success(`${user.externallyManaged ? 'Removed' : 'Deleted'} ${displayName(user)}`, {
				position: 'bottom-center'
			});
			void load();
			return { error: '' };
		}
		if (!response) return { error: fallback };
		const found = problemOf(response, fallback);
		return { error: found.message, detail: found.detail };
	}

	function searchText(user: User): string {
		return [
			user.fullName,
			user.username,
			user.email,
			String(user.uid),
			user.shell,
			...groupNames(user),
			statusOf(user).label,
			user.externallyManaged ? 'external' : ''
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, User>();
	const columns = helper.columns([
		helper.accessor((user) => displayName(user), {
			id: 'name',
			header: 'User',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((user) => user.uid, {
			id: 'uid',
			header: 'UID',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(uidCell, row.original)
		}),
		helper.accessor((user) => groupNames(user).join(' '), {
			id: 'groups',
			header: 'Groups',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(groupsCell, row.original)
		}),
		helper.accessor((user) => user.shell, {
			id: 'shell',
			header: 'Shell',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(shellCell, row.original)
		}),
		helper.accessor((user) => statusOf(user).label, {
			id: 'status',
			header: 'Status',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.accessor((user) => signedIn(user)?.getTime() ?? 0, {
			id: 'last',
			header: 'Last Sign-In',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(lastCell, row.original)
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

{#snippet nameCell(user: User)}
	{@const details = [user.fullName.trim() ? user.username : '', user.email].filter(Boolean)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'details', id: user.id })}
			>
				{displayName(user)}
			</button>
			{#if isSelf(user, claims)}
				<span
					class="text-muted-foreground shrink-0 rounded border px-1.5 text-[11px] leading-4 font-medium"
				>
					You
				</span>
			{/if}
			{#if user.externallyManaged}
				<span
					class="bg-muted shrink-0 rounded px-1.5 text-[11px] leading-4 font-medium"
					title="Managed outside Sylve"
				>
					External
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

{#snippet uidCell(user: User)}
	<span class="font-mono text-xs">{user.uid}</span>
{/snippet}

{#snippet groupsCell(user: User)}
	{@const names = groupNames(user)}
	{#if names.length}
		<span class="flex min-w-0 items-baseline gap-1.5" title={names.join(', ')}>
			<span class="truncate">{names.slice(0, 2).join(', ')}</span>
			{#if names.length > 2}
				<span class="text-muted-foreground shrink-0 text-xs">+{names.length - 2}</span>
			{/if}
		</span>
	{:else}
		<span class="text-muted-foreground">None</span>
	{/if}
{/snippet}

{#snippet shellCell(user: User)}
	<span class="block truncate font-mono text-xs" title={user.shell}>{user.shell}</span>
{/snippet}

{#snippet statusCell(user: User)}
	{@const state = busy.get(user.id)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		{@const status = statusOf(user)}
		<span class="flex min-w-0 items-center gap-2"><Dot tone={status.tone} />{status.label}</span>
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
					label="Details"
					icon="icon-[lucide--info]"
					onSelect={() => (dialog = { kind: 'details', id: user.id })}
				/>
				<MenuAction
					label="Edit…"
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
				{:else}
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
					label={user.externallyManaged ? 'Remove…' : 'Delete…'}
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(user)}
					onSelect={() => openDelete(user)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, User>)}
	{@const user = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(user)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(user)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">UID</dt>
			<dd class="mt-1">{@render uidCell(user)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Groups</dt>
			<dd class="mt-1">{@render groupsCell(user)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(user)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Last Sign-In</dt>
			<dd class="mt-1">{@render lastCell(user)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Users · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">Authentication</span>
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
				label="Import…"
				icon="icon-[lucide--user-round-plus]"
				variant="outline"
				reason={block || (users === null ? 'Loading…' : '')}
				onclick={() => (dialog = { kind: 'import' })}
			/>
			<BlockedButton
				label="New User"
				icon="icon-[lucide--plus]"
				reason={block || (users === null ? 'Loading…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh users"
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
				{users ? 'The users couldn’t be refreshed.' : 'The users couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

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
			uid: '6rem',
			groups: '16%',
			shell: '12rem',
			status: '9rem',
			last: '10rem',
			actions: '3.5rem'
		}}
		columnClasses={{ actions: 'pr-3' }}
		loading={users === null && !failed}
		searchPlaceholder="Search names, usernames, groups or shells…"
		fullWidthSearch
		emptyMessage="No Unix users yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && all}
	<Editor
		hostname={host}
		users={all}
		{groups}
		{doas}
		{samba}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog?.kind === 'import'}
	<Import hostname={host} onClose={() => (dialog = null)} onSaved={() => void load()} />
{:else if dialog && current && all}
	{@const user = current}
	{#if dialog.kind === 'details'}
		<Details
			{user}
			self={isSelf(user, claims)}
			actions={actionsOf(user)}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'edit'}
		<Editor
			hostname={host}
			{user}
			users={all}
			{groups}
			{doas}
			{samba}
			self={isSelf(user, claims)}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'passkeys'}
		<Passkeys
			{user}
			node={host}
			self={isSelf(user, claims)}
			noAccess={grants !== null && aclGroups !== null && accessOf(user, grants, aclGroups).none}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'ownTwoFactor'}
		<TwoFactor
			onClose={() => {
				dialog = null;
				void load();
			}}
		/>
	{:else if dialog.kind === 'twoFactor'}
		<TwoFactor
			target={{ id: user.id, name: displayName(user), node: host }}
			onClose={() => {
				dialog = null;
				void load();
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
				<span class="text-foreground font-semibold break-all">{user.username}</span> is signed out
				right away and can’t sign in {user.externallyManaged
					? 'to Sylve until you unlock them. Their Unix account isn’t touched.'
					: 'to Sylve or the node until you unlock them.'}
			</span>
		</Confirm>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title={user.externallyManaged
				? `Remove ${displayName(user)} from Sylve?`
				: `Delete ${displayName(user)}?`}
			icon="icon-[lucide--trash-2]"
			action={user.externallyManaged ? 'Remove User' : 'Delete User'}
			busy={user.externallyManaged ? 'Removing…' : 'Deleting…'}
			destructive
			onConfirm={() => remove(user)}
			onClose={() => (dialog = null)}
		>
			{#if user.externallyManaged}
				<span class="block">
					Sylve forgets <span class="text-foreground font-semibold break-all">{user.username}</span>
					and signs them out. Their Unix account, groups and home stay as they are.
				</span>
			{:else}
				<span class="block">
					Sylve deletes the Unix account
					<span class="text-foreground font-semibold break-all">{user.username}</span>, along with
					their Sylve sign-in and passkeys.
				</span>
				{#if user.homeDirectory !== NO_HOME}
					<div class="text-foreground">
						<Toggle
							id="remove-home-{user.id}"
							label="Also Delete Their Home Directory"
							help="Deletes {user.homeDirectory} and everything in it. Leave it off to keep the files."
							checked={removeHome}
							onChange={(value) => (removeHome = value)}
						/>
					</div>
				{/if}
			{/if}
		</Confirm>
	{/if}
{/if}
