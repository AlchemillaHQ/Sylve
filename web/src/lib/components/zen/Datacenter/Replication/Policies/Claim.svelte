<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { claimReplicationPolicy } from '$lib/api/cluster/replication';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationNodeFreeze, ReplicationPolicy } from '$lib/types/cluster/replication';
	import { frozePhrase, offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { nodeName, ownerOf, replicationError } from '../replication.svelte';

	let {
		policy,
		nodes,
		guest,
		freeze,
		onClose,
		onDone
	}: {
		policy: ReplicationPolicy;
		nodes: ClusterNode[];
		guest: string;
		freeze: ReplicationNodeFreeze | null;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => policy);
	const frozen = untrack(() => freeze);
	const AUTO = 'auto';
	const owner = ownerOf(target);
	const ownerNode = untrack(() => nodes.find((node) => node.nodeUUID === owner));
	const ownerLabel = untrack(() => nodeName(nodes, owner));

	let destination = $state(AUTO);
	let start = $state(frozen ? frozen.runningPolicies.includes(target.id) : true);
	let accepted = $state(false);
	let confirmedOff = $state(false);
	let typed = $state('');
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let choices = $derived(
		target.targets
			.map((entry) => entry.nodeId.trim())
			.filter((nodeId) => nodeId && nodeId !== owner)
			.map((nodeId) => ({
				value: nodeId,
				label: nodeName(nodes, nodeId),
				online: nodes.find((node) => node.nodeUUID === nodeId)?.status === 'online',
				maintenance: !!nodes.find((node) => node.nodeUUID === nodeId)?.maintenance
			}))
	);
	let reachable = $derived(choices.filter((choice) => choice.online && !choice.maintenance));
	let needsPoweredOff = $derived(
		frozen ? !frozen.guestsVerifiedStopped : ownerNode?.fence?.state !== 'armed'
	);
	let issues = $derived({
		destination: reachable.length ? '' : 'No target node is online',
		accepted: accepted ? '' : 'Required',
		typed: typed.trim().toUpperCase() === 'CLAIM' ? '' : 'Type CLAIM'
	});

	async function submit() {
		attempted = true;
		if (saving || Object.values(issues).some(Boolean)) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		const fallback = 'The claim couldn’t be started.';
		try {
			const response = await claimReplicationPolicy(target.id, {
				targetNodeId: destination === AUTO ? undefined : destination,
				startGuest: start,
				confirmOwnerOff: needsPoweredOff ? accepted : confirmedOff || undefined
			});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = replicationError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`Claiming ${guest}`, { position: 'bottom-center' });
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
	title="Claim {guest}"
	icon="icon-[mdi--hand-back-right-outline]"
	description="Start {guest} from its copy on another node while {ownerLabel} is down."
	action="Claim"
	busy="Starting…"
	destructive
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<p class="text-muted-foreground text-sm leading-relaxed">
		{#if frozen}
			{`${ownerLabel} ${frozePhrase(frozen)}, then ${offlinePhrase(ownerNode?.lastSeenAt)}.`}
			{frozen.guestsVerifiedStopped
				? 'Its guests were stopped before it went down.'
				: 'Its guests may still be running.'}
		{:else}
			{`${ownerLabel} ${offlinePhrase(ownerNode?.lastSeenAt)}.`}
		{/if}
		The guest starts from the freshest complete copy; writes that never reached it are lost. When {ownerLabel}
		comes back, it won’t start its old copy.
	</p>

	<FieldBlock
		id="{id}-destination"
		label="Claim On"
		help="Best Available picks the healthiest target with the freshest complete copy. Only this policy’s online targets are listed."
		error={issues.destination}
	>
		<Select.Root
			type="single"
			value={destination}
			onValueChange={(value) => (destination = value)}
			disabled={saving || reachable.length === 0}
		>
			<Select.Trigger id="{id}-destination" class="bg-background h-9 w-full dark:hover:bg-input/30">
				<span class="truncate">
					{destination === AUTO
						? 'Best Available'
						: (choices.find((choice) => choice.value === destination)?.label ?? destination)}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				<Select.Item value={AUTO} label="Best Available" />
				{#each choices as choice (choice.value)}
					<Select.Item
						value={choice.value}
						label={choice.label}
						disabled={!choice.online || choice.maintenance}
					>
						{choice.label}
						{#if !choice.online}
							<span class="text-muted-foreground ml-auto text-xs">Offline</span>
						{:else if choice.maintenance}
							<span class="text-muted-foreground ml-auto text-xs">In Maintenance</span>
						{/if}
					</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>

	<Toggle
		id="{id}-start"
		label="Start the Guest"
		help={frozen
			? 'Set from whether it was running when the node froze.'
			: 'Turn this off to bring the guest over stopped, so you can check it first.'}
		checked={start}
		disabled={saving}
		onChange={(value) => (start = value)}
	/>

	{#if !needsPoweredOff && !frozen}
		<div class="flex items-start gap-2.5">
			<Checkbox
				id="{id}-confirm-off"
				checked={confirmedOff}
				disabled={saving}
				onCheckedChange={(value) => (confirmedOff = value === true)}
			/>
			<Label for="{id}-confirm-off" class="leading-snug font-normal">
				I have checked that {ownerLabel} is powered off, so the claim doesn’t wait for its fencing to
				reset it.
			</Label>
		</div>
	{/if}

	<div class="space-y-3 rounded-md border border-red-500/40 bg-red-500/5 p-3">
		<div class="flex items-start gap-2.5">
			<Checkbox
				id="{id}-accept"
				checked={accepted}
				disabled={saving}
				onCheckedChange={(value) => (accepted = value === true)}
				aria-invalid={attempted && issues.accepted ? true : undefined}
			/>
			<Label for="{id}-accept" class="leading-snug font-normal">
				{#if needsPoweredOff}
					I have checked that {ownerLabel} is powered off, and I accept losing its newest writes.
				{:else}
					I understand the newest writes on {ownerLabel} may be lost.
				{/if}
				{#if attempted && issues.accepted}
					<span class="text-destructive text-xs">(Required)</span>
				{/if}
			</Label>
		</div>
		<FieldBlock
			id="{id}-typed"
			label="Type CLAIM to Confirm"
			help="An extra check, because a claim can lose data."
			error={attempted ? issues.typed : ''}
		>
			<Input
				id="{id}-typed"
				value={typed}
				placeholder="CLAIM"
				autocomplete="off"
				autocapitalize="characters"
				spellcheck={false}
				disabled={saving}
				class="font-mono"
				oninput={(event) => (typed = event.currentTarget.value)}
				aria-invalid={attempted && issues.typed ? true : undefined}
			/>
		</FieldBlock>
	</div>
</EditDialog>
