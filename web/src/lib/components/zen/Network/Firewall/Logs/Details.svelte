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
	import { formatBytesBinary } from '$lib/utils/bytes';
	import {
		actionOf,
		directionLabel,
		protocolLabel,
		ruleLabel,
		ruleUrl,
		TYPE_LABELS,
		type Hit
	} from './logs';

	let {
		hostname,
		hit,
		interfaceLabel,
		onClose
	}: {
		hostname: string;
		hit: Hit;
		interfaceLabel: string;
		onClose: () => void;
	} = $props();

	let action = $derived(actionOf(hit));
</script>

{#snippet field(label: string, value: string, note = '', mono = false)}
	<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-3 py-2">
		<dt class="text-muted-foreground">{label}</dt>
		<dd class="flex min-w-0 flex-col">
			<span class="break-all {mono ? 'font-mono text-xs leading-5' : ''}">{value || '—'}</span>
			{#if note}
				<span class="text-muted-foreground text-xs">{note}</span>
			{/if}
		</dd>
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span class="{action.icon} {action.tone} size-5 shrink-0" aria-hidden="true"></span>
					<span class="truncate">
						{action.label}{hit.direction ? ` · ${directionLabel(hit.direction)}` : ''}
					</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					A packet logged by {ruleLabel(hit)} at {new Date(hit.timestamp).toLocaleString()}.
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
		<div class="min-h-0 flex-1 overflow-y-auto px-4 py-2">
			<dl class="divide-y text-sm">
				{@render field('Time', new Date(hit.timestamp).toLocaleString())}
				<div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-3 py-2">
					<dt class="text-muted-foreground">Rule</dt>
					<dd class="flex min-w-0 flex-col items-start">
						<a
							href={ruleUrl(hostname, hit)}
							class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full rounded-sm font-medium break-words underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
							aria-label="Open {ruleLabel(hit)}"
						>
							{ruleLabel(hit)}
						</a>
						{#if hit.ruleType !== 'advanced'}
							<span class="text-muted-foreground text-xs">{TYPE_LABELS[hit.ruleType]}</span>
						{/if}
					</dd>
				</div>
				{@render field(
					'Interface',
					interfaceLabel,
					interfaceLabel !== hit.interface ? hit.interface : ''
				)}
				{@render field('Protocol', hit.protocol ? protocolLabel(hit.protocol) : '')}
				{@render field('Source', hit.source, hit.sourcePort ? `Port ${hit.sourcePort}` : '', true)}
				{@render field(
					'Destination',
					hit.destination,
					hit.destinationPort ? `Port ${hit.destinationPort}` : '',
					true
				)}
				{@render field('Size', formatBytesBinary(hit.bytes, { fallback: '0 B' }))}
			</dl>
			<div class="space-y-1.5 py-3">
				<p class="text-muted-foreground text-sm">PF Log Line</p>
				<pre
					class="bg-muted/40 rounded-md border p-2 font-mono text-xs break-all whitespace-pre-wrap">{hit.rawLine ||
						'—'}</pre>
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
