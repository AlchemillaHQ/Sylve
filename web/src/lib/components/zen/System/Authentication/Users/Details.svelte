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
	import type { User } from '$lib/types/auth';
	import BlockedButton from '../../../Datacenter/Backups/BlockedButton.svelte';
	import Dot from '../../../Datacenter/Backups/Dot.svelte';
	import { displayName, signedIn } from '../../../Datacenter/Permissions/access.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import {
		keySummary,
		modeLabel,
		NO_HOME,
		otherGroups,
		primaryName,
		statusOf,
		type Action
	} from './users';

	let {
		user,
		self,
		actions,
		onClose
	}: {
		user: User;
		self: boolean;
		actions: Action[];
		onClose: () => void;
	} = $props();

	let status = $derived(statusOf(user));
	let last = $derived(signedIn(user));
	let aux = $derived(otherGroups(user));
	let destructive = $derived(actions.filter((action) => action.destructive));
	let others = $derived(actions.filter((action) => !action.destructive));
	let home = $derived(user.homeDirectory !== NO_HOME);
</script>

{#snippet section(title: string)}
	<h3 class="text-muted-foreground mb-2 text-xs font-medium tracking-wide uppercase">{title}</h3>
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
				<Dialog.Title class="flex min-w-0 items-center gap-2.5 text-base leading-6">
					<span
						class="icon-[mdi--account] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="truncate">{displayName(user)}</span>
					{#if self}
						<span
							class="text-muted-foreground shrink-0 rounded border px-1.5 text-xs leading-5 font-normal"
						>
							You
						</span>
					{/if}
					{#if user.externallyManaged}
						<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5 font-normal"
							>External</span
						>
					{/if}
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground truncate font-mono text-sm">
					{user.username} · UID {user.uid}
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
				<div>
					{@render section('Account')}
					<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
						<Fact label="Full Name" value={user.fullName || 'None'} muted={!user.fullName} />
						<Fact label="Email" value={user.email || 'None'} muted={!user.email} />
						<Fact label="Status">
							<span class="flex items-center gap-2"><Dot tone={status.tone} />{status.label}</span>
						</Fact>
						<Fact
							label="Last Sign-In"
							value={last ? last.toLocaleString() : 'Never'}
							muted={!last}
						/>
						<Fact label="Fat Finger Protection" value={user.confirmGuestActions ? 'On' : 'Off'} />
						<Fact label="Managed By" value={user.externallyManaged ? 'Outside Sylve' : 'Sylve'} />
					</dl>
				</div>
				<div>
					{@render section('Groups')}
					<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
						<Fact
							label="Primary Group"
							value={primaryName(user) || 'Set outside Sylve'}
							muted={!primaryName(user)}
						/>
						<Fact
							label="Other Groups"
							value={aux.map((group) => group.name).join(', ') || 'None'}
							muted={!aux.length}
						/>
					</dl>
				</div>
				<div>
					{@render section('Home & Shell')}
					<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
						<Fact
							label="Home Directory"
							value={home ? user.homeDirectory : 'None'}
							mono={home}
							muted={!home}
						/>
						<Fact
							label="Home Permissions"
							value={home ? modeLabel(user.homeDirPerms) : '—'}
							mono={home}
							muted={!home}
						/>
						<Fact label="Shell" value={user.shell} mono />
					</dl>
				</div>
				<div>
					{@render section('Security')}
					<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
						<Fact label="Password Sign-In" value={user.disablePassword ? 'Off' : 'On'} />
						<Fact label="Two-Factor Authentication" value={user.twoFactorEnabled ? 'On' : 'Off'} />
						<Fact
							label="Passkeys"
							value={user.passkeyEligible ? 'Can register' : 'Needs a Sylve password'}
							muted={!user.passkeyEligible}
						/>
						{#if user.username !== 'root'}
							<Fact
								label="Run Commands as root"
								value={user.doasEnabled ? 'Yes, with doas' : 'No'}
								class="sm:col-span-2"
							/>
						{/if}
						<Fact
							label="SSH Public Key"
							value={user.sshPublicKey ? keySummary(user.sshPublicKey) : 'None'}
							mono={Boolean(user.sshPublicKey)}
							muted={!user.sshPublicKey}
							class="sm:col-span-2"
						/>
					</dl>
				</div>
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
