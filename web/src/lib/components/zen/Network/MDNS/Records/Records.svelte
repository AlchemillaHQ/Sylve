<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { deleteMdnsRecord, getMdnsRecords, getMdnsSettings } from '$lib/api/network/mdns';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Iface } from '$lib/types/network/iface';
	import type { MdnsRecordWithManaged, MdnsSettings } from '$lib/types/network/mdns';
	import { isSwitchList } from '$lib/types/network/switch';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import Remove from '../../WireGuard/Remove.svelte';
	import {
		interfaceChoices,
		NOT_FOUND,
		recordStatus,
		requestError,
		serviceLabel,
		splitInterfaces,
		txtEntries,
		type MdnsData,
		type Tone
	} from '../mdns';
	import Status from '../Status.svelte';
	import Editor from './Editor.svelte';

	let { data }: { data: MdnsData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const interfaces: Iface[] = Array.isArray(initial.interfaces) ? initial.interfaces : [];
	const switches = isSwitchList(initial.switches) ? initial.switches : null;

	let fetched = $state.raw<MdnsRecordWithManaged[] | APIResponse | null>(initial.records);
	let records = $state.raw<MdnsRecordWithManaged[]>(
		Array.isArray(initial.records) ? initial.records : []
	);
	let settings = $state.raw<MdnsSettings | null>(
		isAPIResponse(initial.settings) ? null : initial.settings
	);
	let loading = $state(false);
	let editor = $state<{ session: number; record?: MdnsRecordWithManaged } | null>(null);
	let removing = $state.raw<MdnsRecordWithManaged | null>(null);
	let session = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('mdns'));
	let failed = $derived(!Array.isArray(fetched));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let running = $derived(settings?.running ?? false);
	let choices = $derived(
		interfaceChoices(interfaces, switches, [
			...records.flatMap((record) => splitInterfaces(record.interfaces)),
			...splitInterfaces(settings?.interfaces ?? '')
		])
	);
	let labels = $derived(new Map(choices.map((choice) => [choice.value, choice.label])));
	let defaults = $derived(
		splitInterfaces(settings?.interfaces ?? '')
			.map((name) => labels.get(name) ?? name)
			.join(', ') || 'Every Interface Except WireGuard'
	);

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const options = { hostname, signal: lifetime.signal };
			const [nextRecords, nextSettings] = await Promise.all([
				asResult(getMdnsRecords(options)),
				asResult(getMdnsSettings(options))
			]);
			if (lifetime.signal.aborted) return;
			fetched = nextRecords;
			if (Array.isArray(nextRecords)) records = nextRecords;
			if (!isAPIResponse(nextSettings)) settings = nextSettings;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			fetched = { status: 'error', message: 'mdns_records_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	const interval = useInterval(() => (storage.idle ? 60_000 : 10_000), {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && serviceOn) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function openEditor(record?: MdnsRecordWithManaged) {
		editor = { session: ++session, record };
	}

	const helper = createColumnHelper<DataTableFeatures, MdnsRecordWithManaged>();
	const columns = helper.columns([
		helper.accessor('name', {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((record) => `${serviceLabel(record.type)} ${record.type}`, {
			id: 'service',
			header: 'Service',
			cell: ({ row }) => renderSnippet(serviceCell, row.original)
		}),
		helper.accessor('port', {
			id: 'port',
			header: 'Port',
			cell: ({ row }) => renderSnippet(portCell, row.original)
		}),
		helper.accessor((record) => txtEntries(record.txt).join(' '), {
			id: 'txt',
			header: 'TXT',
			enableSorting: false,
			cell: ({ row }) => renderSnippet(txtCell, row.original)
		}),
		helper.accessor((record) => record.interfaces, {
			id: 'interfaces',
			header: 'Interfaces',
			cell: ({ row }) => renderSnippet(interfacesCell, row.original)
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

{#snippet dot(tone: Tone)}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'idle'
				? 'bg-amber-500'
				: tone === 'bad'
					? 'bg-destructive'
					: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet nameCell(record: MdnsRecordWithManaged)}
	{@const status = recordStatus(record, records, running)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-baseline">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="{canModify && !record.managed ? 'Edit' : 'View'} {record.name}"
				aria-haspopup="dialog"
				onclick={() => openEditor(record)}
			>
				{record.name}
			</button>
			{#if record.managed}
				<span class="text-muted-foreground shrink-0 text-xs">&nbsp;(Samba)</span>
			{/if}
		</span>
		<span class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs">
			{@render dot(status.tone)}
			<span class="truncate">{status.label}</span>
		</span>
	</div>
{/snippet}

{#snippet serviceCell(record: MdnsRecordWithManaged)}
	{@const label = serviceLabel(record.type)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if label}
			<span class="truncate">{label}</span>
		{/if}
		<span class="truncate font-mono text-xs {label ? 'text-muted-foreground' : ''}"
			>{record.type}</span
		>
	</div>
{/snippet}

{#snippet portCell(record: MdnsRecordWithManaged)}
	<span class="font-mono text-xs tabular-nums">{record.port}</span>
{/snippet}

{#snippet txtCell(record: MdnsRecordWithManaged)}
	{@const entries = txtEntries(record.txt)}
	<div class="grid grid-cols-[minmax(0,1fr)]" title={entries.join('\n')}>
		{#each entries.slice(0, 2) as entry (entry)}
			<span class="truncate font-mono text-xs">{entry}</span>
		{:else}
			<span class="text-muted-foreground text-xs">None</span>
		{/each}
		{#if entries.length > 2}
			<span class="text-muted-foreground text-xs">and {entries.length - 2} more</span>
		{/if}
	</div>
{/snippet}

{#snippet interfacesCell(record: MdnsRecordWithManaged)}
	{@const names = splitInterfaces(record.interfaces)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#each names as name (name)}
			<span class="truncate text-xs" title={name}>
				{labels.get(name) ?? name}
				{#if record.missingInterfaces.includes(name)}
					<span class="text-amber-600 dark:text-amber-400">(Missing)</span>
				{/if}
			</span>
		{:else}
			<span class="text-muted-foreground truncate text-xs">Same as Settings</span>
		{/each}
	</div>
{/snippet}

{#snippet rowActions(record: MdnsRecordWithManaged)}
	{@const managed = record.managed ? 'Samba manages it. Change it in Samba settings.' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {record.name}"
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
					if (editor || removing) event.preventDefault();
				}}
			>
				{#if canModify && !record.managed}
					<MenuAction
						label="Edit"
						icon="icon-[lucide--pencil]"
						onSelect={() => openEditor(record)}
					/>
				{:else}
					<MenuAction
						label="View Details"
						icon="icon-[lucide--eye]"
						onSelect={() => openEditor(record)}
					/>
				{/if}
				{#if canModify}
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={managed}
						onSelect={() => (removing = record)}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, MdnsRecordWithManaged>)}
	{@const record = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(record)}
			<p class="text-muted-foreground truncate font-mono text-xs">
				{record.type} · {record.port}
			</p>
		</div>
		{@render rowActions(record)}
	</div>
{/snippet}

<svelte:head><title>mDNS Records · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--broadcast] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">mDNS</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Records</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify && serviceOn}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Record
				</Button>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh mDNS records"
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
		<ServiceNotice message="mDNS is off on this node." />
	{:else}
		{#if settings}
			<Status {settings} />
		{/if}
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
					{records.length
						? 'The records could not be refreshed. Showing the last loaded state.'
						: 'The records could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
					>Try Again</Button
				>
			</div>
		{/if}
		<DataTable
			data={records}
			{columns}
			getRowId={(record) => (record.managed ? `samba-${record.type}` : String(record.id))}
			getRowLabel={(record) => record.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ port: '5rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search names, services or TXT entries…"
			fullWidthSearch
			emptyMessage="No records yet. Add one for each service other devices should find by name."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor}
	{#key editor.session}
		<Editor
			{hostname}
			record={editor.record}
			{records}
			{choices}
			{defaults}
			readOnly={!canModify || Boolean(editor.record?.managed)}
			onClose={() => (editor = null)}
			onSaved={() => void load()}
		/>
	{/key}
{/if}

{#if removing}
	{@const record = removing}
	<Remove
		{hostname}
		title="Delete Record"
		subject={record.name}
		effect="Other devices stop seeing it right away."
		action={(options) => deleteMdnsRecord(record.id, options)}
		missing={NOT_FOUND}
		done="{record.name} deleted"
		describeError={requestError}
		onClose={() => (removing = null)}
		onDone={() => void load()}
	/>
{/if}
