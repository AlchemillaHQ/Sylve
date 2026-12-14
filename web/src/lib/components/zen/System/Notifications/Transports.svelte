<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { listUsers } from '$lib/api/auth/local';
	import {
		deleteNotificationTransport,
		getNotificationTransports,
		testNotificationTransport,
		updateNotificationTransport
	} from '$lib/api/notifications';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { User } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import {
		inputOf,
		problemOf,
		recall,
		remember,
		sendsTo,
		typeOf,
		type Transport
	} from './notifications';
	import TransportEditor from './TransportEditor.svelte';
	import TransportIcon from './TransportIcon.svelte';

	let { hostname }: { hostname: string } = $props();

	type Memory = { transports: Transport[]; users: User[] };
	type Dialog = { kind: 'create' } | { kind: 'edit' | 'delete'; id: number };

	const host = untrack(() => hostname);
	const remembered = recall<Memory>('transports');
	const busy = new SvelteMap<number, string>();

	let transports = $state.raw<Transport[] | null>(remembered?.transports ?? null);
	let users = $state.raw<User[]>(remembered?.users ?? []);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let block = $derived(canModify ? '' : 'You can’t change notification transports');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (transports?.find((transport) => transport.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [config, userList] = await Promise.all([
				getNotificationTransports().catch(() => null),
				listUsers(undefined, { hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !config || isAPIResponse(config);
			if (config && !isAPIResponse(config)) transports = config.transports;
			if (userList && !isAPIResponse(userList)) users = userList;
			if (transports) remember<Memory>('transports', { transports, users });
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

	function blocked(transport: Transport): string {
		if (block) return block;
		return busy.has(transport.id) ? 'Wait until the current change finishes' : '';
	}

	async function sendTest(transport: Transport) {
		busy.set(transport.id, 'Sending…');
		try {
			const response = await testNotificationTransport(transport.id).catch(() => null);
			if (closed) return;
			if (response?.status === 'success') {
				toast.success(`Sent a test to ${transport.name}`, { position: 'bottom-center' });
				return;
			}
			const found = response
				? problemOf(response, 'The test couldn’t be sent.')
				: { message: 'Sylve couldn’t be reached.' };
			toast.error(`${transport.name}: ${found.message}`, { position: 'bottom-center' });
		} finally {
			busy.delete(transport.id);
		}
	}

	async function setEnabled(transport: Transport, enabled: boolean) {
		busy.set(transport.id, enabled ? 'Turning On…' : 'Turning Off…');
		try {
			const response = await updateNotificationTransport(
				transport.id,
				inputOf(transport, enabled)
			).catch(() => null);
			if (closed) return;
			if (response && !isAPIResponse(response)) {
				transports = response.transports;
				toast.success(`Turned ${transport.name} ${enabled ? 'on' : 'off'}`, {
					position: 'bottom-center'
				});
				return;
			}
			const found = response
				? problemOf(response, `It couldn’t be turned ${enabled ? 'on' : 'off'}.`)
				: { message: 'Sylve couldn’t be reached.' };
			toast.error(`${transport.name}: ${found.message}`, { position: 'bottom-center' });
		} finally {
			busy.delete(transport.id);
		}
	}

	async function remove(transport: Transport): Promise<Outcome> {
		const response = await deleteNotificationTransport(transport.id).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`Deleted ${transport.name}`, { position: 'bottom-center' });
			void load();
			return { error: '' };
		}
		if (!response) return { error: 'Sylve couldn’t be reached.' };
		const found = problemOf(response, 'It couldn’t be deleted.');
		return { error: found.message, detail: found.detail };
	}

	const helper = createColumnHelper<DataTableFeatures, Transport>();
	const columns = helper.columns([
		helper.accessor((transport) => transport.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((transport) => typeOf(transport.type).label, {
			id: 'type',
			header: 'Type',
			sortFn: 'text'
		}),
		helper.accessor((transport) => sendsTo(transport), {
			id: 'to',
			header: 'Sends To',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(toCell, row.original)
		}),
		helper.accessor((transport) => (transport.enabled ? 'On' : 'Off'), {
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

{#snippet nameCell(transport: Transport)}
	<span class="flex min-w-0 items-center gap-2">
		<TransportIcon type={transport.type} />
		{#if blocked(transport)}
			<span class="truncate font-medium">{transport.name}</span>
		{:else}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-haspopup="dialog"
				aria-label="Edit {transport.name}"
				onclick={() => (dialog = { kind: 'edit', id: transport.id })}
			>
				{transport.name}
			</button>
		{/if}
	</span>
{/snippet}

{#snippet toCell(transport: Transport)}
	{@const text = sendsTo(transport)}
	<span
		class="block truncate {transport.type === 'pushover'
			? 'text-muted-foreground'
			: 'font-mono text-xs'}"
		title={text}
	>
		{text}
	</span>
{/snippet}

{#snippet statusCell(transport: Transport)}
	{@const state = busy.get(transport.id)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={transport.enabled ? 'good' : 'muted'} />{transport.enabled ? 'On' : 'Off'}
		</span>
	{/if}
{/snippet}

{#snippet rowActions(transport: Transport)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {transport.name}"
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
					label="Send Test"
					icon="icon-[lucide--flask-conical]"
					blocked={blocked(transport)}
					onSelect={() => void sendTest(transport)}
				/>
				<MenuAction
					label="Edit…"
					icon="icon-[lucide--pencil]"
					blocked={blocked(transport)}
					onSelect={() => (dialog = { kind: 'edit', id: transport.id })}
				/>
				<MenuAction
					label={transport.enabled ? 'Turn Off' : 'Turn On'}
					icon={transport.enabled ? 'icon-[lucide--power-off]' : 'icon-[lucide--power]'}
					blocked={blocked(transport)}
					onSelect={() => void setEnabled(transport, !transport.enabled)}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete…"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={blocked(transport)}
					onSelect={() => (dialog = { kind: 'delete', id: transport.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Transport>)}
	{@const transport = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(transport)}
			<p class="text-muted-foreground truncate text-xs">
				{typeOf(transport.type).label} · {sendsTo(transport)}
			</p>
			{@render statusCell(transport)}
		</div>
		{@render rowActions(transport)}
	</div>
{/snippet}

<svelte:head><title>Transports · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--swap-horizontal-bold] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Notifications</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Transports</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex w-full items-center gap-2 sm:w-auto">
			<BlockedButton
				label="New Transport"
				icon="icon-[lucide--plus]"
				class="flex-1 sm:flex-none"
				reason={block || (transports === null ? 'Loading…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh transports"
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
				{transports
					? 'The transports couldn’t be refreshed.'
					: 'The transports couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	<DataTable
		data={transports ?? []}
		{columns}
		getRowId={(transport) => String(transport.id)}
		getRowLabel={(transport) => transport.name}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={25}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{ type: '8rem', status: '9rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		loading={transports === null && !failed}
		searchPlaceholder="Search transports…"
		fullWidthSearch
		emptyMessage="No transports yet. Add one to get notifications outside Sylve."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'create' && transports}
	<TransportEditor {users} onClose={() => (dialog = null)} onSaved={() => void load()} />
{:else if dialog && current}
	{@const transport = current}
	{#if dialog.kind === 'edit'}
		<TransportEditor
			{transport}
			{users}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog.kind === 'delete'}
		{@const others = (transports ?? []).filter(
			(entry) => entry.id !== transport.id && entry.type === transport.type && entry.enabled
		).length}
		<Confirm
			title="Delete {transport.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Transport"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(transport)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve stops sending notifications to it{others
					? '.'
					: `. Rules that send to ${typeOf(transport.type).label} won’t reach anyone until you add another.`}
			</span>
		</Confirm>
	{/if}
{/if}
