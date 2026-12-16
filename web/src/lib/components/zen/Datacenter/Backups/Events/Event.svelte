<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getBackupEventProgress } from '$lib/api/cluster/backups';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Progress } from '$lib/components/ui/progress/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { BackupEventProgress, BackupJob } from '$lib/types/cluster/backups';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import Dot from '../Dot.svelte';
	import {
		actionLabel,
		active,
		duration,
		jobName,
		reason,
		restorePoint,
		statusOf,
		subject,
		when,
		type EventRow
	} from './events';

	let {
		row,
		job,
		target,
		node,
		clustered,
		onClose,
		onFinished
	}: {
		row: EventRow;
		job: BackupJob | undefined;
		target: string;
		node: string;
		clustered: boolean;
		onClose: () => void;
		onFinished: () => void;
	} = $props();

	const initial = untrack(() => row);
	let progress = $state.raw<BackupEventProgress | null>(null);
	let failure = $state('');
	let now = $state(Date.now());
	let closed = false;

	let event = $derived(progress?.event ?? initial);
	let finalizing = $derived(progress?.phase === 'finalizing' && active(event.status));
	let status = $derived(
		finalizing
			? { tone: 'warning' as const, label: 'Finalizing', busy: true }
			: statusOf(event.status)
	);
	let source = $derived(subject(event, job));
	let point = $derived(restorePoint(event));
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
		const before = event.status;
		try {
			const result = await getBackupEventProgress(initial.id, initial.node);
			if (closed) return;
			progress = result;
			failure = '';
			if (active(before) && !active(result.event.status)) onFinished();
		} catch (error) {
			if (!closed)
				failure = error instanceof Error ? error.message : 'The event couldn’t be loaded';
		}
	}

	void load();
	const timer = setInterval(() => {
		now = Date.now();
		if (storage.visible && active(event.status)) void load();
	}, 2000);
	onDestroy(() => {
		closed = true;
		clearInterval(timer);
	});

	async function copy(text: string, what: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(`${what} copied`, { position: 'bottom-center' });
		} catch {
			toast.error(`The ${what.toLowerCase()} couldn’t be copied`, { position: 'bottom-center' });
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
							class="{event.mode === 'restore'
								? 'icon-[mdi--backup-restore]'
								: 'icon-[mdi--cloud-upload-outline]'} text-zen-highlight-foreground size-5 shrink-0 self-center"
							aria-hidden="true"
						></span>
						{actionLabel(event)}
						<span class="text-muted-foreground font-mono text-sm font-normal">#{event.id}</span>
					</span>
					<span class="flex items-baseline gap-2 text-sm font-normal">
						<span class="flex self-center"><Dot tone={status.tone} busy={status.busy} /></span>
						{status.label}
					</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">Details of this backup event.</Dialog.Description>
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
					<Fact
						label={source.kind === 'jail'
							? 'Jail'
							: source.kind === 'vm'
								? 'VM'
								: source.kind === 'container'
									? 'Container'
									: 'Dataset'}
					>
						{#if source.name}
							{source.name}
							<span class="text-muted-foreground font-mono text-xs">{source.id}</span>
						{:else}
							<span class="font-mono text-xs break-all">{source.id}</span>
						{/if}
					</Fact>
					<Fact label="Job" value={jobName(event, job)} muted={!job} />
					<Fact label="Target" value={target} />
					{#if clustered}
						<Fact label="Node" value={node} />
					{/if}
					<Fact label="Started" value={when(event.startedAt)} />
					<Fact label={event.completedAt ? 'Finished' : 'Running For'}>
						{#if event.completedAt}
							{when(event.completedAt)}
							<span class="text-muted-foreground">· {duration(event)}</span>
						{:else}
							{duration(event, now)}
						{/if}
					</Fact>
					{#if point}
						<Fact label="Restore Point" value={point} />
					{/if}
				</dl>
				<dl class="grid gap-3 rounded-md border px-3 py-2.5">
					<Fact label="From" value={event.sourceDataset || '—'} mono />
					<Fact label="To" value={event.targetEndpoint || '—'} mono />
				</dl>

				{#if active(event.status) || progress?.movedBytes}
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
						{#if finalizing}
							<p class="text-muted-foreground text-xs">
								The transfer is done. Sylve is checking and saving the backup.
							</p>
						{/if}
					</section>
				{/if}

				{#if event.error}
					<section
						class="space-y-2 rounded-md border border-red-500/30 bg-red-500/5 px-3 py-2.5"
						aria-label="Error"
					>
						<div class="flex items-start justify-between gap-3">
							<p class="text-destructive font-medium break-words">{reason(event.error)}</p>
							<Button
								variant="outline"
								size="sm"
								class="h-7 shrink-0 gap-1.5 text-xs"
								onclick={() => void copy(event.error, 'Error')}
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
							onclick={() => void copy(event.output, 'Log')}
						>
							<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>Copy
						</Button>
					</div>
					{#if progress === null && !failure}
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
