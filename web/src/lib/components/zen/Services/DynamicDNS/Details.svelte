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
	import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import type { Action } from '../Certificates/certificates';
	import { providerLabel, recordLabel, sourceLabel, statusOf, when } from './ddns';
	import ProviderIcon from './ProviderIcon.svelte';

	let {
		entry,
		certificates,
		actions,
		onClose
	}: {
		entry: DynamicDNSEntry;
		certificates: Certificate[];
		actions: Action[];
		onClose: () => void;
	} = $props();

	let status = $derived(statusOf(entry));
	let source = $derived(sourceLabel(entry));
	let destructive = $derived(actions.filter((action) => action.destructive));
	let others = $derived(actions.filter((action) => !action.destructive));
	let families = $derived(
		[
			entry.recordType !== 'AAAA'
				? {
						label: 'IPv4',
						address: entry.lastIPv4,
						state: entry.ipv4Status,
						error: entry.ipv4Error
					}
				: null,
			entry.recordType !== 'A'
				? {
						label: 'IPv6',
						address: entry.lastIPv6,
						state: entry.ipv6Status,
						error: entry.ipv6Error
					}
				: null
		].filter((family) => family !== null)
	);

	async function copy(value: string) {
		try {
			await navigator.clipboard.writeText(value);
			toast.success('Error copied', { position: 'bottom-center' });
		} catch {
			toast.error('The error couldn’t be copied', { position: 'bottom-center' });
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
					<ProviderIcon provider={entry.provider} class="size-5" />
					<span class="truncate font-mono">{entry.hostname}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-sm">
					{providerLabel(entry.provider)} · {recordLabel(entry.recordType)}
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
					<Fact label="Address From">
						{source.label}
						{#if source.detail}
							<span class="text-muted-foreground font-mono text-xs">· {source.detail}</span>
						{/if}
					</Fact>
					{#each families as family (family.label)}
						<Fact label="{family.label} Address">
							{#if family.address}
								<span class="font-mono">{family.address}</span>
							{:else}
								<span class="text-muted-foreground">Not published yet</span>
							{/if}
							{#if family.error}
								<span class="text-destructive block text-xs break-words">{family.error}</span>
							{/if}
						</Fact>
					{/each}
					<Fact label="Checks" value="Every {entry.intervalMinutes} min" />
					<Fact
						label="Last Checked"
						value={when(entry.lastSyncAt) || 'Not yet'}
						muted={!entry.lastSyncAt}
					/>
					<Fact
						label="Last Updated"
						value={when(entry.lastSuccessAt) || 'Not yet'}
						muted={!entry.lastSuccessAt}
					/>
					{#if entry.enabled && entry.nextRetryAt}
						<Fact
							label="Next Try"
							value="{when(entry.nextRetryAt)}{entry.consecutiveFailures
								? ` · ${entry.consecutiveFailures} failed in a row`
								: ''}"
						/>
					{/if}
					{#if certificates.length}
						<Fact label="Used By" class="sm:col-span-2">
							{certificates.map((certificate) => certificate.name).join(', ')}
							<span class="text-muted-foreground text-xs">· Sylve.app certificate</span>
						</Fact>
					{/if}
				</dl>

				{#if entry.lastError}
					<div
						class="rounded-md border px-3 py-2.5 {status.tone === 'danger'
							? 'border-destructive/40'
							: 'border-amber-500/40'}"
						role="status"
					>
						<div class="flex items-start justify-between gap-3">
							<p class="font-medium">Last Error</p>
							<Button
								variant="outline"
								size="sm"
								class="h-7 shrink-0 gap-1.5 text-xs"
								onclick={() => void copy(entry.lastError)}
							>
								<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>
								Copy
							</Button>
						</div>
						<p class="text-muted-foreground mt-1 font-mono text-xs leading-5 break-words">
							{entry.lastError}
						</p>
					</div>
				{/if}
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
