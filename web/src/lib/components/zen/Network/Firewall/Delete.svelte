<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts" generics="T extends { id: number; name: string; enabled: boolean }">
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../Shares/shared';
	import { validationDetail } from './rules';

	type Options = { hostname: string; signal: AbortSignal };

	let {
		hostname,
		rules,
		summary,
		remove,
		removeMany,
		missing: missingCode,
		effect,
		warning = '',
		describeError,
		onClose,
		onDone
	}: {
		hostname: string;
		rules: T[];
		summary: (rule: T) => string;
		remove: (id: number, options: Options) => Promise<APIResponse>;
		removeMany: (ids: number[], options: Options) => Promise<APIResponse>;
		missing: string;
		effect: { one: string; many: string };
		warning?: string;
		describeError: (response: APIResponse, fallback: string) => string;
		onClose: () => void;
		onDone: (deleted: number[]) => void;
	} = $props();

	const lifetime = new AbortController();
	const chosen = untrack(() => rules.map((rule) => ({ ...rule })));
	const single = chosen.length === 1 ? chosen[0] : undefined;
	let deleting = $state(false);
	let failure = $state('');
	let detail = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (deleting) return;
		deleting = true;
		failure = '';
		detail = '';
		const fallback = single ? 'It couldn’t be deleted.' : 'They couldn’t be deleted.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = single
				? await remove(single.id, options)
				: await removeMany(
						chosen.map((rule) => rule.id),
						options
					);
			if (lifetime.signal.aborted) return;
			const missing = errorCode(response) === missingCode;
			if (response.status === 'success' || (single && missing)) {
				toast.success(single ? `${single.name} deleted` : `${chosen.length} rules deleted`, {
					position: 'bottom-center'
				});
				onDone(chosen.map((rule) => rule.id));
				onClose();
				return;
			}
			if (missing) {
				toast.error('Some of these rules no longer exist, so nothing was deleted.', {
					position: 'bottom-center'
				});
				onDone([]);
				onClose();
				return;
			}
			failure = describeError(response, fallback);
			detail = validationDetail(response);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = fallback;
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
					{single ? 'Delete Rule?' : `Delete ${chosen.length} Rules?`}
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
					<span class="text-foreground font-semibold break-all">{single.name}</span>
					will be removed from
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>.
					{single.enabled ? effect.one : 'It’s disabled, so the firewall doesn’t change.'}
				{:else}
					These rules will be removed from
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>.
					{effect.many}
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
						'aria-label': 'Rules to delete',
						tabindex: 0
					}}
				>
					<ul class="divide-y text-sm">
						{#each chosen as rule (rule.id)}
							<li class="flex min-w-0 items-center justify-between gap-3 px-3 py-2">
								<span class="truncate font-medium">{rule.name}</span>
								<span class="text-muted-foreground shrink-0 text-xs">{summary(rule)}</span>
							</li>
						{/each}
					</ul>
				</ScrollArea>
			{/if}
			{#if warning}
				<p
					class="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm"
					role="note"
				>
					<span
						class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					{warning}
				</p>
			{/if}
			{#if failure}
				<div class="space-y-2" role="alert">
					<p class="text-destructive text-sm break-words">{failure}</p>
					{#if detail}
						<ScrollArea
							class="rounded-md border"
							fade
							scrollbarYClasses="hidden"
							viewportProps={{
								class: 'max-h-32',
								role: 'region',
								'aria-label': 'PF output',
								tabindex: 0
							}}
						>
							<pre class="p-2 font-mono text-xs break-words whitespace-pre-wrap">{detail}</pre>
						</ScrollArea>
					{/if}
				</div>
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
					{single ? 'Delete Rule' : `Delete ${chosen.length} Rules`}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
