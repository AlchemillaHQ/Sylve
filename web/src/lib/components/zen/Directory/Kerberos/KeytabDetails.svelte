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
	import type { KerberosKeytab } from '$lib/types/directory-services';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import type { Use } from './kerberos';
	import UsedBy from './UsedBy.svelte';

	type Action = {
		id: string;
		label: string;
		icon: string;
		destructive?: boolean;
		blocked: string;
		run: () => void;
	};

	let {
		keytab,
		hostname,
		use,
		actions,
		onClose
	}: {
		keytab: KerberosKeytab;
		hostname: string;
		use: Use | null;
		actions: Action[];
		onClose: () => void;
	} = $props();

	let destructive = $derived(actions.filter((action) => action.destructive));
	let others = $derived(actions.filter((action) => !action.destructive));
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
						class="icon-[mdi--key-chain] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="truncate">{keytab.name}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-sm">
					{keytab.principals.length}
					{keytab.principals.length === 1 ? 'principal' : 'principals'}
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
				<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-3">
					<Fact label="Source" value={keytab.managed ? 'Active Directory' : 'Uploaded'} />
					<Fact label="Used By">
						<UsedBy {use} {hostname} />
					</Fact>
					<Fact label="Changed" value={new Date(keytab.updatedAt).toLocaleString()} />
				</dl>
				<div>
					<h3 class="text-muted-foreground pb-1.5 text-xs">Principals</h3>
					<ul class="divide-y border-t">
						{#each keytab.principals as principal (principal)}
							<li class="py-2 font-mono text-xs leading-5 break-all">{principal}</li>
						{/each}
					</ul>
				</div>
				{#if keytab.managed}
					<p class="text-muted-foreground text-xs leading-5">
						Active Directory keeps this keytab up to date while the node is joined.
					</p>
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
