<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setNetworkInheritance } from '$lib/api/jail/jail';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { networkProblem } from './network';

	let {
		hostname,
		jail,
		ipv4,
		ipv6,
		onClose,
		onDone
	}: {
		hostname: string;
		jail: Jail;
		ipv4: boolean;
		ipv6: boolean;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const target = untrack(() => jail);
	const next = untrack(() => ({ ipv4, ipv6 }));
	const sharing = next.ipv4 || next.ipv6;
	const families = [next.ipv4 ? 'IPv4' : '', next.ipv6 ? 'IPv6' : ''].filter(Boolean).join(' and ');
	const removing = sharing && !(target.inheritIPv4 || target.inheritIPv6) ? target.networks : [];

	let busy = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (busy) return;
		busy = true;
		failure = '';
		const fallback = 'The host network setting couldn’t be changed.';
		try {
			const result = await setNetworkInheritance(target.ctId, next.ipv4, next.ipv6, { hostname });
			if (closed) return;
			if (isAPIResponse(result)) {
				failure = networkProblem(result, fallback).message;
				return;
			}
			toast.success(
				sharing
					? `${target.name} now shares the host’s ${families}`
					: `${target.name} no longer shares the host network`,
				{ position: 'bottom-center' }
			);
			onDone();
			onClose();
		} catch {
			if (!closed) failure = fallback;
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !busy) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
		aria-busy={busy}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--server] {removing.length
							? 'text-destructive'
							: 'text-zen-highlight-foreground'} size-5 shrink-0"
						aria-hidden="true"
					></span>
					{sharing ? 'Share the Host Network?' : 'Stop Sharing the Host Network?'}
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={busy}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={busy}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				{#if sharing}
					<span class="text-foreground font-semibold break-all">{target.name}</span> uses the
					{families} addresses of
					<span class="text-foreground font-semibold break-words">{hostname}</span> instead of its own
					network.
				{:else}
					<span class="text-foreground font-semibold break-all">{target.name}</span> stops using the
					addresses of
					<span class="text-foreground font-semibold break-words">{hostname}</span>. It has no
					network until you add one.
				{/if}
			</AlertDialog.Description>
			{#if removing.length}
				<div class="rounded-md border p-3 text-sm">
					<p class="font-medium">
						{removing.length === 1 ? 'This network is removed' : 'These networks are removed'}
					</p>
					<ul class="text-muted-foreground mt-1 list-inside list-disc">
						{#each removing as entry (entry.id)}
							<li class="break-all">{entry.name}</li>
						{/each}
					</ul>
				</div>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 gap-2 border-t p-4">
			<Button
				variant={removing.length ? 'destructive' : 'default'}
				class="gap-2"
				disabled={busy}
				onclick={confirm}
			>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Saving…
				{:else if failure}
					Try Again
				{:else if removing.length}
					Remove and Share
				{:else}
					{sharing ? 'Share' : 'Stop Sharing'}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
