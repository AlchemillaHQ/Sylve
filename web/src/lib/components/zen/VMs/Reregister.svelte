<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { reinitializeVMConfig } from '$lib/api/vm/vm';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { requestError } from './vms';

	let {
		hostname,
		vm,
		onClose,
		onDone
	}: { hostname: string; vm: VM; onClose: () => void; onDone: () => void } = $props();

	const target = untrack(() => vm);
	let busy = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (busy) return;
		busy = true;
		failure = '';
		try {
			const response = await reinitializeVMConfig(target.rid, hostname);
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`${target.name} re-registered; it hasn’t been started`, {
					position: 'bottom-center'
				});
				onDone();
				onClose();
				return;
			}
			failure = requestError(response, 'It couldn’t be re-registered.');
		} catch {
			if (!closed) failure = 'It couldn’t be re-registered.';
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
						class="icon-[lucide--file-cog] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Re-register {target.name}?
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
				Libvirt has no definition for this VM. Sylve rebuilds it from the VM’s saved settings. Its
				disks, UEFI variables and TPM state are kept, and it isn’t started.
			</AlertDialog.Description>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button class="gap-2" disabled={busy} onclick={confirm}>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Re-registering…
				{:else if failure}
					Try Again
				{:else}
					Re-register
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
