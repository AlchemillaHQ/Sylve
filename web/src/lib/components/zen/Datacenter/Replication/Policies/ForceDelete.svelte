<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { forceDeleteReplicationPolicy } from '$lib/api/cluster/replication';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
	import { offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { nodeName, ownerOf, replicationError } from '../replication.svelte';

	let {
		policy,
		nodes,
		guest,
		onClose,
		onDone
	}: {
		policy: ReplicationPolicy;
		nodes: ClusterNode[];
		guest: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => policy);
	const owner = ownerOf(target);
	const ownerLabel = untrack(() => nodeName(nodes, owner));
	const lastSeen = untrack(() => nodes.find((node) => node.nodeUUID === owner)?.lastSeenAt);
	const replicaNodes = untrack(() =>
		target.targets
			.map((entry) => entry.nodeId.trim())
			.filter((nodeId) => nodeId && nodeId !== owner)
			.map((nodeId) => nodeName(nodes, nodeId))
			.join(', ')
	);

	let lost = $state(false);
	let reason = $state('');
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function submit() {
		if (saving || !lost) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		const fallback = 'The policy couldn’t be force deleted.';
		try {
			const response = await forceDeleteReplicationPolicy(target.id, reason.trim());
			if (closed) return;
			if (response.status !== 'success') {
				saveError = replicationError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`Force deleted ${target.name}`, { position: 'bottom-center' });
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Force Delete Policy"
	icon="icon-[lucide--octagon-alert]"
	description="Remove {target.name} from the cluster while {ownerLabel} is lost."
	action="Force Delete"
	busy="Deleting…"
	destructive
	{saving}
	changed={lost}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<p class="text-muted-foreground text-sm leading-relaxed">
		{`${ownerLabel} ${offlinePhrase(lastSeen)}.`} Only the cluster state of
		<span class="text-foreground font-semibold break-all">{target.name}</span> is removed. Its
		replicas on {replicaNodes || 'other nodes'} are kept in quarantine; nothing is destroyed.
	</p>
	<p class="text-muted-foreground text-sm leading-relaxed">
		If {ownerLabel} comes back, it keeps its copy of {guest} as an ordinary unprotected guest; Sylve doesn’t
		start it. To keep protecting {guest} on a target, use Claim instead.
	</p>

	<div class="grid gap-1.5">
		<Label for="{id}-reason" class="text-foreground"
			>Reason <span class="text-muted-foreground">(Optional)</span></Label
		>
		<Input
			id="{id}-reason"
			class="h-9"
			maxlength={512}
			placeholder="For example, the node’s hardware failed"
			disabled={saving}
			bind:value={reason}
		/>
	</div>

	<div class="rounded-md border border-red-500/40 bg-red-500/5 p-3">
		<div class="flex items-start gap-2.5">
			<Checkbox
				id="{id}-lost"
				checked={lost}
				disabled={saving}
				onCheckedChange={(value) => (lost = value === true)}
			/>
			<Label for="{id}-lost" class="leading-snug font-normal">The Owner Node Is Lost</Label>
		</div>
	</div>
</EditDialog>
