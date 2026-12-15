<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import PanelButton from '$lib/components/zen/Dashboard/PanelButton.svelte';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { safeAdvisoryURL, type JailPackage } from '$lib/types/jail/packages';
	import {
		hostUpdateReason,
		type HostUpdateAction,
		type HostUpdateRequest
	} from '$lib/types/system/updates';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { format } from 'date-fns';
	import { untrack } from 'svelte';
	import { useUpdatesData } from './data.svelte';
	import Details from './Details.svelte';
	import Operation from './Operation.svelte';
	import Status from './Status.svelte';
	import { ago, availableOf, selectBlock } from './updates';

	type Finding = {
		key: string;
		name: string;
		version: string;
		id: string;
		description: string;
		url: string;
		cves: string[];
		pkg: JailPackage | null;
	};
	type Line = { text: string; alert?: boolean };

	let { hostname }: { hostname: string } = $props();

	let details = $state.raw<JailPackage | null>(null);

	const { data } = useUpdatesData(
		untrack(() => hostname),
		() => Boolean(details)
	);

	let view = $derived(data.view);
	let findings = $derived.by((): Finding[] => {
		if (!view) return [];
		const installed = new Map(view.packages.map((pkg) => [pkg.name, pkg]));
		return view.audit.packages.flatMap((entry) =>
			entry.advisories.map((advisory) => ({
				key: `${entry.name}@${entry.version}#${advisory.id}`,
				name: entry.name,
				version: entry.version,
				id: advisory.id,
				description: advisory.description || advisory.id,
				url: advisory.url,
				cves: advisory.cves,
				pkg: installed.get(entry.name) ?? null
			}))
		);
	});
	let names = $derived([...new Set(findings.map((finding) => finding.name))]);
	let affected = $derived(
		names
			.map((name) => findings.find((finding) => finding.name === name)?.pkg ?? null)
			.filter((pkg): pkg is JailPackage => pkg !== null)
	);
	let fixable = $derived(affected.filter((pkg) => availableOf(pkg, view)));
	let selectable = $derived(fixable.filter((pkg) => !selectBlock(pkg)));
	let previewBlock = $derived(
		data.packageBlock ||
			(!fixable.length
				? 'No vulnerable package has an update yet'
				: !selectable.length
					? 'These need Preview All Upgrades on the Packages page'
					: '')
	);
	let vulnerableLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (view.auditError) {
			return { text: `Audit failed: ${hostUpdateReason(view.auditError)}`, alert: true };
		}
		if (!view.auditAt) return { text: 'Run an audit to check for known issues' };
		if (!findings.length) return { text: 'No known issues' };
		const advisories = new Set(findings.map((finding) => finding.id)).size;
		const cves = new Set(findings.flatMap((finding) => finding.cves)).size;
		return {
			text: `${count(advisories, 'advisory', 'advisories')} · ${count(cves, 'CVE', 'CVEs')}`
		};
	});
	let updatesLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (!view.auditAt) return { text: 'Run an audit first' };
		if (!names.length) return { text: 'Nothing needs an update' };
		if (!view.updatesChecked) return { text: 'Check for updates to see which have one' };
		const missing = affected.length - fixable.length;
		const parts = [
			missing ? `${missing} ${missing === 1 ? 'has' : 'have'} no update yet` : 'All have updates',
			fixable.length > selectable.length
				? `${fixable.length - selectable.length} need Preview All Upgrades`
				: ''
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});
	let auditLine = $derived.by((): Line => {
		if (!view) return { text: '' };
		if (!view.auditAt) return { text: 'Scheduled checks run audits too' };
		const parts = [
			ago(view.auditAt),
			view.audit.databaseAt ? `Advisories from ${day(view.audit.databaseAt)}` : '',
			view.auditStale ? 'May be out of date' : ''
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});

	async function run(action: HostUpdateAction, request: HostUpdateRequest = {}) {
		if (data.packageBlock) return;
		await data.run(action, request);
	}

	function upgradeBlock(finding: Finding): string {
		if (data.packageBlock) return data.packageBlock;
		if (!finding.pkg) return 'It’s no longer installed';
		const blocked = selectBlock(finding.pkg);
		if (blocked) return blocked;
		if (!view?.updatesChecked) return 'Check for updates first';
		return availableOf(finding.pkg, view) ? '' : 'No update is available yet';
	}

	function count(value: number, one: string, many: string): string {
		return `${value.toLocaleString()} ${value === 1 ? one : many}`;
	}

	function day(value: string): string {
		return format(new Date(value), 'MMM d, yyyy');
	}

	function sample(cves: string[]): string {
		const shown = cves.slice(0, 12).join(', ');
		return cves.length > 12 ? `${shown} and ${(cves.length - 12).toLocaleString()} more` : shown;
	}

	const helper = createColumnHelper<DataTableFeatures, Finding>();
	const columns = helper.columns([
		helper.accessor((finding) => finding.name, {
			id: 'package',
			header: 'Package',
			cell: ({ row }) => renderSnippet(packageCell, row.original)
		}),
		helper.accessor((finding) => `${finding.description} ${finding.id}`, {
			id: 'advisory',
			header: 'Advisory',
			cell: ({ row }) => renderSnippet(advisoryCell, row.original)
		}),
		helper.accessor((finding) => finding.cves.join(' '), {
			id: 'cves',
			header: 'CVEs',
			sortFn: (a, b) => a.original.cves.length - b.original.cves.length,
			cell: ({ row }) => renderSnippet(cveCell, row.original)
		}),
		helper.accessor((finding) => (finding.pkg ? availableOf(finding.pkg, view) : ''), {
			id: 'update',
			header: 'Update',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(updateCell, row.original)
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

{#snippet skeleton()}
	<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
{/snippet}

{#snippet muted(text: string)}
	<p class="text-muted-foreground truncate text-xl leading-8 font-semibold tracking-tight">
		{text}
	</p>
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet packageCell(finding: Finding)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-medium">{finding.name}</span>
		<span class="text-muted-foreground truncate font-mono text-xs">{finding.version}</span>
	</div>
{/snippet}

{#snippet advisoryCell(finding: Finding)}
	{@const url = safeAdvisoryURL(finding.url)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		{#if url}
			<a
				href={url}
				target="_blank"
				rel="noopener noreferrer"
				class="focus-visible:ring-ring flex min-w-0 items-center gap-1.5 rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				title={finding.description}
			>
				<span class="truncate">{finding.description}</span>
				<span
					class="icon-[lucide--external-link] text-muted-foreground size-3.5 shrink-0"
					aria-hidden="true"
				></span>
				<span class="sr-only">(opens in a new tab)</span>
			</a>
		{:else}
			<span class="truncate" title={finding.description}>{finding.description}</span>
		{/if}
		<span class="text-muted-foreground truncate font-mono text-xs" title={finding.id}>
			{finding.id.slice(0, 8)}
		</span>
	</div>
{/snippet}

{#snippet cveCell(finding: Finding)}
	{#if !finding.cves.length}
		<span class="text-muted-foreground text-xs">None Listed</span>
	{:else if finding.cves.length <= 2}
		<span class="block truncate font-mono text-xs" title={finding.cves.join(', ')}>
			{finding.cves.join(', ')}
		</span>
	{:else}
		<span class="text-sm tabular-nums" title={sample(finding.cves)}>
			{count(finding.cves.length, 'CVE', 'CVEs')}
		</span>
	{/if}
{/snippet}

{#snippet updateCell(finding: Finding)}
	{@const next = finding.pkg ? availableOf(finding.pkg, view) : ''}
	{#if !finding.pkg}
		<span class="text-muted-foreground text-xs">No Longer Installed</span>
	{:else if finding.pkg.version !== finding.version}
		<span class="text-muted-foreground block truncate font-mono text-xs">
			Now {finding.pkg.version}
		</span>
	{:else if next}
		<span
			class="block truncate font-mono text-xs text-emerald-600 dark:text-emerald-400"
			title={next}
		>
			<span aria-hidden="true">→</span><span class="sr-only">Can be upgraded to</span>
			{next}
		</span>
	{:else}
		<span class="text-muted-foreground text-xs">
			{view?.updatesChecked ? 'None Yet' : 'Not Checked'}
		</span>
	{/if}
{/snippet}

{#snippet rowActions(finding: Finding)}
	{@const url = safeAdvisoryURL(finding.url)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {finding.name}, {finding.description}"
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
					label="Open Advisory"
					icon="icon-[lucide--external-link]"
					blocked={url ? '' : 'It has no valid link'}
					onSelect={() => url && window.open(url, '_blank', 'noopener,noreferrer')}
				/>
				<MenuAction
					label="Package Details"
					icon="icon-[lucide--info]"
					blocked={finding.pkg ? '' : 'It’s no longer installed'}
					onSelect={() => (details = finding.pkg)}
				/>
				<MenuAction
					label="Preview Upgrade"
					icon="icon-[lucide--package-check]"
					blocked={upgradeBlock(finding)}
					onSelect={() => void run('packages-preview', { packages: [finding.name] })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Finding>)}
	{@const finding = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render packageCell(finding)}
			{@render advisoryCell(finding)}
			<div class="flex min-w-0 items-center gap-3">
				{@render cveCell(finding)}
				{@render updateCell(finding)}
			</div>
		</div>
		{@render rowActions(finding)}
	</div>
{/snippet}

<svelte:head><title>Audit · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--shield-search] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Updates</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Audit</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={data.loading}
			onclick={() => void data.load()}
			aria-label="Refresh"
		>
			<span
				class="icon-[lucide--refresh-cw] size-4"
				class:animate-spin={data.loading}
				aria-hidden="true"
			></span>
		</Button>
	</header>

	<div class="grid gap-4">
		<Status {data} />

		{#if view && !view.ready && view.reason && view.reason !== 'host_update_in_progress'}
			<div
				class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span class="icon-[lucide--info] text-muted-foreground size-4 shrink-0" aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">{hostUpdateReason(view.reason)}</p>
			</div>
		{/if}

		<div class="grid gap-4 @3xl:grid-cols-3">
			<Panel title="Vulnerabilities" icon="icon-[lucide--shield-alert]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Audit Now"
						icon="icon-[lucide--scan-search]"
						blocked={data.packageBlock}
						onclick={() => void run('audit')}
					/>
				{/snippet}
				{#if !view}
					{@render skeleton()}
				{:else if !view.auditAt}
					{@render muted('Not Audited')}
				{:else}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums {names.length
							? 'text-amber-600 dark:text-amber-400'
							: ''}"
					>
						{names.length || 'None'}
					</p>
				{/if}
				{@render line(vulnerableLine)}
			</Panel>

			<Panel title="Updates" icon="icon-[lucide--package-check]" class="@container">
				{#snippet aside()}
					{#if view && !view.updatesChecked}
						<PanelButton
							label="Check Now"
							icon="icon-[lucide--refresh-cw]"
							blocked={data.packageBlock}
							onclick={() => void run('check')}
						/>
					{:else}
						<PanelButton
							label="Preview"
							icon="icon-[lucide--package-check]"
							blocked={previewBlock}
							onclick={() =>
								void run('packages-preview', { packages: selectable.map((pkg) => pkg.name) })}
						/>
					{/if}
				{/snippet}
				{#if !view}
					{@render skeleton()}
				{:else if !view.auditAt}
					{@render muted('Not Audited')}
				{:else if !names.length}
					{@render muted('None Needed')}
				{:else if !view.updatesChecked}
					{@render muted('Not Checked')}
				{:else}
					<p class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums">
						{fixable.length}
						<span class="text-muted-foreground text-xl">of {affected.length}</span>
					</p>
				{/if}
				{@render line(updatesLine)}
			</Panel>

			<Panel title="Last Audit" icon="icon-[lucide--calendar-clock]" class="@container">
				{#if !view}
					{@render skeleton()}
				{:else if !view.auditAt}
					{@render muted('Never')}
				{:else}
					<p class="truncate text-xl leading-8 font-semibold tracking-tight">
						{format(new Date(view.auditAt), 'MMM d, HH:mm')}
					</p>
				{/if}
				{@render line(auditLine)}
			</Panel>
		</div>

		<DataTable
			data={findings}
			{columns}
			getRowId={(finding) => finding.key}
			getRowLabel={(finding) => `${finding.name}, ${finding.description}`}
			initialSorting={[{ id: 'package', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			loading={!view && !data.loadError}
			searchPlaceholder="Search advisories and CVEs…"
			fullWidthSearch
			columnWidths={{ package: '14rem', cves: '9rem', update: '12rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			emptyMessage={!view?.auditAt
				? 'Run an audit to check for known vulnerabilities.'
				: view.auditStale || view.auditError
					? 'No findings from the last audit, but it may be out of date.'
					: 'No known vulnerabilities.'}
			{mobileRow}
		/>
	</div>
</div>

{#if details}
	{@const pkg = details}
	<Details
		{pkg}
		available={availableOf(pkg, view)}
		stale={Boolean(view?.auditStale || data.loadError)}
		blocked={data.packageBlock || selectBlock(pkg)}
		onUpgrade={() => {
			details = null;
			void run('packages-preview', { packages: [pkg.name] });
		}}
		onClose={() => (details = null)}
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
