<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { forceDeleteReplicationPolicy } from '$lib/api/cluster/replication';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
	import { handleAPIError } from '$lib/utils/http';
	import { offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { replicationError } from '$lib/components/zen/Datacenter/Replication/replication.svelte';

	let {
		open = $bindable(),
		policy,
		nodes,
		onDone
	}: {
		open: boolean;
		policy: ReplicationPolicy;
		nodes: ClusterNode[];
		onDone: () => void;
	} = $props();

	const owner = untrack(() => (policy.activeNodeId || policy.sourceNodeId || '').trim());
	const ownerNode = untrack(() => nodes.find((node) => node.nodeUUID === owner));
	const ownerLabel = ownerNode?.hostname || owner.slice(0, 8);

	let reason = $state('');
	let lost = $state(false);
	let saving = $state(false);

	async function forceDelete() {
		if (!lost || saving) return;
		saving = true;
		try {
			const result = await forceDeleteReplicationPolicy(policy.id, reason.trim());
			if (result.status === 'success') {
				toast.success(`${policy.name} force deleted`, { position: 'bottom-center' });
				open = false;
				onDone();
				return;
			}
			handleAPIError(result);
			toast.error(replicationError(result, 'The policy couldn’t be force deleted.'), {
				position: 'bottom-center'
			});
		} catch {
			toast.error('The policy couldn’t be force deleted.', { position: 'bottom-center' });
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="flex max-h-[85vh] w-[90%] max-w-xl flex-col overflow-hidden p-5"
		onClose={() => (open = false)}
	>
		<Dialog.Header>
			<Dialog.Title>Force Delete Policy</Dialog.Title>
		</Dialog.Header>
		<div class="grid min-h-0 flex-1 gap-4 overflow-y-auto pr-1 text-sm">
			<p class="text-muted-foreground">
				{`${ownerLabel} ${offlinePhrase(ownerNode?.lastSeenAt)}.`}
				Force Delete removes {policy.name} from the cluster state only. The targets’ replicas are kept
				in quarantine; nothing is destroyed. If {ownerLabel} comes back, it keeps its copy as an ordinary
				unprotected guest; Sylve doesn’t start it. To keep protecting the guest on a target, use Claim
				instead.
			</p>
			<CustomValueInput
				label="Reason (Optional)"
				placeholder="For example, node hardware failed"
				bind:value={reason}
				classes="space-y-1"
			/>
			<div class="rounded-md border border-red-500/40 bg-red-500/10 p-3">
				<CustomCheckbox
					label="The Owner Node Is Lost"
					bind:checked={lost}
					classes="flex items-center gap-2"
				/>
			</div>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
			<Button variant="destructive" disabled={!lost || saving} onclick={() => void forceDelete()}>
				{#if saving}
					<span class="icon-[mdi--loading] mr-1 h-4 w-4 animate-spin"></span>
					<span>Deleting</span>
				{:else}
					<span>Force Delete</span>
				{/if}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
