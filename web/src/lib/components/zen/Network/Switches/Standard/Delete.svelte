<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteSwitch } from '$lib/api/network/switch';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { StandardSwitch } from '$lib/types/network/switch';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import { requestError } from './standard';

	let {
		hostname,
		sw,
		connected,
		onClose,
		onDone
	}: {
		hostname: string;
		sw: StandardSwitch;
		connected: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const lifetime = new AbortController();
	const { id, name, bridgeName, ports } = untrack(() => sw);
	const via = untrack(() => connected);
	let deleting = $state(false);
	let failure = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (deleting) return;
		deleting = true;
		failure = '';
		try {
			const response = await deleteSwitch(id, { hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			const code = errorCode(response);
			if (response.status === 'success' || code === 'standard_switch_not_found') {
				toast.success(`${name} deleted`, { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			if (code.startsWith('standard_switch_in_use_by_')) {
				toast.error(`${name} is in use now, so it wasn’t deleted.`, {
					position: 'bottom-center'
				});
				onDone();
				onClose();
				return;
			}
			failure = requestError(response, 'It couldn’t be deleted.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = 'It couldn’t be deleted.';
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
					Delete Switch?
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
				<span class="text-foreground font-mono text-sm font-semibold break-all">{name}</span>
				will be removed from
				<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>, and its
				bridge <span class="text-foreground font-mono text-sm break-all">{bridgeName}</span> with
				its host addresses goes away.
				{#if ports.length}
					{ports.length === 1 ? 'Its port is' : 'Its ports are'} released, but the addresses
					{ports.length === 1 ? 'it' : 'they'} had before joining aren’t restored.
				{/if}
			</AlertDialog.Description>
			{#if via}
				<p
					class="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm"
					role="note"
				>
					<span
						class="icon-[lucide--plug-zap] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					You’re connected to Sylve through this switch ({via}), so you’ll lose the connection.
				</p>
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
					Delete Switch
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
