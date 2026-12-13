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
	import type { VMTemplate } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Fact from '../VM/Fact.svelte';
	import { BOOT_ROMS, EMULATIONS, switchLabel, vcpus } from './templates';

	let {
		template,
		block,
		onCreate,
		onClose
	}: {
		template: VMTemplate;
		block: string;
		onCreate: () => void;
		onClose: () => void;
	} = $props();

	let count = $derived(vcpus(template));
	let cloudInit = $derived(
		[
			{ label: 'User Data', value: template.cloudInitData ?? '' },
			{ label: 'Meta Data', value: template.cloudInitMetaData ?? '' },
			{ label: 'Network Config', value: template.cloudInitNetworkConfig ?? '' }
		].filter((entry) => entry.value.trim())
	);
	let extra = $derived((template.extraBhyveOptions ?? []).filter((line) => line.trim()));

	function when(value: string): string {
		const date = new Date(value);
		return Number.isNaN(date.getTime())
			? value
			: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
	}

	function plural(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}

	async function copy(text: string, what: string) {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(`${what} copied`, { position: 'bottom-center' });
		} catch {
			toast.error(`The ${what.toLowerCase()} couldn’t be copied`, { position: 'bottom-center' });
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
				<Dialog.Title class="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-base leading-6">
					<span class="flex min-w-0 items-baseline gap-2.5">
						<span
							class="icon-[mdi--monitor-shimmer] text-zen-highlight-foreground size-5 shrink-0 self-center"
							aria-hidden="true"
						></span>
						<span class="truncate">{template.name}</span>
					</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-sm">
					Made from {template.sourceVmName || 'a VM'} · VM {template.sourceVmRid}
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
					<Fact label="CPU">
						{plural(count, 'vCPU', 'vCPUs')}
						<span class="text-muted-foreground">
							· {plural(template.cpuSockets, 'socket', 'sockets')} × {plural(
								template.cpuCores,
								'core',
								'cores'
							)} × {plural(template.cpuThreads, 'thread', 'threads')}
						</span>
					</Fact>
					<Fact label="Memory" value={formatBytesBinary(template.ram, { fallback: '0 B' })} />
					<Fact label="Firmware" value={BOOT_ROMS[template.bootRom] ?? template.bootRom} />
					<Fact label="TPM" value={template.tpmEmulation ? 'On' : 'Off'} />
					<Fact
						label="Console"
						value={[
							template.vncEnabled ? `VNC · ${template.vncResolution}` : '',
							template.serial ? 'Serial' : ''
						]
							.filter(Boolean)
							.join(' and ') || 'None'}
					/>
					<Fact label="Guest Agent" value={template.qemuGuestAgent ? 'On' : 'Off'} />
					<Fact
						label="Start at Boot"
						value={template.startAtBoot ? `Yes · order ${template.startOrder}` : 'No'}
					/>
					<Fact label="Clock" value={template.timeOffset === 'utc' ? 'UTC' : 'Local Time'} />
					<Fact label="Created" value={when(template.createdAt)} />
					<Fact label="Template ID" value={String(template.id)} mono />
				</dl>

				<dl class="grid gap-3 rounded-md border px-3 py-2.5">
					<Fact label={template.storages.length === 1 ? 'Disk' : 'Disks'}>
						{#each template.storages as storage, index (storage.sourceStorageId)}
							<span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
								<span>{storage.name || `Disk ${index + 1}`}</span>
								<span class="text-muted-foreground text-xs">
									{formatBytesBinary(storage.size, { fallback: '0 B' })} · {storage.type === 'zvol'
										? 'Volume'
										: 'Raw file'} · {EMULATIONS[storage.emulation] ?? storage.emulation} · on {storage.pool}
								</span>
							</span>
						{:else}
							<span class="text-muted-foreground">None</span>
						{/each}
					</Fact>
					<Fact label={template.networks.length === 1 ? 'Network' : 'Networks'}>
						{#each template.networks as network, index (index)}
							<span class="flex min-w-0 flex-wrap items-baseline gap-x-2">
								<span>{switchLabel(network)}</span>
								<span class="text-muted-foreground text-xs">
									{EMULATIONS[network.emulation] ?? network.emulation}{network.enable
										? ''
										: ' · off'}
								</span>
							</span>
						{:else}
							<span class="text-muted-foreground">None</span>
						{/each}
					</Fact>
					{#if template.description.trim()}
						<Fact label="Description" value={template.description} />
					{/if}
					{#if extra.length}
						<Fact label="Extra bhyve Options" value={extra.join('\n')} mono />
					{/if}
				</dl>

				{#each cloudInit as entry (entry.label)}
					<details class="group overflow-hidden rounded-md border">
						<summary
							class="flex cursor-pointer items-center justify-between gap-3 px-3 py-2 select-none"
						>
							<span class="flex items-center gap-2 font-medium">
								<span
									class="icon-[lucide--chevron-right] size-4 transition-transform group-open:rotate-90"
									aria-hidden="true"
								></span>
								Cloud-Init {entry.label}
							</span>
							<Button
								variant="ghost"
								size="sm"
								class="h-7 gap-1.5 text-xs"
								onclick={(event: MouseEvent) => {
									event.preventDefault();
									void copy(entry.value, entry.label);
								}}
							>
								<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>Copy
							</Button>
						</summary>
						<pre
							class="bg-muted/30 m-0 max-h-72 overflow-auto border-t p-3 font-mono text-xs break-all whitespace-pre-wrap">{entry.value}</pre>
					</details>
				{/each}
			</div>
		</ScrollArea>
		<div class="flex shrink-0 justify-end border-t px-4 py-3">
			<BlockedButton
				label="Create VMs…"
				icon="icon-[lucide--copy-plus]"
				reason={block}
				onclick={onCreate}
			/>
		</div>
	</Dialog.Content>
</Dialog.Root>
