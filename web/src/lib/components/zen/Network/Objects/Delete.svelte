<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		bulkDeleteNetworkObjectsResult,
		deleteNetworkObjectResult
	} from '$lib/api/network/object';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../Shares/shared';
	import { requestError, typeChoice } from './objects';

	let {
		hostname,
		items,
		onClose,
		onDone
	}: {
		hostname: string;
		items: NetworkObject[];
		onClose: () => void;
		onDone: (deleted: number[]) => void;
	} = $props();

	const lifetime = new AbortController();
	const chosen = untrack(() => items.map(({ id, name, type }) => ({ id, name, type })));
	const ids = chosen.map((item) => item.id);
	const single = chosen.length === 1 ? chosen[0] : undefined;
	let deleting = $state(false);
	let failure = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (deleting) return;
		deleting = true;
		failure = '';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = single
				? await deleteNetworkObjectResult(single.id, options)
				: await bulkDeleteNetworkObjectsResult(ids, options);
			if (lifetime.signal.aborted) return;
			const code = errorCode(response);
			if (response.status === 'success' || (single && code === 'network_object_not_found')) {
				onDone(ids);
				toast.success(single ? `${single.name} deleted` : `${ids.length} objects deleted`, {
					position: 'bottom-center'
				});
				onClose();
				return;
			}
			if (code === 'network_object_not_found' || code === 'network_object_in_use') {
				onDone([]);
				toast.error(
					code === 'network_object_not_found'
						? 'Some of them no longer exist, so none were deleted.'
						: single
							? `${single.name} is in use now, so it wasn’t deleted.`
							: 'One of them is in use now, so none were deleted.',
					{ position: 'bottom-center' }
				);
				onClose();
				return;
			}
			failure = requestError(
				response,
				single ? 'It couldn’t be deleted.' : 'They couldn’t be deleted.'
			);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = single ? 'It couldn’t be deleted.' : 'They couldn’t be deleted.';
		} finally {
			if (!lifetime.signal.aborted) deleting = false;
		}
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
					{single ? 'Delete Object?' : `Delete ${chosen.length} Objects?`}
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
					will be deleted from
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>. Nothing
					uses it.
				{:else}
					These objects will be deleted from
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>. Nothing
					uses them.
				{/if}
			</AlertDialog.Description>
			{#if !single}
				<ScrollArea
					class="rounded-md border"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{
						class: 'max-h-40',
						role: 'region',
						'aria-label': 'Objects to delete',
						tabindex: 0
					}}
				>
					<ul class="divide-y text-sm">
						{#each chosen as item (item.id)}
							<li class="flex min-w-0 items-center justify-between gap-3 px-3 py-2">
								<span class="truncate font-mono font-medium">{item.name}</span>
								<span class="text-muted-foreground shrink-0 text-xs"
									>{typeChoice(item.type).label}</span
								>
							</li>
						{/each}
					</ul>
				</ScrollArea>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={deleting} onclick={confirm}>
				{#if deleting}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Deleting…
				{:else if failure}
					Try Again
				{:else}
					{single ? 'Delete Object' : `Delete ${chosen.length} Objects`}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
