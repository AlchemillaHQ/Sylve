<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { purgeReplicationQuarantine } from '$lib/api/cluster/replication';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type {
		ReplicationQuarantineEntry,
		ReplicationQuarantineListing
	} from '$lib/types/cluster/replication';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { dateToAgo } from '$lib/utils/time';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import { guestKind, nodeName, quarantineBytes, replicationError } from '../replication.svelte';

	let {
		quarantine,
		nodes,
		block,
		onChange
	}: {
		quarantine: ReplicationQuarantineListing;
		nodes: ClusterNode[];
		block: string;
		onChange: () => void;
	} = $props();

	const KINDS = {
		diverged: { label: 'Diverged', help: 'Has writes the new owner never got' },
		orphaned: { label: 'Orphaned', help: 'Replica of a force deleted policy' }
	};

	let purging = $state.raw<ReplicationQuarantineEntry | null>(null);

	function when(value: string): string {
		const date = new Date(value);
		return Number.isNaN(date.getTime())
			? ''
			: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
	}

	async function purge(entry: ReplicationQuarantineEntry): Promise<Outcome> {
		const response = await purgeReplicationQuarantine(entry.nodeId, entry.dataset).catch(
			() => null
		);
		onChange();
		if (response?.status === 'success') {
			toast.success(`Purged ${entry.dataset}`, { position: 'bottom-center' });
			return { error: '' };
		}
		return failure(response, replicationError, 'The quarantined data couldn’t be purged.');
	}
</script>

<section class="bg-card mb-4 rounded-lg border text-sm" aria-label="Quarantined data">
	<div class="flex min-w-0 items-center gap-3 px-4 py-3">
		<span
			class="icon-[mdi--archive-alert-outline] size-5 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<div class="grid min-w-0">
			<span class="font-medium">Quarantined Data</span>
			<span class="text-muted-foreground text-xs">
				{quarantine.entries.length
					? 'Replica data Sylve set aside instead of destroying. Nothing here is deleted automatically.'
					: 'No quarantined data on the nodes Sylve could check.'}
			</span>
		</div>
		{#if quarantine.entries.length}
			<span class="text-muted-foreground ml-auto shrink-0 text-xs tabular-nums">
				{formatBytesBinary(quarantineBytes(quarantine))} in total
			</span>
		{/if}
	</div>
	{#if quarantine.entries.length}
		<div class="overflow-x-auto border-t">
			<table class="w-full text-left text-sm">
				<thead class="text-muted-foreground text-xs">
					<tr class="border-b">
						<th scope="col" class="px-4 py-2 font-medium">Node</th>
						<th scope="col" class="px-4 py-2 font-medium">Dataset</th>
						<th scope="col" class="px-4 py-2 font-medium">Kind</th>
						<th scope="col" class="px-4 py-2 font-medium">Guest</th>
						<th scope="col" class="px-4 py-2 font-medium">Size</th>
						<th scope="col" class="px-4 py-2 font-medium">Quarantined</th>
						<th scope="col" class="px-4 py-2"><span class="sr-only">Actions</span></th>
					</tr>
				</thead>
				<tbody class="divide-y">
					{#each quarantine.entries as entry (`${entry.nodeId}/${entry.dataset}`)}
						<tr>
							<td class="px-4 py-2 whitespace-nowrap">{nodeName(nodes, entry.nodeId)}</td>
							<td class="min-w-48 px-4 py-2 font-mono text-xs break-all">{entry.dataset}</td>
							<td class="px-4 py-2">
								<span class="grid min-w-36">
									<span>{KINDS[entry.kind].label}</span>
									<span class="text-muted-foreground text-xs">{KINDS[entry.kind].help}</span>
								</span>
							</td>
							<td class="px-4 py-2 whitespace-nowrap">
								{entry.guestId ? `${guestKind(entry.guestType)} ${entry.guestId}` : '—'}
							</td>
							<td class="px-4 py-2 whitespace-nowrap tabular-nums">
								{formatBytesBinary(entry.usedBytes)}
							</td>
							<td class="px-4 py-2 whitespace-nowrap" title={when(entry.quarantinedAt)}>
								{when(entry.quarantinedAt) ? dateToAgo(entry.quarantinedAt) : '—'}
							</td>
							<td class="px-4 py-1.5 text-right">
								<BlockedButton
									label="Purge"
									icon="icon-[lucide--trash-2]"
									variant="outline"
									reason={block}
									onclick={() => (purging = entry)}
								/>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
	{#if quarantine.unreachable.length}
		<p class="text-muted-foreground border-t px-4 py-2.5 text-xs">
			Couldn’t check: {quarantine.unreachable.map((nodeId) => nodeName(nodes, nodeId)).join(', ')}
		</p>
	{/if}
</section>

{#if purging}
	{@const entry = purging}
	<Confirm
		title="Purge Quarantined Data"
		icon="icon-[lucide--trash-2]"
		action="Purge"
		busy="Purging…"
		destructive
		onConfirm={() => purge(entry)}
		onClose={() => (purging = null)}
	>
		<span class="block">
			<span class="text-foreground font-semibold break-all">{entry.dataset}</span> on
			{nodeName(nodes, entry.nodeId)} is destroyed permanently, with all its snapshots and child datasets.
			This can’t be undone.
		</span>
		{#if entry.kind === 'diverged'}
			<span class="block">It holds writes that never reached the guest’s current copy.</span>
		{/if}
	</Confirm>
{/if}
