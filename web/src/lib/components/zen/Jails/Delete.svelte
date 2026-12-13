<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteJail } from '$lib/api/jail/jail';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { parseGuestDeletionData } from '$lib/types/common';
	import type { Jail } from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { jailError, rootPool } from './jails';

	let {
		hostname,
		jail,
		running,
		onClose,
		onDone
	}: {
		hostname: string;
		jail: Jail;
		running: boolean;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const target = untrack(() => jail);
	const macs = target.networks.filter((network) => network.macId).length;
	const pool = rootPool(target);

	let deleteRoot = $state(false);
	let deleteMacs = $state(true);
	let busy = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (busy) return;
		busy = true;
		failure = '';
		const fallback = 'The jail couldn’t be deleted.';
		try {
			const response = await deleteJail(target.ctId, macs > 0 && deleteMacs, deleteRoot, hostname);
			if (closed) return;
			if (response.status === 'success') {
				const data = parseGuestDeletionData(response.data);
				const warned = data.warnings.length > 0 || response.message?.endsWith('_with_warnings');
				if (warned) {
					toast.warning(`${target.name} deleted, but cleanup was incomplete`, {
						position: 'bottom-center',
						duration: 8000
					});
				} else if (data.retainedDatasets.length) {
					toast.success(
						`${target.name} deleted; its files are kept at ${data.retainedDatasets.join(', ')}`,
						{ position: 'bottom-center', duration: 8000 }
					);
				} else {
					toast.success(`${target.name} deleted`, { position: 'bottom-center' });
				}
				onDone();
				onClose();
				return;
			}
			failure = jailError(response, fallback);
		} catch {
			if (!closed) failure = fallback;
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

{#snippet option(id: string, text: string, checked: boolean, set: (value: boolean) => void)}
	<div class="flex items-start gap-2">
		<Checkbox
			id="{id}-{target.ctId}"
			class="mt-0.5"
			{checked}
			disabled={busy}
			onCheckedChange={(value) => set(value === true)}
		/>
		<Label for="{id}-{target.ctId}" class="block leading-snug font-normal">{text}</Label>
	</div>
{/snippet}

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
					<span class="icon-[lucide--trash-2] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					Delete Jail?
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
				<span class="text-foreground font-semibold break-all">{target.name}</span>
				<span class="text-muted-foreground font-mono text-xs">({target.ctId})</span>
				is deleted from
				<span class="text-foreground font-semibold break-words">{hostname}</span>.{running
					? ' It’s running, so it’s stopped first.'
					: ''}
			</AlertDialog.Description>
			<div class="space-y-2 rounded-md border p-3 text-sm">
				{@render option(
					'root',
					pool ? `Delete its root filesystem on ${pool}` : 'Delete its root filesystem',
					deleteRoot,
					(value) => (deleteRoot = value)
				)}
				{#if macs}
					{@render option(
						'macs',
						macs === 1 ? 'Delete its MAC object' : `Delete its ${macs} MAC objects`,
						deleteMacs,
						(value) => (deleteMacs = value)
					)}
				{/if}
				{#if !deleteRoot}
					<p class="text-muted-foreground text-xs leading-5">
						A root filesystem you keep can become a new jail later, using an existing dataset as its
						base.
					</p>
				{/if}
			</div>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 gap-2 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={busy} onclick={confirm}>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Deleting…
				{:else if failure}
					Try Again
				{:else}
					Delete
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
