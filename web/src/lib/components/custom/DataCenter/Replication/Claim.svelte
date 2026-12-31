<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { claimReplicationPolicy } from '$lib/api/cluster/replication';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationNodeFreeze, ReplicationPolicy } from '$lib/types/cluster/replication';
	import { handleAPIError } from '$lib/utils/http';
	import { frozePhrase, offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { replicationError } from '$lib/components/zen/Datacenter/Replication/replication.svelte';

	let {
		open = $bindable(),
		policy,
		nodes,
		freeze,
		onDone
	}: {
		open: boolean;
		policy: ReplicationPolicy;
		nodes: ClusterNode[];
		freeze: ReplicationNodeFreeze | null;
		onDone: () => void;
	} = $props();

	const owner = untrack(() => (policy.activeNodeId || policy.sourceNodeId || '').trim());
	const ownerNode = untrack(() => nodes.find((node) => node.nodeUUID === owner));
	const ownerLabel = ownerNode?.hostname || owner.slice(0, 8) || 'the active node';
	const frozen = untrack(() => freeze);

	let targetNodeId = $state('');
	let start = $state(untrack(() => (frozen ? frozen.runningPolicies.includes(policy.id) : true)));
	let accepted = $state(false);
	let confirmedOff = $state(false);
	let typed = $state('');
	let saving = $state(false);

	let needsPoweredOff = $derived(
		frozen ? !frozen.guestsVerifiedStopped : ownerNode?.fence?.state !== 'armed'
	);
	let targetOptions = $derived([
		{ value: '', label: 'Best Available' },
		...policy.targets
			.map((target) => target.nodeId.trim())
			.filter((nodeId) => nodeId && nodeId !== owner)
			.map((nodeId) => {
				const node = nodes.find((entry) => entry.nodeUUID === nodeId);
				return {
					value: nodeId,
					label: node?.hostname || nodeId.slice(0, 8),
					disabled: node?.status !== 'online' || !!node?.maintenance
				};
			})
	]);
	let ready = $derived(accepted && typed.trim().toUpperCase() === 'CLAIM' && !saving);

	async function claim() {
		if (!ready) return;
		saving = true;
		try {
			const result = await claimReplicationPolicy(policy.id, {
				targetNodeId: targetNodeId || undefined,
				startGuest: start,
				confirmOwnerOff: needsPoweredOff ? accepted : confirmedOff || undefined
			});
			if (result.status === 'success') {
				toast.success(`Claiming ${policy.name}`, { position: 'bottom-center' });
				open = false;
				onDone();
				return;
			}
			handleAPIError(result);
			toast.error(replicationError(result, 'The claim couldn’t be started.'), {
				position: 'bottom-center'
			});
		} catch {
			toast.error('The claim couldn’t be started.', { position: 'bottom-center' });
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
			<Dialog.Title>Claim {policy.name}</Dialog.Title>
		</Dialog.Header>
		<div class="grid min-h-0 flex-1 gap-4 overflow-y-auto pr-1 text-sm">
			<p class="text-muted-foreground">
				{#if frozen}
					{`${ownerLabel} ${frozePhrase(frozen)}, then ${offlinePhrase(ownerNode?.lastSeenAt)}.`}
					{frozen.guestsVerifiedStopped
						? 'Its guests were stopped before it went down.'
						: 'Its guests may still be running.'}
				{:else}
					{`${ownerLabel} ${offlinePhrase(ownerNode?.lastSeenAt)}.`}
				{/if}
				The guest starts from the freshest complete copy; writes that never reached it are lost. When
				{ownerLabel} comes back, it won’t start its old copy.
			</p>
			<SimpleSelect
				label="Claim On"
				value={targetNodeId}
				options={targetOptions}
				onChange={(value) => (targetNodeId = value)}
			/>
			<CustomCheckbox
				label="Start the guest after the claim"
				bind:checked={start}
				classes="flex items-center gap-2"
			/>
			{#if !needsPoweredOff && !frozen}
				<CustomCheckbox
					label={`I have checked that ${ownerLabel} is powered off, so the claim doesn’t wait for its fencing to reset it.`}
					bind:checked={confirmedOff}
					classes="flex items-start gap-2"
				/>
			{/if}
			<div class="rounded-md border border-red-500/40 bg-red-500/10 p-3">
				<div class="space-y-3">
					<CustomCheckbox
						label={needsPoweredOff
							? `I have checked that ${ownerLabel} is powered off, and I accept losing its newest writes.`
							: `I understand the newest writes on ${ownerLabel} may be lost.`}
						bind:checked={accepted}
						classes="flex items-start gap-2"
					/>
					<CustomValueInput
						label="Type CLAIM to continue"
						placeholder="CLAIM"
						bind:value={typed}
						classes="space-y-1"
					/>
				</div>
			</div>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
			<Button variant="destructive" disabled={!ready} onclick={() => void claim()}>
				{#if saving}
					<span class="icon-[mdi--loading] mr-1 h-4 w-4 animate-spin"></span>
					<span>Requesting</span>
				{:else}
					<span>Claim</span>
				{/if}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
