<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { isRequestCancellation, type NodeAPIDataRequestOptions } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode, pendingApply, requestError } from './iscsi';

	type Item = { id: number; name: string; detail?: string };

	let {
		hostname,
		kind,
		items,
		remove,
		onClose,
		onDone
	}: {
		hostname: string;
		kind: 'target' | 'initiator';
		items: Item[];
		remove: (id: number, options: NodeAPIDataRequestOptions) => Promise<APIResponse>;
		onClose: () => void;
		onDone: (deleted: number[]) => void;
	} = $props();

	const lifetime = new AbortController();
	const chosen = untrack(() => items.map((item) => ({ ...item })));
	const single = chosen.length === 1 ? chosen[0] : undefined;
	const noun = untrack(() => (kind === 'target' ? 'Target' : 'Initiator'));
	let deleting = $state(false);
	let failures = $state<{ id: number; name: string; reason: string }[]>([]);
	let remaining = $state(chosen.map((item) => item.id));

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (deleting) return;
		deleting = true;
		failures = [];
		const deleted: number[] = [];
		const failed: { id: number; name: string; reason: string }[] = [];
		let pending = false;
		for (const item of chosen.filter((entry) => remaining.includes(entry.id))) {
			try {
				const response = await remove(item.id, { hostname, signal: lifetime.signal });
				if (lifetime.signal.aborted) return;
				if (response.status === 'success') {
					deleted.push(item.id);
					pending ||= pendingApply(response);
				} else if (['target_not_found', 'initiator_not_found'].includes(errorCode(response))) {
					deleted.push(item.id);
				} else {
					failed.push({
						id: item.id,
						name: item.name,
						reason: requestError(response, 'It couldn’t be deleted.')
					});
				}
			} catch (error) {
				if (lifetime.signal.aborted || isRequestCancellation(error)) return;
				failed.push({ id: item.id, name: item.name, reason: 'It couldn’t be deleted.' });
			}
		}
		remaining = remaining.filter((id) => !deleted.includes(id));
		failures = failed;
		deleting = false;
		if (deleted.length) onDone(deleted);
		if (pending) {
			toast.warning('Deleted, but the iSCSI service couldn’t apply the change yet.', {
				position: 'bottom-center'
			});
		} else if (deleted.length) {
			toast.success(single ? `${single.name} deleted` : `${deleted.length} ${kind}s deleted`, {
				position: 'bottom-center'
			});
		}
		if (failed.length === 0) onClose();
	}
</script>

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !deleting) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={deleting ? 'ignore' : 'close'}
		aria-busy={deleting}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span class="icon-[lucide--trash-2] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					{single ? `Delete ${noun}?` : `Delete ${chosen.length} ${noun}s?`}
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={deleting}>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						disabled={deleting}
					>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				{#if single}
					<span class="text-foreground font-mono text-sm font-semibold break-all"
						>{single.name}</span
					>
					{kind === 'target'
						? 'will no longer be shared from'
						: 'will be disconnected and removed from'}
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>.
					{kind === 'target'
						? 'Its volumes and their data are kept.'
						: 'The remote target and its data aren’t affected.'}
				{:else}
					{kind === 'target'
						? 'These targets will no longer be shared from'
						: 'These initiators will be disconnected and removed from'}
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>.
					{kind === 'target'
						? 'Their volumes and data are kept.'
						: 'The remote targets and their data aren’t affected.'}
				{/if}
			</AlertDialog.Description>
			{#if !single}
				<ScrollArea
					class="rounded-md border"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{
						class: 'max-h-40 overscroll-contain',
						role: 'region',
						'aria-label': `${noun}s to delete`,
						tabindex: 0
					}}
				>
					<ul class="divide-y text-sm">
						{#each chosen as item (item.id)}
							<li class="flex min-w-0 items-center justify-between gap-3 px-3 py-2">
								<span class="truncate font-mono font-medium">{item.name}</span>
								{#if item.detail}
									<span class="text-muted-foreground truncate text-xs">{item.detail}</span>
								{/if}
							</li>
						{/each}
					</ul>
				</ScrollArea>
			{/if}
			{#if failures.length}
				<div class="text-destructive space-y-1 text-sm" role="alert">
					<p class="font-medium">
						{failures.length === 1
							? `${failures[0].name} couldn’t be deleted.`
							: `${failures.length} ${kind}s couldn’t be deleted.`}
					</p>
					<ul class="list-disc space-y-0.5 pl-5 break-words">
						{#each failures as failure (failure.id)}
							<li>
								{failures.length === 1 ? failure.reason : `${failure.name}: ${failure.reason}`}
							</li>
						{/each}
					</ul>
				</div>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={deleting} onclick={confirm}>
				{#if deleting}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Deleting…
				{:else if failures.length}
					Try Again
				{:else}
					{single ? `Delete ${noun}` : `Delete ${chosen.length} ${noun}s`}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
