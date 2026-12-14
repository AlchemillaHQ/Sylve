<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getContainerImageInfo, getContainerLogs, getStats } from '$lib/api/container/container';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Chart from '$lib/components/zen/Dashboard/Chart.svelte';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { containerTitle, type ContainerImageInfo } from '$lib/types/container/container';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { floatToNDecimals } from '$lib/utils/numbers';
	import { format } from 'date-fns';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { fade } from 'svelte/transition';
	import type { Range } from '../../VMs/VM/cache';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import Log from '../../VMs/VM/Log.svelte';
	import { editBlock, imageParts, isRunning, networkLabel } from '../containers';
	import { RESTARTS } from '../Create/create';
	import { summaryMemory, type Snapshot } from './cache';
	import { getContainerPage } from './context';
	import General from './General.svelte';

	const PLOT = 80;
	const HOUR = 60 * 60 * 1000;
	const RANGES: { value: Range; label: string; short: string; span: number }[] = [
		{ value: 'minutely', label: 'Last Hour', short: '1 Hour', span: HOUR },
		{ value: 'hourly', label: 'Last 24 Hours', short: '24 Hours', span: 24 * HOUR },
		{ value: 'daily', label: 'Last 30 Days', short: '30 Days', span: 30 * 24 * HOUR }
	];

	const page = getContainerPage();
	const { hostname, ocId } = page;
	const lifetime = new AbortController();
	const memory = summaryMemory(hostname, ocId);
	const generations: Record<Range, number> = { minutely: 0, hourly: 0, daily: 0 };

	let range = $state<Range>(memory.range);
	let snapshots = $state.raw<Partial<Record<Range, Snapshot>>>(memory.snapshots);
	let failed = $state.raw<Partial<Record<Range, boolean>>>({});
	let image = $state.raw<{ runtimeId: string; info: ContainerImageInfo } | null>(memory.image);
	let imageFailed = $state(false);
	let editing = $state(false);
	let viewingLog = $state(false);
	let imageGeneration = 0;
	let previous: Snapshot | null = null;

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live);
	let motion = $derived(prefersReducedMotion.current ? 0 : 200);
	let running = $derived(item ? isRunning(item) : false);
	let runtimeId = $derived(container?.runtimeId ?? '');
	let info = $derived(image && image.runtimeId === runtimeId ? image.info : null);
	let canEdit = $derived(allowed('Guest.Config.Options', `/container/${ocId}`));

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

	async function loadStep(step: Range) {
		const current = ++generations[step];
		try {
			const result = await asResult(getStats(ocId, step, { hostname, signal: lifetime.signal }));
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

	async function loadImage(id: string) {
		if (!id) return;
		const current = ++imageGeneration;
		imageFailed = false;
		try {
			const result = await asResult(
				getContainerImageInfo(ocId, { hostname, signal: lifetime.signal })
			);
			if (lifetime.signal.aborted || current !== imageGeneration) return;
			if (isAPIResponse(result)) {
				imageFailed = true;
				return;
			}
			image = { runtimeId: id, info: result };
			memory.image = image;
		} catch (error) {
			if (lifetime.signal.aborted || current !== imageGeneration) return;
			if (!isRequestCancellation(error)) imageFailed = true;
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
		() => runtimeId,
		(id) => {
			if (id && image?.runtimeId !== id) void loadImage(id);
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

	onMount(() => {
		const toolbar = page.setToolbar(rangePicker);
		const refresh = page.onRefresh(() =>
			Promise.all([
				loadStep('minutely'),
				range === 'minutely' ? undefined : loadStep(range),
				loadImage(runtimeId)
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

	function short(value: string): string {
		return value.replace(/^sha256:/, '').slice(0, 12);
	}

	async function readLogs(signal: AbortSignal) {
		const result = await getContainerLogs(ocId, { hostname, signal });
		return isAPIResponse(result) ? result : { logs: result };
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
		{item?.state === 'creating' ? 'Being Created' : 'Not Running'}
	</p>
{/snippet}

{#snippet trend(series: typeof cpuSeries)}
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
				floor={5}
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

{#if container && item && live}
	{@const parts = imageParts(container.image)}
	{@const at = running ? container.runtime?.startedAt : container.runtime?.finishedAt}
	{@const address = (live.ips[0] || container.ip).split('/')[0]}
	{@const ports = container.ports.map(
		(port) =>
			`${port.hostIp ? `${port.hostIp}:` : ''}${port.hostPort} → ${port.containerPort}${port.protocol === 'udp' ? '/udp' : ''}`
	)}
	<div class="grid gap-4">
		<div class="grid gap-4 @2xl:grid-cols-2">
			<Panel title="CPU" icon="icon-[lucide--cpu]">
				{#snippet aside()}{container.cores
						? count(container.cores, 'Core', 'Cores')
						: 'No Limit'}{/snippet}
				{#if running && live.cpu !== null}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums"
						in:fade={{ duration: motion }}
					>
						{percent(live.cpu)}
					</p>
				{:else}
					{@render idle()}
				{/if}
				<p class="text-muted-foreground mt-1 text-xs">
					{#if container.cores}
						{running ? 'Of its' : 'Up to'} {count(container.cores, 'core', 'cores')}
					{:else}
						{running ? 'Of all the host’s cores' : 'Can use all the host’s cores'}
					{/if}
				</p>
				{@render trend(cpuSeries)}
			</Panel>

			<Panel title="Memory" icon="icon-[lucide--memory-stick]">
				{#snippet aside()}{container.memory
						? `${formatBytesBinary(container.memory)} Limit`
						: 'No Limit'}{/snippet}
				{#if running && live.memory !== null}
					<p
						class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums"
						in:fade={{ duration: motion }}
					>
						{percent(live.memory)}
					</p>
				{:else}
					{@render idle()}
				{/if}
				<p class="text-muted-foreground mt-1 text-xs">
					{#if container.memory}
						{running ? 'Of its' : 'Up to'} {formatBytesBinary(container.memory)}
					{:else}
						{running ? 'Of the host’s memory' : 'Can use all the host’s memory'}
					{/if}
				</p>
				{@render trend(memorySeries)}
			</Panel>
		</div>

		<div class="grid gap-4 @4xl:grid-cols-3">
			<Panel title="Details" icon="icon-[lucide--info]" class="@4xl:col-span-2" divided>
				{#snippet aside()}
					<div class="flex items-center gap-2">
						<EditButton blocked={editBlock(item, live, canEdit)} onclick={() => (editing = true)} />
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
					<Fact label="Name" value={container.name} mono />
					<Fact label="Image">
						<span class="block truncate" title={container.image}>{parts.name}</span>
					</Fact>
					<Fact
						label="Image OS"
						value={container.os === 'freebsd'
							? 'FreeBSD'
							: container.os === 'linux'
								? 'Linux'
								: 'Auto'}
					/>
					<Fact label="Pool" value={container.pool} />
					<Fact label="Network">
						{networkLabel(item)}
						{#if address && container.network}
							<span class="text-muted-foreground font-mono text-xs">{address}</span>
						{/if}
					</Fact>
					<Fact label="Published Ports" value={ports.join(', ') || 'None'} muted={!ports.length} />
					{#if container.stack}
						<Fact label="Stack" value={container.stackTitle || container.stack} />
					{/if}
					<Fact
						label="Start at Boot"
						value={container.startAtBoot
							? container.startOrder
								? `Yes · Order ${container.startOrder}`
								: 'Yes'
							: 'No'}
					/>
					<Fact
						label="Restart Policy"
						value={RESTARTS.find((entry) => entry.value === container.restart)?.label ??
							container.restart}
					/>
					<Fact
						label={running ? 'Started' : 'Stopped'}
						value={when(at, at ? 'Never' : '—')}
						class="tabular-nums"
					/>
					<Fact
						label="Description"
						value={container.description.trim() || 'None'}
						muted={!container.description.trim()}
						class="col-span-full whitespace-pre-wrap"
					/>
				</dl>
			</Panel>

			<Panel title="Image" icon="icon-[lucide--layers]" divided>
				{#if info}
					<div in:fade={{ duration: motion }}>
						<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
							<Fact label="Title" value={info.title || parts.name} class="col-span-full" />
							<Fact label="Version" value={info.version || '—'} muted={!info.version} />
							<Fact label="Size" value={formatBytesBinary(info.size, { fallback: '0 B' })} />
							<Fact label="Image ID" value={short(info.id) || '—'} mono />
							<Fact label="Digest" value={short(info.digest) || '—'} mono />
							{#if info.url}
								<Fact label="Homepage" class="col-span-full">
									<a
										href={info.url}
										target="_blank"
										rel="noopener noreferrer"
										class="text-zen-highlight-foreground block truncate underline-offset-4 hover:underline"
										>{info.url}</a
									>
								</Fact>
							{/if}
							<Fact
								label="Exposed Ports"
								value={info.exposedPorts.join(', ') || 'None'}
								muted={!info.exposedPorts.length}
								mono={info.exposedPorts.length > 0}
							/>
							<Fact
								label="Volumes"
								value={info.volumes.join(', ') || 'None'}
								muted={!info.volumes.length}
								mono={info.volumes.length > 0}
							/>
						</dl>
						{#if container.updateDigest}
							<p class="text-zen-highlight-foreground mt-3 flex items-center gap-1.5 text-xs">
								<span class="icon-[lucide--circle-arrow-up] size-3.5" aria-hidden="true"></span>
								A newer build of this image is available.
							</p>
						{/if}
					</div>
				{:else if imageFailed || !runtimeId}
					<p class="text-muted-foreground text-sm">
						{runtimeId
							? 'The image details couldn’t be read.'
							: 'The image details appear once the container is created.'}
					</p>
				{:else}
					<div class="grid gap-4" role="status">
						<span class="sr-only">Reading the image details</span>
						{#each ['w-40', 'w-28', 'w-36'] as width (width)}
							<div class="grid gap-1.5">
								{@render bar('h-3 w-16')}
								{@render bar(`h-4 ${width}`)}
							</div>
						{/each}
					</div>
				{/if}
			</Panel>
		</div>
	</div>

	{#if editing}
		<General
			{hostname}
			{container}
			{running}
			onClose={() => (editing = false)}
			onSaved={() => void page.refresh()}
		/>
	{/if}

	{#if viewingLog}
		<Log
			name={containerTitle(container)}
			description="The last 500 lines of the container’s output, updated every few seconds."
			read={readLogs}
			onClose={() => (viewingLog = false)}
		/>
	{/if}
{:else}
	<div class="grid gap-4" role="status">
		<span class="sr-only">Loading the container</span>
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
