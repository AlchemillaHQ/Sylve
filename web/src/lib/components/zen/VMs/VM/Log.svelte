<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval } from 'runed';
	import { onDestroy, tick } from 'svelte';

	let {
		name,
		description,
		read,
		onClose
	}: {
		name: string;
		description: string;
		read: (signal: AbortSignal) => Promise<{ logs: string } | APIResponse>;
		onClose: () => void;
	} = $props();

	const lifetime = new AbortController();
	let text = $state('');
	let failed = $state(false);
	let loaded = $state(false);
	let viewport = $state<HTMLPreElement | null>(null);
	let following = true;

	async function load() {
		try {
			const result = await asResult(read(lifetime.signal));
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				failed = true;
				return;
			}
			failed = false;
			const changed = result.logs !== text;
			text = result.logs;
			loaded = true;
			if (changed && following) {
				await tick();
				viewport?.scrollTo({ top: viewport.scrollHeight });
			}
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) failed = true;
		}
	}

	void load();
	const interval = useInterval(3_000, { callback: () => void load() });
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[min(40rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--scroll-text] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Log — {name}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-xs">
					{description}
				</Dialog.Description>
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
		{#if failed && !loaded}
			<p class="text-destructive p-4 text-sm" role="alert">The log couldn’t be read.</p>
		{:else if loaded && !text.trim()}
			<p class="text-muted-foreground p-4 text-sm">The log is empty.</p>
		{:else}
			<pre
				bind:this={viewport}
				onscroll={() => {
					if (viewport) {
						following = viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight < 24;
					}
				}}
				class="bg-muted/30 min-h-0 flex-1 overflow-auto p-4 font-mono text-xs leading-5 whitespace-pre-wrap break-all"
				aria-label="Log">{text || 'Loading…'}</pre>
		{/if}
	</Dialog.Content>
</Dialog.Root>
