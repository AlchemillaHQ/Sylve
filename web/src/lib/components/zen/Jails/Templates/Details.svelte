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
	import { ExecPhaseDefs, type JailTemplate } from '$lib/types/jail/jail';
	import type { SwitchList } from '$lib/types/network/switch';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import { ALLOWED_OPTIONS } from '../Create/create';
	import { TYPES } from '../jails';
	import { lines } from '../Jail/Options/options';
	import { limitsLabel, networkLabels } from './templates';

	let {
		template,
		switches,
		block,
		onCreate,
		onClose
	}: {
		template: JailTemplate;
		switches: SwitchList | null;
		block: string;
		onCreate: () => void;
		onClose: () => void;
	} = $props();

	const LABELS = new Map(ALLOWED_OPTIONS.map((option) => [option.value, option.label]));

	let nics = $derived(networkLabels(template, switches));
	let hooks = $derived(
		ExecPhaseDefs.filter((phase) =>
			template.hooks.some((hook) => hook.phase === phase.key && hook.enabled && hook.script.trim())
		).map((phase) => phase.label.replace(/\s*\(.*\)$/, ''))
	);
	let texts = $derived(
		[
			{ label: 'Mounts (fstab)', value: template.fstab },
			{ label: 'DNS (resolv.conf)', value: template.resolvConf },
			{ label: 'Extra Jail Settings', value: template.additionalOptions },
			{ label: 'Device Rules', value: template.devfsRuleset }
		].filter((entry) => lines(entry.value).length)
	);

	function when(value: string): string {
		const date = new Date(value);
		return Number.isNaN(date.getTime())
			? value
			: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
	}

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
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
						class="icon-[lucide--layout-template] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="truncate">{template.name}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-sm">
					Made from {template.sourceJailName || 'a jail'} · Jail {template.sourceJailCtid}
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
					<Fact label="Type" value={TYPES[template.type] ?? template.type} />
					<Fact label="Limits" value={limitsLabel(template)} muted={!template.resourceLimits} />
					<Fact label="Pool" value={template.pool} />
					<Fact label="Command Timeout" value={count(template.execTimeout, 'Second', 'Seconds')} />
					<Fact label="Clean Environment" value={template.cleanEnvironment ? 'Yes' : 'No'} />
					<Fact label="Wake on LAN" value={template.wol ? 'On' : 'Off'} />
					<Fact label="Created" value={when(template.createdAt)} />
					<Fact label="Template ID" value={String(template.id)} mono />
				</dl>

				<dl class="grid gap-3 rounded-md border px-3 py-2.5">
					<Fact label="Root Dataset" value={template.rootDataset} mono />
					<Fact label={nics.length === 1 ? 'Network' : 'Networks'}>
						{#each nics as nic, index (index)}
							<span class="block">{nic}</span>
						{:else}
							<span class="text-muted-foreground">None</span>
						{/each}
					</Fact>
					<Fact label="Allowed Actions">
						{#if template.allowedOptions.length}
							<span class="flex flex-wrap gap-1.5">
								{#each template.allowedOptions as value (value)}
									<span class="bg-muted rounded px-1.5 text-xs leading-5" title={value}>
										{LABELS.get(value) ?? value}
									</span>
								{/each}
							</span>
						{:else}
							<span class="text-muted-foreground">Only the jail defaults</span>
						{/if}
					</Fact>
					<Fact label="Lifecycle Hooks" value={hooks.join(', ') || 'None'} muted={!hooks.length} />
					{#if lines(template.metadataMeta).length || lines(template.metadataEnv).length}
						<Fact
							label="Metadata"
							value="{count(lines(template.metadataMeta).length, 'value', 'values')} · {count(
								lines(template.metadataEnv).length,
								'environment variable',
								'environment variables'
							)}"
						/>
					{/if}
				</dl>

				{#each texts as entry (entry.label)}
					<details class="group overflow-hidden rounded-md border">
						<summary
							class="flex cursor-pointer items-center gap-2 px-3 py-2 font-medium select-none"
						>
							<span
								class="icon-[lucide--chevron-right] size-4 transition-transform group-open:rotate-90"
								aria-hidden="true"
							></span>
							{entry.label}
						</summary>
						<pre
							class="bg-muted/30 m-0 max-h-72 overflow-auto border-t p-3 font-mono text-xs break-all whitespace-pre-wrap">{entry.value}</pre>
					</details>
				{/each}
			</div>
		</ScrollArea>
		<div class="flex shrink-0 justify-end border-t px-4 py-3">
			<BlockedButton
				label="Create Jails…"
				icon="icon-[lucide--copy-plus]"
				reason={block}
				onclick={onCreate}
			/>
		</div>
	</Dialog.Content>
</Dialog.Root>
