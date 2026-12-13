<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		forceRemovePeer,
		refreshClusterAfterLifecycleChange,
		removePeer
	} from '$lib/api/cluster/cluster';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { PeerRemovalConflictSchema, type PeerRemovalConflict } from '$lib/types/cluster/cluster';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { DEPENDENCIES, dependencyLine, errorDetail, guestOnly, type Member } from './cluster';

	let { member, onClose, onDone }: { member: Member; onClose: () => void; onDone: () => void } =
		$props();

	const id = $props.id();
	const target = untrack(() => member);
	const name = target.hostname || target.id;
	const OUTCOMES: Record<string, { title: string; detail: string }> = {
		cluster_target_unreachable: {
			title: 'The node was unreachable before removal started.',
			detail: 'Fix connectivity and retry, or fence it off before forcing the removal.'
		},
		cluster_removal_start_uncertain: {
			title: 'The removal outcome is uncertain.',
			detail: 'Don’t force it or retry right away. Check the node’s leave status first.'
		},
		cluster_removal_cleanup_unconfirmed: {
			title: 'It left the membership, but its cleanup isn’t confirmed.',
			detail: 'Keep it isolated and check its local leave status before using it again.'
		},
		cluster_leave_active_mutations: {
			title: 'The node is still running active work.',
			detail: 'Close open consoles or wait for running operations on it, then retry.'
		},
		cluster_version_check_unavailable: {
			title: 'Sylve couldn’t check every member’s version.',
			detail: 'Make sure the other members are online and reachable, then retry.'
		},
		cluster_version_mismatch: {
			title: 'Every member taking part must run the same Sylve version.',
			detail: 'Upgrade the member the details name, then retry.'
		}
	};

	let busy = $state(false);
	let force = $state(false);
	let fenced = $state(false);
	let conflict = $state.raw<PeerRemovalConflict | null>(null);
	let outcome = $state('');
	let outcomeDetail = $state('');
	let retain = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let guests = $derived(guestOnly(conflict));
	let canForce = $derived(
		outcome === 'cluster_target_unreachable' || (outcome !== '' && !target.online)
	);
	let canRetry = $derived(
		outcome === 'cluster_leave_active_mutations' || outcome === 'cluster_version_check_unavailable'
	);

	function readConflict(data: unknown): PeerRemovalConflict | null {
		const parsed = PeerRemovalConflictSchema.safeParse(data);
		return parsed.success ? parsed.data : null;
	}

	function startForce() {
		force = true;
		fenced = false;
		conflict = null;
		outcome = '';
		outcomeDetail = '';
		failure = '';
	}

	async function confirm(retainGuests: boolean) {
		if (busy) return;
		busy = true;
		retain = retainGuests;
		conflict = null;
		outcome = '';
		outcomeDetail = '';
		failure = '';
		try {
			const response = await removePeer(target.id, retainGuests);
			if (closed) return;
			if (response.error) {
				const code = String(response.message ?? '');
				if (code === 'peer_removal_blocked') {
					conflict = readConflict(response.data);
					return;
				}
				if (OUTCOMES[code]) {
					outcome = code;
					outcomeDetail = errorDetail(response);
					if (code === 'cluster_removal_cleanup_unconfirmed') {
						await refreshClusterAfterLifecycleChange();
						onDone();
					}
					return;
				}
				if (code === 'not_leader') {
					onDone();
					failure = 'This node is no longer the leader. Retry on the current leader.';
					return;
				}
				failure = `${name} couldn’t be removed. ${errorDetail(response)}`.trim();
				return;
			}
			await refreshClusterAfterLifecycleChange();
			onDone();
			toast.success(
				target.suffrage.toLowerCase() === 'voter'
					? `${name} removed. The cluster now has less redundancy.`
					: `${name} removed`,
				{ position: 'bottom-center' }
			);
			onClose();
		} catch {
			if (!closed) failure = `${name} couldn’t be removed.`;
		} finally {
			if (!closed) busy = false;
		}
	}

	async function confirmForce() {
		if (busy || !fenced) return;
		busy = true;
		conflict = null;
		failure = '';
		try {
			const response = await forceRemovePeer(target.id);
			if (closed) return;
			if (response.error) {
				if (response.message === 'peer_removal_blocked') {
					conflict = readConflict(response.data);
					return;
				}
				failure =
					response.message === 'cluster_consensus_unavailable'
						? 'Raft can’t commit the removal without quorum.'
						: `The membership couldn’t be removed. ${errorDetail(response)}`.trim();
				return;
			}
			await refreshClusterAfterLifecycleChange();
			onDone();
			toast.success(`${name} removed from the membership. Its cleanup isn’t confirmed.`, {
				position: 'bottom-center'
			});
			onClose();
		} catch {
			if (!closed) failure = 'The membership couldn’t be removed.';
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

{#snippet dependencies(value: PeerRemovalConflict)}
	{#if value.dependencies.length === 0}
		<p class="text-muted-foreground text-xs">No blocking resources were reported. Retry.</p>
	{:else}
		<ul class="text-muted-foreground mt-1 max-h-48 space-y-0.5 overflow-y-auto text-xs">
			{#each value.dependencies as dependency (dependency.kind + dependency.id)}
				<li class="break-words">
					<span class="text-foreground">{DEPENDENCIES[dependency.kind] ?? dependency.kind}</span>
					{dependencyLine(dependency) ? `· ${dependencyLine(dependency)}` : ''}
				</li>
			{/each}
		</ul>
	{/if}
{/snippet}

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !busy) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
		aria-busy={busy}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="{force
							? 'icon-[lucide--octagon-alert]'
							: 'icon-[lucide--user-x]'} text-destructive size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">
						{force ? `Force remove ${name}?` : `Remove ${name} from the cluster?`}
					</span>
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={busy}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={busy}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4 text-sm">
			{#if force}
				<AlertDialog.Description class="leading-relaxed text-pretty break-words">
					This only removes it from the Raft membership. Sylve doesn’t contact or clean up the node,
					and this can’t get past a missing quorum.
				</AlertDialog.Description>
				<p class="text-muted-foreground font-mono text-xs break-all">{target.id}</p>
				{#if conflict}
					<div class="rounded-md border p-3">
						<p class="font-medium">It still owns cluster resources</p>
						{@render dependencies(conflict)}
					</div>
				{/if}
				<div class="rounded-md border p-3">
					<div class="flex items-start gap-2">
						<Checkbox id="{id}-fenced" class="mt-0.5" bind:checked={fenced} disabled={busy} />
						<Label for="{id}-fenced" class="block leading-snug font-normal">
							Its power, storage or network is fenced off from the cluster
						</Label>
					</div>
				</div>
			{:else if busy}
				<AlertDialog.Description class="flex items-center gap-2 leading-relaxed">
					<span class="icon-[lucide--loader-circle] size-4 shrink-0 animate-spin" aria-hidden="true"
					></span>
					Removing safely. The node is fencing its local work and leaving Raft.
				</AlertDialog.Description>
			{:else if outcome}
				<div class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3">
					<p class="font-medium">{OUTCOMES[outcome].title}</p>
					<p class="text-muted-foreground mt-1">{OUTCOMES[outcome].detail}</p>
				</div>
				{#if outcomeDetail}
					<details class="text-muted-foreground text-xs">
						<summary class="cursor-pointer select-none">Technical Details</summary>
						<p class="bg-muted mt-1.5 max-h-24 overflow-auto rounded p-2 font-mono break-all">
							{outcomeDetail}
						</p>
					</details>
				{/if}
			{:else if conflict}
				{#if guests}
					<AlertDialog.Description class="leading-relaxed text-pretty break-words">
						Only guests still belong to it. Remove it anyway to keep them on that node as standalone
						guests.
					</AlertDialog.Description>
				{:else}
					<AlertDialog.Description class="leading-relaxed text-pretty break-words">
						It still owns cluster resources. Resolve these before removing it.
					</AlertDialog.Description>
				{/if}
				<div class="rounded-md border p-3">{@render dependencies(conflict)}</div>
			{:else}
				<AlertDialog.Description class="leading-relaxed text-pretty break-words">
					It stops taking part in quorum and leaves the cluster for good. This can’t be undone.
				</AlertDialog.Description>
				{#if target.online}
					<p class="text-destructive leading-relaxed">
						It’s online right now. Removing a running node is destructive; continue only if you mean
						to.
					</p>
				{/if}
			{/if}
			{#if failure}
				<p class="text-destructive break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 gap-2 border-t p-4">
			{#if force}
				<Button
					variant="destructive"
					class="gap-2"
					disabled={busy || !fenced}
					onclick={() => void confirmForce()}
				>
					{#if busy}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Removing…
					{:else}
						Force Remove Membership
					{/if}
				</Button>
			{:else if outcome}
				{#if canForce}
					<Button variant="outline" onclick={startForce}>Force Remove…</Button>
				{/if}
				{#if canRetry}
					<Button onclick={() => void confirm(retain)}>Retry</Button>
				{/if}
				{#if !canForce && !canRetry}
					<Button variant="outline" onclick={onClose}>Close</Button>
				{/if}
			{:else if conflict}
				{#if guests}
					<Button variant="destructive" disabled={busy} onclick={() => void confirm(true)}>
						Remove and Keep Guests
					</Button>
				{:else}
					<Button variant="outline" onclick={onClose}>Close</Button>
				{/if}
			{:else}
				{#if !target.online}
					<Button variant="outline" disabled={busy} onclick={startForce}>Force Remove…</Button>
				{/if}
				<Button
					variant="destructive"
					class="gap-2"
					disabled={busy}
					onclick={() => void confirm(false)}
				>
					{#if busy}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Removing…
					{:else}
						Remove from Cluster
					{/if}
				</Button>
			{/if}
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
