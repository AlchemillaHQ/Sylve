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
	import type { Tunable } from '$lib/types/system/tunables';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';

	let { tunable, onClose }: { tunable: Tunable; onClose: () => void } = $props();

	const shown = untrack(() => tunable);

	async function copy() {
		try {
			await navigator.clipboard.writeText(shown.value);
			toast.success('Copied the value', { position: 'bottom-center' });
		} catch {
			toast.error('The value couldn’t be copied.', { position: 'bottom-center' });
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
		class="flex max-h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[mdi--tune-variant] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 font-mono break-all">{shown.name}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-xs">
					{shown.type} · {shown.value.length.toLocaleString()}
					{shown.value.length === 1 ? 'character' : 'characters'}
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
		<div class="min-h-0 flex-1 overflow-auto p-4">
			<pre
				class="bg-muted/30 rounded-md border p-3 font-mono text-xs leading-5 break-all whitespace-pre-wrap">{shown.value}</pre>
		</div>
		<div class="flex shrink-0 justify-end border-t p-4">
			<Button variant="outline" class="gap-2" onclick={() => void copy()}>
				<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
				Copy
			</Button>
		</div>
	</Dialog.Content>
</Dialog.Root>
