<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { page as route } from '$app/state';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import PanelButton from '$lib/components/zen/Dashboard/PanelButton.svelte';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { canManagePower, openPowerConfirm } from '$lib/stores/power.svelte';
	import { packageKindLabel, type JailPackage } from '$lib/types/jail/packages';
	import {
		hostUpdateReason,
		type HostUpdateAction,
		type HostUpdateRequest
	} from '$lib/types/system/updates';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import type { RowSelectionState } from '@tanstack/table-core';
	import { untrack } from 'svelte';
	import { useUpdatesData } from './data.svelte';
	import Details from './Details.svelte';
	import Operation from './Operation.svelte';
	import Schedule from './Schedule.svelte';
	import Status from './Status.svelte';
	import { ago, availableOf, isSystem, scheduleText, selectBlock, SUPERUSER_ONLY } from './updates';

	type Filter = 'all' | 'vulnerable' | 'updates';
	type Line = { text: string; alert?: boolean };

	let { hostname }: { hostname: string } = $props();

	let filter = $state<Filter>('all');
	let selection = $state<RowSelectionState>({});
	let details = $state.raw<JailPackage | null>(null);
	let scheduling = $state(false);

	const { data, first } = useUpdatesData(
		untrack(() => hostname),
		() => scheduling || Boolean(details)
	);
	void first.then(() => {
		if (!data.task && data.view && route.url.searchParams.get('dialog') === 'monitoring') {
			scheduling = true;
		}
	});

	let view = $derived(data.view);
	let changeBlock = $derived(data.packageBlock);
	let packages = $derived(view?.packages ?? []);
	let vulnerable = $derived(packages.filter((pkg) => pkg.advisories.length > 0));
	let updates = $derived(packages.filter((pkg) => availableOf(pkg, view)));
	let systemUpdates = $derived(updates.filter(isSystem).length);
	let shown = $derived(
		filter === 'vulnerable' ? vulnerable : filter === 'updates' ? updates : packages
	);
	let selected = $derived(
		Object.entries(selection)
			.filter(([, on]) => on)
			.map(([name]) => name)
			.filter((name) => packages.some((pkg) => pkg.name === name && !selectBlock(pkg)))
	);
	let stale = $derived(Boolean(view?.auditStale || data.loadError));
	let blocked = $derived.by(() => {
		if (!view?.updatesChecked || !view.availableBlocked) return '';
		const affected = view.availableBlocked.split(':').slice(1).join(':').trim();
		const reason = hostUpdateReason(view.availableBlocked);
		return affected ? `${reason} Affected: ${affected}` : reason;
	});
	let updatesLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (view.checkError) {
			return { text: `Check failed: ${hostUpdateReason(view.checkError)}`, alert: true };
		}
		if (view.updatesChecked) {
			const apps = updates.length - systemUpdates;
			const parts = [
				updates.length ? '' : 'Up to date',
				systemUpdates ? `${systemUpdates} System` : '',
				apps ? count(apps, 'App', 'Apps') : '',
				view.checkedAt ? `Checked ${ago(view.checkedAt)}` : ''
			];
			return { text: parts.filter(Boolean).join(' · ') };
		}
		if (view.checkedAt) {
			return { text: `Last checked ${ago(view.checkedAt)} · Check again for current results` };
		}
		return { text: 'Check which packages have newer versions' };
	});
	let auditLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (view.auditError) {
			return { text: `Audit failed: ${hostUpdateReason(view.auditError)}`, alert: true };
		}
		if (!view.auditAt) return { text: 'Run an audit to check for known issues' };
		const parts = [
			vulnerable.length
				? `${vulnerable.length === 1 ? 'Package' : 'Packages'} with known issues`
				: 'No known issues',
			`Audited ${ago(view.auditAt)}`,
			view.auditStale ? 'May be out of date' : ''
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});
	let scheduleLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		const failures = [
			view.failureCount > 0 ? count(view.failureCount, 'failed check', 'failed checks') : '',
			view.auditFailureCount > 0
				? count(view.auditFailureCount, 'failed audit', 'failed audits')
				: ''
		].filter(Boolean);
		if (failures.length) return { text: `${failures.join(' and ')} in a row`, alert: true };
		if (!view.monitoring || !view.nextCheckAt) {
			return { text: 'Checks only run when you start them' };
		}
		const next =
			new Date(view.nextCheckAt).getTime() <= Date.now()
				? 'Due now'
				: `Next ${ago(view.nextCheckAt)}`;
		return { text: view.lastAttemptAt ? `${next} · Last ${ago(view.lastAttemptAt)}` : next };
	});

	async function run(action: HostUpdateAction, request: HostUpdateRequest = {}) {
		if (changeBlock) return;
		if ((await data.run(action, request)) && action === 'packages-preview') selection = {};
	}

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}

	const helper = createColumnHelper<DataTableFeatures, JailPackage>();
	const columns = helper.columns([
		helper.accessor((pkg) => pkg.name, {
			id: 'name',
			header: 'Package',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((pkg) => pkg.version, {
			id: 'version',
			header: 'Version',
			cell: ({ row }) => renderSnippet(versionCell, row.original)
		}),
		helper.accessor((pkg) => pkg.advisories.length * 10 + Number(Boolean(availableOf(pkg, view))), {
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

{#snippet line(value: Line)}
	<p
		class="mt-1 truncate text-xs {value.alert ? 'text-destructive' : 'text-muted-foreground'}"
		title={value.text || undefined}
	>
		{value.text}
	</p>
{/snippet}

{#snippet notice(icon: string, text: string)}
	<div class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm" role="status">
		<span class="{icon} size-4 shrink-0" aria-hidden="true"></span>
		<p class="min-w-0 flex-1">{text}</p>
	</div>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nameCell(pkg: JailPackage)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-medium">{pkg.name}</span>
		<span class="text-muted-foreground truncate font-mono text-xs">{pkg.origin}</span>
	</div>
{/snippet}

{#snippet versionCell(pkg: JailPackage)}
	{@const next = availableOf(pkg, view)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] font-mono text-xs leading-5">
		<span class="truncate">{pkg.version}</span>
		{#if next}
			<span class="truncate text-emerald-600 dark:text-emerald-400">
				<span aria-hidden="true">→</span><span class="sr-only">Can be upgraded to</span>
				{next}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet badge(text: string, tone: string)}
	<span class="shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium {tone}">{text}</span>
{/snippet}

{#snippet statusCell(pkg: JailPackage)}
	<div class="flex flex-wrap items-center gap-1.5">
		{#if pkg.advisories.length}
			{@render badge(
				count(pkg.advisories.length, 'Vulnerability', 'Vulnerabilities'),
				'bg-amber-500/15 text-amber-700 dark:text-amber-300'
			)}
		{/if}
		{#if availableOf(pkg, view)}
			{@render badge('Update', 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300')}
		{/if}
		{#if pkg.locked}
			{@render badge('Locked', 'bg-muted text-muted-foreground')}
		{/if}
		{#if pkg.kind !== 'application'}
			{@render badge(packageKindLabel(pkg.kind), 'bg-muted text-muted-foreground')}
		{:else if pkg.protected}
			{@render badge('Protected', 'bg-muted text-muted-foreground')}
		{/if}
		{#if !pkg.advisories.length && !availableOf(pkg, view) && !pkg.locked && pkg.kind === 'application' && !pkg.protected}
			<span class="text-muted-foreground text-xs">{stale ? 'Not Audited Lately' : 'OK'}</span>
		{/if}
	</div>
{/snippet}

{#snippet rowActions(pkg: JailPackage)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {pkg.name}"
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
					if (details) event.preventDefault();
				}}
			>
				<MenuAction
					label="Details"
					icon="icon-[lucide--info]"
					blocked=""
					onSelect={() => (details = pkg)}
				/>
				<MenuAction
					label="Preview Upgrade"
					icon="icon-[lucide--package-check]"
					blocked={changeBlock || selectBlock(pkg)}
					onSelect={() => void run('packages-preview', { packages: [pkg.name] })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, JailPackage>)}
	{@const pkg = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(pkg)}
			{@render versionCell(pkg)}
			{@render statusCell(pkg)}
		</div>
		{@render rowActions(pkg)}
	</div>
{/snippet}

{#snippet filters()}
	<div
		class="bg-muted flex h-9 w-full items-center rounded-md p-0.5 @2xl:inline-flex @2xl:w-auto"
		role="radiogroup"
		aria-label="Show"
	>
		{#each [['all', 'All', packages.length], ['vulnerable', 'Vulnerable', vulnerable.length], ['updates', 'Has Update', updates.length]] as const as [value, label, total] (value)}
			<button
				type="button"
				role="radio"
				aria-checked={filter === value}
				class="h-8 flex-1 rounded px-3 text-sm whitespace-nowrap transition-colors @2xl:flex-none {filter ===
				value
					? 'bg-background font-medium shadow-sm'
					: 'text-muted-foreground hover:text-foreground'}"
				onclick={() => (filter = value)}
			>
				{label}
				<span class="text-muted-foreground ml-1 tabular-nums">{total}</span>
			</button>
		{/each}
	</div>
{/snippet}

<svelte:head><title>Packages · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--package-variant] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Updates</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Packages</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex w-full items-center gap-2 sm:w-auto">
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} class="h-9 flex-1 gap-2 sm:flex-none">
							<span class="icon-[lucide--package-check] size-4" aria-hidden="true"></span>
							Upgrade
							<span class="icon-[lucide--chevron-down] size-4 opacity-70" aria-hidden="true"></span>
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="w-64">
					<MenuAction
						label={selected.length ? `Preview Selected (${selected.length})` : 'Preview Selected'}
						icon="icon-[lucide--list-checks]"
						blocked={changeBlock || (selected.length ? '' : 'Tick packages in the list first')}
						onSelect={() => void run('packages-preview', { packages: selected })}
					/>
					<MenuAction
						label="Preview All Upgrades"
						icon="icon-[lucide--package-check]"
						blocked={changeBlock}
						onSelect={() => void run('packages-preview')}
					/>
					<DropdownMenu.Separator />
					<p class="text-muted-foreground px-2 py-1.5 text-xs leading-5">
						A preview changes nothing. You choose whether to upgrade after seeing it.
					</p>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.loading}
				onclick={() => void data.load()}
				aria-label="Refresh packages"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	<div class="grid gap-4">
		<Status {data} />

		{#if view?.rebootRequired}
			<div
				class="bg-card flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--rotate-ccw] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					Reboot this host to finish the update installed {ago(view.rebootRequiredAt) || 'earlier'}.
					It still runs the old kernel and libraries.
				</p>
				{#if canManagePower(hostname)}
					<Button
						variant="outline"
						size="sm"
						class="h-8"
						onclick={() => openPowerConfirm(hostname, 'reboot')}
					>
						Reboot Now…
					</Button>
				{/if}
			</div>
		{/if}

		{#if view && !view.ready && view.reason && view.reason !== 'host_update_in_progress'}
			{@render notice('icon-[lucide--info] text-muted-foreground', hostUpdateReason(view.reason))}
		{/if}

		{#if blocked}
			{@render notice('icon-[lucide--triangle-alert] text-amber-600 dark:text-amber-400', blocked)}
		{/if}

		{#if view?.updatesChecked && view.managerPending}
			{@render notice(
				'icon-[lucide--info] text-muted-foreground',
				'pkg has an update. Upgrading installs it first, then the rest in the same run.'
			)}
		{/if}

		{#if view?.baseRepositoryFrom}
			{@render notice(
				'icon-[lucide--info] text-muted-foreground',
				`Base packages came from ${view.baseRepositoryFrom}, which is no longer configured. Updates come from ${view.baseRepository}.`
			)}
		{/if}

		<div class="grid gap-4 @3xl:grid-cols-3">
			<Panel title="Updates" icon="icon-[lucide--refresh-cw]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Check Now"
						icon="icon-[lucide--refresh-cw]"
						blocked={changeBlock}
						onclick={() => void run('check')}
					/>
				{/snippet}
				{#if !view}
					<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
				{:else if !view.updatesChecked}
					<p class="text-muted-foreground text-xl leading-8 font-semibold tracking-tight">
						Not Checked
					</p>
				{:else}
					<p class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums">
						{updates.length || 'None'}
					</p>
				{/if}
				{@render line(updatesLine)}
			</Panel>

			<Panel title="Vulnerabilities" icon="icon-[lucide--shield-alert]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Audit Now"
						icon="icon-[lucide--scan-search]"
						blocked={changeBlock}
						onclick={() => void run('audit')}
					/>
				{/snippet}
				{#if !view}
					<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
				{:else if !view.auditAt}
					<p class="text-muted-foreground text-xl leading-8 font-semibold tracking-tight">
						Not Audited
					</p>
				{:else}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums {vulnerable.length
							? 'text-amber-600 dark:text-amber-400'
							: ''}"
					>
						{vulnerable.length || 'None'}
					</p>
				{/if}
				{@render line(auditLine)}
			</Panel>

			<Panel title="Scheduled Checks" icon="icon-[lucide--calendar-clock]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Edit"
						icon="icon-[lucide--pencil]"
						blocked={!view ? 'Loading…' : data.canChange ? '' : SUPERUSER_ONLY}
						onclick={() => (scheduling = true)}
					/>
				{/snippet}
				{#if !view}
					<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
				{:else}
					<p
						class="truncate text-xl leading-8 font-semibold tracking-tight {view.monitoring
							? ''
							: 'text-muted-foreground'}"
					>
						{scheduleText(view)}
					</p>
				{/if}
				{@render line(scheduleLine)}
			</Panel>
		</div>

		<DataTable
			data={shown}
			{columns}
			getRowId={(pkg) => pkg.name}
			getRowLabel={(pkg) => pkg.name}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			loading={!view && !data.loadError}
			selectable
			bind:selection
			selectionBlock={selectBlock}
			searchPlaceholder="Search packages…"
			fullWidthSearch
			columnWidths={{ version: '12rem', status: '14rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			emptyMessage={filter === 'vulnerable'
				? 'No package has a known vulnerability.'
				: filter === 'updates'
					? view?.updatesChecked
						? 'No package has an update.'
						: 'Updates haven’t been checked. Use Check Now.'
					: 'No packages are installed.'}
			toolbar={filters}
			toolbarRow="mobile"
			{mobileRow}
		/>
	</div>
</div>

{#if details}
	{@const pkg = details}
	<Details
		{pkg}
		available={availableOf(pkg, view)}
		{stale}
		blocked={changeBlock || selectBlock(pkg)}
		onUpgrade={() => {
			details = null;
			void run('packages-preview', { packages: [pkg.name] });
		}}
		onClose={() => (details = null)}
	/>
{/if}

{#if scheduling && view}
	<Schedule
		hostname={data.hostname}
		{view}
		onClose={() => (scheduling = false)}
		onSaved={() => void data.load()}
	/>
{/if}

{#key data.task}
	{#if data.task > 0}
		<Operation
			hostname={data.hostname}
			jobId={data.task}
			canChange={data.canChange}
			bootEnvironmentSupported={view?.bootEnvironmentSupported ?? false}
			onChanged={data.load}
			onClose={() => {
				data.task = 0;
				void data.load();
			}}
		/>
	{/if}
{/key}
