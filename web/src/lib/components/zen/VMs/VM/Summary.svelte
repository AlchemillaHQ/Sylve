<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getQGAInfo, getStats, getVMLogs } from '$lib/api/vm/vm';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import Chart from '$lib/components/zen/Dashboard/Chart.svelte';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { DomainState, type QGAInfo, type VM, type VMStat } from '$lib/types/vm/vm';
	import {
		formatBitsPerSecondDecimal,
		formatBytesBinary,
		formatBytesPerSecondBinary
	} from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { floatToNDecimals } from '$lib/utils/numbers';
	import { format } from 'date-fns';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { fade } from 'svelte/transition';
	import { BOOT_ROMS } from '../Create/create';
	import { networkLabels, storageSummary, vcpus } from '../vms';
	import Addresses from './Addresses.svelte';
	import { summaryMemory, type Range, type Snapshot } from './cache';
	import { getVMPage } from './context';
	import Edit from './Edit.svelte';
	import EditButton from './EditButton.svelte';
	import Fact from './Fact.svelte';
	import Log from './Log.svelte';
	import { guestAddresses } from './summary';

	type Flow = { label: string; tone: string; value: number | null | undefined };

	const PLOT = 80;

	const HOUR = 60 * 60 * 1000;
	const MIB = 1024 * 1024;
	const RANGES: { value: Range; label: string; short: string; span: number }[] = [
		{ value: 'minutely', label: 'Last Hour', short: '1 Hour', span: HOUR },
		{ value: 'hourly', label: 'Last 24 Hours', short: '24 Hours', span: 24 * HOUR },
		{ value: 'daily', label: 'Last 30 Days', short: '30 Days', span: 30 * 24 * HOUR }
	];

	const page = getVMPage();
	const { hostname, rid } = page;
	const lifetime = new AbortController();
	const memory = summaryMemory(hostname, rid);
	const generations: Record<Range, number> = { minutely: 0, hourly: 0, daily: 0 };

	let range = $state<Range>(memory.range);
	let snapshots = $state.raw<Partial<Record<Range, Snapshot>>>(memory.snapshots);
	let failed = $state.raw<Partial<Record<Range, boolean>>>({});
	let agent = $state.raw<QGAInfo | null>(memory.agent);
	let agentSilent = $state(memory.agentSilent);
	let agentLoading = $state(false);
	let editing = $state(false);
	let viewingLog = $state(false);
	let viewingAddresses = $state(false);
	let agentGeneration = 0;
	let previous: Snapshot | null = null;

	let vm = $derived(page.vm);
	let motion = $derived(prefersReducedMotion.current ? 0 : 200);
	let running = $derived(vm?.state === DomainState.DomainRunning);
	let agentWanted = $derived(Boolean(vm?.qemuGuestAgent && running));
	let agentPending = $derived(agentWanted && !agent && !agentSilent);
	let showGuest = $derived(agentWanted && (agent !== null || agentPending));
	let canEdit = $derived(allowed('Guest.Config.Options', `/vm/${rid}`));
	let recent = $derived(snapshots.minutely ?? null);

	let latest = $derived.by(() => {
		if (!running) return null;
		const candidates: { point: VMStat; at: number }[] = [];
		const point = recent?.points.at(-1);
		if (recent && point) candidates.push({ point, at: recent.at });
		if (vm?.usage) candidates.push({ point: vm.usage, at: page.now });
		const fresh = candidates
			.filter((entry) => entry.at - Date.parse(entry.point.createdAt) <= 60_000)
			.sort((a, b) => Date.parse(b.point.createdAt) - Date.parse(a.point.createdAt));
		return fresh[0]?.point ?? null;
	});
	let sampling = $derived(running && !latest && !recent && !failed.minutely);

	let chosen = $derived(RANGES.find((entry) => entry.value === range) ?? RANGES[0]);
	let displayed = $derived.by(() => {
		const next = snapshots[range] ?? previous;
		previous = next;
		return next;
	});
	let switching = $derived(displayed !== null && displayed.step !== range);

	let period = $derived.by(() => {
		const span = RANGES.find((entry) => entry.value === (displayed?.step ?? range))?.span ?? HOUR;
		const end = displayed?.at ?? Date.now();
		const start = end - span;
		const points = (displayed?.points ?? [])
			.map((point) => ({ ...point, date: Date.parse(point.createdAt) }))
			.filter((point) => point.date >= start && point.date <= end);
		return { start, end, points };
	});

	let cpuSeries = $derived([
		{
			name: 'CPU',
			color: 'var(--zen-accent)',
			points: period.points.map((point) => ({ date: point.date, value: point.cpuUsage }))
		}
	]);

	let memorySeries = $derived([
		{
			name: 'Memory',
			color: 'var(--zen-accent)',
			points: period.points.map((point) => ({ date: point.date, value: point.memoryUsed * MIB }))
		}
	]);

	let diskSeries = $derived([
		{
			name: 'Read',
			color: 'var(--zen-accent)',
			points: measured('diskReadBytesPerSecond')
		},
		{
			name: 'Write',
			color: 'var(--zen-contrast)',
			points: measured('diskWriteBytesPerSecond')
		}
	]);

	let networkSeries = $derived([
		{
			name: 'In',
			color: 'var(--zen-accent)',
			points: measured('networkReceiveBytesPerSecond')
		},
		{
			name: 'Out',
			color: 'var(--zen-contrast)',
			points: measured('networkSendBytesPerSecond')
		}
	]);

	let enabledNics = $derived(vm?.networks.filter((entry) => entry.enable) ?? []);
	let slirpNics = $derived(enabledNics.filter((entry) => entry.switchType === 'slirp').length);

	let addresses = $derived(vm && agent ? guestAddresses(agent, vm) : []);
	let shownAddresses = $derived(addresses.filter((entry) => entry.ips.length > 0).slice(0, 3));
	let moreAddresses = $derived(
		addresses.length > shownAddresses.length ||
			addresses.some((entry) => entry.ips.length > 1 || entry.local.length > 0)
	);

	function measured(
		field:
			| 'diskReadBytesPerSecond'
			| 'diskWriteBytesPerSecond'
			| 'networkReceiveBytesPerSecond'
			| 'networkSendBytesPerSecond'
	) {
		return period.points.flatMap((point) => {
			const value = point[field];
			return typeof value === 'number' ? [{ date: point.date, value }] : [];
		});
	}

	async function loadStep(step: Range) {
		const current = ++generations[step];
		try {
			const result = await asResult(getStats(rid, step, { hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== generations[step]) return;
			if (isAPIResponse(result)) {
				failed = { ...failed, [step]: true };
				return;
			}
			snapshots = { ...snapshots, [step]: { step, points: result, at: Date.now() } };
			memory.snapshots = snapshots;
			if (failed[step]) failed = { ...failed, [step]: false };
		} catch (error) {
			if (lifetime.signal.aborted || current !== generations[step]) return;
			if (!isRequestCancellation(error)) failed = { ...failed, [step]: true };
		}
	}

	async function loadAgent() {
		if (!agentWanted || agentLoading) return;
		const current = ++agentGeneration;
		agentLoading = true;
		try {
			const result = await asResult(getQGAInfo(rid, { hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== agentGeneration) return;
			if (isAPIResponse(result)) {
				agentSilent = true;
			} else {
				agent = result;
				agentSilent = false;
			}
		} catch (error) {
			if (lifetime.signal.aborted || current !== agentGeneration) return;
			if (!isRequestCancellation(error)) agentSilent = true;
		} finally {
			if (!lifetime.signal.aborted && current === agentGeneration) {
				agentLoading = false;
				memory.agent = agent;
				memory.agentSilent = agentSilent;
			}
		}
	}

	void loadStep('minutely');
	if (memory.range !== 'minutely') void loadStep(memory.range);

	watch(
		() => range,
		(next) => {
			memory.range = next;
			void loadStep(next);
		},
		{ lazy: true }
	);

	watch(
		() => agentWanted,
		(wanted) => {
			agentGeneration++;
			agentLoading = false;
			if (wanted) {
				void loadAgent();
			} else if (vm) {
				agent = null;
				agentSilent = false;
				memory.agent = null;
				memory.agentSilent = false;
				viewingAddresses = false;
			}
		}
	);

	const recentTimer = useInterval(() => (storage.idle ? 60_000 : 15_000), {
		callback: () => {
			if (storage.visible) void loadStep('minutely');
		}
	});
	const rangeTimer = useInterval(60_000, {
		callback: () => {
			if (storage.visible && !storage.idle && range !== 'minutely') void loadStep(range);
		}
	});
	const agentTimer = useInterval(30_000, {
		callback: () => {
			if (storage.visible && !storage.idle) void loadAgent();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (!visible || idle) return;
			void loadStep('minutely');
			if (range !== 'minutely') void loadStep(range);
			void loadAgent();
		},
		{ lazy: true }
	);

	onMount(() => {
		const toolbar = page.setToolbar(rangePicker);
		const refresh = page.onRefresh(() =>
			Promise.all([
				loadStep('minutely'),
				range === 'minutely' ? undefined : loadStep(range),
				loadAgent()
			])
		);
		return () => {
			toolbar();
			refresh();
		};
	});

	onDestroy(() => {
		lifetime.abort();
		recentTimer.pause();
		rangeTimer.pause();
		agentTimer.pause();
	});

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}

	function percent(value: number): string {
		return `${floatToNDecimals(value, 1)}%`;
	}

	function storageLine(target: VM): string {
		const images = target.storages.filter((entry) => entry.type === 'image').length;
		const folders = target.storages.filter((entry) => entry.type === 'filesystem').length;
		const parts = [count(storageSummary(target).disks, 'Disk', 'Disks')];
		if (images) parts.push(count(images, 'Image', 'Images'));
		if (folders) parts.push(count(folders, 'Shared Folder', 'Shared Folders'));
		return parts.join(' · ');
	}

	function pools(target: VM): string {
		const names = new Set(
			target.storages
				.filter((entry) => (entry.type === 'zvol' || entry.type === 'raw') && entry.pool)
				.map((entry) => entry.pool)
		);
		return [...names].join(', ');
	}

	function consoleLine(target: VM): string {
		const parts: string[] = [];
		if (target.vncEnabled) parts.push(`VNC on ${target.vncPort}`);
		if (target.serial) parts.push('Serial');
		return parts.join(' · ') || 'None';
	}

	function agentLine(target: VM): string {
		if (!target.qemuGuestAgent) return 'Off';
		if (agentWanted && agentSilent && !agent) return 'On · Not Answering';
		return 'On';
	}

	function idleLabel(target: VM): string {
		return target.state === DomainState.DomainRunning ? 'No Recent Sample' : 'Not Running';
	}
</script>

{#snippet rangePicker()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<div
					class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
				>
					<button
						type="button"
						class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 @xl:px-3 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1"
						aria-label="Chart range: {chosen.label}"
						{...props}
					>
						<span class="icon-[lucide--clock] text-muted-foreground size-4" aria-hidden="true"
						></span>
						<span class="@xl:hidden">{chosen.short}</span>
						<span class="hidden @xl:inline">{chosen.label}</span>
						<span
							class="icon-[lucide--chevron-down] text-muted-foreground size-4"
							aria-hidden="true"
						></span>
					</button>
				</div>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="w-44">
			<DropdownMenu.RadioGroup bind:value={range}>
				{#each RANGES as entry (entry.value)}
					<DropdownMenu.RadioItem value={entry.value} class="cursor-pointer">
						{entry.label}
					</DropdownMenu.RadioItem>
				{/each}
			</DropdownMenu.RadioGroup>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet chartSkeleton()}
	<div class="mt-auto pt-4">
		{@render bar('h-[101px] w-full opacity-60')}
	</div>
{/snippet}

{#snippet idle(target: VM)}
	<p class="text-muted-foreground text-xl leading-8 font-semibold tracking-tight">
		{idleLabel(target)}
	</p>
{/snippet}

{#snippet trend(
	series: typeof cpuSeries,
	formatter: (value: number) => string,
	floor: number,
	limit: number
)}
	{#if displayed}
		<div
			class="mt-auto pt-4 transition-opacity duration-200 {switching ? 'opacity-40' : ''}"
			aria-busy={switching}
			in:fade={{ duration: motion }}
		>
			<Chart
				{series}
				format={formatter}
				start={period.start}
				end={period.end}
				{floor}
				{limit}
				height={PLOT}
			/>
		</div>
	{:else if failed[range]}
		<div
			class="text-muted-foreground mt-auto flex h-[101px] items-center justify-center pt-4 text-xs"
		>
			The history couldn’t be loaded
		</div>
	{:else}
		{@render chartSkeleton()}
	{/if}
{/snippet}

{#snippet flows(entries: Flow[], formatter: (value: number) => string)}
	{@const total = entries.every((entry) => typeof entry.value === 'number')
		? entries.reduce((sum, entry) => sum + (entry.value ?? 0), 0)
		: null}
	<div in:fade={{ duration: motion }}>
		<p class="text-[28px] leading-8 font-semibold tracking-tight whitespace-nowrap tabular-nums">
			{total === null ? '—' : formatter(total)}
		</p>
		<p class="text-muted-foreground mt-1 truncate text-xs tabular-nums">
			{#each entries as entry, index (entry.label)}
				{#if index > 0}<span class="mx-1.5" aria-hidden="true">·</span>{/if}<span
					class="{entry.tone} mr-1">{entry.label}</span
				>{typeof entry.value === 'number' ? formatter(entry.value) : '—'}
			{/each}
		</p>
	</div>
{/snippet}

{#snippet quiet(text: string)}
	<p class="text-muted-foreground text-xl leading-8 font-semibold tracking-tight">{text}</p>
{/snippet}

{#if vm}
	{@const disks = storageSummary(vm)}
	{@const nics = networkLabels(vm)}
	<div class="grid gap-4">
		<div class="grid gap-4 @2xl:grid-cols-2 @5xl:grid-cols-4">
			<Panel title="CPU" icon="icon-[lucide--cpu]">
				{#snippet aside()}{count(vcpus(vm), 'vCPU', 'vCPUs')}{/snippet}
				{#if latest}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums"
						in:fade={{ duration: motion }}
					>
						{percent(latest.cpuUsage)}
					</p>
				{:else if sampling}
					{@render bar('h-8 w-24')}
				{:else}
					{@render idle(vm)}
				{/if}
				<p class="text-muted-foreground mt-1 text-xs">
					{count(vm.cpuSockets, 'Socket', 'Sockets')} · {count(vm.cpuCores, 'Core', 'Cores')} · {count(
						vm.cpuThreads,
						'Thread',
						'Threads'
					)}
				</p>
				{@render trend(cpuSeries, percent, 5, 100)}
			</Panel>

			<Panel title="Memory" icon="icon-[lucide--memory-stick]">
				{#if latest}
					<div in:fade={{ duration: motion }}>
						<p class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
							<span
								class="text-[28px] leading-8 font-semibold tracking-tight whitespace-nowrap tabular-nums"
							>
								{formatBytesBinary(latest.memoryUsed * MIB)}
							</span>
							<span class="text-muted-foreground text-sm whitespace-nowrap tabular-nums">
								of {formatBytesBinary(vm.ram)}
							</span>
						</p>
						<p class="text-muted-foreground mt-1 text-xs tabular-nums">
							{percent(latest.memoryUsage)} Used
						</p>
					</div>
				{:else if sampling}
					{@render bar('h-8 w-32')}
					{@render bar('mt-1 h-4 w-20')}
				{:else}
					{@render idle(vm)}
					<p class="text-muted-foreground mt-1 text-xs tabular-nums">
						{formatBytesBinary(vm.ram)} Allocated
					</p>
				{/if}
				{@render trend(memorySeries, (value) => formatBytesBinary(value), vm.ram, vm.ram)}
			</Panel>

			<Panel title="Storage" icon="icon-[lucide--hard-drive]">
				{#snippet aside()}
					{disks.disks > 0 ? formatBytesBinary(disks.size) : ''}{pools(vm)
						? ` on ${pools(vm)}`
						: ''}
				{/snippet}
				{#if !running}
					{@render idle(vm)}
				{:else if disks.disks === 0}
					{@render quiet('No Disks')}
				{:else if latest}
					{@render flows(
						[
							{ label: 'Read', tone: 'text-zen-accent', value: latest.diskReadBytesPerSecond },
							{
								label: 'Write',
								tone: 'text-zen-contrast',
								value: latest.diskWriteBytesPerSecond
							}
						],
						formatBytesPerSecondBinary
					)}
				{:else if sampling}
					{@render bar('h-8 w-28')}
					{@render bar('mt-1 h-4 w-40')}
				{:else}
					{@render idle(vm)}
				{/if}
				{#if !running || disks.disks === 0 || (!latest && !sampling)}
					<p class="text-muted-foreground mt-1 truncate text-xs">{storageLine(vm)}</p>
				{/if}
				{@render trend(diskSeries, (value) => formatBytesPerSecondBinary(value), 1024, Infinity)}
			</Panel>

			<Panel title="Network" icon="icon-[lucide--network]">
				{#snippet aside()}
					<span class="flex items-center gap-1">
						{count(enabledNics.length, 'Interface', 'Interfaces')}
						{#if slirpNics > 0}
							<Tooltip.Root delayDuration={150}>
								<Tooltip.Trigger
									type="button"
									aria-label="About user-mode NICs"
									class="text-muted-foreground hover:text-foreground focus-visible:ring-ring -my-1 inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
								>
									<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
								</Tooltip.Trigger>
								<Tooltip.Content
									side="top"
									align="end"
									sideOffset={6}
									class="max-w-64 text-left leading-5"
								>
									User-mode (SLIRP) NICs have no host interface, so their traffic isn’t measured.
								</Tooltip.Content>
							</Tooltip.Root>
						{/if}
					</span>
				{/snippet}
				{#if !running}
					{@render idle(vm)}
				{:else if enabledNics.length === 0}
					{@render quiet('No Network')}
				{:else if slirpNics === enabledNics.length}
					{@render quiet('Not Measured')}
				{:else if latest}
					{@render flows(
						[
							{
								label: 'In',
								tone: 'text-zen-accent',
								value: latest.networkReceiveBytesPerSecond
							},
							{
								label: 'Out',
								tone: 'text-zen-contrast',
								value: latest.networkSendBytesPerSecond
							}
						],
						formatBitsPerSecondDecimal
					)}
				{:else if sampling}
					{@render bar('h-8 w-28')}
					{@render bar('mt-1 h-4 w-40')}
				{:else}
					{@render idle(vm)}
				{/if}
				{#if !running || enabledNics.length === 0 || slirpNics === enabledNics.length || (!latest && !sampling)}
					<p class="text-muted-foreground mt-1 truncate text-xs">
						{nics.map((nic) => nic.label + (nic.off ? ' (Off)' : '')).join(' · ') ||
							'No Interfaces'}
					</p>
				{/if}
				{@render trend(networkSeries, (value) => formatBitsPerSecondDecimal(value), 125, Infinity)}
			</Panel>
		</div>

		<div class="grid gap-4 {showGuest ? '@4xl:grid-cols-3' : ''}">
			<Panel
				title="Details"
				icon="icon-[lucide--info]"
				class={showGuest ? '@4xl:col-span-2' : ''}
				divided
			>
				{#snippet aside()}
					<div class="flex items-center gap-2">
						<EditButton
							blocked={canEdit ? '' : 'You can’t edit this VM'}
							onclick={() => (editing = true)}
						/>
						<Button
							variant="outline"
							size="sm"
							class="text-foreground h-7 gap-1.5"
							onclick={() => (viewingLog = true)}
						>
							<span class="icon-[lucide--scroll-text] size-3.5" aria-hidden="true"></span>
							View Log
						</Button>
					</div>
				{/snippet}
				<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @4xl:grid-cols-4">
					<Fact label="Firmware" value={BOOT_ROMS[vm.bootRom]?.label ?? vm.bootRom} />
					<Fact label="Console" value={consoleLine(vm)} />
					<Fact
						label="Start at Boot"
						value={vm.startAtBoot ? (vm.startOrder ? `Yes · Order ${vm.startOrder}` : 'Yes') : 'No'}
					/>
					<Fact label="Clock" value={vm.timeOffset === 'utc' ? 'UTC' : 'Local Time'} />
					<Fact label="TPM" value={vm.tpmEmulation ? 'On' : 'Off'} />
					<Fact label="Guest Agent" value={agentLine(vm)} />
					<Fact
						label="Created"
						value={format(Date.parse(vm.createdAt), 'MMM d, yyyy, HH:mm')}
						class="tabular-nums"
					/>
					<Fact
						label="Last Started"
						value={vm.startedAt ? format(Date.parse(vm.startedAt), 'MMM d, yyyy, HH:mm') : 'Never'}
						class="tabular-nums"
					/>
					<Fact
						label="Description"
						value={vm.description.trim() || 'None'}
						muted={!vm.description.trim()}
						class="col-span-full whitespace-pre-wrap"
					/>
				</dl>
			</Panel>

			{#if showGuest}
				<Panel title="Guest" icon="icon-[lucide--bot]" divided>
					{#snippet aside()}
						{#if agent}
							<div class="flex">
								<Button
									variant="outline"
									size="icon"
									class="text-foreground size-7"
									disabled={agentLoading}
									onclick={() => void loadAgent()}
									aria-label="Ask the guest agent again"
								>
									<span
										class="icon-[lucide--refresh-cw] size-3.5"
										class:animate-spin={agentLoading}
										aria-hidden="true"
									></span>
								</Button>
							</div>
						{/if}
					{/snippet}
					{#if agent}
						<div in:fade={{ duration: motion }}>
							<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
								<Fact
									label="System"
									value={agent.osInfo['pretty-name'] || agent.osInfo.name || 'Unknown'}
									class="col-span-full"
								/>
								<Fact label="Kernel" value={agent.osInfo['kernel-release'] || '—'} mono />
								<Fact label="Architecture" value={agent.osInfo.machine || '—'} mono />
								<Fact label="Addresses" class="col-span-full">
									<div class="grid min-w-0 gap-2">
										{#each shownAddresses as entry, index (index)}
											<div class="grid min-w-0">
												<p class="flex min-w-0 items-baseline gap-2">
													<span class="shrink-0 font-medium">{entry.name}</span>
													{#if entry.network}
														<span class="text-muted-foreground truncate text-xs"
															>{entry.network}</span
														>
													{/if}
												</p>
												<p class="flex min-w-0 items-baseline gap-1.5 text-xs leading-5">
													<span class="truncate font-mono">{entry.ips[0]}</span>
													{#if entry.ips.length > 1}
														<span class="text-muted-foreground shrink-0"
															>+{entry.ips.length - 1}</span
														>
													{/if}
												</p>
											</div>
										{:else}
											<span class="text-muted-foreground">None Reported</span>
										{/each}
										{#if moreAddresses}
											<Button
												variant="link"
												size="sm"
												class="text-zen-highlight-foreground h-auto justify-self-start p-0 text-xs"
												onclick={() => (viewingAddresses = true)}
											>
												Show All Addresses
											</Button>
										{/if}
									</div>
								</Fact>
							</dl>
							{#if agentSilent}
								<p class="text-muted-foreground mt-3 text-xs">
									The agent stopped answering. This is its last report.
								</p>
							{/if}
						</div>
					{:else}
						<div class="grid gap-4" role="status">
							<span class="sr-only">Asking the guest agent</span>
							{#each ['w-40', 'w-28', 'w-36'] as width (width)}
								<div class="grid gap-1.5">
									{@render bar('h-3 w-16')}
									{@render bar(`h-4 ${width}`)}
								</div>
							{/each}
						</div>
					{/if}
				</Panel>
			{/if}
		</div>
	</div>

	{#if editing}
		<Edit {hostname} {vm} onClose={() => (editing = false)} onSaved={() => void page.refresh()} />
	{/if}

	{#if viewingLog}
		<Log
			name={vm.name}
			description="The last 512 lines from bhyve, updated every few seconds."
			read={(signal) => getVMLogs(rid, { hostname, signal })}
			onClose={() => (viewingLog = false)}
		/>
	{/if}

	{#if viewingAddresses && agent}
		<Addresses name={vm.name} {addresses} onClose={() => (viewingAddresses = false)} />
	{/if}
{:else}
	<div class="grid gap-4" role="status">
		<span class="sr-only">Loading the VM</span>
		<div class="grid gap-4 @2xl:grid-cols-2 @5xl:grid-cols-4">
			{#each [['CPU', 'icon-[lucide--cpu]'], ['Memory', 'icon-[lucide--memory-stick]']] as [title, icon] (title)}
				<Panel {title} {icon}>
					{@render bar('h-8 w-28')}
					{@render bar('mt-1 h-4 w-36')}
					{@render chartSkeleton()}
				</Panel>
			{/each}
			{#each [['Storage', 'icon-[lucide--hard-drive]'], ['Network', 'icon-[lucide--network]']] as [title, icon] (title)}
				<Panel {title} {icon}>
					{@render bar('h-8 w-28')}
					{@render bar('mt-1 h-4 w-40')}
					{@render bar('mt-1 h-4 w-32')}
					{@render chartSkeleton()}
				</Panel>
			{/each}
		</div>
		<Panel title="Details" icon="icon-[lucide--info]" divided>
			<div class="grid grid-cols-2 gap-x-6 gap-y-4 @4xl:grid-cols-4">
				{#each [0, 1, 2, 3, 4, 5, 6, 7] as index (index)}
					<div class="grid gap-1.5">
						{@render bar('h-3 w-16')}
						{@render bar('h-4 w-28')}
					</div>
				{/each}
			</div>
		</Panel>
	</div>
{/if}
