<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { purgeReplicationQuarantine } from '$lib/api/cluster/replication';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type {
		ReplicationQuarantineEntry,
		ReplicationQuarantineListing
	} from '$lib/types/cluster/replication';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { handleAPIError } from '$lib/utils/http';
	import { dateToAgo } from '$lib/utils/time';
	import { toast } from 'svelte-sonner';
	import {
		quarantineBytes,
		replicationError
	} from '$lib/components/zen/Datacenter/Replication/replication.svelte';

	let {
		open = $bindable(),
		listing,
		nodes,
		canModify,
		onChange
	}: {
		open: boolean;
		listing: ReplicationQuarantineListing | null;
		nodes: ClusterNode[];
		canModify: boolean;
		onChange: () => Promise<void>;
	} = $props();

	const KINDS = {
		diverged: {
			label: 'Diverged',
			detail: 'The old owner’s copy after a force failover, with writes the new owner never got'
		},
		orphaned: {
			label: 'Orphaned',
			detail: 'A replica kept after its policy was force deleted'
		}
	};

	let purgeOpen = $state(false);
	let pending = $state<ReplicationQuarantineEntry | null>(null);

	function hostname(nodeId: string): string {
		return nodes.find((node) => node.nodeUUID === nodeId)?.hostname || nodeId.slice(0, 8);
	}

	function guest(entry: ReplicationQuarantineEntry): string {
		if (!entry.guestId) return '-';
		return `${entry.guestType === 'jail' ? 'Jail' : 'VM'} ${entry.guestId}`;
	}

	function openPurge(entry: ReplicationQuarantineEntry) {
		pending = entry;
		purgeOpen = true;
	}

	async function purge() {
		if (!pending) return;
		const fallback = 'The quarantined data couldn’t be purged.';
		try {
			const result = await purgeReplicationQuarantine(pending.nodeId, pending.dataset);
			await onChange();
			if (result.status === 'success') {
				toast.success('Quarantined data purged', { position: 'bottom-center' });
				return;
			}
			handleAPIError(result);
			toast.error(replicationError(result, fallback), { position: 'bottom-center' });
		} catch {
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			purgeOpen = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[85vh] w-full max-w-3xl! flex-col gap-0 overflow-hidden p-6">
		<Dialog.Header class="shrink-0 pr-10">
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[mdi--archive-alert-outline]"
					size="h-5 w-5"
					gap="gap-2"
					title="Quarantined Data"
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="text-muted-foreground mt-2 flex shrink-0 gap-3 text-xs">
			<p>
				Replica data Sylve set aside instead of destroying. Nothing here is deleted automatically.
			</p>
			{#if listing?.entries.length}
				<span class="ml-auto shrink-0 tabular-nums">
					Total {formatBytesBinary(quarantineBytes(listing))}
				</span>
			{/if}
		</div>

		<div class="mt-4 min-h-0 overflow-auto rounded-md border">
			{#if !listing}
				<div class="text-muted-foreground flex h-24 items-center justify-center text-sm">
					Loading quarantined data…
				</div>
			{:else if listing.entries.length === 0}
				<div class="text-muted-foreground flex h-24 items-center justify-center text-sm">
					No quarantined data on the nodes Sylve could check.
				</div>
			{:else}
				<table class="w-full text-xs">
					<thead class="bg-muted text-muted-foreground sticky top-0">
						<tr>
							<th class="p-2 text-left">Node</th>
							<th class="p-2 text-left">Dataset</th>
							<th class="p-2 text-left">Kind</th>
							<th class="p-2 text-left">Guest</th>
							<th class="p-2 text-left">Size</th>
							<th class="p-2 text-left">Quarantined</th>
							<th class="p-2"></th>
						</tr>
					</thead>
					<tbody>
						{#each listing.entries as entry (`${entry.nodeId}:${entry.dataset}`)}
							<tr class="border-t align-middle">
								<td class="p-2">{hostname(entry.nodeId)}</td>
								<td class="p-2 font-mono break-all">{entry.dataset}</td>
								<td class="p-2">
									<span title={KINDS[entry.kind].detail}>{KINDS[entry.kind].label}</span>
								</td>
								<td class="p-2 whitespace-nowrap">{guest(entry)}</td>
								<td class="p-2 whitespace-nowrap">{formatBytesBinary(entry.usedBytes)}</td>
								<td class="p-2 whitespace-nowrap">
									{entry.quarantinedAt ? dateToAgo(entry.quarantinedAt) : '-'}
								</td>
								<td class="p-2 text-right">
									<Button
										size="sm"
										variant="outline"
										class="h-6"
										disabled={!canModify}
										onclick={() => openPurge(entry)}
									>
										<div class="flex items-center">
											<span class="icon-[mdi--delete-forever] mr-1 h-4 w-4"></span>
											<span>Purge</span>
										</div>
									</Button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{/if}
		</div>

		{#if listing && listing.unreachable.length > 0}
			<p class="text-muted-foreground mt-3 shrink-0 text-xs">
				Couldn’t check: {listing.unreachable.map((nodeId) => hostname(nodeId)).join(', ')}
			</p>
		{/if}
	</Dialog.Content>
</Dialog.Root>

<AlertDialog
	bind:open={purgeOpen}
	title="Purge Quarantined Data"
	description={pending
		? `This permanently destroys ${pending.dataset} and everything under it on ${hostname(pending.nodeId)}. It can’t be undone.`
		: ''}
	confirmLabel="Purge"
	loadingLabel="Purging"
	keepOpenOnConfirm
	actions={{
		onConfirm: purge,
		onCancel: () => (purgeOpen = false)
	}}
/>
