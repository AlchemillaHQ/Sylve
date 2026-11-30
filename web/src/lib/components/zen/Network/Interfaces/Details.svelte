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
	import { hostInterfaceL3Labels } from '$lib/utils/network/ifaceL3';
	import { untrack } from 'svelte';
	import { interfaceAddresses, type Item } from './interfaces';

	type Fact = { label: string; value: string; mono?: boolean; warning?: boolean; wide?: boolean };

	let { item, onClose }: { item: Item; onClose: () => void } = $props();

	const { name, iface: live, entry: row, kind, owner: usedBy, link } = untrack(() => item);
	const addresses = live ? interfaceAddresses(live) : [];
	const conflicts = hostInterfaceL3Labels(row?.conflicts);

	const general: Fact[] = [
		{ label: 'Type', value: kind.label },
		...(live?.description && live.description !== usedBy
			? [{ label: 'Description', value: live.description }]
			: []),
		...(live?.model ? [{ label: 'Model', value: live.model }] : []),
		...(live?.driver ? [{ label: 'Driver', value: live.driver, mono: true }] : []),
		...(live?.ether ? [{ label: 'MAC Address', value: live.ether, mono: true }] : []),
		...(live?.hwaddr && live.hwaddr !== live.ether
			? [{ label: 'Hardware MAC', value: live.hwaddr, mono: true }]
			: []),
		...(live?.vlanParent
			? [{ label: 'VLAN', value: `${live.vlanTag ?? 0} on ${live.vlanParent}`, mono: true }]
			: []),
		{ label: 'MTU', value: String(live?.mtu ?? row?.mtu ?? '—') },
		{ label: 'Metric', value: String(live?.metric ?? row?.metric ?? '—') },
		...(link
			? [
					{
						label: 'Link',
						value: [link.label, link.speed].filter(Boolean).join(' · '),
						warning: link.tone === 'warning'
					}
				]
			: []),
		...(live?.media?.subtype
			? [
					{
						label: 'Media',
						value: [live.media.subtype, ...(live.media.options ?? []), live.media.mode]
							.filter(Boolean)
							.join(', ')
					}
				]
			: [])
	];

	const hostIP: Fact[] = row
		? [
				{
					label: 'Applied Addresses',
					value: row.managedAddresses.map((address) => address.address).join(', ') || 'None',
					mono: true,
					wide: true
				},
				{ label: 'MTU Before Sylve', value: String(row.mtuBaseline ?? '—') },
				{ label: 'Metric Before Sylve', value: String(row.metricBaseline ?? '—') },
				{
					label: 'IPv6',
					value:
						row.ipv6Mode === 'enabled'
							? 'On'
							: row.ipv6Mode === 'disabled'
								? 'Off'
								: 'Left as found'
				},
				...(conflicts.length
					? [{ label: 'Problems', value: conflicts.join('. '), warning: true }]
					: [])
			]
		: [];
</script>

{#snippet section(title: string, entries: Fact[])}
	<section class="space-y-2">
		<h3 class="text-sm font-medium">{title}</h3>
		<dl class="grid gap-x-6 gap-y-4 rounded-md border p-4 text-sm sm:grid-cols-2">
			{#each entries as entry (entry.label)}
				<div class="min-w-0 {entry.wide ? 'sm:col-span-2' : ''}">
					<dt class="text-muted-foreground text-xs">{entry.label}</dt>
					<dd
						class="mt-1 {entry.wide ? 'break-words' : 'break-all'} {entry.mono
							? 'font-mono text-xs leading-5'
							: ''} {entry.warning ? 'font-medium text-amber-600 dark:text-amber-400' : ''}"
					>
						{entry.value}
					</dd>
				</div>
			{/each}
		</dl>
	</section>
{/snippet}

{#snippet chips(title: string, values: string[])}
	<section class="space-y-2">
		<h3 class="text-sm font-medium">{title}</h3>
		<ul class="flex flex-wrap gap-1.5">
			{#each values as value (value)}
				<li class="bg-muted rounded border px-1.5 py-0.5 font-mono text-xs leading-5">{value}</li>
			{/each}
		</ul>
	</section>
{/snippet}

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
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span class="{kind.icon} text-zen-highlight-foreground size-5 shrink-0" aria-hidden="true"
					></span>
					<span class="min-w-0 break-all {usedBy ? '' : 'font-mono'}">{usedBy || name}</span>
					{#if usedBy}
						<span class="text-muted-foreground font-mono text-sm font-normal break-all">{name}</span
						>
					{/if}
				</Dialog.Title>
				<Dialog.Description class="sr-only">Details of the interface {name}.</Dialog.Description>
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
			class="min-h-0 flex-1"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{
				class: 'max-h-[calc(100dvh-7rem)] sm:max-h-[min(40rem,80dvh)] overscroll-contain',
				role: 'region',
				'aria-label': `Details of ${name}`,
				tabindex: 0
			}}
		>
			<div class="space-y-5 p-4">
				{#if !live}
					<p class="text-sm text-amber-600 dark:text-amber-400">
						The interface is missing. Sylve keeps its Host IP settings so they can be removed.
					</p>
				{/if}
				{@render section('General', general)}
				{#if addresses.length}
					<section class="space-y-2">
						<h3 class="text-sm font-medium">Addresses</h3>
						<ul class="divide-y rounded-md border text-sm">
							{#each addresses as address (address.cidr)}
								<li class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
									<span class="min-w-0 font-mono text-xs break-all">{address.cidr}</span>
									<span class="text-muted-foreground text-xs">{address.family}</span>
									{#each address.flags as flag (flag)}
										<span class="bg-muted rounded px-1.5 text-xs leading-5">{flag}</span>
									{/each}
								</li>
							{/each}
						</ul>
					</section>
				{/if}
				{#if row}
					{@render section('Host IP', hostIP)}
				{/if}
				{#if live?.bridgeMembers?.length}
					{@render chips(
						'Members',
						live.bridgeMembers.map((member) => member.name)
					)}
				{/if}
				{#if live?.flags.desc?.length}
					{@render chips('Flags', live.flags.desc)}
				{/if}
				{#if live?.capabilities.enabled.desc?.length}
					{@render chips('Capabilities', live.capabilities.enabled.desc)}
				{/if}
			</div>
		</ScrollArea>
	</Dialog.Content>
</Dialog.Root>
