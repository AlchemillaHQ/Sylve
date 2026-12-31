<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getReplicationEvent, getReplicationEventProgress } from '$lib/api/cluster/replication';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Progress } from '$lib/components/ui/progress/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationEvent, ReplicationEventProgress } from '$lib/types/cluster/replication';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { nodeName } from '../replication.svelte';
	import {
		busy,
		duration,
		isMove,
		outcomes,
		problem,
		statusOf,
		typeLabel,
		when,
		type EventRow
	} from './events.svelte';
	import { informative, messageText, reasonText } from '../text.svelte';

	let {
		row,
		policy,
		guest,
		from,
		to,
		node,
		nodes,
		onClose,
		onFinished
	}: {
		row: EventRow;
		policy: string;
		guest: string;
		from: string;
		to: string;
		node: string;
		nodes: ClusterNode[];
		onClose: () => void;
		onFinished: () => void;
	} = $props();

	const initial = untrack(() => row);
	const local = initial.scope !== 'transition';
	let progress = $state.raw<ReplicationEventProgress | null>(null);
	let full = $state.raw<ReplicationEvent | null>(null);
	let failure = $state('');
	let loaded = $state(false);
	let now = $state(Date.now());
	let closed = false;

	let event = $derived(progress?.event ?? full ?? row);
	let status = $derived(statusOf(event));
	let results = $derived(outcomes(event));
	let percent = $derived.by((): number | null => {
		if (!progress) return null;
		if (event.status === 'success') return 100;
		if (progress.progressPercent !== null && progress.progressPercent !== undefined) {
			return Math.max(0, Math.min(100, progress.progressPercent));
		}
		const { movedBytes, totalBytes } = progress;
		return movedBytes && totalBytes
			? Math.max(0, Math.min(100, (movedBytes / totalBytes) * 100))
			: null;
	});

	async function load() {
		const before = busy(event);
		try {
			let latest: ReplicationEvent;
			if (local) {
				const result = await getReplicationEventProgress(initial.id, initial.node || undefined);
				if (closed) return;
				progress = result;
				latest = result.event;
			} else {
				latest = await getReplicationEvent(initial.id, 'transition', initial.node || undefined);
				if (closed) return;
				full = latest;
			}
			failure = '';
			if (before && !busy(latest)) onFinished();
		} catch (error) {
			if (!closed)
				failure = error instanceof Error ? error.message : 'The event couldn’t be loaded';
		} finally {
			if (!closed) loaded = true;
		}
	}

	void load();
	const timer = setInterval(() => {
		now = Date.now();
		if (storage.visible && busy(event)) void load();
	}, 2000);
	onDestroy(() => {
		closed = true;
		clearInterval(timer);
	});

	async function copy(text: string, log: boolean) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(log ? 'Log copied' : 'Error copied', { position: 'bottom-center' });
		} catch {
			toast.error(log ? 'The log couldn’t be copied' : 'The error couldn’t be copied', {
				position: 'bottom-center'
			});
		}
	}
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-base leading-6">
					<span class="flex items-baseline gap-2.5">
						<span
							class="{isMove(event)
								? 'icon-[mdi--swap-horizontal-bold]'
								: 'icon-[mdi--sync]'} text-zen-highlight-foreground size-5 shrink-0 self-center"
							aria-hidden="true"
						></span>
						{typeLabel(event)}
						<span class="text-muted-foreground font-mono text-sm font-normal">#{event.id}</span>
					</span>
					<span class="flex items-baseline gap-2 text-sm font-normal">
						<span class="flex self-center"><Dot tone={status.tone} busy={status.busy} /></span>
						{status.label}
					</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">Details of this replication event.</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-4 p-4 text-sm">
				{#if failure}
					<p class="text-destructive break-words" role="alert">{failure}</p>
				{/if}
				<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
					<Fact label="Policy" value={policy} />
					<Fact label="Guest" value={guest} />
					<Fact label="From" value={from} />
					{#if results.length}
						<Fact label="To" class={results.some((entry) => !entry.ok) ? 'sm:col-span-2' : ''}>
							<ul class="space-y-1">
								{#each results as entry (entry.nodeId)}
									<li class="flex min-w-0 items-baseline gap-2">
										<Dot tone={entry.ok ? 'good' : 'danger'} />
										<span class="shrink-0">{nodeName(nodes, entry.nodeId)}</span>
										<span
											class="min-w-0 text-xs break-words {entry.ok
												? 'text-muted-foreground'
												: 'text-destructive'}">{entry.detail}</span
										>
									</li>
								{/each}
							</ul>
						</Fact>
					{:else}
						<Fact label="To" value={to} />
					{/if}
					<Fact label="Recorded On" value={node} />
					<Fact label="Started" value={when(event.startedAt)} />
					<Fact label={event.completedAt || !busy(event) ? 'Finished' : 'Running For'}>
						{#if event.completedAt}
							{when(event.completedAt)}
							<span class="text-muted-foreground">· {duration(event)}</span>
						{:else if busy(event)}
							{duration(event, now)}
						{:else}
							<span class="text-muted-foreground">Not recorded</span>
						{/if}
					</Fact>
					{#if informative(event.message)}
						<Fact label="What Happened" value={messageText(event.message)} />
					{/if}
				</dl>

				{#if local && (busy(event) || progress?.movedBytes)}
					<section class="space-y-2 rounded-md border px-3 py-2.5" aria-label="Transfer">
						<div class="flex flex-wrap items-baseline justify-between gap-2">
							<span class="font-medium">Transfer</span>
							<span class="text-muted-foreground text-xs tabular-nums">
								{progress?.movedBytes ? formatBytesBinary(progress.movedBytes) : 'Starting…'}
								{#if progress?.totalBytes}
									of about {formatBytesBinary(progress.totalBytes)}
								{/if}
								{#if percent !== null}
									· {Math.round(percent)}%
								{/if}
							</span>
						</div>
						<Progress value={percent ?? 0} max={100} class="h-2" />
					</section>
				{/if}

				{#if event.error}
					<section
						class="space-y-2 rounded-md border border-red-500/30 bg-red-500/5 px-3 py-2.5"
						aria-label="Error"
					>
						<div class="flex items-start justify-between gap-3">
							<p class="text-destructive font-medium break-words">
								{results.some((entry) => !entry.ok)
									? reasonText(event.error)
									: problem(event, nodes)}
							</p>
							<Button
								variant="outline"
								size="sm"
								class="h-7 shrink-0 gap-1.5 text-xs"
								onclick={() => void copy(event.error, false)}
							>
								<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>Copy
							</Button>
						</div>
						<details class="text-muted-foreground text-xs">
							<summary class="cursor-pointer select-none">Technical Details</summary>
							<p class="mt-1 font-mono break-all">{event.error}</p>
						</details>
					</section>
				{/if}

				<section class="overflow-hidden rounded-md border" aria-label="Log">
					<div class="flex items-center justify-between gap-3 border-b px-3 py-1.5">
						<span class="font-medium">Log</span>
						<Button
							variant="ghost"
							size="sm"
							class="h-7 gap-1.5 text-xs"
							disabled={!event.output}
							onclick={() => void copy(event.output, true)}
						>
							<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>Copy
						</Button>
					</div>
					{#if !loaded}
						<div class="space-y-1.5 p-3" role="status">
							<span class="sr-only">Loading the log</span>
							<span class="bg-muted block h-3 w-3/4 animate-pulse rounded" aria-hidden="true"
							></span>
							<span class="bg-muted block h-3 w-1/2 animate-pulse rounded" aria-hidden="true"
							></span>
						</div>
					{:else}
						<pre
							class="bg-muted/30 m-0 max-h-72 overflow-auto p-3 font-mono text-xs break-all whitespace-pre-wrap">{event.output ||
								'Nothing was logged.'}</pre>
					{/if}
				</section>
			</div>
		</ScrollArea>
	</Dialog.Content>
</Dialog.Root>
