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
	import type { StaticRouteSuggestion } from '$lib/types/network/route';

	let {
		rule,
		suggestions,
		onPick,
		onClose
	}: {
		rule: string;
		suggestions: StaticRouteSuggestion[];
		onPick: (suggestion: StaticRouteSuggestion) => void;
		onClose: () => void;
	} = $props();

	function nextHop(suggestion: StaticRouteSuggestion): string {
		if (suggestion.nextHopMode === 'interface') return suggestion.interface;
		return suggestion.gatewayZone
			? `${suggestion.gateway}%${suggestion.gatewayZone}`
			: suggestion.gateway;
	}
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[mdi--routes] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Return Routes — {rule}</span>
				</Dialog.Title>
				<Dialog.Description class="text-left text-sm">
					Pick the route to add. Each one leads back to part of the rule’s source.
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
			viewportProps={{
				class: 'min-h-0 flex-1 overscroll-contain',
				role: 'region',
				'aria-label': 'Return routes',
				tabindex: 0
			}}
		>
			<ul class="space-y-2 p-3">
				{#each suggestions as suggestion, index (index)}
					<li>
						<button
							type="button"
							class="hover:bg-muted/40 focus-visible:ring-ring grid w-full min-w-0 cursor-pointer gap-1 rounded-md border px-3 py-2 text-left focus-visible:ring-2 focus-visible:outline-none"
							onclick={() => onPick(suggestion)}
						>
							<span class="flex min-w-0 items-baseline gap-2">
								<span class="truncate font-mono text-sm font-medium">{suggestion.destination}</span>
								<span class="text-muted-foreground shrink-0 text-xs">FIB {suggestion.fib}</span>
							</span>
							<span class="text-muted-foreground flex min-w-0 items-baseline gap-2 text-xs">
								<span class="shrink-0">Via</span>
								<span class="truncate font-mono">{nextHop(suggestion)}</span>
							</span>
						</button>
					</li>
				{/each}
			</ul>
		</ScrollArea>
	</Dialog.Content>
</Dialog.Root>
