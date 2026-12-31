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
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ReplicationHAStatus } from '$lib/types/cluster/replication';
	import { handleAPIError } from '$lib/utils/http';
	import { frozePhrase, offlinePhrase } from '$lib/utils/system/fencing.svelte';
	import { dateToAgo } from '$lib/utils/time';
	import { toast } from 'svelte-sonner';
	import { replicationError } from '$lib/components/zen/Datacenter/Replication/replication.svelte';

	let {
		ha,
		nodes,
		canModify,
		onChange
	}: {
		ha: ReplicationHAStatus;
		nodes: ClusterNode[];
		canModify: boolean;
		onChange: () => Promise<void>;
	} = $props();

	const POLICY_OPTIONS = [
		{
			value: 'conditional',
			label: 'Conditional',
			detail: 'Reboot freezes; shut down hands off'
		},
		{ value: 'freeze', label: 'Freeze', detail: 'Reboot and shut down freeze' },
		{ value: 'handoff', label: 'Hand Off', detail: 'Reboot and shut down hand off' }
	];

	let disarmOpen = $state(false);
	let mode = $state<ReplicationHADisarmMode>('freeze');
	let reason = $state('');
	let saving = $state(false);

	let armed = $derived(ha.state === 'armed');
	let arming = $derived(ha.state === 'arming');

	function hostname(nodeId: string): string {
		return nodes.find((node) => node.nodeUUID === nodeId)?.hostname || nodeId.slice(0, 8);
	}

	function online(nodeId: string): boolean {
		return nodes.find((node) => node.nodeUUID === nodeId)?.status === 'online';
	}

	function lastSeen(nodeId: string): string | null | undefined {
		return nodes.find((node) => node.nodeUUID === nodeId)?.lastSeenAt;
	}

	async function run(
		request: () => Promise<{ status: string; message?: string; error?: string | string[] }>,
		done: string,
		fallback: string
	): Promise<boolean> {
		saving = true;
		try {
			const result = await request();
			await onChange();
			if (result.status === 'success') {
				toast.success(done, { position: 'bottom-center' });
				return true;
			}
			handleAPIError(result as never);
			toast.error(replicationError(result, fallback), { position: 'bottom-center' });
			return false;
		} catch {
			toast.error(fallback, { position: 'bottom-center' });
			return false;
		} finally {
			saving = false;
		}
	}

	async function disarm() {
		const ok = await run(
			() => disarmReplicationHA(mode, reason.trim()),
			'HA disarmed',
			'HA couldn’t be disarmed.'
		);
		if (ok) disarmOpen = false;
	}
</script>

