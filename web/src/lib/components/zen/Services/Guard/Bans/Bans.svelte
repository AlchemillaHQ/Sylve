<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getGuardBans, getGuardProtections, getGuardSettings } from '$lib/api/services/guard';
	import { Badge } from '$lib/components/ui/badge/index.js';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { GuardBan, GuardProtection, GuardSettings } from '$lib/types/services/guard';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import BlockedButton from '../../../Datacenter/Backups/BlockedButton.svelte';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { expiryText, ordinal, protectionLabel, reasonText, type GuardData } from '../guard';
	import Status from '../Status.svelte';
	import Editor from './Editor.svelte';
	import Unban from './Unban.svelte';

	let { data }: { data: GuardData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let fetched = $state.raw<GuardBan[] | APIResponse | null>(initial.bans);
	let bans = $state.raw<GuardBan[]>(Array.isArray(initial.bans) ? initial.bans : []);
	let settings = $state.raw<GuardSettings | null>(
		isAPIResponse(initial.settings) ? null : initial.settings
	);
	let protections = $state.raw<GuardProtection[] | null>(
		Array.isArray(initial.protections) ? initial.protections : null
	);
	let loading = $state(false);
	let now = $state(Date.now());
	let editor = $state<number | null>(null);
	let unbanning = $state.raw<GuardBan | null>(null);
	let session = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('guard'));
	let failed = $derived(!Array.isArray(fetched));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let enabled = $derived((protections ?? []).filter((protection) => protection.enabled));
	let blocked = $derived(
		!protections
			? 'Guard’s protections couldn’t be loaded. Refresh and try again.'
			: enabled.length
				? ''
				: 'Every protection is off. Turn one on in Guard Settings first.'
	);

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const options = { hostname, signal: lifetime.signal };
			const [nextBans, nextSettings, nextProtections] = await Promise.all([
				asResult(getGuardBans(options)),
				asResult(getGuardSettings(options)),
				asResult(getGuardProtections(options))
			]);
			if (lifetime.signal.aborted) return;
			now = Date.now();
			fetched = nextBans;
			if (Array.isArray(nextBans)) bans = nextBans;
			if (!isAPIResponse(nextSettings)) settings = nextSettings;
			if (Array.isArray(nextProtections)) protections = nextProtections;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			fetched = { status: 'error', message: 'guard_bans_unreachable', error: '' };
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

	function time(value: string | null): number {
		if (!value) return Number.POSITIVE_INFINITY;
		const parsed = Date.parse(value);
		return Number.isNaN(parsed) ? 0 : parsed;
	}

	const helper = createColumnHelper<DataTableFeatures, GuardBan>();
	const columns = helper.columns([
		helper.accessor('address', {
			id: 'address',
			header: 'Address',
			cell: ({ row }) => renderSnippet(addressCell, row.original)
		}),
		helper.accessor((ban) => protectionLabel(ban.protection), {
			id: 'protection',
			header: 'Protection'
		}),
		helper.accessor((ban) => reasonText(ban.reason), {
			id: 'reason',
			header: 'Reason',
			cell: ({ row }) => renderSnippet(reasonCell, row.original)
		}),
		helper.accessor('failures', {
			id: 'failures',
			header: 'Failures',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(failuresCell, row.original)
		}),
		helper.accessor((ban) => time(ban.bannedAt), {
			id: 'bannedAt',
			header: 'Banned',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(bannedCell, row.original)
		}),
		helper.accessor((ban) => time(ban.expiresAt), {
			id: 'expiresAt',
			header: 'Expires',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(expiresCell, row.original)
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

{#snippet badge(text: string, title: string)}
	<Badge
		variant="outline"
		class="text-muted-foreground shrink-0 px-1.5 py-0 text-[10px] font-medium"
		{title}
	>
		{text}
	</Badge>
{/snippet}

{#snippet addressCell(ban: GuardBan)}
	<div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
		<span class="min-w-0 truncate font-mono text-sm font-medium" title={ban.address}
			>{ban.address}</span
		>
		{#if ban.manual}
			{@render badge('Manual', 'Banned by hand')}
		{/if}
		{#if ban.offences > 1}
			{@render badge(
				`${ordinal(ban.offences)} Ban`,
				`This address has been banned ${ban.offences} times, so this ban lasts longer.`
			)}
		{/if}
	</div>
{/snippet}

{#snippet reasonCell(ban: GuardBan)}
	<span class="block truncate">{reasonText(ban.reason) || '—'}</span>
{/snippet}

{#snippet failuresCell(ban: GuardBan)}
	<span class="font-mono text-xs tabular-nums">{ban.failures || '—'}</span>
{/snippet}

{#snippet bannedCell(ban: GuardBan)}
	<span class="whitespace-nowrap" title={new Date(ban.bannedAt).toLocaleString()}>
		{dateToAgo(ban.bannedAt)}
	</span>
{/snippet}

{#snippet expiresCell(ban: GuardBan)}
	<span
		class="whitespace-nowrap {ban.expiresAt ? '' : 'text-muted-foreground'}"
		title={ban.expiresAt ? new Date(ban.expiresAt).toLocaleString() : undefined}
	>
		{expiryText(ban.expiresAt, now)}
	</span>
{/snippet}

{#snippet rowActions(ban: GuardBan)}
	{#if canModify}
		<div class="flex justify-end">
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							aria-label="Actions for {ban.address}"
							{...props}
						>
							<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content
					align="end"
					class="w-48"
					onCloseAutoFocus={(event) => {
						if (unbanning) event.preventDefault();
					}}
				>
					<MenuAction
						label="Unban"
						icon="icon-[lucide--shield-off]"
						onSelect={() => (unbanning = ban)}
					/>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</div>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, GuardBan>)}
	{@const ban = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render addressCell(ban)}
			<p class="text-muted-foreground truncate text-xs">
				{protectionLabel(ban.protection)} · {reasonText(ban.reason)}
			</p>
			<p class="text-muted-foreground truncate text-xs">
				{dateToAgo(ban.bannedAt)} · {expiryText(ban.expiresAt, now)}
			</p>
		</div>
		{@render rowActions(ban)}
	</div>
{/snippet}

<svelte:head><title>Guard Bans · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--shield-lock-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Guard</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Bans</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify && serviceOn}
				<BlockedButton
					label="Ban an Address"
					icon="icon-[lucide--plus]"
					reason={blocked}
					onclick={() => (editor = ++session)}
				/>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || !serviceOn}
				onclick={() => void load()}
				aria-label="Refresh bans"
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
		<ServiceNotice message="Guard is off on this node." />
	{:else}
		{#if settings}
			<Status {settings} {protections} />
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
					{bans.length
						? 'The bans could not be refreshed. Showing the last loaded state.'
						: 'The bans could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
					>Try Again</Button
				>
			</div>
		{/if}
		<DataTable
			data={bans}
			{columns}
			getRowId={(ban) => String(ban.id)}
			getRowLabel={(ban) => ban.address}
			initialSorting={[{ id: 'bannedAt', desc: true }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ failures: '6rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search addresses, protections or reasons…"
			fullWidthSearch
			emptyMessage="Nothing is banned. Addresses that keep failing to sign in show up here."
			{mobileRow}
		/>
	{/if}
</div>

{#if editor !== null && protections}
	{#key editor}
		<Editor
			{hostname}
			protections={enabled}
			ipv6Prefix={settings?.ipv6Prefix ?? null}
			onClose={() => (editor = null)}
			onSaved={() => void load()}
		/>
	{/key}
{/if}

{#if unbanning}
	<Unban {hostname} ban={unbanning} onClose={() => (unbanning = null)} onDone={() => void load()} />
{/if}
