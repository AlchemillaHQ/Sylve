<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { generateJoinKey } from '$lib/api/cluster/cluster';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Fact from '../../VMs/VM/Fact.svelte';
	import { errorDetail } from './cluster';

	let { leader, onClose }: { leader: string; onClose: () => void } = $props();

	let key = $state('');
	let address = $state('');
	let loading = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function generate() {
		if (loading) return;
		loading = true;
		failure = '';
		try {
			const result = await generateJoinKey();
			if (closed) return;
			if (isAPIResponse(result)) {
				failure = `A join key couldn’t be generated. ${errorDetail(result)}`.trim();
				return;
			}
			key = result.key;
			address = result.address;
		} catch {
			if (!closed) failure = 'A join key couldn’t be generated.';
		} finally {
			if (!closed) loading = false;
		}
	}

	async function copy() {
		if (!key) return;
		try {
			await navigator.clipboard.writeText(key);
			toast.success('Join key copied', { position: 'bottom-center' });
		} catch {
			toast.error('The key couldn’t be copied. Select it and copy it instead.', {
				position: 'bottom-center'
			});
		}
	}
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--key-round] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0">Add a Node</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					Generate a one-time key that lets another node join this cluster.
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
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4 text-sm">
			{#if key}
				<dl class="grid gap-4 sm:grid-cols-2">
					<Fact label="Join Through" value={address} mono />
					<Fact label="Leader" value={leader || '—'} mono />
				</dl>
				<div class="space-y-1.5">
					<div class="flex items-center justify-between gap-2">
						<span class="text-muted-foreground text-xs">Join Key</span>
						<Tooltip.Root delayDuration={150}>
							<Tooltip.Trigger
								type="button"
								aria-label="About join keys"
								class="text-muted-foreground hover:text-foreground inline-flex size-5 items-center justify-center rounded-sm"
							>
								<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
							</Tooltip.Trigger>
							<Tooltip.Content side="top" align="end" class="max-w-72 text-left">
								A key admits one node, which joins through this node. Generating a new key replaces
								this one.
							</Tooltip.Content>
						</Tooltip.Root>
					</div>
					<p class="bg-muted/50 rounded-md border p-3 font-mono text-xs leading-5 break-all">
						{key}
					</p>
				</div>
			{:else}
				<p class="text-muted-foreground leading-relaxed">
					Generate a join key here. On the new node, open Data Center › Cluster, choose Join a
					Cluster, and enter the key with the address shown next to it.
				</p>
			{/if}
			{#if failure}
				<p class="text-destructive break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<div class="flex shrink-0 items-center justify-end gap-2 border-t p-4">
			<Button
				variant={key ? 'outline' : 'default'}
				class="h-9 gap-2"
				disabled={loading}
				onclick={() => void generate()}
			>
				{#if loading}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Generating…
				{:else}
					{key ? 'Generate New Key' : 'Generate Join Key'}
				{/if}
			</Button>
			{#if key}
				<Button class="h-9 gap-2" onclick={() => void copy()}>
					<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
					Copy Key
				</Button>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
