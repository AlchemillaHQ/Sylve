<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { page as route } from '$app/state';
	import { storage } from '$lib';
	import { getJailPackages, startPackageOperation } from '$lib/api/jail/packages';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import {
		packageKindLabel,
		packageReason,
		type JailPackage,
		type PackageAction,
		type PackageRequest,
		type PackageView
	} from '$lib/types/jail/packages';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import type { RowSelectionState } from '@tanstack/table-core';
	import { useInterval } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { getJailPage } from '../context';
	import Details from './Details.svelte';
	import Operation from './Operation.svelte';
	import { availableOf, jobTitle, PHASES, scheduleText, selectBlock } from './packages';
	import Schedule from './Schedule.svelte';

	type Filter = 'all' | 'vulnerable' | 'updates';
	type Line = { text: string; alert?: boolean };

	const page = getJailPage();
	const { hostname, ctId } = page;
	const path = `/jail/${ctId}`;
	const canAudit = allowed('Guest.Audit', path);
	const canChange = allowed('Guest.Config.Options', path);
	const lifetime = new AbortController();

	let view = $state.raw<PackageView | null>(null);
	let loadError = $state('');
	let loading = $state(false);
	let starting = $state(false);
	let filter = $state<Filter>('all');
	let selection = $state<RowSelectionState>({});
	let task = $state(0);
	let details = $state.raw<JailPackage | null>(null);
	let scheduling = $state(false);
	let stranger = $state(false);
	let generation = 0;

	let busy = $derived(starting || Boolean(view?.activeJob));
	let block = $derived(
		!view
			? loadError || 'Loading…'
			: loadError
				? loadError
				: !view.ready
					? packageReason(view.reason || 'package_database_unavailable')
					: view.readOnly
						? packageReason('package_root_readonly')
						: busy
							? 'Wait for the current package job to finish'
							: ''
	);
	let auditBlock = $derived(canAudit ? block : 'You can’t audit this jail');
	let packages = $derived(view?.packages ?? []);
	let vulnerable = $derived(packages.filter((pkg) => pkg.advisories.length > 0));
	let updates = $derived(packages.filter((pkg) => availableOf(pkg, view)));
	let systemUpdates = $derived(updates.filter((pkg) => pkg.kind === 'base'));
	let appUpdates = $derived(updates.filter((pkg) => pkg.kind !== 'base'));
	let shown = $derived(
		filter === 'vulnerable' ? vulnerable : filter === 'updates' ? updates : packages
	);
	let selected = $derived(
		Object.entries(selection)
			.filter(([, on]) => on)
			.map(([name]) => name)
	);
	let stale = $derived(Boolean(view?.auditStale || loadError));
	let auditLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (view.auditError) return { text: packageReason(view.auditError), alert: true };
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
	let updatesLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (view.checkError) return { text: packageReason(view.checkError), alert: true };
		if (!view.updatesChecked && !view.systemUpdatesChecked) {
			return { text: 'Check which packages have newer versions' };
		}
		const parts = [
			view.updatesChecked ? count(appUpdates.length, 'App', 'Apps') : '',
			view.pkgbase && view.systemUpdatesChecked ? `${systemUpdates.length} System` : '',
			view.checkedAt ? `Checked ${ago(view.checkedAt)}` : ''
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});
	let scheduleLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		const monitoring = view.monitoring;
		if (monitoring.skipReason) {
			return { text: `Last skipped: ${packageReason(monitoring.skipReason)}` };
		}
		if (monitoring.failureCount > 0) {
			return {
				text: `${count(monitoring.failureCount, 'failure', 'failures')} in a row`,
				alert: true
			};
		}
		if (!monitoring.enabled || !monitoring.nextAuditAt) {
			return { text: 'Audits only run when you start them' };
		}
		const next = `Next ${ago(monitoring.nextAuditAt)}`;
		return {
			text: monitoring.lastSuccessAt ? `${next} · Last ${ago(monitoring.lastSuccessAt)}` : next
		};
	});

	async function load(): Promise<PackageView | null> {
		const mine = ++generation;
		loading = true;
		try {
			const result = await asResult(getJailPackages(ctId, { hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || mine !== generation) return null;
			if (isAPIResponse(result)) {
				loadError = packageReason(result.message, 'The package list isn’t available.');
				return null;
			}
			view = result;
			loadError = '';
			return result;
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error) && mine === generation) {
				loadError = 'The package list isn’t available.';
			}
			return null;
		} finally {
			if (!lifetime.signal.aborted && mine === generation) loading = false;
		}
	}

	void load().then((result) => {
		if (!result) return;
		const params = route.url.searchParams;
		const jailId = params.get('jailId');
		const guid = params.get('guid');
		if ((jailId && Number(jailId) !== result.jailId) || (guid && guid !== result.guid)) {
			stranger = true;
			return;
		}
		const job = params.get('job');
		const id = job === 'active' ? (result.activeJob?.taskId ?? 0) : Number(job);
		if (Number.isSafeInteger(id) && id > 0) task = id;
	});

	onMount(() => {
		const toolbar = page.setToolbar(upgradeMenu);
		const refresh = page.onRefresh(load);
		return () => {
			toolbar();
			refresh();
		};
	});
	onDestroy(() => lifetime.abort());

	useInterval(3000, {
		callback: () => {
			if (view?.activeJob && !task && !loading && storage.visible) void load();
		}
	});

	async function run(action: PackageAction, request: PackageRequest = {}) {
		if (block || starting) return;
		starting = true;
		try {
			const result = await startPackageOperation(ctId, action, request, { hostname });
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(packageReason(result.message), { position: 'bottom-center' });
				return;
			}
			task = result.taskId;
			selection = {};
			void load();
		} catch {
			if (!lifetime.signal.aborted) {
				toast.error('The package job couldn’t be started.', { position: 'bottom-center' });
			}
		} finally {
			if (!lifetime.signal.aborted) starting = false;
		}
	}

	function ago(value: string | null | undefined): string {
		return value ? dateToAgo(value) : '';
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

{#snippet toolButton(label: string, icon: string, blocked: string, onclick: () => void)}
	{#if blocked}
		<Tooltip.Root delayDuration={300}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="outline"
						size="sm"
						class="text-foreground h-7 cursor-help gap-1.5 px-2 opacity-50 @[17rem]:px-3"
						aria-disabled="true"
					>
						<span class="{icon} size-3.5" aria-hidden="true"></span>
						<span class="sr-only @[17rem]:not-sr-only">{label}</span>
						<span class="sr-only">: {blocked}</span>
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="top" class="max-w-64 text-left text-pretty">{blocked}</Tooltip.Content>
		</Tooltip.Root>
	{:else}
		<Button
			variant="outline"
			size="sm"
			class="text-foreground h-7 gap-1.5 px-2 @[17rem]:px-3"
			{onclick}
		>
			<span class="{icon} size-3.5" aria-hidden="true"></span>
			<span class="sr-only @[17rem]:not-sr-only">{label}</span>
		</Button>
	{/if}
{/snippet}

{#snippet line(value: Line)}
	<p
		class="mt-1 truncate text-xs {value.alert ? 'text-destructive' : 'text-muted-foreground'}"
		title={value.text || undefined}
	>
		{value.text}
	</p>
{/snippet}

{#snippet upgradeMenu()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<div
					class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
				>
					<button
						{...props}
						type="button"
						class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 @xl:px-3"
					>
						<span
							class="icon-[lucide--package-check] text-muted-foreground size-4"
							aria-hidden="true"
						></span>
						Upgrade
						<span
							class="icon-[lucide--chevron-down] text-muted-foreground size-4"
							aria-hidden="true"
						></span>
					</button>
				</div>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-64">
			<MenuAction
				label={selected.length ? `Preview Selected (${selected.length})` : 'Preview Selected'}
				icon="icon-[lucide--list-checks]"
				blocked={auditBlock || (selected.length ? '' : 'Tick packages in the list first')}
				onSelect={() => void run('upgrade/preview', { packages: selected })}
			/>
			<MenuAction
				label="Preview All Upgrades"
				icon="icon-[lucide--package-check]"
				blocked={auditBlock}
				onSelect={() => void run('upgrade/preview', { all: true })}
			/>
			{#if view?.pkgbase}
				<DropdownMenu.Separator />
				<MenuAction
					label="Preview System Upgrade"
					icon="icon-[lucide--layers]"
					blocked={auditBlock}
					onSelect={() => void run('upgrade/preview', { all: true, scope: 'system' })}
				/>
			{/if}
			<DropdownMenu.Separator />
			<p class="text-muted-foreground px-2 py-1.5 text-xs leading-5">
				A preview changes nothing. You choose whether to upgrade after seeing it.
			</p>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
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
					blocked={auditBlock || selectBlock(pkg)}
					onSelect={() => void run('upgrade/preview', { packages: [pkg.name] })}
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

<div class="grid gap-4">
	{#if stranger}
		<div class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm" role="status">
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				The audit you followed belongs to an earlier jail with this ID. This is the current jail.
			</p>
		</div>
	{/if}

	{#if view?.activeJob}
		<button
			type="button"
			class="bg-card hover:bg-muted/40 flex w-full items-center gap-3 rounded-lg border px-4 py-3 text-left text-sm transition-colors"
			onclick={() => view?.activeJob && (task = view.activeJob.taskId)}
		>
			<span class="icon-[lucide--loader-circle] size-4 shrink-0 animate-spin" aria-hidden="true"
			></span>
			<span class="min-w-0 flex-1 truncate">
				<span class="font-medium">{jobTitle(view.activeJob)}</span>
				<span class="text-muted-foreground"> · {PHASES[view.activeJob.phase] ?? 'Working'}…</span>
			</span>
			<span class="text-zen-highlight-foreground shrink-0 text-xs font-medium">View Progress</span>
		</button>
	{/if}

	{#if loadError && !view}
		<div
			class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="alert"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">{loadError}</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{:else if view && !view.ready && view.reason}
		<div class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm" role="status">
			<span class="icon-[lucide--info] text-muted-foreground size-4 shrink-0" aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">{packageReason(view.reason)}</p>
		</div>
	{/if}

	<div class="grid gap-4 @3xl:grid-cols-3">
		<Panel title="Vulnerabilities" icon="icon-[lucide--shield-alert]" class="@container">
			{#snippet aside()}
				{@render toolButton(
					'Audit Now',
					'icon-[lucide--scan-search]',
					auditBlock,
					() => void run('audit')
				)}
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
					{vulnerable.length ? vulnerable.length : 'None'}
				</p>
			{/if}
			{@render line(auditLine)}
		</Panel>

		<Panel title="Updates" icon="icon-[lucide--refresh-cw]" class="@container">
			{#snippet aside()}
				{@render toolButton(
					'Check Now',
					'icon-[lucide--refresh-cw]',
					auditBlock,
					() => void run('check-updates')
				)}
			{/snippet}
			{#if !view}
				<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
			{:else if !view.updatesChecked && !view.systemUpdatesChecked}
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

		<Panel title="Scheduled Audit" icon="icon-[lucide--calendar-clock]" class="@container">
			{#snippet aside()}
				{@render toolButton(
					'Edit',
					'icon-[lucide--pencil]',
					!view ? 'Loading…' : canChange ? '' : 'You can’t change this jail’s audit schedule',
					() => (scheduling = true)
				)}
			{/snippet}
			{#if !view}
				<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
			{:else}
				<p
					class="truncate text-xl leading-8 font-semibold tracking-tight {view.monitoring.enabled
						? ''
						: 'text-muted-foreground'}"
				>
					{scheduleText(view.monitoring)}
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
		loading={!view && !loadError}
		selectable
		bind:selection
		selectionBlock={selectBlock}
		searchPlaceholder="Search packages…"
		columnWidths={{ version: '12rem', status: '14rem', actions: '3.5rem' }}
		columnClasses={{ actions: 'pr-3' }}
		emptyMessage={filter === 'vulnerable'
			? 'No package has a known vulnerability.'
			: filter === 'updates'
				? 'No package has an update.'
				: 'No packages are installed.'}
		toolbar={filters}
		toolbarRow="mobile"
		{mobileRow}
	/>
</div>

{#if details}
	{@const pkg = details}
	<Details
		{hostname}
		{ctId}
		{pkg}
		available={availableOf(pkg, view)}
		{stale}
		blocked={auditBlock || selectBlock(pkg)}
		onUpgrade={() => {
			details = null;
			void run('upgrade/preview', { packages: [pkg.name] });
		}}
		onClose={() => (details = null)}
	/>
{/if}

{#if scheduling && view}
	<Schedule
		{hostname}
		{ctId}
		name={page.jail?.name ?? String(ctId)}
		monitoring={view.monitoring}
		onClose={() => (scheduling = false)}
		onSaved={() => void load()}
	/>
{/if}

{#key task}
	{#if task > 0}
		<Operation
			{hostname}
			{ctId}
			taskId={task}
			canApply={canChange}
			onChanged={load}
			onClose={() => {
				task = 0;
				void load();
			}}
		/>
	{/if}
{/key}
