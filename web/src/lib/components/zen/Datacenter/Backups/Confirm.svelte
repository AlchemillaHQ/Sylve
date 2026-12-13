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
	import { onDestroy, type Snippet } from 'svelte';
	import type { Outcome } from './shared';

	let {
		title,
		icon,
		action,
		busy,
		destructive = false,
		onConfirm,
		onClose,
		children
	}: {
		title: string;
		icon: string;
		action: string;
		busy: string;
		destructive?: boolean;
		onConfirm: () => Promise<Outcome>;
		onClose: () => void;
		children: Snippet;
	} = $props();

	let working = $state(false);
	let failure = $state('');
	let detail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (working) return;
		working = true;
		failure = '';
		detail = '';
		try {
			const outcome = await onConfirm();
			if (closed) return;
			if (!outcome.error) {
				onClose();
				return;
			}
			failure = outcome.error;
			detail = outcome.detail ?? '';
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
					<span
						class="{icon} {destructive
							? 'text-destructive'
							: 'text-zen-highlight-foreground'} size-5 shrink-0"
						aria-hidden="true"
					></span>
					{title}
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
			<AlertDialog.Description
				class="text-muted-foreground w-full space-y-3 text-left text-sm leading-relaxed text-pretty break-words"
			>
				{@render children()}
			</AlertDialog.Description>
			{#if failure}
				<div class="space-y-2" role="alert">
					<p class="text-destructive text-sm break-words">{failure}</p>
					{#if detail}
						<details class="text-muted-foreground text-xs">
							<summary class="cursor-pointer select-none">Technical Details</summary>
							<p class="mt-1 font-mono break-all">{detail}</p>
						</details>
					{/if}
				</div>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button
				variant={destructive ? 'destructive' : 'default'}
				class="gap-2"
				disabled={working}
				onclick={confirm}
			>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					{busy}
				{:else if failure}
					Try Again
				{:else}
					{action}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
