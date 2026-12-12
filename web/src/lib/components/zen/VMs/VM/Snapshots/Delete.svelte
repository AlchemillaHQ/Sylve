<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteVMSnapshot } from '$lib/api/vm/snapshots';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { VMSnapshot } from '$lib/types/vm/snapshots';
	import type { VM } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { snapshotProblem } from './snapshots';

	let {
		hostname,
		vm,
		snapshot,
		size,
		onClose,
		onDone
	}: {
		hostname: string;
		vm: VM;
		snapshot: VMSnapshot;
		size: number | null;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const owner = untrack(() => vm);
	const target = untrack(() => snapshot);
	const freed = untrack(() => size);
	const fallback = `${target.name} couldn’t be deleted.`;

	let working = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (working) return;
		working = true;
		failure = '';
		try {
			const response = await deleteVMSnapshot(owner.rid, target.id, { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`${target.name} deleted`, { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			failure = snapshotProblem(response, fallback).message;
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
					<span class="icon-[lucide--trash-2] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Delete {target.name}?</span>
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
				You can’t roll back to it anymore.
				<span class="text-foreground text-sm font-semibold break-words">{owner.name}</span>
				itself doesn’t change{#if freed}, and about {formatBytesBinary(freed)} is freed{/if}.
			</AlertDialog.Description>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={working} onclick={() => void confirm()}>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Deleting…
				{:else}
					Delete
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
