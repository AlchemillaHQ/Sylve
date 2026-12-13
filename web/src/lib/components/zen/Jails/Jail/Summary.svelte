<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getJailGuestInfo, getJailLogs, getStats } from '$lib/api/jail/jail';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Chart from '$lib/components/zen/Dashboard/Chart.svelte';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { Jail, JailGuestInfo } from '$lib/types/jail/jail';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { floatToNDecimals } from '$lib/utils/numbers';
	import { format } from 'date-fns';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { fade } from 'svelte/transition';
	import Addresses from '../../VMs/VM/Addresses.svelte';
	import type { Range } from '../../VMs/VM/cache';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import Log from '../../VMs/VM/Log.svelte';
	import { isRunning, networkLabels, rootPool, TYPES } from '../jails';
	import { summaryMemory, type Snapshot } from './cache';
	import { getJailPage } from './context';
	import Edit from './Edit.svelte';
	import { jailAddresses, traffic } from './summary';

	const PLOT = 80;
	const HOUR = 60 * 60 * 1000;
	const RANGES: { value: Range; label: string; short: string; span: number }[] = [
		{ value: 'minutely', label: 'Last Hour', short: '1 Hour', span: HOUR },
		{ value: 'hourly', label: 'Last 24 Hours', short: '24 Hours', span: 24 * HOUR },
		{ value: 'daily', label: 'Last 30 Days', short: '30 Days', span: 30 * 24 * HOUR }
	];

	const page = getJailPage();
	const { hostname, ctId } = page;
	const lifetime = new AbortController();
	const memory = summaryMemory(hostname, ctId);
	const generations: Record<Range, number> = { minutely: 0, hourly: 0, daily: 0 };

	let range = $state<Range>(memory.range);
	let snapshots = $state.raw<Partial<Record<Range, Snapshot>>>(memory.snapshots);
	let failed = $state.raw<Partial<Record<Range, boolean>>>({});
	let guest = $state.raw<JailGuestInfo | null>(memory.guest);
	let guestSilent = $state(false);
	let guestLoading = $state(false);
	let editing = $state(false);
	let viewingLog = $state(false);
	let viewingAddresses = $state(false);
	let guestGeneration = 0;
	let previous: Snapshot | null = null;

	let jail = $derived(page.jail);
	let live = $derived(page.live);
	let motion = $derived(prefersReducedMotion.current ? 0 : 200);
	let running = $derived(isRunning(live ?? undefined));
	let limited = $derived(Boolean(jail?.resourceLimits));
	let guestWanted = $derived(jail?.type === 'freebsd' && running);
	let guestPending = $derived(guestWanted && !guest && !guestSilent);
	let showGuest = $derived(guestWanted && (guest !== null || guestPending));
	let canEdit = $derived(allowed('Guest.Config.Options', `/jail/${ctId}`));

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
			points: period.points.map((point) => ({ date: point.date, value: point.memoryUsage }))
		}
	]);

	let addresses = $derived(jail && guest ? jailAddresses(guest, jail) : []);
	let shownAddresses = $derived(addresses.filter((entry) => entry.ips.length > 0).slice(0, 3));
	let moreAddresses = $derived(
		addresses.length > shownAddresses.length ||
			addresses.some((entry) => entry.ips.length > 1 || entry.local.length > 0)
	);
	let moved = $derived(guest ? traffic(guest) : null);

	async function loadStep(step: Range) {
		const current = ++generations[step];
		try {
			const result = await asResult(getStats(ctId, step, { hostname, signal: lifetime.signal }));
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

	async function loadGuest() {
		if (!guestWanted || guestLoading) return;
		const current = ++guestGeneration;
		guestLoading = true;
		try {
			const result = await asResult(getJailGuestInfo(ctId, { hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== guestGeneration) return;
			if (isAPIResponse(result) || !result.available || !result.osInfo) {
				guestSilent = true;
			} else {
				guest = result;
				guestSilent = false;
			}
		} catch (error) {
			if (lifetime.signal.aborted || current !== guestGeneration) return;
			if (!isRequestCancellation(error)) guestSilent = true;
		} finally {
			if (!lifetime.signal.aborted && current === guestGeneration) {
				guestLoading = false;
				memory.guest = guest;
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
		() => guestWanted,
		(wanted) => {
			guestGeneration++;
			guestLoading = false;
			guestSilent = false;
			if (wanted) {
				void loadGuest();
			} else if (jail) {
				guest = null;
				memory.guest = null;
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
	const guestTimer = useInterval(15_000, {
		callback: () => {
			if (storage.visible && !storage.idle) void loadGuest();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (!visible || idle) return;
			void loadStep('minutely');
			if (range !== 'minutely') void loadStep(range);
			void loadGuest();
		},
		{ lazy: true }
	);

	onMount(() => {
		const toolbar = page.setToolbar(rangePicker);
		const refresh = page.onRefresh(() =>
			Promise.all([
				loadStep('minutely'),
				range === 'minutely' ? undefined : loadStep(range),
				loadGuest()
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
		guestTimer.pause();
	});

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}

	function percent(value: number): string {
		return `${floatToNDecimals(value, 1)}%`;
	}

	function when(value: string | null | undefined, fallback: string): string {
		const parsed = value ? Date.parse(value) : NaN;
		return Number.isFinite(parsed) && parsed > 0 ? format(parsed, 'MMM d, yyyy, HH:mm') : fallback;
	}

	function cpuLimit(target: Jail): string {
		return limited && target.cores ? count(target.cores, 'Core', 'Cores') : 'No Limit';
	}

	function memoryLimit(target: Jail): number {
		return limited && target.memory > 0 ? target.memory : 0;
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

{#snippet idle()}
	<p class="text-muted-foreground text-xl leading-8 font-semibold tracking-tight">
		{live?.state === 'UNKNOWN' ? 'State Unknown' : 'Not Running'}
	</p>
{/snippet}

{#snippet trend(series: typeof cpuSeries, floor: number)}
	{#if displayed}
		<div
			class="mt-auto pt-4 transition-opacity duration-200 {switching ? 'opacity-40' : ''}"
			aria-busy={switching}
			in:fade={{ duration: motion }}
		>
			<Chart
				{series}
				format={percent}
				start={period.start}
				end={period.end}
				{floor}
				limit={100}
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

{#if jail && live}
	{@const ceiling = memoryLimit(jail)}
	{@const nics = networkLabels(jail)}
	<div class="grid gap-4">
		<div class="grid gap-4 @2xl:grid-cols-2">
			<Panel title="CPU" icon="icon-[lucide--cpu]">
				{#snippet aside()}{cpuLimit(jail)}{/snippet}
				{#if running && live.pcpu !== null}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums"
						in:fade={{ duration: motion }}
					>
						{percent(live.pcpu)}
					</p>
				{:else}
					{@render idle()}
				{/if}
				<p class="text-muted-foreground mt-1 text-xs">
					{#if limited && jail.cores}
						{running ? 'Of its' : 'Up to'} {count(jail.cores, 'core', 'cores')}
					{:else}
						{running ? 'Of all the host’s cores' : 'Can use all the host’s cores'}
					{/if}
				</p>
				{@render trend(cpuSeries, 5)}
			</Panel>

			<Panel title="Memory" icon="icon-[lucide--memory-stick]">
				{#snippet aside()}{ceiling ? `${formatBytesBinary(ceiling)} Limit` : 'No Limit'}{/snippet}
				{#if running && live.memory !== null}
					<div in:fade={{ duration: motion }}>
						<p class="flex flex-wrap items-baseline gap-x-2 gap-y-1">
							<span
								class="text-[28px] leading-8 font-semibold tracking-tight whitespace-nowrap tabular-nums"
							>
								{formatBytesBinary(live.memory, { fallback: '0 B' })}
							</span>
							{#if ceiling}
								<span class="text-muted-foreground text-sm whitespace-nowrap tabular-nums">
									of {formatBytesBinary(ceiling)}
								</span>
							{/if}
						</p>
						<p class="text-muted-foreground mt-1 text-xs tabular-nums">
							{ceiling
								? `${percent(Math.min(100, (live.memory / ceiling) * 100))} Used`
								: 'Resident memory'}
						</p>
					</div>
				{:else}
					{@render idle()}
					<p class="text-muted-foreground mt-1 text-xs tabular-nums">
						{ceiling ? `Up to ${formatBytesBinary(ceiling)}` : 'Can use all the host’s memory'}
					</p>
				{/if}
				{@render trend(memorySeries, ceiling ? 5 : 1)}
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
							blocked={canEdit ? '' : 'You can’t edit this jail'}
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
					<Fact label="Type" value={TYPES[jail.type] ?? jail.type} />
					<Fact
						label="Hostname"
						value={jail.hostname || 'Based on Name'}
						muted={!jail.hostname}
						mono={Boolean(jail.hostname)}
					/>
					<Fact label="Pool" value={rootPool(jail) || '—'} />
					<Fact label="Network" value={nics.join(' · ') || 'None'} muted={!nics.length} />
					<Fact
						label="Start at Boot"
						value={jail.startAtBoot
							? jail.startOrder
								? `Yes · Order ${jail.startOrder}`
								: 'Yes'
							: 'No'}
					/>
					<Fact label="Created" value={when(jail.createdAt, '—')} class="tabular-nums" />
					<Fact label="Last Started" value={when(jail.startedAt, 'Never')} class="tabular-nums" />
					<Fact label="Last Stopped" value={when(jail.stoppedAt, 'Never')} class="tabular-nums" />
					<Fact
						label="Description"
						value={jail.description?.trim() || 'None'}
						muted={!jail.description?.trim()}
						class="col-span-full whitespace-pre-wrap"
					/>
				</dl>
			</Panel>

			{#if showGuest}
				<Panel title="Guest" icon="icon-[lucide--box]" divided>
					{#snippet aside()}
						{#if guest}
							<div class="flex">
								<Button
									variant="outline"
									size="icon"
									class="text-foreground size-7"
									disabled={guestLoading}
									onclick={() => void loadGuest()}
									aria-label="Read the guest information again"
								>
									<span
										class="icon-[lucide--refresh-cw] size-3.5"
										class:animate-spin={guestLoading}
										aria-hidden="true"
									></span>
								</Button>
							</div>
						{/if}
					{/snippet}
					{#if guest?.osInfo}
						<div in:fade={{ duration: motion }}>
							<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
								<Fact
									label="System"
									value={[guest.osInfo.name, guest.osInfo.version].filter(Boolean).join(' ') ||
										'Unknown'}
									class="col-span-full"
								/>
								<Fact label="Host Kernel" value={guest.osInfo.kernelRelease || '—'} mono />
								<Fact label="Architecture" value={guest.osInfo.architecture || '—'} mono />
								<Fact label="Addresses" class="col-span-full">
									<div class="grid min-w-0 gap-2">
										{#if guest.networkMode === 'disabled'}
											<span class="text-muted-foreground">Networking Off</span>
										{:else}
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
										{/if}
									</div>
								</Fact>
								{#if moved}
									<Fact
										label="Traffic Since Start"
										value="In {formatBytesBinary(moved.received, {
											fallback: '0 B'
										})} · Out {formatBytesBinary(moved.sent, { fallback: '0 B' })}"
										class="col-span-full tabular-nums"
									/>
								{/if}
							</dl>
							{#if guestSilent}
								<p class="text-muted-foreground mt-3 text-xs">
									The jail stopped answering. This is its last report.
								</p>
							{/if}
						</div>
					{:else}
						<div class="grid gap-4" role="status">
							<span class="sr-only">Reading the guest information</span>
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
		<Edit {hostname} {jail} onClose={() => (editing = false)} onSaved={() => void page.refresh()} />
	{/if}

	{#if viewingLog}
		<Log
			name={jail.name}
			description="The last 512 lines of the jail’s console output, updated every few seconds."
			read={(signal) => getJailLogs(ctId, { hostname, signal })}
			onClose={() => (viewingLog = false)}
		/>
	{/if}

	{#if viewingAddresses && guest}
		<Addresses name={jail.name} {addresses} onClose={() => (viewingAddresses = false)} />
	{/if}
{:else}
	<div class="grid gap-4" role="status">
		<span class="sr-only">Loading the jail</span>
		<div class="grid gap-4 @2xl:grid-cols-2">
			{#each [['CPU', 'icon-[lucide--cpu]'], ['Memory', 'icon-[lucide--memory-stick]']] as [title, icon] (title)}
				<Panel {title} {icon}>
					{@render bar('h-8 w-28')}
					{@render bar('mt-1 h-4 w-36')}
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
