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
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { GuestAddress } from './summary';

	let {
		name,
		addresses,
		onClose
	}: { name: string; addresses: GuestAddress[]; onClose: () => void } = $props();
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[min(36rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--network] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Addresses — {name}</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					Addresses the guest agent reports for {name}.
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
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<ul class="divide-y">
				{#each addresses as entry, index (index)}
					<li class="grid min-w-0 gap-1 px-4 py-3">
						<p class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
							<span class="font-medium">{entry.name}</span>
							{#if entry.network}
								<span class="text-muted-foreground text-xs">{entry.network}</span>
							{/if}
							{#if entry.mac}
								<span class="text-muted-foreground ml-auto font-mono text-xs">{entry.mac}</span>
							{/if}
						</p>
						{#each entry.ips as ip (ip)}
							<p class="font-mono text-xs leading-5 break-all">{ip}</p>
						{/each}
						{#each entry.local as ip (ip)}
							<p class="flex min-w-0 items-baseline gap-2 text-xs leading-5">
								<span class="text-muted-foreground font-mono break-all">{ip}</span>
								<span class="text-muted-foreground shrink-0">Link-Local</span>
							</p>
						{/each}
					</li>
				{/each}
			</ul>
		</ScrollArea>
	</Dialog.Content>
</Dialog.Root>
