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
	import type { Snippet } from 'svelte';

	let {
		title,
		icon,
		description,
		saving,
		changed,
		error = '',
		detail = '',
		locked = false,
		readonly = false,
		destructive = false,
		size = 'sm:max-w-lg',
		action = 'Save Changes',
		busy = 'Saving…',
		onSubmit,
		onClose,
		children
	}: {
		title: string;
		icon: string;
		description: string;
		saving: boolean;
		changed: boolean;
		error?: string;
		detail?: string;
		locked?: boolean;
		readonly?: boolean;
		destructive?: boolean;
		size?: string;
		action?: string;
		busy?: string;
		onSubmit: () => void;
		onClose: () => void;
		children: Snippet;
	} = $props();
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving && !locked) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 {size}"
		showCloseButton={false}
		escapeKeydownBehavior={saving || locked ? 'ignore' : 'close'}
		aria-busy={saving}
	>
		<form
			class="flex min-h-0 flex-1 flex-col"
			novalidate
			onsubmit={(event) => {
				event.preventDefault();
				onSubmit();
			}}
		>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span class="{icon} text-zen-highlight-foreground size-5 shrink-0" aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">{title}</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">{description}</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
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
				<div class="space-y-4 p-4">{@render children()}</div>
			</ScrollArea>
			{#if error}
				<div class="shrink-0 space-y-2 border-t px-4 py-3" role="alert">
					<p class="text-destructive text-sm break-words">{error}</p>
					{#if detail}
						<details class="text-muted-foreground text-xs">
							<summary class="cursor-pointer select-none">Technical Details</summary>
							<p class="mt-1 font-mono break-all">{detail}</p>
						</details>
					{/if}
				</div>
			{/if}
			{#if !readonly}
				<div class="flex shrink-0 items-center justify-end gap-3 border-t p-4">
					<Button
						type="submit"
						variant={destructive ? 'destructive' : 'default'}
						class="h-9 gap-2"
						disabled={saving || !changed}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							{busy}
						{:else}
							{action}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
