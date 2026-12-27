<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { PeerRemovalConflict } from '$lib/types/cluster/cluster';
	import { onDestroy } from 'svelte';
	import { DEPENDENCIES, dependencyLine, type LeaveResult } from './cluster';

	let {
		hostname,
		mode = 'leave',
		onLeave,
		onClose
	}: {
		hostname: string;
		mode?: 'leave' | 'reset' | 'cancel';
		onLeave: (retainGuests: boolean) => Promise<LeaveResult>;
		onClose: () => void;
	} = $props();

	const TITLES = {
		leave: 'Leave the cluster?',
		reset: 'Reset cluster state?',
		cancel: 'Cancel the join?'
	};
	const ACTIONS = { leave: 'Leave Cluster', reset: 'Reset Cluster State', cancel: 'Cancel Join' };
	const WORKING = { leave: 'Leaving…', reset: 'Resetting…', cancel: 'Cancelling…' };

	let working = $state(false);
	let failure = $state('');
	let detail = $state('');
	let conflict = $state.raw<PeerRemovalConflict | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	async function confirm(retainGuests: boolean) {
		if (working) return;
		working = true;
		failure = '';
		detail = '';
		try {
			const result = await onLeave(retainGuests);
			if (closed) return;
			if (result.kind === 'done') {
				onClose();
			} else if (result.kind === 'guests') {
				conflict = result.conflict;
			} else {
				failure = result.message;
				detail = result.detail;
			}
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
					<span class="icon-[lucide--log-out] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">{TITLES[mode]}</span>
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
				<span class="text-foreground text-sm font-semibold break-all">{hostname}</span>
				{#if mode === 'cancel'}
					stops joining the cluster. Nothing on it changes: its notes, backup targets, jobs, guests
					and users stay as they are.
				{:else}
					{mode === 'reset' ? 'stops joining and clears' : 'leaves the cluster and clears'} its cluster
					data: notes, backup targets and jobs, replication policies, encryption keys it only got from
					other nodes, cluster SSH keys, maintenance state, guest ID claims and events. Queued and running
					guest tasks are marked as failed. Guests, users and permissions stay. Sylve then restarts on
					this node.
				{/if}
			</AlertDialog.Description>
			{#if conflict}
				<div class="rounded-md border p-3 text-sm">
					<p class="font-medium">These guests still belong to this node</p>
					<ul class="text-muted-foreground mt-1 max-h-40 space-y-0.5 overflow-y-auto text-xs">
						{#each conflict.dependencies as dependency (dependency.kind + dependency.id)}
							<li class="break-words">
								{DEPENDENCIES[dependency.kind] ?? dependency.kind}
								{dependencyLine(dependency) ? `· ${dependencyLine(dependency)}` : ''}
							</li>
						{/each}
					</ul>
					<p class="text-muted-foreground mt-2 text-xs">
						Leave anyway to keep them on this node as standalone guests.
					</p>
				</div>
			{/if}
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
				{#if detail}
					<details class="text-muted-foreground text-xs">
						<summary class="cursor-pointer select-none">Technical Details</summary>
						<p class="bg-muted mt-1.5 max-h-24 overflow-auto rounded p-2 font-mono break-all">
							{detail}
						</p>
					</details>
				{/if}
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button
				variant="destructive"
				class="gap-2"
				disabled={working}
				onclick={() => void confirm(conflict !== null)}
			>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					{WORKING[mode]}
				{:else if conflict}
					Leave and Keep Guests
				{:else}
					{ACTIONS[mode]}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
