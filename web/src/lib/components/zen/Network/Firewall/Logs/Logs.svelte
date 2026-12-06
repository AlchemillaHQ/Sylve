<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import {
		getFirewallLiveLogs,
		getFirewallNATRules,
		getFirewallTrafficRules
	} from '$lib/api/network/firewall';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import type { FirewallNATRule, FirewallTrafficRule } from '$lib/types/network/firewall';
	import type { Iface } from '$lib/types/network/iface';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { cn } from '$lib/utils.js';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { format, isToday } from 'date-fns';
	import { Debounced, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { isList, nodeResource } from '../../DHCP/resources.svelte';
	import { firewallInterfaceChoices, ordered } from '../rules';
	import Details from './Details.svelte';
	import {
		ACTIONS,
		actionOf,
		directionLabel,
		logsUrl,
		protocolLabel,
		ruleLabel,
		ruleQuery,
		TYPE_LABELS,
		type Hit,
		type LogsData
	} from './logs';

	let { data }: { data: LogsData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const LIMIT = 500;
	const KEPT = 2000;

	const trafficRules = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getFirewallTrafficRules,
		valid: isList<FirewallTrafficRule>,
		initial: initial.trafficRules,
		fallback: [],
		fresh: true
	});
	const natRules = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getFirewallNATRules,
		valid: isList<FirewallNATRule>,
		initial: initial.natRules,
		fallback: [],
		fresh: true
	});
	const interfaces = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getInterfaces,
		valid: isList<Iface>,
		initial: initial.interfaces,
		fallback: [],
		fresh: initial.fresh.interfaces,
		cache: 'network-interfaces'
	});
	const switches = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: (options) => getSwitches(options.hostname, options.signal),
		valid: isSwitchList,
		initial: initial.switches,
		fallback: emptySwitchList(),
		fresh: initial.fresh.switches,
		cache: 'network-switches'
	});

	let rule = $state(initial.rule);
	let action = $state('all');
	let direction = $state('all');
	let searchText = $state('');
	const search = new Debounced(() => searchText, 300);
	let hits = $state.raw<Hit[]>([]);
	let loading = $state(true);
	let failed = $state(false);
	let paused = $state(false);
	let sourceError = $state('');
	let viewing = $state.raw<Hit | null>(null);
	let cursor = 0;
	let request: AbortController | null = null;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('firewall'));
	let filtered = $derived(rule !== 'all' || action !== 'all' || direction !== 'all');
	let filterKey = $derived(JSON.stringify([rule, action, direction, search.current.trim()]));
	let traffic = $derived(
		ordered(trafficRules.current).filter(
			(entry) => (entry.log && entry.kind !== 'advanced') || rule === `traffic:${entry.id}`
		)
	);
	let nat = $derived(
		ordered(natRules.current).filter((entry) => entry.log || rule === `nat:${entry.id}`)
	);
	let logging = $derived(
		trafficRules.current.some((entry) => entry.log && entry.enabled) ||
			natRules.current.some((entry) => entry.log && entry.enabled)
	);
	let ruleNames = $derived(
		new Map<string, string>([
			['all', 'All Rules'],
			['traffic', 'All Traffic Rules'],
			['nat', 'All NAT Rules'],
			['advanced', 'Advanced Rules'],
			...traffic.map((entry) => [`traffic:${entry.id}`, entry.name] as const),
			...nat.map((entry) => [`nat:${entry.id}`, entry.name] as const)
		])
	);
	let labels = $derived(
		new Map(
			firewallInterfaceChoices(interfaces.current, switches.current, [
				...new Set(hits.map((hit) => hit.interface).filter(Boolean))
			]).map((choice) => [choice.value, choice.label])
		)
	);
	let status = $derived(
		paused
			? { label: 'Paused', dot: 'bg-muted-foreground' }
			: failed || sourceError || !serviceOn
				? { label: 'Not Recording', dot: 'bg-amber-500' }
				: { label: 'Live', dot: 'bg-emerald-500 animate-pulse' }
	);

	async function fetchHits(reset: boolean) {
		if (!reset && (request || paused)) return;
		request?.abort();
		const controller = new AbortController();
		request = controller;
		const signal = AbortSignal.any([controller.signal, lifetime.signal]);
		try {
			const result = await getFirewallLiveLogs(
				reset ? 0 : cursor,
				LIMIT,
				{
					...ruleQuery(rule),
					action: action === 'all' ? undefined : action,
					direction: direction === 'in' || direction === 'out' ? direction : undefined,
					query: search.current.trim(),
					recent: reset
				},
				{ hostname, signal }
			);
			if (signal.aborted) return;
			if (isAPIResponse(result)) {
				failed = true;
				return;
			}
			failed = false;
			sourceError = result.sourceStatus === 'ok' ? '' : result.sourceError || 'unavailable';
			cursor = result.nextCursor;
			const fresh = [...result.items].reverse();
			hits = reset ? fresh : [...fresh, ...hits].slice(0, KEPT);
		} catch {
			if (!signal.aborted) failed = true;
		} finally {
			if (request === controller) {
				request = null;
				loading = false;
			}
		}
	}

	function reload() {
		loading = true;
		void fetchHits(true);
	}

	function clearFilters() {
		rule = 'all';
		action = 'all';
		direction = 'all';
	}

	watch(() => filterKey, reload);
	watch(
		() => rule,
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		(next) => replaceState(logsUrl(hostname, next), page.state),
		{ lazy: true }
	);
	const interval = useInterval(() => (storage.idle ? 15_000 : 2_000), {
		callback: () => {
			if (storage.visible) void fetchHits(false);
		}
	});
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function shortTime(value: string): string {
		const date = new Date(value);
		if (Number.isNaN(date.getTime())) return value;
		return format(date, isToday(date) ? 'HH:mm:ss' : 'MMM d, HH:mm:ss');
	}

	const clearClasses = 'shrink-0 gap-2 @3xl:w-auto @3xl:px-3';

	const helper = createColumnHelper<DataTableFeatures, Hit>();
	const columns = helper.columns([
		helper.accessor('cursor', {
			id: 'time',
			header: 'Time',
			sortDescFirst: true,
			cell: ({ row }) => renderSnippet(timeCell, row.original)
		}),
		helper.accessor(ruleLabel, {
			id: 'rule',
			header: 'Rule',
			cell: ({ row }) => renderSnippet(ruleCell, row.original)
		}),
		helper.accessor('action', {
			id: 'action',
			header: 'Action',
			cell: ({ row }) => renderSnippet(actionCell, row.original)
		}),
		helper.accessor('source', {
			id: 'source',
			header: 'Source',
			cell: ({ row }) => renderSnippet(sourceCell, row.original)
		}),
		helper.accessor('destination', {
			id: 'destination',
			header: 'Destination',
			cell: ({ row }) => renderSnippet(destinationCell, row.original)
		}),
		helper.accessor((hit) => labels.get(hit.interface) ?? hit.interface, {
			id: 'interface',
			header: 'Interface',
			cell: ({ row }) => renderSnippet(interfaceCell, row.original)
		}),
		helper.accessor('bytes', {
			id: 'size',
			header: 'Size',
			cell: ({ row }) => formatBytesBinary(row.original.bytes, { fallback: '0 B' })
		}),
		helper.display({
			id: 'details',
			header: () => renderSnippet(detailsHeader, undefined),
			cell: ({ row }) => renderSnippet(detailsCell, row.original),
			enableSorting: false
		})
	]);
