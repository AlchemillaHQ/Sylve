<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteVM, forceDeleteVM, purgeVMRegistration } from '$lib/api/vm/vm';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { parseGuestDeletionData, type APIResponse } from '$lib/types/common';
	import type { VM } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { GUARDS, requestError, vmCode } from './vms';

	let {
		hostname,
		vm,
		stale = false,
		onClose,
		onDone
	}: {
		hostname: string;
		vm: VM;
		stale?: boolean;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const target = untrack(() => vm);
	const purge = untrack(() => stale);
	const volumes = target.storages.filter((storage) => storage.type === 'zvol').length;
	const images = target.storages.filter((storage) => storage.type === 'raw').length;
	const macs = target.networks.filter((network) => network.macId).length;

	let mode = $state<'delete' | 'force'>('delete');
	let deleteMacs = $state(true);
	let deleteVolumes = $state(false);
	let deleteImages = $state(false);
	let busy = $state(false);
	let failure = $state('');
	let forceOffered = $state(false);
	let closed = false;

	onDestroy(() => (closed = true));

	let title = $derived(
		purge ? 'Remove Stale Entry' : mode === 'force' ? 'Force Delete VM' : 'Delete VM'
	);
	let kept = $derived(
		!purge && mode === 'delete' && ((volumes && !deleteVolumes) || (images && !deleteImages))
	);

	function finish(response: APIResponse) {
		const data = parseGuestDeletionData(response.data);
		const name = target.name;
		const warned = data.warnings.length > 0 || response.message?.endsWith('_with_warnings');
		if (purge) {
			const text = `${name} removed; its datasets were kept`;
			if (warned) toast.warning(`${text}, with warnings`, { position: 'bottom-center' });
			else toast.success(text, { position: 'bottom-center' });
		} else if (mode === 'force') {
			if (warned)
				toast.warning(`${name} force deleted, with warnings`, { position: 'bottom-center' });
			else toast.success(`${name} force deleted`, { position: 'bottom-center' });
		} else if (warned) {
			const where = data.retainedDatasets.length ? `: ${data.retainedDatasets.join(', ')}` : '';
			toast.warning(`${name} deleted, but cleanup was incomplete${where}`, {
				position: 'bottom-center',
				duration: 8000
			});
		} else if (data.retainedDatasets.length) {
			toast.warning(`${name} deleted; storage kept at ${data.retainedDatasets.join(', ')}`, {
				position: 'bottom-center',
				duration: 8000
			});
		} else {
			toast.success(`${name} deleted`, { position: 'bottom-center' });
		}
	}

	async function confirm() {
		if (busy) return;
		busy = true;
		failure = '';
		const fallback = purge
			? 'The stale entry couldn’t be removed.'
			: mode === 'force'
				? 'The VM couldn’t be force deleted.'
				: 'The VM couldn’t be deleted.';
		try {
			const response = purge
				? await purgeVMRegistration(target.rid, deleteMacs, hostname)
				: mode === 'force'
					? await forceDeleteVM(target.rid, deleteMacs, hostname)
					: await deleteVM(target.rid, deleteMacs, deleteImages, deleteVolumes, hostname);
			if (closed) return;
			if (response.status === 'success') {
				finish(response);
				onDone();
				onClose();
				return;
			}
			if (vmCode(response) === 'vm_not_found') {
				toast.success(`${target.name} no longer exists`, { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			failure = requestError(response, fallback);
			forceOffered = !purge && mode === 'delete' && !GUARDS.has(vmCode(response));
		} catch {
			if (closed) return;
			failure = fallback;
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

{#snippet option(id: string, text: string, checked: boolean, set: (value: boolean) => void)}
	<div class="flex items-start gap-2">
		<Checkbox
			id="{id}-{target.rid}"
			class="mt-0.5"
			{checked}
			disabled={busy}
			onCheckedChange={(value) => set(value === true)}
		/>
		<Label for="{id}-{target.rid}" class="block leading-snug font-normal">{text}</Label>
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
					{title}?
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
				<span class="text-muted-foreground font-mono text-xs">({target.rid})</span>
				{#if purge}
					is removed from Sylve on
					<span class="text-foreground font-semibold break-words">{hostname}</span>. Its disks and
					datasets are kept, so you can import them again.
				{:else if mode === 'force'}
					and everything Sylve knows about it are removed from
					<span class="text-foreground font-semibold break-words">{hostname}</span>, including all
					its datasets. Steps that fail are skipped and reported as warnings.
				{:else}
					is deleted from
					<span class="text-foreground font-semibold break-words">{hostname}</span>.
				{/if}
			</AlertDialog.Description>
			{#if (mode === 'delete' && !purge && (volumes || images)) || macs}
				<div class="space-y-2 rounded-md border p-3 text-sm">
					{#if volumes && mode === 'delete' && !purge}
						{@render option(
							'volumes',
							volumes === 1 ? 'Delete its ZFS volume' : `Delete its ${volumes} ZFS volumes`,
							deleteVolumes,
							(value) => (deleteVolumes = value)
						)}
					{/if}
					{#if images && mode === 'delete' && !purge}
						{@render option(
							'images',
							images === 1 ? 'Delete its raw disk image' : `Delete its ${images} raw disk images`,
							deleteImages,
							(value) => (deleteImages = value)
						)}
					{/if}
					{#if macs}
						{@render option(
							'macs',
							macs === 1 ? 'Delete its MAC object' : `Delete its ${macs} MAC objects`,
							deleteMacs,
							(value) => (deleteMacs = value)
						)}
					{/if}
					{#if kept}
						<p class="text-muted-foreground text-xs leading-5">
							Disks you leave unticked are kept, and you can import them into another VM later.
						</p>
					{/if}
				</div>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 gap-2 border-t p-4">
			{#if forceOffered && mode === 'delete'}
				<Button
					variant="outline"
					disabled={busy}
					onclick={() => {
						mode = 'force';
						failure = '';
					}}
				>
					Force Delete…
				</Button>
			{/if}
			<Button variant="destructive" class="gap-2" disabled={busy} onclick={confirm}>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					{purge ? 'Removing…' : 'Deleting…'}
				{:else if failure}
					Try Again
				{:else}
					{purge ? 'Remove' : mode === 'force' ? 'Force Delete' : 'Delete'}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
