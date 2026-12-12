<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storageDelete } from '$lib/api/vm/storage';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import type { VM, VMStorage } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { isDisk, storageProblem } from './storage';

	let {
		hostname,
		vm,
		storage,
		onClose,
		onDone
	}: {
		hostname: string;
		vm: VM;
		storage: VMStorage;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const device = untrack(() => storage);
	const disk = isDisk(device);
	const name = device.name || 'this device';

	let purge = $state(false);
	let working = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm() {
		if (working) return;
		working = true;
		failure = '';
		try {
			const response = await storageDelete(owner.rid, device.id, {
				hostname,
				deleteBacking: disk && purge
			});
			if (closed) return;
			if (response.status === 'success') {
				toast.success(
					disk && purge ? `${name} detached and its data deleted` : `${name} detached`,
					{ position: 'bottom-center' }
				);
				onDone();
				onClose();
				return;
			}
			failure = storageProblem(response, `${name} couldn’t be detached.`).message;
		} catch {
			if (!closed) failure = `${name} couldn’t be detached.`;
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
					<span class="icon-[lucide--unplug] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Detach {name}?</span>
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
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				It’s removed from
				<span class="text-foreground text-sm font-semibold break-words">{owner.name}</span>.
				{#if disk}
					Its data stays on the pool unless you delete it below.
				{:else if device.type === 'image'}
					The image stays in your downloads.
				{:else}
					The file system and its files stay as they are.
				{/if}
			</AlertDialog.Description>
			{#if disk}
				<div class="rounded-md border p-3 text-sm">
					<div class="flex items-start gap-2">
						<Checkbox id="{id}-purge" class="mt-0.5" bind:checked={purge} disabled={working} />
						<Label for="{id}-purge" class="block leading-snug font-normal">
							Also delete its data
							{#if device.dataset?.name}
								<span class="text-muted-foreground block font-mono text-xs break-all">
									{device.dataset.name}
								</span>
							{/if}
						</Label>
					</div>
				</div>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button
				variant={disk && purge ? 'destructive' : 'default'}
				class="gap-2"
				disabled={working}
				onclick={() => void confirm()}
			>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Detaching…
				{:else}
					{disk && purge ? 'Detach and Delete Data' : 'Detach'}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
