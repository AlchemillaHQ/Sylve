<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getContainers } from '$lib/api/container/container';
	import { deleteRegistryCredential, getRegistryCredentials } from '$lib/api/container/resources';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ContainerListItem, RegistryCredential } from '$lib/types/container/container';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import ServiceNotice from '../../Shares/iSCSI/ServiceNotice.svelte';
	import { usedBy } from '../containers';
	import { count } from '../Images/images';
	import UsedBy from '../UsedBy.svelte';
	import Login from './Login.svelte';
	import { friendlyName, pullersOf, recallLogins, rememberLogins } from './registries';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recallLogins(host);
	const lifetime = new AbortController();

	let logins = $state.raw<RegistryCredential[] | null>(remembered?.logins ?? null);
	let containers = $state.raw<ContainerListItem[]>(remembered?.containers ?? []);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('containers'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change registry logins');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (logins?.find((login) => login.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, all] = await Promise.all([
				getRegistryCredentials(host).catch(() => null),
				getContainers(host, lifetime.signal).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (Array.isArray(all)) containers = all;
			failed = !list;
			if (list) logins = list;
			if (logins) rememberLogins(host, { logins, containers });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	async function remove(login: RegistryCredential): Promise<Outcome> {
		const result = await deleteRegistryCredential(login.id, host).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted the login for ${login.registry}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		const problem = describeContainerError(result);
		return { error: problem.title, detail: problem.detail };
	}

	const helper = createColumnHelper<DataTableFeatures, RegistryCredential>();
	const columns = helper.columns([
		helper.accessor((login) => `${login.registry} ${friendlyName(login.registry)}`, {
			id: 'registry',
			header: 'Registry',
			cell: ({ row }) => renderSnippet(registryCell, row.original)
		}),
		helper.accessor((login) => login.username, {
			id: 'username',
			header: 'Username',
			cell: ({ row }) => renderSnippet(usernameCell, row.original)
		}),
		helper.accessor(
			(login) =>
				usedBy(pullersOf(login, containers), hostname)
					.map((user) => user.label)
					.join(' '),
			{
				id: 'used',
				header: 'Used By',
				cell: ({ row }) => renderSnippet(usedCell, row.original)
			}
		),
		helper.accessor((login) => new Date(login.updatedAt).getTime(), {
			id: 'updated',
			header: 'Changed',
			enableGlobalFilter: false,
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

{#snippet registryCell(login: RegistryCredential)}
	{@const name = friendlyName(login.registry)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if name}
			<span class="truncate font-medium">{name}</span>
			<span class="text-muted-foreground truncate font-mono text-xs" title={login.registry}>
				{login.registry}
			</span>
		{:else}
			<span class="truncate font-medium" title={login.registry}>{login.registry}</span>
		{/if}
	</div>
{/snippet}

{#snippet usernameCell(login: RegistryCredential)}
	<span class="block truncate" title={login.username}>{login.username}</span>
{/snippet}

{#snippet usedCell(login: RegistryCredential)}
	<UsedBy users={usedBy(pullersOf(login, containers), hostname)} empty="No Containers" />
{/snippet}

{#snippet updatedCell(login: RegistryCredential)}
	<span class="whitespace-nowrap" title={new Date(login.updatedAt).toLocaleString()}>
		{dateToAgo(login.updatedAt)}
	</span>
{/snippet}

{#snippet rowActions(login: RegistryCredential)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {login.registry}"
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
					label="Edit…"
					icon="icon-[lucide--pencil]"
					blocked={modifyBlock}
					onSelect={() => (dialog = { kind: 'edit', id: login.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={modifyBlock}
					onSelect={() => (dialog = { kind: 'delete', id: login.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, RegistryCredential>)}
	{@const login = row.original}
	{@const pullers = pullersOf(login, containers).length}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render registryCell(login)}
			<p class="text-muted-foreground truncate text-xs">
				{login.username} · {pullers ? count(pullers, 'container', 'containers') : 'No containers'}
			</p>
		</div>
		{@render rowActions(login)}
	</div>
{/snippet}

<svelte:head><title>Registries · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--key-round] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Containers</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Registries</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if serviceOn}
				<BlockedButton
					label="New Login"
					icon="icon-[lucide--plus]"
					reason={logins === null ? 'Loading…' : modifyBlock}
					onclick={() => (dialog = { kind: 'create' })}
				/>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh registry logins"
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
		<ServiceNotice message="Containers are off on this node." />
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
				<p class="min-w-0 flex-1">The registry logins couldn’t be loaded.</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}
		<DataTable
			data={logins ?? []}
			{columns}
			getRowId={(login) => String(login.id)}
			getRowLabel={(login) => login.registry}
			initialSorting={[{ id: 'registry', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ username: '12rem', used: '14rem', updated: '8rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			loading={logins === null && !failed}
			searchPlaceholder="Search registries or usernames…"
			fullWidthSearch
			emptyMessage="No registry logins yet. Add one to pull private images."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create' && logins}
	<Login hostname={host} {logins} onClose={() => (dialog = null)} onSaved={() => void load()} />
{:else if dialog && current && logins}
	{@const login = current}
	{#if dialog.kind === 'edit'}
		<Login
			hostname={host}
			{logins}
			{login}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const pullers = pullersOf(login, containers).length}
		<Confirm
			title="Delete the login for {login.registry}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Login"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(login)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve forgets the <span class="text-foreground font-semibold">{login.username}</span> login
				for <span class="text-foreground font-semibold break-all">{login.registry}</span>.
			</span>
			{#if pullers}
				<span class="block">
					{count(pullers, 'container pulls', 'containers pull')} from it. Their next pull or image update
					runs without a login, which fails for private images.
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
