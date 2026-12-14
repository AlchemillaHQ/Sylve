<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getCertificates } from '$lib/api/services/certificates';
	import {
		deleteDynamicDNSEntry,
		getDynamicDNSEntries,
		syncDynamicDNSEntry,
		updateDynamicDNSEntry
	} from '$lib/api/services/dynamic-dns';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { Certificate } from '$lib/types/services/certificates';
	import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import type { Action } from '../Certificates/certificates';
	import {
		actionError,
		inputOfEntry,
		providerLabel,
		recallEntries,
		recordLabel,
		rememberEntries,
		sourceLabel,
		statusOf,
		usersOf
	} from './ddns';
	import Details from './Details.svelte';
	import Editor from './Editor.svelte';
	import ProviderIcon from './ProviderIcon.svelte';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'create' } | { kind: 'details' | 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recallEntries(host);
	const lifetime = new AbortController();

	let entries = $state.raw<DynamicDNSEntry[] | null>(remembered?.entries ?? null);
	let certificates = $state.raw<Certificate[]>(remembered?.certificates ?? []);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let working = $state<string[]>([]);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change Dynamic DNS');
	let publishing = $derived(entries?.some((entry) => entry.lastStatus === 'pending') ?? false);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (entries?.find((entry) => entry.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [list, certs] = await Promise.all([
				getDynamicDNSEntries(host, lifetime.signal, true).catch(() => null),
				getCertificates(host, lifetime.signal).catch(() => null)
			]);
			if (closed || mine !== round) return;
			if (Array.isArray(certs)) certificates = certs;
			failed = !Array.isArray(list);
			if (Array.isArray(list)) entries = list;
			if (entries) rememberEntries(host, { entries, certificates });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(() => (publishing ? 10_000 : 60_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	function busy(entry: DynamicDNSEntry): string {
		return working.some((tag) => tag.startsWith(`${entry.id}:`)) ? 'Working…' : '';
	}

	async function track(entry: DynamicDNSEntry, key: string, task: () => Promise<void>) {
		const tag = `${entry.id}:${key}`;
		if (working.includes(tag)) return;
		working = [...working, tag];
		try {
			await task();
		} finally {
			working = working.filter((value) => value !== tag);
		}
	}

	function sync(entry: DynamicDNSEntry) {
		void track(entry, 'sync', async () => {
			const result = await syncDynamicDNSEntry(entry.id, host).catch(() => null);
			if (closed) return;
			if (!result || isAPIResponse(result)) {
				const problem = actionError(result, `${entry.hostname} couldn’t be updated.`);
				toast.error(problem.error, {
					description: problem.detail || undefined,
					position: 'bottom-center'
				});
				return;
			}
			void load();
			const position = 'bottom-center';
			if (result.lastStatus === 'success') {
				toast.success(`${result.hostname} is up to date`, { position });
			} else if (!result.enabled) {
				toast.error(`${result.hostname} stopped after an error`, {
					description: result.lastError || undefined,
					position
				});
			} else if (result.lastStatus === 'pending') {
				toast.warning(`${providerLabel(result.provider)} is still publishing ${result.hostname}`, {
					position
				});
			} else if (result.lastStatus === 'partial') {
				toast.warning(`Only part of ${result.hostname} was updated`, {
					description: result.ipv4Error || result.ipv6Error || result.lastError || undefined,
					position
				});
			} else {
				toast.error(`${result.hostname} couldn’t be updated`, {
					description: result.lastError || undefined,
					position
				});
			}
		});
	}

	function toggle(entry: DynamicDNSEntry) {
		void track(entry, 'toggle', async () => {
			const result = await updateDynamicDNSEntry(
				entry.id,
				inputOfEntry(entry, !entry.enabled),
				host
			).catch(() => null);
			if (closed) return;
			if (!result || isAPIResponse(result)) {
				const problem = actionError(
					result,
					`${entry.hostname} couldn’t be turned ${entry.enabled ? 'off' : 'on'}.`
				);
				toast.error(problem.error, {
					description: problem.detail || undefined,
					position: 'bottom-center'
				});
				return;
			}
			toast.success(`Turned ${entry.enabled ? 'off' : 'on'} ${entry.hostname}`, {
				position: 'bottom-center'
			});
			void load();
		});
	}

	async function remove(entry: DynamicDNSEntry): Promise<Outcome> {
		const result = await deleteDynamicDNSEntry(entry.id, host).catch(() => null);
		if (result?.status === 'success') {
			toast.success(`Deleted ${entry.hostname}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		const problem = actionError(result, 'The entry couldn’t be deleted.');
		return { error: problem.error, detail: problem.detail };
	}

	function actionsOf(entry: DynamicDNSEntry): Action[] {
		const users = usersOf(entry, certificates);
		return [
			{
				id: 'delete',
				label: 'Delete',
				icon: 'icon-[lucide--trash-2]',
				destructive: true,
				blocked:
					modifyBlock ||
					(users.length
						? `The ${users.map((user) => user.name).join(', ')} certificate uses it. Delete the certificate first.`
						: ''),
				run: () => (dialog = { kind: 'delete', id: entry.id })
			},
			{
				id: 'edit',
				label: 'Edit…',
				icon: 'icon-[lucide--pencil]',
				blocked: modifyBlock,
				run: () => (dialog = { kind: 'edit', id: entry.id })
			},
			{
				id: 'toggle',
				label: entry.enabled ? 'Turn Off' : 'Turn On',
				icon: entry.enabled ? 'icon-[lucide--pause]' : 'icon-[lucide--play]',
				blocked: modifyBlock || busy(entry),
				run: () => toggle(entry)
			},
			{
				id: 'sync',
				label: 'Update Now',
				icon: 'icon-[lucide--refresh-cw]',
				blocked: modifyBlock || busy(entry),
				run: () => sync(entry)
			}
		];
	}

	const helper = createColumnHelper<DataTableFeatures, DynamicDNSEntry>();
	const columns = helper.columns([
		helper.accessor((entry) => `${entry.hostname} ${providerLabel(entry.provider)}`, {
			id: 'hostname',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((entry) => `${entry.lastIPv4} ${entry.lastIPv6}`, {
			id: 'address',
			header: 'Address',
			cell: ({ row }) => renderSnippet(addressCell, row.original)
		}),
		helper.accessor((entry) => sourceLabel(entry).label, {
			id: 'source',
			header: 'Address From',
			cell: ({ row }) => renderSnippet(sourceCell, row.original)
		}),
		helper.accessor((entry) => statusOf(entry).label, {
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

{#snippet nameCell(entry: DynamicDNSEntry)}
	<div class="flex min-w-0 items-center gap-3">
		<ProviderIcon provider={entry.provider} class="size-5" />
		<div class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] justify-items-start">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'details', id: entry.id })}
			>
				{entry.hostname}
			</button>
			<span class="text-muted-foreground max-w-full truncate text-xs">
				{providerLabel(entry.provider)} · {recordLabel(entry.recordType)}
			</span>
		</div>
	</div>
{/snippet}

{#snippet addressCell(entry: DynamicDNSEntry)}
	{@const addresses = [
		entry.recordType !== 'AAAA' ? entry.lastIPv4 : '',
		entry.recordType !== 'A' ? entry.lastIPv6 : ''
	].filter(Boolean)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each addresses as address (address)}
			<span class="truncate font-mono text-sm" title={address}>{address}</span>
		{:else}
			<span class="text-muted-foreground">Not Published</span>
		{/each}
	</div>
{/snippet}

{#snippet sourceCell(entry: DynamicDNSEntry)}
	{@const source = sourceLabel(entry)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{source.label}</span>
		{#if source.detail}
			<span class="text-muted-foreground truncate font-mono text-xs" title={source.detail}>
				{source.detail}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet statusCell(entry: DynamicDNSEntry)}
	{@const status = statusOf(entry)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={status.tone === 'busy' ? 'muted' : status.tone} busy={status.tone === 'busy'} />
			<span class="truncate">{status.label}</span>
		</span>
		{#if status.note}
			<span class="text-muted-foreground truncate pl-4 text-xs" title={status.note}>
				{status.note}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet rowActions(entry: DynamicDNSEntry)}
	{@const actions = actionsOf(entry)}
	{@const others = actions.filter((action) => !action.destructive).reverse()}
	{@const destructive = actions.filter((action) => action.destructive)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {entry.hostname}"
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
					onSelect={() => (dialog = { kind: 'details', id: entry.id })}
				/>
				{#each others as action (action.id)}
					<MenuAction
						label={action.label}
						icon={action.icon}
						blocked={action.blocked}
						onSelect={action.run}
					/>
				{/each}
				<DropdownMenu.Separator />
				{#each destructive as action (action.id)}
					<MenuAction
						label={action.label}
						icon={action.icon}
						destructive
						blocked={action.blocked}
						onSelect={action.run}
					/>
				{/each}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, DynamicDNSEntry>)}
	{@const entry = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(entry)}
			<p class="text-muted-foreground truncate text-xs">
				{[statusOf(entry).label, entry.lastIPv4 || entry.lastIPv6].filter(Boolean).join(' · ')}
			</p>
		</div>
		{@render rowActions(entry)}
	</div>
{/snippet}

<svelte:head><title>Dynamic DNS · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--globe] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Services</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Dynamic DNS</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Entry"
				icon="icon-[lucide--plus]"
				reason={entries === null ? 'Loading…' : modifyBlock}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh Dynamic DNS"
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
			<p class="min-w-0 flex-1">The Dynamic DNS entries couldn’t be loaded.</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}
	<DataTable
		data={entries ?? []}
		{columns}
		getRowId={(entry) => String(entry.id)}
		getRowLabel={(entry) => entry.hostname}
		initialSorting={[{ id: 'hostname', desc: false }]}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{ address: '12rem', source: '13rem', status: '14rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		loading={entries === null && !failed}
		searchPlaceholder="Search names, providers or addresses…"
		fullWidthSearch
		emptyMessage="No Dynamic DNS entries yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && entries}
	<Editor hostname={host} {entries} onClose={() => (dialog = null)} onSaved={() => void load()} />
{:else if dialog && current && entries}
	{@const entry = current}
	{#if dialog.kind === 'details'}
		<Details
			{entry}
			certificates={usersOf(entry, certificates)}
			actions={actionsOf(entry)}
			onClose={() => (dialog = null)}
		/>
	{:else if dialog.kind === 'edit'}
		<Editor
			hostname={host}
			{entries}
			{entry}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete {entry.hostname}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Entry"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(entry)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve stops updating <span class="text-foreground font-semibold break-all"
					>{entry.hostname}</span
				>
				and forgets its {providerLabel(entry.provider)} credentials.
			</span>
			<span class="block">The DNS record itself stays at its last address.</span>
		</Confirm>
	{/if}
{/if}
