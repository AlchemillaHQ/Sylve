<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		cancelReplicationPolicyDelete,
		deleteReplicationPolicy,
		runReplicationPolicy,
		updateReplicationPolicy
	} from '$lib/api/cluster/replication';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
	import { sleep } from '$lib/utils';
	import { dateToAgo } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import Confirm from '../../Backups/Confirm.svelte';
	import Dot from '../../Backups/Dot.svelte';
	import { failure, type Outcome } from '../../Backups/shared';
	import { useReplicationData, type ReplicationSeeds } from '../data.svelte';
	import {
		clusterBlock,
		createBlock,
		guestIcon,
		guestKind,
		guestOf,
		haReason,
		inputOf,
		moving,
		nodeName,
		ownerOf,
		protection,
		replicas,
		replicationError,
		scheduleText,
		unfencedNodes,
		type Replica
	} from '../replication.svelte';
	import Claim from './Claim.svelte';
	import Editor from './Editor.svelte';
	import ForceDelete from './ForceDelete.svelte';
	import HAStrip from './HAStrip.svelte';
	import Move from './Move.svelte';
	import Quarantine from './Quarantine.svelte';

	let { cached }: { cached: ReplicationSeeds } = $props();

	type Dialog =
		| { kind: 'create' }
		| {
				kind: 'edit' | 'move' | 'claim' | 'delete' | 'forceDelete' | 'cancelDelete' | 'disable';
				id: number;
		  };

	const data = useReplicationData(
		untrack(() => cached),
		{ quarantine: true }
	);
	const busy = new SvelteMap<number, string>();
	let dialog = $state<Dialog | null>(null);
	let finishPastOffline = $state(false);

	let policies = $derived(data.policies);
	let nodes = $derived(data.nodes ?? []);
	let block = $derived(data.canModify ? '' : 'You don’t have permission to change replication');
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (policies?.find((policy) => policy.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	function guestName(policy: ReplicationPolicy): string {
		return (
			guestOf(policy, data.resources ?? [])?.name ??
			`${guestKind(policy.guestType)} ${policy.guestId}`
		);
	}

	function blocked(policy: ReplicationPolicy, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(policy.id)) return 'Wait until the current action finishes';
		if (moving(policy)) return 'Wait until the guest has finished moving';
		if (policy.protectionState === 'deleting') return 'The policy is being deleted';
		return reasons.find(Boolean) ?? '';
	}

	function freezeOf(policy: ReplicationPolicy) {
		return data.ha?.freezes.find((freeze) => freeze.nodeId === ownerOf(policy)) ?? null;
	}

	let haBlock = $derived(
		data.ha?.state === 'arming'
			? 'Wait until HA has finished re-arming'
			: data.ha && data.ha.state !== 'armed'
				? 'HA is disarmed'
				: ''
	);
	let newBlock = $derived(
		block || (policies === null ? 'Loading the policies…' : createBlock(policies, nodes))
	);

	function ownerNode(policy: ReplicationPolicy) {
		return nodes.find((node) => node.nodeUUID === ownerOf(policy));
	}

	function enableFencingBlock(policy: ReplicationPolicy): string {
		if (policy.enabled || policy.failoverMode !== 'auto_force') return '';
		const missing = unfencedNodes(nodes, [
			ownerOf(policy),
			...policy.targets.map((target) => target.nodeId)
		]);
		return missing.length ? `No working fencing on ${missing.join(', ')}` : '';
	}

	function claimBlock(policy: ReplicationPolicy): string {
		const owner = ownerNode(policy);
		return blocked(
			policy,
			data.ha?.supported ? '' : 'HA status isn’t available yet',
			policy.enabled ? '' : 'Enable the policy first',
			owner?.status === 'online' ? 'The active node is online; use Move instead' : '',
			haBlock
		);
	}

	function deleteBlock(policy: ReplicationPolicy, transition = moving(policy)): string {
		return (
			block ||
			(busy.has(policy.id) ? 'Wait until the current action finishes' : '') ||
			(transition ? 'Wait until the guest has finished moving' : '')
		);
	}

	function ownerLost(policy: ReplicationPolicy): boolean {
		const owner = ownerOf(policy);
		return (
			data.nodes !== null &&
			owner !== '' &&
			nodes.find((node) => node.nodeUUID === owner)?.status !== 'online'
		);
	}

	function forceDeleteBlock(policy: ReplicationPolicy): string {
		return deleteBlock(policy, false);
	}

	function runBlock(policy: ReplicationPolicy): string {
		const owner = ownerNode(policy);
		return blocked(
			policy,
			policy.enabled ? '' : 'Enable the policy first',
			policy.haEligible ? '' : haReason(policy.haReasons),
			owner && owner.status !== 'online' ? 'The active node is offline' : '',
			policy.lastStatus === 'running' ? 'A sync is already running' : ''
		);
	}

	function moveBlock(policy: ReplicationPolicy): string {
		const owner = ownerOf(policy);
		const online = policy.targets.some(
			(target) =>
				target.nodeId !== owner &&
				nodes.find((node) => node.nodeUUID === target.nodeId)?.status === 'online'
		);
		const ownerOffline = ownerNode(policy)?.status !== 'online';
		return blocked(
			policy,
			policy.enabled ? '' : 'Enable the policy first',
			policy.haEligible ? '' : haReason(policy.haReasons),
			haBlock,
			ownerOffline && freezeOf(policy) ? 'The active node is frozen; use Claim instead' : '',
			online ? '' : 'No target node is online'
		);
	}

	type Reply = { status: string; message?: string; error?: string | string[] };

	async function act(
		policy: ReplicationPolicy,
		doing: string,
		run: () => Promise<Reply | null>,
		done: string | ((response: Reply) => string),
		fallback: string
	): Promise<Outcome> {
		busy.set(policy.id, doing);
		try {
			const [response] = await Promise.all([run().catch(() => null), sleep(1000)]);
			if (!data.destroyed) await data.loadPolicies();
			if (response?.status === 'success') {
				toast.success(typeof done === 'string' ? done : done(response), {
					position: 'bottom-center'
				});
				return { error: '' };
			}
			return failure(response as never, replicationError, fallback);
		} finally {
			busy.delete(policy.id);
		}
	}

	function report(policy: ReplicationPolicy, outcome: Promise<Outcome>) {
		void outcome.then((result) => {
			if (result.error && !data.destroyed) {
				toast.error(`Policy ${policy.name}: ${result.error}`, { position: 'bottom-center' });
			}
		});
	}

	function setEnabled(policy: ReplicationPolicy, enabled: boolean): Promise<Outcome> {
		return act(
			policy,
			enabled ? 'Enabling…' : 'Disabling…',
			() => updateReplicationPolicy(policy.id, inputOf(policy, { enabled })),
			enabled ? `Enabled ${policy.name}` : `Disabled ${policy.name}`,
			enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.'
		);
	}

	function remove(policy: ReplicationPolicy, finishPastOffline: boolean): Promise<Outcome> {
		void act(
			policy,
			'Deleting…',
			() => deleteReplicationPolicy(policy.id, finishPastOffline),
			(response) =>
				response.message === 'replication_policy_deleted_with_offline_targets'
					? `Deleted ${policy.name}. Copies on offline targets are quarantined when they come back.`
					: `Deleted ${policy.name}`,
			'It couldn’t be deleted.'
		).then((result) => {
			if (result.error)
				toast.error(`Policy ${policy.name}: ${result.error}`, { position: 'bottom-center' });
		});
		return Promise.resolve({ error: '' });
	}

	function searchText(policy: ReplicationPolicy): string {
		return [
			policy.name,
			policy.description,
			guestName(policy),
			`${guestKind(policy.guestType)} ${policy.guestId}`,
			...replicas(policy, nodes).map((entry) => entry.node),
			protection(policy, replicas(policy, nodes)).label
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function when(value: string | null | undefined): string {
		if (!value) return '';
		const date = new Date(value);
		return Number.isNaN(date.getTime())
			? ''
			: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
	}

	const helper = createColumnHelper<DataTableFeatures, ReplicationPolicy>();
	const columns = helper.columns([
		helper.accessor((policy) => policy.name, {
			id: 'name',
			header: 'Policy',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((policy) => guestName(policy), {
			id: 'guest',
			header: 'Guest',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(guestCell, row.original)
		}),
		helper.accessor((policy) => protection(policy, replicas(policy, nodes)).label, {
			id: 'protection',
			header: 'Protection',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(protectionCell, row.original)
		}),
		helper.accessor((policy) => policy.targets.length, {
			id: 'replicas',
			header: 'Replicas',
			enableSorting: false,
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(replicasCell, row.original)
		}),
		helper.accessor((policy) => policy.nextRunAt ?? '', {
			id: 'schedule',
			header: 'Schedule',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(scheduleCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(policy: ReplicationPolicy)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {policy.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-60"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label="Sync Now"
					icon="icon-[lucide--refresh-cw]"
					blocked={runBlock(policy)}
					onSelect={() =>
						report(
							policy,
							act(
								policy,
								'Starting sync…',
								() => runReplicationPolicy(policy.id),
								`Sync started for ${policy.name}`,
								'The sync couldn’t be started.'
							)
						)}
				/>
				<MenuAction
					label="Move Active Guest…"
					icon="icon-[mdi--swap-horizontal-bold]"
					blocked={moveBlock(policy)}
					onSelect={() => (dialog = { kind: 'move', id: policy.id })}
				/>
				<MenuAction
					label="Claim…"
					icon="icon-[mdi--hand-back-right-outline]"
					blocked={claimBlock(policy)}
					onSelect={() => (dialog = { kind: 'claim', id: policy.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={blocked(policy, clusterBlock(policy))}
					onSelect={() => (dialog = { kind: 'edit', id: policy.id })}
				/>
				<MenuAction
					label={policy.enabled ? 'Disable…' : 'Enable'}
					icon={policy.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
					blocked={blocked(
						policy,
						policy.haEligible ? '' : haReason(policy.haReasons),
						enableFencingBlock(policy)
					)}
					onSelect={() => {
						if (policy.enabled) dialog = { kind: 'disable', id: policy.id };
						else report(policy, setEnabled(policy, true));
					}}
				/>
				<DropdownMenu.Separator />
				{#if policy.protectionState === 'deleting'}
					<MenuAction
						label="Cancel Delete…"
						icon="icon-[lucide--undo-2]"
						blocked={deleteBlock(policy)}
						onSelect={() => (dialog = { kind: 'cancelDelete', id: policy.id })}
					/>
				{/if}
				<MenuAction
					label={policy.protectionState === 'deleting' ? 'Retry Cleanup' : 'Delete'}
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(policy)}
					onSelect={() => (dialog = { kind: 'delete', id: policy.id })}
				/>
				{#if ownerLost(policy)}
					<MenuAction
						label="Force Delete…"
						icon="icon-[lucide--octagon-alert]"
						destructive
						blocked={forceDeleteBlock(policy)}
						onSelect={() => (dialog = { kind: 'forceDelete', id: policy.id })}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(policy: ReplicationPolicy)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if blocked(policy)}
			<span class="max-w-full truncate font-medium" title={policy.name}>{policy.name}</span>
		{:else}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="Edit {policy.name}"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'edit', id: policy.id })}
			>
				{policy.name}
			</button>
		{/if}
		{#if policy.description}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={policy.description}>
				{policy.description}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet guestCell(policy: ReplicationPolicy)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			<span
				class="{guestIcon(policy.guestType)} text-muted-foreground size-4 shrink-0"
				aria-hidden="true"
			></span>
			<span class="truncate">{guestName(policy)}</span>
		</span>
		<span class="text-muted-foreground truncate pl-6 text-xs">
			{guestKind(policy.guestType)}
			{policy.guestId} · on {nodeName(nodes, ownerOf(policy))}
		</span>
	</div>
{/snippet}

{#snippet protectionCell(policy: ReplicationPolicy)}
	{@const state = busy.get(policy.id)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		{@const result = protection(policy, replicas(policy, nodes))}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="flex min-w-0 items-center gap-2">
				<Dot tone={result.tone} busy={result.busy} />
				{#if policy.protectionState === 'deleting' && !deleteBlock(policy)}
					<button
						type="button"
						class="focus-visible:ring-ring min-w-0 cursor-pointer truncate rounded-sm text-left underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
						title="Cancel Delete"
						aria-haspopup="dialog"
						onclick={() => (dialog = { kind: 'cancelDelete', id: policy.id })}
					>
						{result.label}
					</button>
				{:else}
					<span class="truncate">{result.label}</span>
				{/if}
			</span>
			<span class="text-muted-foreground line-clamp-2 text-xs break-words" title={result.detail}
				>{result.detail}</span
			>
			{#if freezeOf(policy)}
				<span class="flex items-center gap-1 text-xs text-sky-700 dark:text-sky-400">
					<span class="icon-[mdi--snowflake] size-3.5 shrink-0" aria-hidden="true"></span>
					Frozen on {nodeName(nodes, ownerOf(policy))}
				</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet chip(entry: Replica)}
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<button
					{...props}
					type="button"
					class="focus-visible:ring-ring inline-flex h-6 max-w-full cursor-help items-center gap-1.5 rounded-md border px-1.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
				>
					{#if entry.state === 'active'}
						<span class="size-2 shrink-0 rounded-full bg-sky-500" aria-hidden="true"></span>
					{:else}
						<Dot
							tone={entry.tone === 'active' ? 'muted' : entry.tone}
							busy={entry.label === 'Syncing'}
						/>
					{/if}
					<span class="truncate font-medium">{entry.node}</span>
					<span class="text-muted-foreground shrink-0"
						>{entry.progress && entry.label === 'Syncing' ? entry.progress : entry.label}</span
					>
				</button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="bottom" align="start" sideOffset={6} class="max-w-80 p-0">
			<dl class="grid gap-1 px-3 py-2.5 text-left">
				<div class="font-medium">{entry.node} · {entry.label}</div>
				{#if entry.weight !== undefined}
					<div class="opacity-70">Priority {entry.weight}</div>
				{/if}
				{#if entry.progress}
					<div class="opacity-70">{entry.progress}</div>
				{/if}
				{#if entry.verifiedAt}
					<div class="opacity-70">Checked {when(entry.verifiedAt)}</div>
				{/if}
				{#if entry.readyUntil}
					<div class="opacity-70">Ready until {when(entry.readyUntil)}</div>
				{/if}
				{#if entry.detail}
					<div class="break-words opacity-70">{entry.detail}</div>
				{/if}
				{#if entry.state === 'active'}
					<div class="opacity-70">The guest runs here; copies are taken from it.</div>
				{/if}
			</dl>
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet replicasCell(policy: ReplicationPolicy)}
	<div class="flex min-w-0 flex-wrap gap-1.5">
		{#each replicas(policy, nodes) as entry (entry.nodeId)}
			{@render chip(entry)}
		{/each}
	</div>
{/snippet}

{#snippet scheduleCell(policy: ReplicationPolicy)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate">{scheduleText(policy.cronExpr)}</span>
		<span class="text-muted-foreground truncate text-xs">
			{#if policy.nextRunAt && policy.enabled}
				<span title={when(policy.nextRunAt)}>Next {when(policy.nextRunAt)}</span>
			{:else if policy.lastRunAt}
				<span title={when(policy.lastRunAt)}>Last {dateToAgo(policy.lastRunAt)}</span>
			{:else}
				Never run
			{/if}
		</span>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, ReplicationPolicy>)}
	{@const policy = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(policy)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(policy)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Guest</dt>
			<dd class="mt-1">{@render guestCell(policy)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Protection</dt>
			<dd class="mt-1">{@render protectionCell(policy)}</dd>
		</div>
		<div class="col-span-2 min-w-0">
			<dt class="text-muted-foreground">Replicas</dt>
			<dd class="mt-1">{@render replicasCell(policy)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Schedule</dt>
			<dd class="mt-1">{@render scheduleCell(policy)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Policies · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--clipboard-list-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Replication</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Policies</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Policy"
				icon="icon-[lucide--plus]"
				reason={newBlock}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh policies"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if data.ha?.supported}
		<HAStrip ha={data.ha} {nodes} {block} onChange={() => data.loadHA()} />
	{/if}
	{#if data.quarantine && (data.quarantine.entries.length || data.quarantine.unreachable.length)}
		<Quarantine
			quarantine={data.quarantine}
			{nodes}
			{block}
			onChange={() => void data.loadQuarantine(true)}
		/>
	{/if}
	{#if data.failed.policies && !policies}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The replication policies couldn’t be loaded.</p>
			<Button
				variant="outline"
				size="sm"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
			>
				Try Again
			</Button>
		</div>
	{:else}
		<DataTable
			data={policies ?? []}
			{columns}
			getRowId={(policy) => String(policy.id)}
			getRowLabel={(policy) => policy.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '17%',
				guest: '18%',
				protection: '18%',
				replicas: '27%',
				schedule: '13rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={policies === null}
			searchPlaceholder="Search policies, guests or nodes…"
			fullWidthSearch
			emptyMessage="No guests are replicated yet. A policy keeps copies of a VM or jail on other nodes, so it can move there if its node fails."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Editor {data} onClose={() => (dialog = null)} onDone={() => void data.loadPolicies()} />
{:else if dialog && current}
	{@const policy = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{policy}
			{data}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadPolicies()}
		/>
	{:else if dialog.kind === 'move'}
		<Move
			{policy}
			{nodes}
			guest={guestName(policy)}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadPolicies()}
		/>
	{:else if dialog.kind === 'claim'}
		<Claim
			{policy}
			{nodes}
			guest={guestName(policy)}
			freeze={freezeOf(policy)}
			onClose={() => (dialog = null)}
			onDone={() => void data.refresh()}
		/>
	{:else if dialog.kind === 'forceDelete'}
		<ForceDelete
			{policy}
			{nodes}
			guest={guestName(policy)}
			onClose={() => (dialog = null)}
			onDone={() => void data.refresh()}
		/>
	{:else if dialog.kind === 'cancelDelete'}
		<Confirm
			title="Cancel Delete of {policy.name}?"
			icon="icon-[lucide--undo-2]"
			action="Cancel Delete"
			busy="Cancelling…"
			onConfirm={() =>
				act(
					policy,
					'Cancelling Delete…',
					() => cancelReplicationPolicyDelete(policy.id),
					`Delete cancelled for ${policy.name}`,
					'The delete couldn’t be cancelled.'
				)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-all">{policy.name}</span> stops being deleted
				and returns to Initializing.
			</span>
			<span class="block">
				Every target is re-seeded from scratch on the next run, so each one gets a full new copy of
				{guestName(policy)}.
			</span>
		</Confirm>
	{:else if dialog.kind === 'disable'}
		<Confirm
			title="Disable {policy.name}?"
			icon="icon-[lucide--circle-pause]"
			action="Disable Policy"
			busy="Disabling…"
			onConfirm={() => setEnabled(policy, false)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Nothing is copied while it’s disabled, and {guestName(policy)} won’t move if
				{nodeName(nodes, ownerOf(policy))} fails. The replicas and settings are kept.
			</span>
		</Confirm>
	{:else if dialog.kind === 'delete'}
		{@const retry = policy.protectionState === 'deleting'}
		<Confirm
			title={retry ? `Retry Cleanup of ${policy.name}?` : `Delete ${policy.name}?`}
			icon="icon-[lucide--trash-2]"
			action={retry ? (finishPastOffline ? 'Delete Anyway' : 'Retry Cleanup') : 'Delete Policy'}
			busy="Cleaning Up Replicas…"
			destructive
			onConfirm={() => remove(policy, retry && finishPastOffline)}
			onClose={() => {
				finishPastOffline = false;
				dialog = null;
			}}
		>
			<span class="block">
				{#if retry}
					The policy is already disabled for deletion. Sylve tries again to remove its replicas and
					the snapshots it made on other nodes.
					<span class="mt-3 flex items-start gap-2.5">
						<Checkbox
							id="delete-past-offline"
							checked={finishPastOffline}
							onCheckedChange={(value) => (finishPastOffline = value === true)}
						/>
						<Label for="delete-past-offline" class="leading-snug font-normal">
							If only offline targets can’t be cleaned up, delete the policy anyway. Their copies
							are quarantined when they come back.
						</Label>
					</span>
				{:else}
					<span class="text-foreground font-semibold break-all">{policy.name}</span> is deleted,
					along with its replicas on {replicas(policy, nodes)
						.filter((entry) => entry.state !== 'active')
						.map((entry) => entry.node)
						.join(', ') || 'other nodes'} and the snapshots it made for them.
				{/if}
			</span>
			<span class="block">
				{guestName(policy)} itself, on {nodeName(nodes, ownerOf(policy))}, is kept as it is.
			</span>
		</Confirm>
	{/if}
{/if}
