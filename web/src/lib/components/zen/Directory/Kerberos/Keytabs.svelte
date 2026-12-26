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
		deleteKerberosKeytab,
		getActiveDirectory,
		getKerberosKeytabs
	} from '$lib/api/directory-services';
	import { getNFSConfig } from '$lib/api/nfs';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ActiveDirectory, KerberosKeytab } from '$lib/types/directory-services';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import Heading from './Heading.svelte';
	import { keytabUse, nfsNeeds, readable, recall, remember } from './kerberos';
	import KeytabDetails from './KeytabDetails.svelte';
	import KeytabEditor from './KeytabEditor.svelte';
	import UsedBy from './UsedBy.svelte';

	let { hostname }: { hostname: string } = $props();

	type Memory = { keytabs: KerberosKeytab[]; ad: ActiveDirectory | null; nfsPrincipal: string };
	type Dialog = { kind: 'create' } | { kind: 'details' | 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recall<Memory>('keytabs', host);

	let keytabs = $state.raw<KerberosKeytab[] | null>(remembered?.keytabs ?? null);
	let ad = $state.raw<ActiveDirectory | null>(remembered?.ad ?? null);
	let nfsPrincipal = $state(remembered?.nfsPrincipal ?? '');
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change Kerberos keytabs');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (keytabs?.find((keytab) => keytab.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, directory, nfs] = await Promise.all([
				getKerberosKeytabs({ hostname: host }).catch(() => null),
				getActiveDirectory({ hostname: host }).catch(() => null),
				getNFSConfig({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !list;
			if (list) keytabs = list;
			if (directory) ad = directory;
			if (nfs) nfsPrincipal = nfs.kerberosPrincipal;
			if (keytabs) remember<Memory>('keytabs', host, { keytabs, ad, nfsPrincipal });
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

	function editBlock(keytab: KerberosKeytab): string {
		return modifyBlock || (keytab.managed ? 'Active Directory manages this keytab' : '');
	}

	function deleteBlock(keytab: KerberosKeytab): string {
		const blocked = editBlock(keytab);
		if (blocked) return blocked;
		if (ad?.keytabId === keytab.id) return 'Active Directory signs in with this keytab';
		if (keytabs && nfsNeeds(keytab, keytabs, nfsPrincipal)) {
			return 'NFS uses this keytab’s service principal';
		}
		return '';
	}

	async function remove(keytab: KerberosKeytab): Promise<Outcome> {
		const result = await deleteKerberosKeytab(keytab.id, { hostname: host }).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted the ${keytab.name} keytab`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!result) return { error: 'Sylve couldn’t be reached.' };
		return { error: readable(result) };
	}

	const helper = createColumnHelper<DataTableFeatures, KerberosKeytab>();
	const columns = helper.columns([
		helper.accessor((keytab) => keytab.name, {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((keytab) => keytab.principals.join(' '), {
			id: 'principals',
			header: 'Principals',
			cell: ({ row }) => renderSnippet(principalsCell, row.original)
		}),
		helper.accessor((keytab) => (keytab.managed ? 'Active Directory' : 'Uploaded'), {
			id: 'source',
			header: 'Source'
		}),
		helper.accessor((keytab) => keytabUse(keytab, ad, nfsPrincipal)?.label ?? '', {
			id: 'used',
			header: 'Used By',
			cell: ({ row }) => renderSnippet(usedCell, row.original)
		}),
		helper.accessor((keytab) => new Date(keytab.updatedAt).getTime(), {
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

{#snippet nameCell(keytab: KerberosKeytab)}
	<button
		type="button"
		class="focus-visible:ring-ring text-zen-highlight-foreground block max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
		aria-haspopup="dialog"
		title={keytab.name}
		onclick={() => (dialog = { kind: 'details', id: keytab.id })}
	>
		{keytab.name}
	</button>
{/snippet}

{#snippet principalsCell(keytab: KerberosKeytab)}
	<span class="flex min-w-0 items-baseline gap-1.5">
		<span class="min-w-0 truncate font-mono text-xs leading-5" title={keytab.principals.join('\n')}>
			{keytab.principals[0] ?? ''}
		</span>
		{#if keytab.principals.length > 1}
			<span class="text-muted-foreground shrink-0 text-xs">+{keytab.principals.length - 1}</span>
		{/if}
	</span>
{/snippet}

{#snippet usedCell(keytab: KerberosKeytab)}
	<UsedBy use={keytabUse(keytab, ad, nfsPrincipal)} {hostname} />
{/snippet}

{#snippet updatedCell(keytab: KerberosKeytab)}
	<span class="whitespace-nowrap" title={new Date(keytab.updatedAt).toLocaleString()}>
		{dateToAgo(keytab.updatedAt)}
	</span>
{/snippet}

{#snippet rowActions(keytab: KerberosKeytab)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {keytab.name}"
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
					label="Details"
					icon="icon-[lucide--info]"
					onSelect={() => (dialog = { kind: 'details', id: keytab.id })}
				/>
				<MenuAction
					label="Edit…"
					icon="icon-[lucide--pencil]"
					blocked={editBlock(keytab)}
					onSelect={() => (dialog = { kind: 'edit', id: keytab.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(keytab)}
					onSelect={() => (dialog = { kind: 'delete', id: keytab.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, KerberosKeytab>)}
	{@const keytab = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(keytab)}
			{@render principalsCell(keytab)}
			<p class="text-muted-foreground truncate text-xs">
				{keytab.managed ? 'Active Directory' : 'Uploaded'} · Changed {dateToAgo(keytab.updatedAt)}
			</p>
		</div>
		{@render rowActions(keytab)}
	</div>
{/snippet}

<svelte:head><title>Keytabs · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<Heading
		icon="icon-[mdi--key-chain]"
		page="Keytabs"
		{loading}
		failed={failed ? 'The keytabs couldn’t be loaded.' : ''}
		onRefresh={() => void load()}
	>
		{#snippet actions()}
			<BlockedButton
				label="New Keytab"
				icon="icon-[lucide--plus]"
				reason={keytabs === null ? 'Loading…' : modifyBlock}
				onclick={() => (dialog = { kind: 'create' })}
			/>
		{/snippet}
	</Heading>

	<DataTable
		data={keytabs ?? []}
		{columns}
		getRowId={(keytab) => String(keytab.id)}
		getRowLabel={(keytab) => keytab.name}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{
			source: '10rem',
			used: '10rem',
			updated: '8rem',
			actions: '3.5rem'
		}}
		columnClasses={{ actions: 'pr-3' }}
		loading={keytabs === null && !failed}
		searchPlaceholder="Search keytabs or principals…"
		fullWidthSearch
		emptyMessage="No keytabs yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && keytabs}
	<KeytabEditor
		hostname={host}
		{keytabs}
		{ad}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog && current && keytabs}
	{@const keytab = current}
	{#if dialog.kind === 'details'}
		<KeytabDetails
			{keytab}
			{hostname}
			use={keytabUse(keytab, ad, nfsPrincipal)}
			actions={[
				{
					id: 'delete',
					label: 'Delete',
					icon: 'icon-[lucide--trash-2]',
					destructive: true,
					blocked: deleteBlock(keytab),
					run: () => (dialog = { kind: 'delete', id: keytab.id })
				},
				{
					id: 'edit',
					label: 'Edit…',
					icon: 'icon-[lucide--pencil]',
					blocked: editBlock(keytab),
					run: () => (dialog = { kind: 'edit', id: keytab.id })
				}
			]}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'edit'}
		<KeytabEditor
			hostname={host}
			{keytabs}
			{keytab}
			{ad}
			{nfsPrincipal}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete the {keytab.name} keytab?"
			icon="icon-[lucide--trash-2]"
			action="Delete Keytab"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(keytab)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve removes its keys for
				<span class="text-foreground font-mono break-all">{keytab.principals.join(', ')}</span>
				from this node.
			</span>
		</Confirm>
	{/if}
{/if}
