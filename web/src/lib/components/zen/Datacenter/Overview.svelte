<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script module lang="ts">
	import type { Snapshot } from './overview';

	let remembered: Snapshot | null = null;
</script>

<script lang="ts">
	import { storage } from '$lib';
	import { listBackupJobsResult, listBackupTargetsResult } from '$lib/api/cluster/backups';
	import { getClusterResourcesResult, getDetails, getNodesResult } from '$lib/api/cluster/cluster';
	import { listReplicationPolicies } from '$lib/api/cluster/replication';
	import { getSimpleContainers } from '$lib/api/container/container';
	import { getBasicInfo } from '$lib/api/info/basic';
	import { getCPUInfo } from '$lib/api/info/cpu';
	import { getRAMInfo } from '$lib/api/info/ram';
	import { getSimpleJails } from '$lib/api/jail/jail';
	import { getSimpleVMs } from '$lib/api/vm/vm';
	import { getPoolsDiskUsageFull } from '$lib/api/zfs/pool';
	import { capacityTone, type Tone } from '$lib/components/custom/ZFS/Dashboard/dashboard';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { AvailableService } from '$lib/types/system/settings';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse, updateCache } from '$lib/utils/http';
	import { floatToNDecimals } from '$lib/utils/numbers';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount, untrack } from 'svelte';
	import Panel from '../Dashboard/Panel.svelte';
	import Nodes from './Nodes.svelte';
	import {
		clusterRows,
		emptySnapshot,
		healthOf,
		localRow,
		protectionOf,
		replicationProtectionOf,
		readSnapshot,
		totals,
		workloadsOf,
		type Local,
		type NodeRow
	} from './overview';
	import Protection from './Protection.svelte';

	let { limited = false, cached = null }: { limited?: boolean; cached?: unknown } = $props();

	const CACHE_KEY = 'datacenter-overview';
	const lifetime = new AbortController();
	const initial = untrack(() => remembered ?? readSnapshot(cached) ?? emptySnapshot());

	let snapshot = $state.raw<Snapshot>(initial);
	let ready = $state(initial.details !== null || initial.ram !== null);
	let refreshing = $state(false);
	let started = false;

	let details = $derived(snapshot.details);
	let clustered = $derived(details?.cluster.enabled ?? false);
	let hostname = $derived(
		snapshot.basic?.hostname || storage.localHostname || storage.hostname || ''
	);
	let local = $derived<Local>({
		hostname,
		version: snapshot.basic?.sylveVersion ?? '',
		cpus: snapshot.cpu?.logicalCores ?? null,
		cpu: snapshot.cpu?.usage ?? null,
		memory: snapshot.ram?.total ?? null,
		memoryUsed: snapshot.ram?.usedPercent ?? null,
		disk: snapshot.disk?.total ?? null,
		diskUsed: snapshot.disk?.usage ?? null
	});
	let workloads = $derived.by(() => {
		if (clustered) {
			const resources = snapshot.resources;
			if (!resources) return null;
			return workloadsOf(
				resources.flatMap((entry) => entry.vms ?? []),
				resources.flatMap((entry) => entry.jails ?? []),
				resources.flatMap((entry) => entry.containers ?? [])
			);
		}
		const guests = snapshot.guests;
		return guests ? workloadsOf(guests.vms, guests.jails, guests.containers) : null;
	});
	let guestTotal = $derived(
		workloads?.length ? workloads.reduce((sum, entry) => sum + entry.total, 0) : null
	);
	let running = $derived(workloads?.reduce((sum, entry) => sum + entry.running, 0) ?? 0);
	let rows = $derived.by<NodeRow[]>(() => {
		if (clustered && details) {
			return clusterRows(snapshot.nodes, details, snapshot.resources ?? [], local);
		}
		return [localRow(local, guestTotal)];
	});
	let sums = $derived(totals(rows));
	let health = $derived(healthOf(details, snapshot.nodes, clustered));
	let leader = $derived(rows.find((row) => row.leader)?.hostname ?? '');
	let healthDetail = $derived(
		!details
			? 'The cluster status couldn’t be loaded'
			: !clustered
				? 'Not part of a cluster'
				: rows.length === 0
					? 'No nodes have reported yet'
					: [`${sums.online} of ${rows.length} nodes online`, leader ? `Leader ${leader}` : '']
							.filter(Boolean)
							.join(' · ')
	);
	let cpuDetail = $derived(
		sums.cpu
			? `${sums.cpu.size} vCPUs` +
					(clustered ? ` across ${sums.online} ${sums.online === 1 ? 'node' : 'nodes'}` : '')
			: ''
	);

	const healthStyle: Record<'success' | 'warning' | 'danger', string> = {
		success: 'icon-[lucide--circle-check] text-green-600 dark:text-green-500',
		warning: 'icon-[lucide--triangle-alert] text-amber-500',
		danger: 'icon-[lucide--circle-x] text-red-600 dark:text-red-500'
	};

	const meterStyle: Record<Tone, string> = {
		success: 'bg-zen-accent',
		neutral: 'bg-zen-accent',
		warning: 'bg-amber-500',
		danger: 'bg-red-600 dark:bg-red-500'
	};

	const trackStyle: Record<Tone, string> = {
		success: 'bg-zen-accent/15',
		neutral: 'bg-zen-accent/15',
		warning: 'bg-amber-500/20',
		danger: 'bg-red-600/20'
	};

	function update(patch: Partial<Snapshot>) {
		snapshot = { ...snapshot, ...patch };
		remembered = snapshot;
	}

	function quiet<T>(request: () => Promise<T>): Promise<T | null> {
		return request().catch(() => null);
	}

	function enabled<T>(service: AvailableService, request: () => Promise<T>): Promise<T | null> {
		return getEnabledServicesForHostname(hostname).includes(service)
			? quiet(request)
			: Promise.resolve(null);
	}

	async function loadQuick() {
		const signal = lifetime.signal;
		const [nextDetails, nextRAM, nextBasic] = await Promise.all([
			quiet(getDetails),
			quiet(() => getRAMInfo('current', { signal })),
			quiet(getBasicInfo)
		]);
		if (signal.aborted) return;
		const patch: Partial<Snapshot> = {};
		if (nextDetails && !isAPIResponse(nextDetails)) patch.details = nextDetails;
		if (nextRAM) patch.ram = nextRAM;
		if (nextBasic) patch.basic = nextBasic;
		if ((patch.details ?? snapshot.details)?.cluster.enabled) {
			const nextNodes = await quiet(() => getNodesResult(signal));
			if (signal.aborted) return;
			if (Array.isArray(nextNodes)) patch.nodes = nextNodes;
		} else {
			patch.nodes = [];
		}
		update(patch);
		ready = true;
	}

	async function loadCPU() {
		const signal = lifetime.signal;
		const nextCPU = await quiet(() => getCPUInfo('current', { signal }));
		if (!signal.aborted && nextCPU) update({ cpu: nextCPU });
	}

	async function loadSlow(quick: Promise<void>) {
		const signal = lifetime.signal;
		const [nextDisk, nextJobs, nextPolicies, nextTargets] = await Promise.all([
			quiet(() => getPoolsDiskUsageFull({ signal })),
			quiet(() => listBackupJobsResult()),
			quiet(listReplicationPolicies),
			quiet(listBackupTargetsResult)
		]);
		if (signal.aborted) return;
		const previous = snapshot.protection;
		update({
			disk: nextDisk ?? snapshot.disk,
			protection: {
				jobs: Array.isArray(nextJobs) ? nextJobs : (previous?.jobs ?? null),
				policies: Array.isArray(nextPolicies) ? nextPolicies : (previous?.policies ?? null),
				targets: Array.isArray(nextTargets) ? nextTargets.length : (previous?.targets ?? null)
			}
		});
		await quick;
		if (signal.aborted) return;
		if (snapshot.details?.cluster.enabled) {
			const nextResources = await quiet(() => getClusterResourcesResult(signal));
			if (!signal.aborted && Array.isArray(nextResources)) update({ resources: nextResources });
			return;
		}
		const [vms, jails, containers] = await Promise.all([
			enabled('virtualization', () => getSimpleVMs(undefined, signal)),
			enabled('jails', () => getSimpleJails(undefined, signal)),
			enabled('containers', () => getSimpleContainers(undefined, signal))
		]);
		if (!signal.aborted) update({ guests: { vms, jails, containers } });
	}

	function persist() {
		if (!lifetime.signal.aborted) void updateCache(CACHE_KEY, snapshot).catch(() => undefined);
	}

	async function load() {
		const quick = loadQuick();
		await Promise.all([quick, loadCPU(), loadSlow(quick)]);
		persist();
	}

	async function refresh() {
		if (refreshing) return;
		refreshing = true;
		await load();
		if (!lifetime.signal.aborted) refreshing = false;
	}

	onMount(() => {
		if (limited) return;
		started = true;
		void load();
	});
	onDestroy(() => lifetime.abort());

	useInterval(10_000, {
		callback: () => {
			if (!started || !storage.visible || storage.idle) return;
			void Promise.all([loadQuick(), loadCPU()]).then(persist);
		}
	});
	useInterval(30_000, {
		callback: () => {
			if (!started || !storage.visible || storage.idle) return;
			void loadSlow(Promise.resolve()).then(persist);
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (started && visible && !idle) void load();
		},
		{ lazy: true }
	);
</script>

{#snippet bar(percent: number, label: string)}
	{@const tone = capacityTone(percent)}
	<div
		class="h-2 overflow-hidden rounded-full {trackStyle[tone]}"
		role="meter"
		aria-label={label}
		aria-valuemin="0"
		aria-valuemax="100"
		aria-valuenow={Math.round(percent)}
	>
		<div
			class="h-full rounded-full {meterStyle[tone]}"
			style:width="{Math.min(100, percent)}%"
		></div>
	</div>
{/snippet}

{#snippet skeleton(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet pending(label: string)}
	<div class="space-y-2" role="status">
		<span class="sr-only">Loading {label}</span>
		{@render skeleton('h-8 w-28')}
		{@render skeleton('h-3 w-20')}
	</div>
	<div class="mt-auto pt-4">{@render skeleton('h-2 w-full')}</div>
{/snippet}

{#snippet usage(total: { size: number; used: number; percent: number }, label: string)}
	<p class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
		<span class="text-[28px] leading-8 font-semibold tracking-tight whitespace-nowrap tabular-nums"
			>{formatBytesBinary(total.used)}</span
		>
		<span class="text-muted-foreground text-sm whitespace-nowrap tabular-nums"
			>of {formatBytesBinary(total.size)}</span
		>
	</p>
	<p class="text-muted-foreground mt-1 text-xs tabular-nums">
		{floatToNDecimals(total.percent, 0)}% used
	</p>
	<div class="mt-auto pt-4">{@render bar(total.percent, label)}</div>
{/snippet}

<svelte:head><title>Summary · Data Center</title></svelte:head>

<div class="@container/overview px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
			>
				<span class="icon-[lucide--layout-dashboard] size-5"></span>
			</span>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Data Center</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Summary</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		{#if !limited}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={refreshing}
				onclick={() => void refresh()}
				aria-label="Refresh the summary"
			>
				<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={refreshing}></span>
			</Button>
		{/if}
	</header>

	{#if limited}
		<div class="bg-card mt-4 rounded-lg border p-4">
			<h2 class="text-sm font-medium">This summary needs access to the whole data center</h2>
			<p class="text-muted-foreground mt-1.5 text-sm">
				Pick a node from the scope switcher above to see what you can use there.
			</p>
		</div>
	{:else if !ready}
		<div class="mt-4 grid gap-4" role="status">
			<span class="sr-only">Loading the summary</span>
			<div class="grid gap-4 @2xl:grid-cols-2 @5xl:grid-cols-4">
				{#each [0, 1, 2, 3] as index (index)}
					<div class="bg-card space-y-3 rounded-lg border p-4">
						{@render skeleton('h-4 w-20')}
						{@render skeleton('h-8 w-28')}
						{@render skeleton('h-2 w-full')}
					</div>
				{/each}
			</div>
			<div class="bg-card space-y-3 rounded-lg border p-4">
				{@render skeleton('h-4 w-20')}
				{@render skeleton('h-9 w-full')}
			</div>
		</div>
	{:else}
		<div class="mt-4 grid gap-4">
			<div class="grid gap-4 @2xl:grid-cols-2 @5xl:grid-cols-4">
				<Panel title="Health" icon="icon-[lucide--heart-pulse]">
					<p class="flex items-center gap-2.5">
						<span class="{healthStyle[health.tone]} size-6 shrink-0" aria-hidden="true"></span>
						<span class="text-[28px] leading-8 font-semibold tracking-tight">{health.label}</span>
					</p>
					<p class="text-muted-foreground mt-1 text-xs">{healthDetail}</p>
					<div class="mt-auto pt-4">
						<div
							class="flex h-2 gap-0.5 overflow-hidden rounded-full"
							role="img"
							aria-label="{sums.online} of {rows.length} nodes online"
						>
							{#if sums.online > 0}
								<div
									class="h-full bg-green-600 dark:bg-green-500"
									style:width="{(sums.online / Math.max(1, rows.length)) * 100}%"
								></div>
							{/if}
							{#if rows.length > sums.online}
								<div class="h-full flex-1 bg-red-600 dark:bg-red-500"></div>
							{/if}
						</div>
					</div>
				</Panel>

				<Panel title="CPU" icon="icon-[lucide--cpu]">
					{#if sums.cpu}
						<p class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums">
							{floatToNDecimals(sums.cpu.percent, 1)}%
						</p>
						<p class="text-muted-foreground mt-1 text-xs">{cpuDetail}</p>
						<div class="mt-auto pt-4">{@render bar(sums.cpu.percent, 'CPU')}</div>
					{:else}
						{@render pending('CPU usage')}
					{/if}
				</Panel>

				<Panel title="Memory" icon="icon-[lucide--memory-stick]">
					{#if sums.memory}
						{@render usage(sums.memory, 'Memory')}
					{:else}
						{@render pending('memory usage')}
					{/if}
				</Panel>

				<Panel title="Storage" icon="icon-[lucide--database]">
					{#if sums.disk}
						{@render usage(sums.disk, 'Storage')}
					{:else}
						{@render pending('storage usage')}
					{/if}
				</Panel>
			</div>

			<Nodes {rows} {clustered} />

			<div class="grid gap-4 @3xl:grid-cols-2">
				<Panel title="Workloads" icon="icon-[lucide--boxes]">
					{#snippet aside()}
						{#if workloads?.length}
							<span
								><span class="text-foreground tabular-nums">{running}</span> of {guestTotal} Running</span
							>
						{/if}
					{/snippet}
					{#if !workloads}
						<div class="space-y-3" role="status">
							<span class="sr-only">Loading workloads</span>
							{#each [0, 1, 2] as index (index)}
								{@render skeleton('h-5 w-full')}
							{/each}
						</div>
					{:else if workloads.length === 0}
						<p class="text-muted-foreground text-sm">No workload services are enabled.</p>
					{:else}
						<ul class="divide-y text-[13px]">
							{#each workloads as workload (workload.label)}
								<li class="flex items-center gap-2.5 py-2.5 last:pb-0">
									<span class="{workload.icon} text-muted-foreground size-4 shrink-0"></span>
									<span>{workload.label}</span>
									<span class="text-muted-foreground ml-auto shrink-0 tabular-nums">
										<span class="text-foreground font-medium">{workload.running}</span>
										/ {workload.total}
									</span>
								</li>
							{/each}
						</ul>
					{/if}
				</Panel>

				<Protection
					loading={snapshot.protection === null}
					backups={snapshot.protection?.jobs ? protectionOf(snapshot.protection.jobs) : null}
					replication={clustered && snapshot.protection?.policies
						? replicationProtectionOf(snapshot.protection.policies, snapshot.nodes)
						: null}
					targets={snapshot.protection?.targets ?? null}
				/>
			</div>
		</div>
	{/if}
</div>
