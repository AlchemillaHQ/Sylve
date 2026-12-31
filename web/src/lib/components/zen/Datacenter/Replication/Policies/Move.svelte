<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { failoverReplicationPolicy } from '$lib/api/cluster/replication';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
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
	const AUTO = 'auto';
	const owner = ownerOf(target);

	let online = $derived(nodes.find((node) => node.nodeUUID === owner)?.status === 'online');
	let fenced = $derived(nodes.find((node) => node.nodeUUID === owner)?.fence?.state === 'armed');
	let destination = $state(AUTO);
	let pin = $state(true);
	let accepted = $state(false);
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
	let force = $derived(!online);
	let needsPoweredOff = $derived(force && !online && !fenced);
	let issues = $derived({
		destination: reachable.length ? '' : 'No target node is online',
		accepted: force && !accepted ? 'Required' : '',
		typed: force && typed.trim().toUpperCase() !== 'FORCE' ? 'Type FORCE' : ''
	});

	async function submit() {
		attempted = true;
		if (saving || Object.values(issues).some(Boolean)) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		const fallback = 'The move couldn’t be started.';
		try {
			const response = await failoverReplicationPolicy(target.id, {
				targetNodeId: destination === AUTO ? undefined : destination,
				mode: force ? 'force' : 'safe',
				confirmDataLoss: force ? true : undefined,
				confirmOwnerOff: needsPoweredOff ? accepted : undefined,
				movePinnedSource: target.sourceMode === 'pinned_primary' ? pin : undefined
			});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = replicationError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(force ? `Recovering ${guest} on another node` : `Moving ${guest}`, {
				position: 'bottom-center'
			});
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
	title="Move {guest}"
	icon="icon-[mdi--swap-horizontal-bold]"
	description="Move the active guest of {target.name} to another node."
	action={force ? 'Force Recovery' : 'Safe Move'}
	busy="Starting…"
	destructive={force}
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<RadioGroup.Root
		value={force ? 'force' : 'safe'}
		disabled={saving}
		class="grid gap-2"
		aria-label="How to move"
	>
		<label
			for="{id}-safe"
			class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-60"
		>
			<span class="flex items-center justify-between gap-2">
				<span class="text-sm font-medium">Safe Move</span>
				<RadioGroup.Item value="safe" id="{id}-safe" disabled={!online} />
			</span>
			<span class="text-muted-foreground text-xs leading-snug">
				{online
					? `Stops the guest on ${nodeName(nodes, owner)}, copies its last changes, then starts it on the new node. Nothing is lost.`
					: `Not possible: ${nodeName(nodes, owner)}, where the guest runs, looks offline.`}
			</span>
		</label>
		<label
			for="{id}-force"
			class="has-[[data-state=checked]]:bg-destructive/5 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-60 has-[[data-state=checked]]:border-red-500/60"
		>
			<span class="flex items-center justify-between gap-2">
				<span class="text-sm font-medium">Force Recovery</span>
				<RadioGroup.Item value="force" id="{id}-force" disabled={online} />
			</span>
			<span class="text-muted-foreground text-xs leading-snug">
				{online
					? `Not available while ${nodeName(nodes, owner)} is online. If it’s stuck, power it off first.`
					: `Starts the guest from the freshest complete copy on another node without waiting for ${nodeName(nodes, owner)}. Writes that never reached that copy are lost.`}
			</span>
		</label>
	</RadioGroup.Root>

	<FieldBlock
		id="{id}-destination"
		label="Move To"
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

	{#if target.sourceMode === 'pinned_primary'}
		<Toggle
			id="{id}-pin"
			label="Make It the Preferred Primary"
			help="This policy keeps a preferred primary node. Turn this on so the guest doesn’t move back there on its own."
			checked={pin}
			disabled={saving}
			onChange={(value) => (pin = value)}
		/>
	{/if}

	{#if force}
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
						I have checked that {nodeName(nodes, owner)} is powered off, and I accept losing its newest
						writes.
					{:else}
						I understand the newest writes on {nodeName(nodes, owner)} may be lost.
					{/if}
					{#if attempted && issues.accepted}
						<span class="text-destructive text-xs">(Required)</span>
					{/if}
				</Label>
			</div>
			<FieldBlock
				id="{id}-typed"
				label="Type FORCE to Confirm"
				help="An extra check, because force recovery can lose data."
				error={attempted ? issues.typed : ''}
			>
				<Input
					id="{id}-typed"
					value={typed}
					placeholder="FORCE"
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
	{/if}
</EditDialog>
