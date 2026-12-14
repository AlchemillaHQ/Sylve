<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		deleteKerberosRealm,
		getActiveDirectory,
		getKerberosRealms
	} from '$lib/api/directory-services';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ActiveDirectory, KerberosRealm } from '$lib/types/directory-services';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import Heading from './Heading.svelte';
	import { readable, realmUse, recall, remember } from './kerberos';
	import RealmEditor from './RealmEditor.svelte';
	import UsedBy from './UsedBy.svelte';

	let { hostname }: { hostname: string } = $props();

	type Memory = { realms: KerberosRealm[]; ad: ActiveDirectory | null };
	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recall<Memory>('realms', host);

	let realms = $state.raw<KerberosRealm[] | null>(remembered?.realms ?? null);
	let ad = $state.raw<ActiveDirectory | null>(remembered?.ad ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change Kerberos realms');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (realms?.find((realm) => realm.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, directory] = await Promise.all([
				getKerberosRealms({ hostname: host }).catch(() => null),
				getActiveDirectory({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !list;
			if (list) realms = list;
			if (directory) ad = directory;
			if (realms) remember<Memory>('realms', host, { realms, ad });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	onDestroy(() => (closed = true));

	function deleteBlock(realm: KerberosRealm): string {
		return modifyBlock || (realmUse(realm, ad) ? 'Active Directory uses this realm' : '');
	}

	async function remove(realm: KerberosRealm): Promise<Outcome> {
		const result = await deleteKerberosRealm(realm.id, { hostname: host }).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted the ${realm.realm} realm`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		return { error: readable(result) };
	}

	const helper = createColumnHelper<DataTableFeatures, KerberosRealm>();
	const columns = helper.columns([
		helper.accessor((realm) => realm.realm, {
			id: 'realm',
			header: 'Realm',
			cell: ({ row }) => renderSnippet(realmCell, row.original)
		}),
		helper.accessor((realm) => realm.kdc.join(' '), {
			id: 'kdc',
			header: 'KDCs',
			cell: ({ row }) => renderSnippet(serversCell, row.original.kdc)
		}),
		helper.accessor((realm) => realm.kpasswdServer.join(' '), {
			id: 'kpasswd',
			header: 'Password Servers',
			cell: ({ row }) => renderSnippet(serversCell, row.original.kpasswdServer)
		}),
		helper.accessor((realm) => realm.adminServer.join(' '), {
			id: 'admin',
			header: 'Admin Servers',
			cell: ({ row }) => renderSnippet(serversCell, row.original.adminServer)
		}),
		helper.accessor((realm) => realmUse(realm, ad)?.label ?? '', {
			id: 'used',
			header: 'Used By',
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

{#snippet realmCell(realm: KerberosRealm)}
	<span class="block truncate font-mono font-medium" title={realm.realm}>{realm.realm}</span>
{/snippet}

{#snippet serversCell(servers: string[])}
	{#if servers.length}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			{#each servers.slice(0, 2) as server (server)}
				<span class="max-w-full truncate font-mono text-xs leading-5" title={server}>{server}</span>
			{/each}
			{#if servers.length > 2}
				<span
					class="text-muted-foreground max-w-full truncate text-xs"
					title={servers.slice(2).join('\n')}
				>
					and {servers.length - 2} more
				</span>
			{/if}
		</div>
	{:else}
		<span class="text-muted-foreground">Found via DNS</span>
	{/if}
{/snippet}

{#snippet usedCell(realm: KerberosRealm)}
	<UsedBy use={realmUse(realm, ad)} {hostname} />
{/snippet}

{#snippet rowActions(realm: KerberosRealm)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {realm.realm}"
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
					onSelect={() => (dialog = { kind: 'edit', id: realm.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(realm)}
					onSelect={() => (dialog = { kind: 'delete', id: realm.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, KerberosRealm>)}
	{@const realm = row.original}
	{@const use = realmUse(realm, ad)}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render realmCell(realm)}
			<p class="text-muted-foreground truncate text-xs">
				{realm.kdc.length ? realm.kdc.join(', ') : 'KDCs found via DNS'}{use
					? ` · Used by ${use.label}`
					: ''}
			</p>
		</div>
		{@render rowActions(realm)}
	</div>
{/snippet}

<svelte:head><title>Realms · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<Heading
		icon="icon-[mdi--earth]"
		page="Realms"
		{loading}
		failed={failed ? 'The Kerberos realms couldn’t be loaded.' : ''}
		onRefresh={() => void load()}
	>
		{#snippet actions()}
			<BlockedButton
				label="New Realm"
				icon="icon-[lucide--plus]"
				reason={realms === null ? 'Loading…' : modifyBlock}
				onclick={() => (dialog = { kind: 'create' })}
			/>
		{/snippet}
	</Heading>

	<DataTable
		data={realms ?? []}
		{columns}
		getRowId={(realm) => String(realm.id)}
		getRowLabel={(realm) => realm.realm}
		initialSorting={[{ id: 'realm', desc: false }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{
			kdc: '13rem',
			kpasswd: '13rem',
			admin: '13rem',
			used: '10rem',
			actions: '3.5rem'
		}}
		columnClasses={{ actions: 'pr-3' }}
		loading={realms === null && !failed}
		searchPlaceholder="Search realms or servers…"
		fullWidthSearch
		emptyMessage="No realms yet. Kerberos finds the servers for every realm through DNS."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && realms}
	<RealmEditor
		hostname={host}
		{realms}
		{ad}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog && current && realms}
	{@const realm = current}
	{#if dialog.kind === 'edit'}
		<RealmEditor
			hostname={host}
			{realms}
			{realm}
			{ad}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete the {realm.realm} realm?"
			icon="icon-[lucide--trash-2]"
			action="Delete Realm"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(realm)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve stops listing its servers. Kerberos then finds them through DNS, if the domain
				publishes them.
			</span>
		</Confirm>
	{/if}
{/if}
