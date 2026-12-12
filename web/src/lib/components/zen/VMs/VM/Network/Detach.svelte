<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteNetworkObjectResult } from '$lib/api/network/object';
	import { detachNetwork } from '$lib/api/vm/network';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { VM, VMNetwork } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { macOf, nicProblem, switchLabel } from './network';

	let {
		hostname,
		vm,
		nic,
		mac,
		onClose,
		onDone
	}: {
		hostname: string;
		vm: VM;
		nic: VMNetwork;
		mac: NetworkObject | null;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const card = untrack(() => nic);
	const object = untrack(() => mac);
	const name = switchLabel(card);
	const address = macOf(card).address;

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
			const response = await detachNetwork(owner.rid, card.id, { hostname });
			if (closed) return;
			if (response.status !== 'success') {
				failure = nicProblem(response, `The ${name} network couldn’t be detached.`).message;
				return;
			}
			if (object && purge) {
				const removed = await deleteNetworkObjectResult(object.id, { hostname });
				if (closed) return;
				if (removed.status !== 'success') {
					toast.error(`The network was detached, but ${object.name} couldn’t be deleted.`, {
						position: 'bottom-center'
					});
					onDone();
					onClose();
					return;
				}
			}
			toast.success(
				object && purge
					? `${name} detached and ${object.name} deleted`
					: `${name} detached from ${owner.name}`,
				{ position: 'bottom-center' }
			);
			onDone();
			onClose();
		} catch {
			if (!closed) failure = `The ${name} network couldn’t be detached.`;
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
				The network card is removed from
				<span class="text-foreground text-sm font-semibold break-words">{owner.name}</span>.
				{#if object}
					Its MAC object stays in Network › Objects unless you delete it below.
				{:else if card.macObj}
					Its MAC object stays in Network › Objects.
				{/if}
			</AlertDialog.Description>
			{#if object}
				<div class="rounded-md border p-3 text-sm">
					<div class="flex items-start gap-2">
						<Checkbox id="{id}-purge" class="mt-0.5" bind:checked={purge} disabled={working} />
						<Label for="{id}-purge" class="block leading-snug font-normal">
							Also delete its MAC object, {object.name}
							{#if address}
								<span class="text-muted-foreground block font-mono text-xs break-all">
									{address}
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
				variant={object && purge ? 'destructive' : 'default'}
				class="gap-2"
				disabled={working}
				onclick={() => void confirm()}
			>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Detaching…
				{:else}
					{object && purge ? 'Detach and Delete MAC' : 'Detach'}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