<div class="border-b text-xs">
	<div class="flex flex-wrap items-center gap-2 px-2 py-1.5">
		{#if armed}
			<span class="icon-[mdi--shield-check] h-4 w-4 text-green-500"></span>
			<span class="font-medium">HA · Armed</span>
			<span class="text-muted-foreground">Fencing and automatic failover are on.</span>
		{:else if arming}
			<span class="icon-[mdi--loading] h-4 w-4 animate-spin text-blue-500"></span>
			<span class="font-medium">HA · Arming</span>
			<span class="text-muted-foreground"
				>Waiting for active nodes to report armed fencing, for up to one lease period.</span
			>
		{:else}
			<span class="icon-[mdi--shield-off-outline] h-4 w-4 text-amber-500"></span>
			<span class="font-medium">HA · Disarmed ({ha.mode === 'ignore' ? 'Ignore' : 'Freeze'})</span>
			<span class="text-muted-foreground">
				No fencing or automatic failover{ha.requestedBy
					? ` · by ${ha.requestedBy}`
					: ''}{ha.updatedAt ? ` ${dateToAgo(ha.updatedAt)}` : ''}{ha.reason
					? ` · ${ha.reason}`
					: ''}
			</span>
		{/if}
		<div class="ml-auto flex items-center gap-2">
			<SimpleSelect
				icon="icon-[mdi--power]"
				title="Shutdown Policy"
				options={POLICY_OPTIONS}
				value={ha.shutdownPolicy}
				disabled={!canModify || saving}
				classes={{
					parent: 'w-36',
					label: '',
					trigger:
						'inline-flex h-6! w-full items-center overflow-hidden px-2 py-0 text-left text-xs'
				}}
				onChange={(value) => {
					if (value === ha.shutdownPolicy) return;
					void run(
						() => setReplicationHAShutdownPolicy(value as ReplicationHAShutdownPolicy),
						'Shutdown policy saved',
						'The shutdown policy couldn’t be saved.'
					);
				}}
			/>
			{#if armed}
				<Button
					size="sm"
					variant="outline"
					class="h-6"
					disabled={!canModify || saving}
					onclick={() => (disarmOpen = true)}
				>
					<span class="icon-[mdi--shield-off-outline] mr-1 h-4 w-4"></span>
					<span>Disarm</span>
				</Button>
			{:else}
				<Button
					size="sm"
					variant="outline"
					class="h-6"
					disabled={!canModify || saving || arming}
					onclick={() =>
						void run(() => armReplicationHA(), 'Re-arming HA', 'HA couldn’t be re-armed.')}
				>
					<span class="icon-[mdi--shield-check] mr-1 h-4 w-4"></span>
					<span>{arming ? 'Arming' : 'Re-arm'}</span>
				</Button>
			{/if}
		</div>
	</div>
	{#each ha.freezes as freeze (freeze.nodeId)}
		<div class="flex items-start gap-2 border-t px-2 py-1.5">
			<span class="icon-[mdi--snowflake] mt-0.5 h-4 w-4 shrink-0 text-sky-500"></span>
			<span>
				<span class="font-medium">{freeze.hostname || hostname(freeze.nodeId)}</span>
				{`${frozePhrase(freeze)}.`}
				{#if online(freeze.nodeId)}
					Its guests don’t fail over until it unfreezes, once it has its leases back.
				{:else}
					{`It ${offlinePhrase(lastSeen(freeze.nodeId))}; its guests aren’t failed over automatically.`}
					{freeze.guestsVerifiedStopped
						? 'Its guests were stopped first.'
						: 'Its guests may still be running; power it off before you claim them.'} Select a policy
					and use Claim to start its guest elsewhere.
				{/if}
			</span>
		</div>
	{/each}
</div>

<Dialog.Root bind:open={disarmOpen}>
	<Dialog.Content class="w-[90%] max-w-lg p-5" onClose={() => (disarmOpen = false)}>
		<Dialog.Header>
			<Dialog.Title>Disarm HA</Dialog.Title>
		</Dialog.Header>
		<div class="grid gap-3 text-sm">
			<p class="text-muted-foreground">
				Fencing stops on every node, and no guest fails over automatically until you re-arm. Leases
				keep renewing.
			</p>
			<RadioGroup.Root bind:value={mode} class="gap-2">
				<label
					for="ha-disarm-freeze"
					class={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${mode === 'freeze' ? 'border-primary bg-muted/30' : ''}`}
				>
					<RadioGroup.Item value="freeze" id="ha-disarm-freeze" class="mt-1" />
					<div class="space-y-1">
						<p class="font-medium">Freeze</p>
						<p class="text-muted-foreground text-xs">
							Everything stays as it is. Guests still need a valid lease to start or stop.
						</p>
					</div>
				</label>
				<label
					for="ha-disarm-ignore"
					class={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${mode === 'ignore' ? 'border-primary bg-muted/30' : ''}`}
				>
					<RadioGroup.Item value="ignore" id="ha-disarm-ignore" class="mt-1" />
					<div class="space-y-1">
						<p class="font-medium">Ignore</p>
						<p class="text-muted-foreground text-xs">
							Each active node can start and stop its guests without a lease, for example while the
							cluster network is down.
						</p>
					</div>
				</label>
			</RadioGroup.Root>
			<CustomValueInput
				label="Reason (Optional)"
				placeholder="For example, switch maintenance"
				bind:value={reason}
				classes="space-y-1"
			/>
		</div>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => (disarmOpen = false)}>Cancel</Button>
			<Button variant="destructive" disabled={saving} onclick={() => void disarm()}>
				{saving ? 'Disarming' : 'Disarm HA'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
