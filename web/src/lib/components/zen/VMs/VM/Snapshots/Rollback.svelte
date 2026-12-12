<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { rollbackVMSnapshot } from '$lib/api/vm/snapshots';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { VMSnapshot } from '$lib/types/vm/snapshots';
	import { DomainState, type VM } from '$lib/types/vm/vm';
	import { isAPIResponse } from '$lib/utils/http';
	import { format } from 'date-fns';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { snapshotProblem, warningText, type Loss } from './snapshots';

	let {
		hostname,
		vm,
		snapshot,
		loss,
		onClose,
		onDone
	}: {
		hostname: string;
		vm: VM;
		snapshot: VMSnapshot;
		loss: Loss;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const SHOWN = 4;
	const owner = untrack(() => vm);
	const target = untrack(() => snapshot);
	const lost = untrack(() => loss);
	const running = owner.state === DomainState.DomainRunning;
	const fallback = `${owner.name} couldn’t be rolled back.`;
	const hidden = Math.max(0, lost.snapshots.length - SHOWN);
	const plural = (count: number, word: string) => `${count} ${word}${count === 1 ? '' : 's'}`;
	const anything = lost.snapshots.length + lost.backups + lost.others > 0;

	let working = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (working) return;
		working = true;
		failure = '';
		try {
			const result = await rollbackVMSnapshot(owner.rid, target.id, { hostname });
			if (closed) return;
			if (isAPIResponse(result)) {
				failure = snapshotProblem(result, fallback).message;
				return;
			}
			const notes = warningText(result.warnings);
			if (notes) {
				toast.warning(`${owner.name} rolled back to ${target.name}`, {
					position: 'bottom-center',
					description: notes
				});
			} else {
				toast.success(`${owner.name} rolled back to ${target.name}`, {
					position: 'bottom-center'
				});
			}
			onDone();
			onClose();
		} catch {
			if (!closed) failure = fallback;
		} finally {
			if (!closed) working = false;
		}
	}
</script>

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !working) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={working ? 'ignore' : 'close'}
		aria-busy={working}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span class="icon-[lucide--history] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Roll back to {target.name}?</span>
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={working}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={working}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				<span class="text-foreground text-sm font-semibold break-words">{owner.name}</span>’s disks
				and settings go back to how they were on {format(new Date(target.createdAt), 'PPp')}.
				{#if running}
					It’s running, so it’s stopped first and started again afterwards.
				{/if}
			</AlertDialog.Description>
			{#if anything}
				<div class="rounded-md border p-3 text-sm">
					<p class="font-medium">Deleted for good</p>
					<ul class="text-muted-foreground mt-1 space-y-0.5">
						{#each lost.snapshots.slice(0, SHOWN) as entry (entry.id)}
							<li class="truncate">{entry.name}</li>
						{/each}
						{#if hidden > 0}
							<li>{plural(hidden, 'more snapshot')}</li>
						{/if}
						{#if lost.backups > 0}
							<li>{plural(lost.backups, 'backup snapshot')} of its disks</li>
						{/if}
						{#if lost.others > 0}
							<li>{plural(lost.others, 'other ZFS snapshot')} of its disks</li>
						{/if}
					</ul>
				</div>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={working} onclick={() => void confirm()}>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Rolling Back…
				{:else}
					Roll Back
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
