<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		armReplicationHA,
		disarmReplicationHA,
		setReplicationHAShutdownPolicy,
		type ReplicationHADisarmMode,
		type ReplicationHAShutdownPolicy
	} from '$lib/api/cluster/replication';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationHAStatus } from '$lib/types/cluster/replication';
	import { frozePhrase, offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { dateToAgo } from '$lib/utils/time';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import { nodeName, replicationError } from '../replication.svelte';

	let {
		ha,
		nodes,
		block,
		onChange
	}: {
		ha: ReplicationHAStatus;
		nodes: ClusterNode[];
		block: string;
		onChange: () => Promise<void>;
	} = $props();

	const id = $props.id();
	const POLICIES: { value: ReplicationHAShutdownPolicy; label: string; help: string }[] = [
		{
			value: 'conditional',
			label: 'Conditional',
			help: 'Reboot freezes protected guests; shut down hands them to another node first.'
		},
		{
			value: 'freeze',
			label: 'Freeze',
			help: 'Reboot and shut down both freeze protected guests.'
		},
		{
			value: 'handoff',
			label: 'Hand Off',
			help: 'Reboot and shut down both hand protected guests to another node first.'
		}
	];

	let disarming = $state(false);
	let mode = $state<ReplicationHADisarmMode>('freeze');
	let reason = $state('');
	let saving = $state(false);

	let armed = $derived(ha.state === 'armed');
	let arming = $derived(ha.state === 'arming');
	let policy = $derived(POLICIES.find((entry) => entry.value === ha.shutdownPolicy) ?? POLICIES[0]);

	function online(nodeId: string): boolean {
		return nodes.find((node) => node.nodeUUID === nodeId)?.status === 'online';
	}

	function lastSeen(nodeId: string): string | null | undefined {
		return nodes.find((node) => node.nodeUUID === nodeId)?.lastSeenAt;
	}

	async function disarm(): Promise<Outcome> {
		const response = await disarmReplicationHA(mode, reason.trim()).catch(() => null);
		await onChange();
		if (response?.status === 'success') {
			toast.success('HA disarmed', { position: 'bottom-center' });
			return { error: '' };
		}
		return failure(response as never, replicationError, 'HA couldn’t be disarmed.');
	}

	async function arm() {
		saving = true;
		try {
			const response = await armReplicationHA().catch(() => null);
			await onChange();
			if (response?.status === 'success') {
				toast.success('Re-arming HA', { position: 'bottom-center' });
			} else {
				toast.error(replicationError(response ?? { message: '' }, 'HA couldn’t be re-armed.'), {
					position: 'bottom-center'
				});
			}
		} finally {
			saving = false;
		}
	}

	async function setPolicy(value: string) {
		if (value === ha.shutdownPolicy) return;
		saving = true;
		try {
			const response = await setReplicationHAShutdownPolicy(
				value as ReplicationHAShutdownPolicy
			).catch(() => null);
			await onChange();
			if (response?.status !== 'success') {
				toast.error(
					replicationError(response ?? { message: '' }, 'The shutdown policy couldn’t be saved.'),
					{ position: 'bottom-center' }
				);
			}
		} finally {
			saving = false;
		}
	}
</script>

<section class="bg-card mb-4 rounded-lg border text-sm" aria-label="High availability">
	<div class="flex flex-wrap items-center gap-x-4 gap-y-3 px-4 py-3">
		<div class="flex min-w-0 flex-1 items-center gap-3">
			{#if armed}
				<span class="icon-[mdi--shield-check] size-5 shrink-0 text-green-600" aria-hidden="true"
				></span>
			{:else if arming}
				<span
					class="icon-[lucide--loader-circle] size-5 shrink-0 animate-spin text-sky-600"
					aria-hidden="true"
				></span>
			{:else}
				<span
					class="icon-[mdi--shield-off-outline] size-5 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
			{/if}
			<div class="grid min-w-0">
				<span class="font-medium">
					{#if armed}
						HA · Armed
					{:else if arming}
						HA · Arming
					{:else}
						HA · Disarmed ({ha.mode === 'ignore' ? 'Ignore' : 'Freeze'})
					{/if}
				</span>
				<span class="text-muted-foreground text-xs">
					{#if armed}
						Fencing and automatic failover are on.
					{:else if arming}
						Waiting for each active node to report a valid lease and armed fencing, for up to one
						lease period.
					{:else}
						No fencing and no automatic failover{ha.mode === 'ignore'
							? '; active nodes can start and stop their guests without a lease'
							: ''}.
						{#if ha.requestedBy}
							{`Disarmed by ${ha.requestedBy}${ha.updatedAt ? ` ${dateToAgo(ha.updatedAt)}` : ''}${ha.reason ? ` · ${ha.reason}` : ''}.`}
						{:else if ha.reason}
							{ha.reason}
						{/if}
					{/if}
				</span>
			</div>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<Label for="{id}-shutdown" class="text-muted-foreground text-xs font-normal"
				>Shutdown Policy</Label
			>
			<Select.Root
				type="single"
				value={ha.shutdownPolicy}
				onValueChange={(value) => void setPolicy(value)}
				disabled={!!block || saving}
			>
				<Select.Trigger
					id="{id}-shutdown"
					class="bg-background h-9 w-36 dark:hover:bg-input/30"
					title={policy.help}
				>
					<span class="truncate">{policy.label}</span>
				</Select.Trigger>
				<Select.Content>
					{#each POLICIES as entry (entry.value)}
						<Select.Item value={entry.value} label={entry.label}>
							<span class="grid">
								<span>{entry.label}</span>
								<span class="text-muted-foreground text-xs">{entry.help}</span>
							</span>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
			{#if armed}
				<BlockedButton
					label="Disarm…"
					icon="icon-[mdi--shield-off-outline]"
					variant="outline"
					reason={block}
					onclick={() => (disarming = true)}
				/>
			{:else}
				<BlockedButton
					label={arming ? 'Arming…' : 'Re-arm'}
					icon="icon-[mdi--shield-check]"
					variant="outline"
					reason={block || (arming ? 'HA is already being re-armed' : saving ? 'Saving…' : '')}
					onclick={() => void arm()}
				/>
			{/if}
		</div>
	</div>
	{#each ha.freezes as freeze (freeze.nodeId)}
		{@const up = online(freeze.nodeId)}
		<div class="flex items-start gap-3 border-t px-4 py-2.5">
			<span
				class="icon-[mdi--snowflake] mt-0.5 size-4 shrink-0 text-sky-600 dark:text-sky-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1 text-xs leading-relaxed">
				<span class="font-medium">{freeze.hostname || nodeName(nodes, freeze.nodeId)}</span>
				{`${frozePhrase(freeze)}.`}
				{#if up}
					Its guests don’t fail over until it unfreezes, once it has its leases back.
				{:else}
					{`It ${offlinePhrase(lastSeen(freeze.nodeId))},`}
					and its guests aren’t failed over automatically.
					{freeze.guestsVerifiedStopped
						? 'Its guests were stopped before it went down.'
						: 'Its guests may still be running; power it off before you claim them.'}
					Use Claim in a policy’s menu to start them elsewhere.
				{/if}
			</p>
		</div>
	{/each}
</section>

{#if disarming}
	<Confirm
		title="Disarm HA?"
		icon="icon-[mdi--shield-off-outline]"
		action="Disarm HA"
		busy="Disarming…"
		destructive
		onConfirm={disarm}
		onClose={() => (disarming = false)}
	>
		<span class="block">
			Fencing stops on every node, and no guest fails over automatically until you re-arm. Leases
			keep renewing.
		</span>
		<RadioGroup.Root
			value={mode}
			onValueChange={(value) => (mode = value as ReplicationHADisarmMode)}
			class="mt-3 grid gap-2"
			aria-label="While disarmed"
		>
			<label
				for="{id}-freeze"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex cursor-pointer flex-col gap-1 rounded-lg border p-2.5"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-foreground text-sm font-medium">Freeze</span>
					<RadioGroup.Item value="freeze" id="{id}-freeze" />
				</span>
				<span class="text-xs leading-snug">
					Everything stays as it is. Guests still need a valid lease to start or stop.
				</span>
			</label>
			<label
				for="{id}-ignore"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex cursor-pointer flex-col gap-1 rounded-lg border p-2.5"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-foreground text-sm font-medium">Ignore</span>
					<RadioGroup.Item value="ignore" id="{id}-ignore" />
				</span>
				<span class="text-xs leading-snug">
					Each active node can start and stop its guests without a lease, for example while the
					cluster network is down.
				</span>
			</label>
		</RadioGroup.Root>
		<span class="mt-3 grid gap-1.5">
			<Label for="{id}-reason" class="text-foreground"
				>Reason <span class="text-muted-foreground">(Optional)</span></Label
			>
			<Input
				id="{id}-reason"
				class="h-9"
				maxlength={512}
				placeholder="For example, switch maintenance"
				bind:value={reason}
			/>
		</span>
	</Confirm>
{/if}
