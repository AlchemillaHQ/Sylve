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
	import type { Certificate } from '$lib/types/services/certificates';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import {
		renewsFrom,
		statusOf,
		typeLabel,
		typeNote,
		when,
		type Action,
		type Status
	} from './certificates';

	let {
		certificate,
		now,
		actions,
		onClose
	}: {
		certificate: Certificate;
		now: number;
		actions: Action[];
		onClose: () => void;
	} = $props();

	let status = $derived<Status>(statusOf(certificate, now));
	let destructive = $derived(actions.filter((action) => action.destructive));
	let others = $derived(actions.filter((action) => !action.destructive));
	let renews = $derived(
		certificate.type === 'lets-encrypt' || certificate.type === 'sylve-managed'
			? certificate.ready
				? `Automatically, from ${when(renewsFrom(certificate))}`
				: 'Automatically, once issued'
			: certificate.type === 'imported'
				? 'Import a new certificate before it expires'
				: certificate.type === 'self-signed'
					? 'Edit the domain to make a new one'
					: 'Never'
	);

	async function copy(value: string) {
		try {
			await navigator.clipboard.writeText(value);
			toast.success('Fingerprint copied', { position: 'bottom-center' });
		} catch {
			toast.error('The fingerprint couldn’t be copied', { position: 'bottom-center' });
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
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-w-0 items-center gap-2.5 text-base leading-6">
					<span
						class="icon-[lucide--shield-check] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="truncate">{certificate.name}</span>
					{#if certificate.active}
						<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5 font-normal"
							>In Use</span
						>
					{:else if certificate.pending}
						<span
							class="shrink-0 rounded border border-amber-500/50 px-1.5 text-xs leading-5 font-normal text-amber-700 dark:text-amber-400"
						>
							Next Restart
						</span>
					{/if}
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground truncate font-mono text-sm">
					{certificate.domain}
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
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-4 p-4 text-sm">
				<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
					<Fact label="Status">
						<span class="flex items-center gap-2">
							<Dot
								tone={status.tone === 'busy' ? 'muted' : status.tone}
								busy={status.tone === 'busy'}
							/>
							{status.label}
						</span>
					</Fact>
					<Fact label="Type">
						{typeLabel(certificate)}
						<span class="text-muted-foreground text-xs">· {typeNote(certificate)}</span>
					</Fact>
					<Fact
						label="Valid From"
						value={when(certificate.notBefore, true) || 'Not issued yet'}
						muted={!certificate.notBefore}
					/>
					<Fact
						label="Valid Until"
						value={when(certificate.notAfter, true) || 'Not issued yet'}
						muted={!certificate.notAfter}
					/>
					<Fact label="Renewal" value={renews} class="sm:col-span-2" />
				</dl>

				{#if status.note && (status.tone === 'danger' || status.tone === 'warning' || status.tone === 'busy')}
					<div
						class="rounded-md border px-3 py-2.5 {status.tone === 'busy'
							? ''
							: status.tone === 'danger'
								? 'border-destructive/40'
								: 'border-amber-500/40'}"
						role="status"
					>
						<p class="font-medium">{status.label}</p>
						<p class="text-muted-foreground mt-0.5 text-xs leading-5 break-words">{status.note}</p>
					</div>
				{/if}

				<dl class="grid gap-3 rounded-md border px-3 py-2.5">
					<Fact label="SHA-256 Fingerprint">
						{#if certificate.fingerprint}
							<span class="flex items-start gap-2">
								<span class="min-w-0 flex-1 font-mono text-xs leading-5 break-all">
									{certificate.fingerprint.match(/.{1,2}/g)?.join(':')}
								</span>
								<Button
									variant="outline"
									size="sm"
									class="h-7 shrink-0 gap-1.5 text-xs"
									onclick={() => void copy(certificate.fingerprint ?? '')}
								>
									<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>
									Copy
								</Button>
							</span>
						{:else}
							<span class="text-muted-foreground">Not issued yet</span>
						{/if}
					</Fact>
					<Fact label="Changed" value={when(certificate.updatedAt, true)} />
				</dl>
			</div>
		</ScrollArea>
		<div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t px-4 py-3">
			<div class="flex flex-wrap gap-2">
				{#each destructive as action (action.id)}
					<BlockedButton
						label={action.label}
						icon={action.icon}
						variant="outline"
						class="text-destructive hover:text-destructive"
						reason={action.blocked}
						onclick={action.run}
					/>
				{/each}
			</div>
			<div class="flex flex-wrap justify-end gap-2">
				{#each others as action, index (action.id)}
					<BlockedButton
						label={action.label}
						icon={action.icon}
						variant={index === others.length - 1 ? 'default' : 'outline'}
						reason={action.blocked}
						onclick={action.run}
					/>
				{/each}
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