</script>

{#snippet timeCell(hit: Hit)}
	<time
		datetime={hit.timestamp}
		title={new Date(hit.timestamp).toLocaleString()}
		class="whitespace-nowrap tabular-nums"
	>
		{shortTime(hit.timestamp)}
	</time>
{/snippet}

{#snippet ruleCell(hit: Hit)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{ruleLabel(hit)}</span>
		{#if hit.ruleType !== 'advanced'}
			<span class="text-muted-foreground truncate text-xs">{TYPE_LABELS[hit.ruleType]}</span>
		{/if}
	</div>
{/snippet}

{#snippet actionCell(hit: Hit)}
	{@const entry = actionOf(hit)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex items-center gap-1.5 whitespace-nowrap">
			<span class="{entry.icon} {entry.tone} size-4 shrink-0" aria-hidden="true"></span>
			{entry.label}
		</span>
		{#if hit.direction}
			<span class="text-muted-foreground flex items-center gap-1.5 text-xs">
				<span
					class="{hit.direction === 'out'
						? 'icon-[lucide--arrow-up-right]'
						: 'icon-[lucide--arrow-down-left]'} size-3.5 shrink-0"
					aria-hidden="true"
				></span>
				{directionLabel(hit.direction)}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet address(value: string, note: string)}
	{#if value}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate font-mono text-xs" title={value}>{value}</span>
			{#if note}
				<span class="text-muted-foreground truncate text-xs">{note}</span>
			{/if}
		</div>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet sourceCell(hit: Hit)}
	{@render address(hit.source, hit.sourcePort ? `Port ${hit.sourcePort}` : '')}
{/snippet}

{#snippet destinationCell(hit: Hit)}
	{@render address(
		hit.destination,
		[
			hit.protocol && protocolLabel(hit.protocol),
			hit.destinationPort && `Port ${hit.destinationPort}`
		]
			.filter(Boolean)
			.join(' · ')
	)}
{/snippet}

{#snippet interfaceCell(hit: Hit)}
	{@const label = labels.get(hit.interface) ?? hit.interface}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{label || '—'}</span>
		{#if label !== hit.interface}
			<span class="text-muted-foreground truncate font-mono text-xs">{hit.interface}</span>
		{/if}
	</div>
{/snippet}

{#snippet detailsHeader(_value: undefined)}
	<span class="sr-only">Details</span>
{/snippet}

{#snippet detailsCell(hit: Hit)}
	<Button
		variant="ghost"
		size="icon"
		class="size-9"
		aria-label="Details for {ruleLabel(hit)} at {shortTime(hit.timestamp)}"
		onclick={() => (viewing = hit)}
	>
		<span class="icon-[lucide--panel-right-open] size-4" aria-hidden="true"></span>
	</Button>
{/snippet}

{#snippet filters()}
	<div class="grid grid-cols-2 gap-2 @3xl:grid-cols-[repeat(3,minmax(0,1fr))_auto]">
		<Select.Root type="single" bind:value={rule}>
			<Select.Trigger
				class="bg-background col-span-2 h-9 w-full @3xl:col-span-1 dark:hover:bg-input/30"
				aria-label="Filter by rule"
			>
				<span class="truncate">{ruleNames.get(rule) ?? 'Unknown Rule'}</span>
			</Select.Trigger>
			<Select.Content class="max-h-80">
				<Select.Item value="all" label="All Rules" />
				<Select.Group>
					<Select.GroupHeading>Traffic Rules</Select.GroupHeading>
					<Select.Item value="traffic" label="All Traffic Rules" />
					{#each traffic as entry (entry.id)}
						<Select.Item value="traffic:{entry.id}" label={entry.name} />
					{/each}
				</Select.Group>
				<Select.Group>
					<Select.GroupHeading>NAT Rules</Select.GroupHeading>
					<Select.Item value="nat" label="All NAT Rules" />
					{#each nat as entry (entry.id)}
						<Select.Item value="nat:{entry.id}" label={entry.name} />
					{/each}
				</Select.Group>
				<Select.Separator />
				<Select.Item value="advanced" label="Advanced Rules" />
			</Select.Content>
		</Select.Root>
		<Select.Root type="single" bind:value={action}>
			<Select.Trigger
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-label="Filter by action"
			>
				<span class="truncate">
					{ACTIONS.find((entry) => entry.value === action)?.label ?? 'All Actions'}
				</span>
			</Select.Trigger>
			<Select.Content>
				<Select.Item value="all" label="All Actions" />
				{#each ACTIONS as entry (entry.value)}
					<Select.Item value={entry.value} label={entry.label} />
				{/each}
			</Select.Content>
		</Select.Root>
		<div class="flex min-w-0 gap-2 @3xl:contents">
			<Select.Root type="single" bind:value={direction}>
				<Select.Trigger
					class="bg-background h-9 w-full min-w-0 dark:hover:bg-input/30"
					aria-label="Filter by direction"
				>
					<span class="truncate">{directionLabel(direction) || 'Both Directions'}</span>
				</Select.Trigger>
				<Select.Content>
					<Select.Item value="all" label="Both Directions" />
					<Select.Item value="in" label="Inbound" />
					<Select.Item value="out" label="Outbound" />
				</Select.Content>
			</Select.Root>
			{#if filtered}
				<Button variant="outline" size="icon" class={clearClasses} onclick={clearFilters}>
					<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
					<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
				</Button>
			{:else}
				<Tooltip.Root delayDuration={500}>
					<Tooltip.Trigger
						type="button"
						aria-disabled="true"
						class={cn(
							buttonVariants({ variant: 'outline', size: 'icon' }),
							clearClasses,
							'cursor-help aria-disabled:pointer-events-auto'
						)}
					>
						<span class="icon-[lucide--filter-x] size-4" aria-hidden="true"></span>
						<span class="sr-only @3xl:not-sr-only">Clear Filters</span>
						<span class="sr-only">: No filters are set</span>
					</Tooltip.Trigger>
					<Tooltip.Content side="bottom" align="end" sideOffset={6} class="max-w-64 text-left">
						No filters are set
					</Tooltip.Content>
				</Tooltip.Root>
			{/if}
		</div>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Hit>)}
	{@const hit = row.original}
	<div class="mb-2 flex min-w-0 items-center justify-between gap-3">
		{@render actionCell(hit)}
		<span class="text-muted-foreground shrink-0 text-xs">{@render timeCell(hit)}</span>
	</div>
	<div class="flex min-w-0 items-end justify-between gap-3">
		<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5">
			<p class="truncate text-sm">{ruleLabel(hit)}</p>
			<p class="text-muted-foreground truncate font-mono text-xs">
				{hit.source || '—'} → {hit.destination || '—'}{hit.destinationPort
					? `:${hit.destinationPort}`
					: ''}
			</p>
		</div>
		{@render detailsCell(hit)}
	</div>
{/snippet}

<svelte:head><title>Firewall Logs · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--text-box-search-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Firewall</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Logs</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<span class="flex items-center gap-2 px-1 text-sm" role="status">
				<span class="size-2 shrink-0 rounded-full {status.dot}" aria-hidden="true"></span>
				{status.label}
			</span>
			<Tooltip.Root delayDuration={150}>
				<Tooltip.Trigger
					type="button"
					aria-label="About the firewall log"
					class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-6 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
				>
					<span class="icon-[lucide--circle-help] size-4" aria-hidden="true"></span>
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" align="end" sideOffset={6} class="max-w-80 text-left">
					Hits on rules with Log on, newest first. Sylve keeps the last 6 hours (up to 30,000 hits)
					in memory, so restarting it clears them.
				</Tooltip.Content>
			</Tooltip.Root>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				onclick={() => (hits = [])}
				aria-label="Clear the list"
				title="Clear the list"
			>
				<span class="icon-[lucide--brush-cleaning] size-4" aria-hidden="true"></span>
			</Button>
			<Button variant="outline" class="h-9 gap-2" onclick={() => (paused = !paused)}>
				<span
					class="{paused ? 'icon-[lucide--play]' : 'icon-[lucide--pause]'} size-4"
					aria-hidden="true"
				></span>
				{paused ? 'Resume' : 'Pause'}
			</Button>
		</div>
	</header>
	{#if !serviceOn}
		<ServiceNotice message="The firewall is off, so nothing is logged." />
	{:else if failed}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{hits.length > 0
					? 'The log could not be refreshed. Showing the last loaded hits.'
					: 'The log could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" onclick={reload}>Try Again</Button>
		</div>
	{:else if sourceError}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				Sylve can’t read PF’s log right now, so new hits aren’t recorded. It keeps trying.
				<span class="text-muted-foreground font-mono text-xs break-all">({sourceError})</span>
			</p>
		</div>
	{:else if !trafficRules.loading && !natRules.loading && !logging}
		<div
			class="bg-card text-muted-foreground mb-4 flex items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span class="icon-[lucide--info] size-4 shrink-0" aria-hidden="true"></span>
			<p class="min-w-0 flex-1">
				No rule is logging. Turn on Log in a Traffic or NAT rule to record its hits here.
			</p>
		</div>
	{/if}
	<DataTable
		data={hits}
		{columns}
		getRowId={(hit) => String(hit.cursor)}
		getRowLabel={(hit) => `${actionOf(hit).label} ${hit.source} by ${ruleLabel(hit)}`}
		globalFilterFn={() => true}
		bind:searchText
		initialSorting={[{ id: 'time', desc: true }]}
		initialPageSize={100}
		pageSizeOptions={[50, 100, 250]}
		columnClasses={{
			time: 'w-28',
			rule: 'min-w-36',
			action: 'w-28',
			source: 'min-w-32',
			destination: 'min-w-32',
			interface: 'min-w-28',
			size: 'w-20 tabular-nums',
			details: 'w-12 pr-3'
		}}
		loading={loading && hits.length === 0}
		searchPlaceholder="Search addresses, ports, rules or interfaces…"
		emptyMessage={filtered || search.current.trim()
			? 'No hits match these filters.'
			: 'No logged hits yet.'}
		fullWidthSearch
		{filters}
		{mobileRow}
	/>
</div>

{#if viewing}
	<Details
		{hostname}
		hit={viewing}
		interfaceLabel={labels.get(viewing.interface) ?? viewing.interface}
		onClose={() => (viewing = null)}
	/>
{/if}
