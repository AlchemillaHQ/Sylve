<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script module lang="ts">
	import type { ClusterNode } from '$lib/types/cluster/cluster';

	let rememberedNodes: ClusterNode[] | null = null;
</script>

<script lang="ts">
	import {
		cancelLeave,
		getDetails,
		getJoinStatus,
		getLeaveStatus,
		getNodesResult,
		refreshClusterAfterLifecycleChange,
		resetCluster
	} from '$lib/api/cluster/cluster';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { connection, planClusterLeaveRestart, reload } from '$lib/stores/api.svelte';
	import { isSuperuser } from '$lib/stores/permissions.svelte';
	import {
		canManagePower,
		canReadPower,
		endNodeMaintenance,
		openPowerConfirm,
		openPowerHistory,
		powerDialogs,
		powerExitBlock
	} from '$lib/stores/power.svelte';
	import {
		PeerRemovalConflictSchema,
		type ClusterDetails,
		type ClusterJoinStatus,
		type ClusterLeaveStatus
	} from '$lib/types/cluster/cluster';
	import {
		getClusterJoinErrorMessage,
		getClusterJoinPhaseMeta,
		getClusterLeaveErrorMessage,
		getClusterLeavePhaseMeta,
		getQuorumStatus,
		voterCounts
	} from '$lib/utils/cluster';
	import { isAPIResponse, removeCache, updateCache } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { watch } from 'runed';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Panel from '../../Dashboard/Panel.svelte';
	import AddNode from './AddNode.svelte';
	import {
		completeSnapshot,
		errorDetail,
		guestOnly,
		members,
		roleCounts,
		type LeaveResult,
		type Member
	} from './cluster';
	import Confirm from '../Backups/Confirm.svelte';
	import Create from './Create.svelte';
	import ForceReset from './ForceReset.svelte';
	import Join from './Join.svelte';
	import Leave from './Leave.svelte';
	import Remove from './Remove.svelte';

	let { initial, cachedNodes = null }: { initial: ClusterDetails | null; cachedNodes?: unknown } =
		$props();

	type Dialog = 'create' | 'join' | 'add' | 'leave' | 'force';

	let details = $state.raw<ClusterDetails | null>(untrack(() => initial));
	const seed = untrack(
		() => rememberedNodes ?? (Array.isArray(cachedNodes) ? (cachedNodes as ClusterNode[]) : null)
	);

	let nodes = $state.raw<ClusterNode[]>(seed ?? []);
	let nodesKnown = $state(untrack(() => seed !== null && completeSnapshot(initial, seed)));
	let joinStatus = $state.raw<ClusterJoinStatus | null>(null);
	let leaveStatus = $state.raw<ClusterLeaveStatus | null>(null);
	let restarting = $state(false);
	let refreshing = $state(false);
	let loadFailed = $state(false);
	let dialog = $state<Dialog | null>(null);
	let removing = $state.raw<Member | null>(null);
	let exitingOffline = $state.raw<Member | null>(null);

	let joinTimer: ReturnType<typeof setTimeout> | null = null;
	let leaveTimer: ReturnType<typeof setTimeout> | null = null;
	let recoveryTimer: ReturnType<typeof setTimeout> | null = null;
	let joinPolling = false;
	let leavePolling = false;
	let recovering = false;
	let recoveryAttempts = 0;
	let destroyed = false;

	let clustered = $derived(details?.cluster.enabled === true);
	let activeJoin = $derived(
		joinStatus && joinStatus.phase !== 'voter' && joinStatus.phase !== 'not_started'
			? joinStatus
			: null
	);
	let canReset = $derived(clustered || activeJoin !== null);
	let canCreate = $derived(
		details?.cluster.raftBootstrap === null && !clustered && activeJoin === null
	);
	let canJoin = $derived(
		details?.cluster.raftBootstrap !== true && !clustered && !activeJoin?.retrying
	);
	let isLeader = $derived(Boolean(details && details.leaderId === details.nodeId));
	let superuser = $derived(isSuperuser());
	let superBlock = $derived(superuser ? '' : 'Only superusers can change the cluster');
	let list = $derived(details ? members(details, nodes) : []);
	let leader = $derived(list.find((member) => member.leader) ?? null);
	let self = $derived(list.find((member) => member.local) ?? null);
	let syncing = $derived(
		clustered && activeJoin !== null && (nodes.length === 0 || (details?.nodes.length ?? 0) === 0)
	);
	let stale = $derived(
		!clustered &&
			activeJoin === null &&
			details?.cluster.raftBootstrap !== null &&
			details?.cluster.raftBootstrap !== undefined
	);
	let quorum = $derived(
		details && clustered && nodesKnown && !syncing ? getQuorumStatus(details, nodes) : null
	);
	let leaving = $derived(Boolean(leaveStatus?.phase));
	let selfName = $derived(self?.hostname || 'This node');
	let voterTally = $derived(details ? voterCounts(details, nodes) : { total: 0, online: 0 });
	let offline = $derived(
		nodesKnown && !syncing ? list.filter((member) => !member.online).length : 0
	);
	let memberDetail = $derived(
		[roleCounts(list), offline ? `${offline} Offline` : ''].filter(Boolean).join(' · ') || '—'
	);

	const quorumStyle = {
		ok: {
			label: 'Quorate',
			icon: 'icon-[lucide--circle-check] text-green-600 dark:text-green-500'
		},
		warning: { label: 'Degraded', icon: 'icon-[lucide--triangle-alert] text-amber-500' },
		error: { label: 'No Quorum', icon: 'icon-[lucide--circle-x] text-red-600 dark:text-red-500' }
	};

	async function loadDetails() {
		const result = await getDetails().catch(() => null);
		if (destroyed) return;
		if (result && !isAPIResponse(result)) {
			details = result;
			loadFailed = false;
			void updateCache('cluster-info', result);
		} else if (!details) {
			loadFailed = true;
		}
	}

	async function loadNodes() {
		const result = await getNodesResult().catch(() => null);
		if (destroyed || !Array.isArray(result)) return;
		nodes = result;
		nodesKnown = true;
		rememberedNodes = result;
		if (completeSnapshot(details, result)) await updateCache('cluster-nodes', result);
		else await removeCache('cluster-nodes');
	}

	async function recover() {
		if (!recovering || completeSnapshot(details, nodes)) return;
		recoveryAttempts += 1;
		await Promise.allSettled([loadDetails(), loadNodes()]);
		if (!recovering || completeSnapshot(details, nodes) || recoveryAttempts >= 8) return;
		recoveryTimer = setTimeout(() => void recover(), 1000);
	}

	function startRecovery() {
		stopRecovery();
		recovering = true;
		recoveryAttempts = 0;
		void recover();
	}

	function stopRecovery() {
		recovering = false;
		if (recoveryTimer) clearTimeout(recoveryTimer);
		recoveryTimer = null;
	}

	async function refreshJoin() {
		if (!joinPolling) return;
		if (details?.cluster.raftBootstrap === true) {
			joinStatus = null;
			return;
		}
		const result = await getJoinStatus().catch(() => null);
		if (destroyed) return;
		if (result && !isAPIResponse(result)) joinStatus = result;
		if (joinPolling && (!result || isAPIResponse(result) || joinStatus?.retrying)) {
			joinTimer = setTimeout(() => void refreshJoin(), 3000);
		}
	}

	function stopJoinPolling() {
		joinPolling = false;
		if (joinTimer) clearTimeout(joinTimer);
		joinTimer = null;
	}

	function startJoinPolling() {
		stopJoinPolling();
		joinPolling = true;
		void refreshJoin();
	}

	function showRestart() {
		planClusterLeaveRestart();
		restarting = true;
		stopRecovery();
		stopJoinPolling();
		stopLeavePolling();
	}

	async function refreshLeave() {
		if (!leavePolling) return;
		const wasActive = Boolean(leaveStatus?.phase);
		const result = await getLeaveStatus().catch(() => null);
		if (destroyed) return;
		if (result && !isAPIResponse(result)) {
			leaveStatus = result;
			if (result.phase) {
				planClusterLeaveRestart();
			} else if (!result.enabled && details?.cluster.enabled) {
				showRestart();
			} else if (!restarting && connection.plannedRestart) {
				connection.plannedRestart = null;
			}
			if (wasActive !== Boolean(result.phase) || result.enabled !== details?.cluster.enabled) {
				await Promise.allSettled([loadDetails(), loadNodes()]);
			}
		}
		if (leavePolling && (!result || isAPIResponse(result) || leaveStatus?.phase)) {
			leaveTimer = setTimeout(() => void refreshLeave(), 3000);
		}
	}

	function stopLeavePolling() {
		leavePolling = false;
		if (leaveTimer) clearTimeout(leaveTimer);
		leaveTimer = null;
	}

	function startLeavePolling() {
		stopLeavePolling();
		leavePolling = true;
		void refreshLeave();
	}

	function reloadAll() {
		if (restarting) return;
		void loadDetails().then(() => {
			startJoinPolling();
			startLeavePolling();
		});
		void loadNodes();
		startRecovery();
	}

	async function refresh() {
		if (refreshing || restarting) return;
		refreshing = true;
		await Promise.allSettled([loadDetails(), loadNodes()]);
		startJoinPolling();
		startLeavePolling();
		if (!destroyed) refreshing = false;
	}

	watch(
		() => reload.datacenterDetailsPulse,
		() => reloadAll(),
		{ lazy: true }
	);

	watch(
		() => reload.datacenterNodesPulse,
		() => {
			if (!restarting) void Promise.allSettled([loadDetails(), loadNodes()]);
		},
		{ lazy: true }
	);

	onMount(() => {
		void loadNodes();
		void loadDetails().then(() => {
			if (destroyed) return;
			startJoinPolling();
			startLeavePolling();
		});
	});

	onDestroy(() => {
		destroyed = true;
		stopRecovery();
		stopJoinPolling();
		stopLeavePolling();
	});

	async function runLeave(retainGuests: boolean): Promise<LeaveResult> {
		const owns = planClusterLeaveRestart();
		stopLeavePolling();
		const response = await resetCluster(retainGuests);
		if (response.error) {
			if (owns) connection.plannedRestart = null;
			reloadAll();
			if (response.message === 'peer_removal_blocked') {
				const parsed = PeerRemovalConflictSchema.safeParse(response.data);
				const conflict = parsed.success ? parsed.data : null;
				if (conflict && guestOnly(conflict)) return { kind: 'guests', conflict };
			}
			return {
				kind: 'error',
				message: getClusterLeaveErrorMessage(`${response.message}: ${errorDetail(response)}`),
				detail: errorDetail(response)
			};
		}
		if (response.message === 'cluster_join_cancelled') {
			if (owns) connection.plannedRestart = null;
			reloadAll();
			toast.success('Join cancelled', { position: 'bottom-center' });
			return { kind: 'done' };
		}
		showRestart();
		await refreshClusterAfterLifecycleChange();
		toast.success('Left the cluster. Sylve is restarting…', { position: 'bottom-center' });
		return { kind: 'done' };
	}

	async function cancelLeaveRequest() {
		const response = await cancelLeave();
		if (response.error) {
			toast.error(getClusterLeaveErrorMessage(String(response.message)), {
				position: 'bottom-center'
			});
			return;
		}
		if (connection.plannedRestart) connection.plannedRestart = null;
		reloadAll();
		toast.success('Leave cancelled', { position: 'bottom-center' });
	}

	function powerBlock(member: Member): string {
		if (!canManagePower(member.hostname)) return 'You don’t have permission to power this node off';
		if (!nodesKnown) return 'Wait until the member status loads';
		if (!member.online) return 'This node is offline';
		return '';
	}

	function removeBlock(member: Member): string {
		if (superBlock) return superBlock;
		if (leaving) return 'Wait until this node finishes leaving';
		if (!nodesKnown) return 'Wait until the member status loads';
		if (!isLeader) {
			return `Only the leader${leader?.hostname ? ` (${leader.hostname})` : ''} can remove members`;
		}
		if (member.leader) return 'The leader can’t remove itself. Leave the cluster instead.';
		return '';
	}

	const helper = createColumnHelper<DataTableFeatures, Member>();
	const columns = helper.columns([
		helper.accessor((member) => member.hostname || member.id, {
			id: 'node',
			header: 'Node',
			cell: ({ row }) => renderSnippet(nodeCell, row.original)
		}),
		helper.accessor((member) => (member.online ? 0 : 1), {
			id: 'status',
			header: 'Status',
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.accessor((member) => member.role, { id: 'role', header: 'Role' }),
		helper.accessor((member) => member.address, {
			id: 'address',
			header: 'Address',
			cell: ({ row }) => renderSnippet(monoCell, row.original.address)
		}),
		helper.accessor((member) => member.version, {
			id: 'version',
			header: 'Version',
			cell: ({ row }) => renderSnippet(versionCell, row.original)
		}),
		helper.accessor((member) => member.fence.label, {
			id: 'fencing',
			header: 'Fencing',
			cell: ({ row }) => renderSnippet(fenceCell, row.original)
		}),
		helper.accessor((member) => member.guests, { id: 'guests', header: 'Guests' }),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet blockedButton(
	label: string,
	icon: string,
	blocked: string,
	variant: 'default' | 'outline',
	onclick: () => void,
	large = false
)}
	{#if blocked}
		<Tooltip.Root delayDuration={300}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						{variant}
						class="{large ? 'h-10 min-w-44 px-5' : 'h-9'} cursor-help gap-2 opacity-50"
						aria-disabled="true"
					>
						<span class="{icon} size-4" aria-hidden="true"></span>
						{label}
						<span class="sr-only">: {blocked}</span>
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty"
				>{blocked}</Tooltip.Content
			>
		</Tooltip.Root>
	{:else}
		<Button {variant} class="{large ? 'h-10 min-w-44 px-5' : 'h-9'} gap-2" {onclick}>
			<span class="{icon} size-4" aria-hidden="true"></span>
			{label}
		</Button>
	{/if}
{/snippet}

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet nodeCell(member: Member)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-2">
			{#if member.hostname || nodesKnown}
				<span class="truncate font-medium">{member.hostname || 'Unknown Node'}</span>
			{:else}
				{@render bar('h-4 w-20')}
			{/if}
			{#if member.leader}
				<span
					class="bg-zen-highlight text-zen-highlight-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
					>Leader</span
				>
			{/if}
			{#if member.local}
				<span
					class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
					>This Node</span
				>
			{/if}
		</span>
		<span class="flex min-w-0 items-center gap-2">
			<span class="text-muted-foreground truncate font-mono text-xs" title={member.id}
				>{member.id}</span
			>
			{#if member.maintenance}
				<span
					class="inline-flex shrink-0 items-center gap-1 rounded bg-amber-500/15 px-1.5 text-[11px] leading-5 font-medium text-amber-700 dark:text-amber-400"
					title={member.maintenance.reason || undefined}
				>
					<span class="icon-[lucide--wrench] size-3" aria-hidden="true"></span>
					{member.maintenance.state === 'entering' ? 'Entering Maintenance' : 'Maintenance'}
				</span>
			{/if}
		</span>
	</div>
{/snippet}

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet statusCell(member: Member)}
	{#if !nodesKnown}
		{@render bar('h-4 w-16')}
	{:else}
		<span class="inline-flex items-center gap-1.5">
			<span
				class="size-2 shrink-0 rounded-full {member.online
					? 'bg-green-600 dark:bg-green-500'
					: 'bg-red-600 dark:bg-red-500'}"
				aria-hidden="true"
			></span>
			{member.online ? 'Online' : 'Offline'}
		</span>
	{/if}
{/snippet}

{#snippet versionCell(member: Member)}
	{#if !nodesKnown}
		{@render bar('h-4 w-28')}
	{:else if member.version}
		<span class="font-mono text-xs whitespace-nowrap" title={member.commit || undefined}
			>{member.version}</span
		>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet fenceCell(member: Member)}
	{#if !nodesKnown}
		{@render bar('h-4 w-24')}
	{:else}
		<span
			class="whitespace-nowrap {member.fence.tone === 'ok'
				? 'text-green-700 dark:text-green-400'
				: member.fence.tone === 'warn'
					? 'text-amber-700 dark:text-amber-400'
					: 'text-muted-foreground'}"
			title={member.fence.detail}>{member.fence.label}</span
		>
	{/if}
{/snippet}

{#snippet monoCell(value: string)}
	{#if value}
		<span class="font-mono text-xs break-all">{value}</span>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet rowActions(member: Member)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {member.hostname || member.id}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-56"
				onCloseAutoFocus={(event) => {
					if (removing || exitingOffline || powerDialogs.confirm) event.preventDefault();
				}}
			>
				{#if member.hostname}
					<MenuAction
						label="Reboot…"
						icon="icon-[lucide--rotate-ccw]"
						blocked={powerBlock(member)}
						onSelect={() => openPowerConfirm(member.hostname, 'reboot')}
					/>
					<MenuAction
						label="Shut Down…"
						icon="icon-[lucide--power]"
						destructive
						blocked={powerBlock(member)}
						onSelect={() => openPowerConfirm(member.hostname, 'poweroff')}
					/>
					{#if member.maintenance}
						<MenuAction
							label="Exit Maintenance"
							icon="icon-[lucide--wrench]"
							blocked={powerExitBlock(member.hostname, member.online, member.maintenance)}
							onSelect={() => {
								if (member.online) void endNodeMaintenance(member.hostname);
								else exitingOffline = member;
							}}
						/>
					{:else}
						<MenuAction
							label="Enter Maintenance…"
							icon="icon-[lucide--wrench]"
							blocked={powerBlock(member)}
							onSelect={() => openPowerConfirm(member.hostname, 'maintenance')}
						/>
					{/if}
					{#if canReadPower(member.hostname)}
						<MenuAction
							label="Power History"
							icon="icon-[lucide--history]"
							blocked={member.online ? '' : 'This node is offline'}
							onSelect={() => openPowerHistory(member.hostname)}
						/>
					{/if}
					<DropdownMenu.Separator />
				{/if}
				<MenuAction
					label="Remove from Cluster"
					icon="icon-[lucide--user-x]"
					destructive
					blocked={removeBlock(member)}
					onSelect={() => (removing = member)}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Member>)}
	{@const member = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nodeCell(member)}
			<p class="text-muted-foreground truncate text-xs">
				{#if nodesKnown}{member.online ? 'Online' : 'Offline'} ·
				{/if}{member.role} · {member.address}
			</p>
		</div>
		{@render rowActions(member)}
	</div>
{/snippet}

{#snippet joinBanner(status: ClusterJoinStatus)}
	{@const phase = getClusterJoinPhaseMeta(status.phase)}
	{@const awaiting = status.awaitingPromotion === true}
	{@const target = Math.max(1, status.targetIndex ?? 1)}
	{@const progress =
		(status.targetIndex ?? 0) > 0
			? Math.max(
					0,
					Math.min(
						status.appliedIndex >= target ? 100 : 99,
						Math.floor((status.appliedIndex / target) * 100)
					)
				)
			: null}
	{@const friendly = status.lastError
		? getClusterJoinErrorMessage(status.lastError, status.retrying)
		: ''}
	<section
		class="bg-card rounded-lg border p-4 {friendly ? 'border-amber-500/40' : ''}"
		aria-live="polite"
	>
		<div class="flex flex-wrap items-start justify-between gap-3">
			<div class="flex min-w-0 items-start gap-2.5">
				<span
					class="mt-0.5 size-5 shrink-0 {status.retrying
						? 'icon-[lucide--loader-circle] animate-spin'
						: friendly
							? 'icon-[lucide--triangle-alert] text-amber-500'
							: 'icon-[lucide--log-in]'}"
					aria-hidden="true"
				></span>
				<div class="min-w-0">
					<h2 class="font-medium">
						Joining a Cluster · {awaiting ? 'Awaiting Promotion' : phase.label}
					</h2>
					<p class="text-muted-foreground mt-0.5 text-sm">
						{awaiting
							? 'This node has caught up with the cluster. The leader will promote it to a voting member.'
							: phase.description}
					</p>
				</div>
			</div>
			{#if canJoin || canReset}
				<div class="flex flex-wrap items-center gap-2">
					{#if canReset}
						{@render blockedButton(
							clustered ? 'Reset Cluster State' : 'Cancel Join',
							clustered ? 'icon-[lucide--rotate-ccw]' : 'icon-[lucide--x]',
							superBlock,
							'outline',
							() => (dialog = 'leave')
						)}
					{/if}
					{#if canJoin}
						{@render blockedButton(
							'Join Again',
							'icon-[lucide--log-in]',
							superBlock,
							'default',
							() => (dialog = 'join')
						)}
					{/if}
				</div>
			{/if}
		</div>
		{#if progress !== null}
			<div class="mt-4 space-y-1.5">
				<div class="flex items-center justify-between text-xs">
					<span class="text-muted-foreground tabular-nums">
						Synchronized {status.appliedIndex.toLocaleString()} of {status.targetIndex?.toLocaleString()}
						entries
					</span>
					<span class="font-medium tabular-nums">{progress}%</span>
				</div>
				<div
					class="bg-zen-accent/15 h-2 overflow-hidden rounded-full"
					role="progressbar"
					aria-label="Cluster state synchronized"
					aria-valuemin="0"
					aria-valuemax="100"
					aria-valuenow={progress}
				>
					<div class="bg-zen-accent h-full rounded-full" style:width="{progress}%"></div>
				</div>
			</div>
		{/if}
		{#if friendly}
			<div class="mt-4 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
				<p class="font-medium">
					{status.retrying
						? 'Retrying Automatically'
						: 'Action Required'}{#if status.attempts > 0}<span
							class="text-muted-foreground font-normal"
							>{` · Attempt ${status.attempts.toLocaleString()}`}</span
						>{/if}
				</p>
				<p class="text-muted-foreground mt-1">{friendly}</p>
				<details class="text-muted-foreground mt-2 text-xs">
					<summary class="cursor-pointer select-none">Technical Details</summary>
					<p class="bg-muted mt-1.5 max-h-24 overflow-auto rounded p-2 font-mono break-all">
						{status.lastError}
					</p>
				</details>
			</div>
		{/if}
	</section>
{/snippet}

{#snippet leaveBanner(status: ClusterLeaveStatus)}
	{@const phase = getClusterLeavePhaseMeta(status.phase)}
	{@const friendly = status.lastError ? getClusterLeaveErrorMessage(status.lastError) : ''}
	<section
		class="bg-card rounded-lg border p-4 {friendly ? 'border-amber-500/40' : ''}"
		aria-live="polite"
	>
		<div class="flex flex-wrap items-start justify-between gap-3">
			<div class="flex min-w-0 items-start gap-2.5">
				<span
					class="mt-0.5 size-5 shrink-0 {friendly
						? 'icon-[lucide--triangle-alert] text-amber-500'
						: 'icon-[lucide--loader-circle] animate-spin'}"
					aria-hidden="true"
				></span>
				<div class="min-w-0">
					<h2 class="font-medium">Leaving the Cluster · {phase.label}</h2>
					<p class="text-muted-foreground mt-0.5 text-sm">{phase.description}</p>
				</div>
			</div>
			{#if friendly}
				<div class="flex flex-wrap items-center gap-2">
					{#if status.phase !== 'cleaning'}
						<span class="inline-flex items-center gap-1">
							{@render blockedButton(
								'Cancel Leave',
								'icon-[lucide--undo-2]',
								superBlock,
								'outline',
								() => void cancelLeaveRequest()
							)}
							<Tooltip.Root delayDuration={150}>
								<Tooltip.Trigger
									type="button"
									aria-label="When to cancel"
									class="text-muted-foreground hover:text-foreground inline-flex size-5 items-center justify-center rounded-sm"
								>
									<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
								</Tooltip.Trigger>
								<Tooltip.Content side="top" class="max-w-64 text-left">
									Cancel only if the leader is gone. If it already removed this node, reset the node
									afterwards.
								</Tooltip.Content>
							</Tooltip.Root>
						</span>
					{/if}
					{@render blockedButton(
						'Force Local Reset…',
						'icon-[lucide--octagon-alert]',
						superBlock,
						'outline',
						() => (dialog = 'force')
					)}
					{@render blockedButton(
						'Retry Leave',
						'icon-[lucide--rotate-ccw]',
						superBlock,
						'default',
						() => (dialog = 'leave')
					)}
				</div>
			{/if}
		</div>
		{#if friendly}
			<div class="mt-4 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
				<p class="font-medium">Attention Required</p>
				<p class="text-muted-foreground mt-1">{friendly}</p>
				<details class="text-muted-foreground mt-2 text-xs">
					<summary class="cursor-pointer select-none">Technical Details</summary>
					<p class="bg-muted mt-1.5 max-h-24 overflow-auto rounded p-2 font-mono break-all">
						{status.lastError}
					</p>
				</details>
			</div>
		{/if}
	</section>
{/snippet}

{#snippet choice(
	title: string,
	icon: string,
	text: string,
	label: string,
	blocked: string,
	variant: 'default' | 'outline',
	onclick: () => void
)}
	<section
		class="bg-card flex flex-wrap items-start gap-x-5 gap-y-4 rounded-lg border p-5 @3xl:items-center @3xl:p-6"
	>
		<span
			class="bg-zen-highlight text-zen-highlight-foreground flex size-12 shrink-0 items-center justify-center rounded-xl"
			aria-hidden="true"><span class="{icon} size-6"></span></span
		>
		<div class="min-w-56 flex-1">
			<h2 class="text-base font-semibold">{title}</h2>
			<p class="text-muted-foreground mt-1 text-sm">{text}</p>
		</div>
		<div class="shrink-0 @3xl:self-center">
			{@render blockedButton(label, icon, blocked, variant, onclick, true)}
		</div>
	</section>
{/snippet}

<svelte:head><title>Cluster · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[carbon--assembly-cluster] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Data Center</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Cluster</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		{#if !restarting}
			<div class="flex items-center gap-2">
				{#if clustered && !leaving}
					{@render blockedButton(
						'Add Node',
						'icon-[lucide--plus]',
						superBlock,
						'default',
						() => (dialog = 'add')
					)}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<Button
									variant="outline"
									size="icon"
									class="size-9"
									aria-label="More cluster actions"
									{...props}
								>
									<span class="icon-[lucide--ellipsis] size-4" aria-hidden="true"></span>
								</Button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content
							align="end"
							class="w-52"
							onCloseAutoFocus={(event) => {
								if (dialog) event.preventDefault();
							}}
						>
							<MenuAction
								label="Leave Cluster"
								icon="icon-[lucide--log-out]"
								destructive
								blocked={superBlock}
								onSelect={() => (dialog = 'leave')}
							/>
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
				<Button
					variant="outline"
					size="icon"
					class="size-9"
					disabled={refreshing}
					onclick={() => void refresh()}
					aria-label="Refresh the cluster"
				>
					<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={refreshing}></span>
				</Button>
			</div>
		{/if}
	</header>

	{#if restarting}
		<div
			class="bg-card flex flex-col items-center justify-center gap-2 rounded-lg border px-4 py-16 text-center"
			role="status"
		>
			<span class="icon-[lucide--loader-circle] text-muted-foreground size-8 animate-spin"></span>
			<p class="mt-2 font-medium">Restarting Sylve</p>
			<p class="text-muted-foreground text-sm">
				This node left the cluster. The page refreshes by itself.
			</p>
		</div>
	{:else if !details}
		{#if loadFailed}
			<div
				class="bg-card flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4"
				role="alert"
			>
				<p class="text-sm">The cluster details couldn’t be loaded.</p>
				<Button variant="outline" size="sm" onclick={() => void refresh()}>Try Again</Button>
			</div>
		{:else}
			<div class="bg-card space-y-3 rounded-lg border p-4" role="status">
				<span class="sr-only">Loading the cluster</span>
				<span class="bg-muted block h-4 w-40 animate-pulse rounded-md" aria-hidden="true"></span>
				<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
			</div>
		{/if}
	{:else}
		<div class="grid gap-4">
			{#if leaveStatus?.phase}
				{@render leaveBanner(leaveStatus)}
			{/if}
			{#if activeJoin}
				{@render joinBanner(activeJoin)}
			{/if}

			{#if clustered}
				<div class="grid gap-4 @2xl:grid-cols-2 @5xl:grid-cols-4">
					<Panel title="Quorum" icon="icon-[lucide--activity]">
						{#if syncing}
							<p class="flex min-w-0 items-center gap-2.5">
								<span
									class="icon-[lucide--loader-circle] text-muted-foreground size-6 shrink-0 animate-spin"
									aria-hidden="true"
								></span>
								<span class="truncate text-[28px] leading-8 font-semibold tracking-tight"
									>Joining…</span
								>
							</p>
							<p class="text-muted-foreground mt-1 text-xs">Waiting for the cluster’s state</p>
						{:else if quorum}
							<p class="flex min-w-0 items-center gap-2.5">
								<span class="{quorumStyle[quorum].icon} size-6 shrink-0" aria-hidden="true"></span>
								<span class="truncate text-[28px] leading-8 font-semibold tracking-tight"
									>{quorumStyle[quorum].label}</span
								>
							</p>
							<p class="text-muted-foreground mt-1 text-xs">
								{voterTally.online} of {voterTally.total}
								{voterTally.total === 1 ? 'voter' : 'voters'} online
							</p>
						{:else}
							{@render bar('h-8 w-36')}
							{@render bar('mt-1.5 h-3 w-28')}
						{/if}
					</Panel>
					<Panel title="Leader" icon="icon-[lucide--crown]">
						{#if syncing}
							<p class="truncate text-[28px] leading-8 font-semibold tracking-tight">Joining…</p>
						{:else if nodesKnown || !leader}
							<p class="truncate text-[28px] leading-8 font-semibold tracking-tight">
								{leader ? leader.hostname || 'Unknown' : 'None'}
							</p>
						{:else}
							{@render bar('h-8 w-28')}
						{/if}
						<p class="text-muted-foreground mt-1 truncate font-mono text-xs">
							{leader?.address || (syncing ? 'Not known yet' : 'No leader elected')}
						</p>
					</Panel>
					<Panel title="This Node" icon="icon-[lucide--server]">
						{#if syncing}
							<p class="truncate text-[28px] leading-8 font-semibold tracking-tight">Joining…</p>
						{:else if nodesKnown}
							<p class="truncate text-[28px] leading-8 font-semibold tracking-tight">
								{self?.hostname || 'Unknown'}
							</p>
						{:else}
							{@render bar('h-8 w-28')}
						{/if}
						<p class="text-muted-foreground mt-1 truncate font-mono text-xs" title={details.nodeId}>
							{details.nodeId}
						</p>
					</Panel>
					<Panel title="Members" icon="icon-[lucide--users]">
						<p class="flex flex-wrap items-baseline gap-x-2">
							<span class="text-[28px] leading-8 font-semibold tracking-tight tabular-nums"
								>{list.length}</span
							>
							<span class="text-muted-foreground text-sm"
								>{list.length === 1 ? 'Node' : 'Nodes'}</span
							>
						</p>
						<p class="text-muted-foreground mt-1 truncate text-xs">
							{syncing ? 'Waiting for the cluster’s state' : memberDetail}
						</p>
					</Panel>
				</div>

				<DataTable
					data={syncing ? [] : list}
					{columns}
					getRowId={(member) => member.id}
					getRowLabel={(member) => member.hostname || member.id}
					initialSorting={[{ id: 'node', desc: false }]}
					initialPageSize={100}
					columnWidths={{ status: '7rem', role: '7rem', guests: '5rem', actions: '3.5rem' }}
					columnClasses={{ actions: 'pr-3' }}
					emptyMessage={syncing
						? 'Members appear once this node has the cluster’s state.'
						: 'No members have reported yet.'}
					compact
					{mobileRow}
				/>
			{:else if !activeJoin}
				<div class="grid gap-4">
					{#if stale}
						<section
							class="bg-card flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber-500/40 p-4"
							role="alert"
						>
							<div class="flex min-w-0 items-start gap-2.5">
								<span
									class="icon-[lucide--triangle-alert] mt-0.5 size-5 shrink-0 text-amber-500"
									aria-hidden="true"
								></span>
								<p class="text-sm">
									This node still has state from an earlier cluster. Reset it before creating or
									joining a cluster.
								</p>
							</div>
							{@render blockedButton(
								'Force Local Reset…',
								'icon-[lucide--octagon-alert]',
								superBlock,
								'outline',
								() => (dialog = 'force')
							)}
						</section>
					{/if}
					{@render choice(
						'Create a Cluster',
						'icon-[carbon--assembly-cluster]',
						'Start a cluster with this node as its first member. Add other nodes afterwards with a join key.',
						'Create Cluster',
						superBlock || (canCreate ? '' : 'Reset the earlier cluster state first'),
						'default',
						() => (dialog = 'create')
					)}
					{@render choice(
						'Join a Cluster',
						'icon-[lucide--log-in]',
						'Add this node to an existing cluster. Generate a join key on one of its nodes with Add Node first.',
						'Join Cluster',
						superBlock || (canJoin ? '' : 'Reset the earlier cluster state first'),
						'outline',
						() => (dialog = 'join')
					)}
				</div>
			{/if}
		</div>
	{/if}
</div>

{#if dialog === 'create'}
	<Create onClose={() => (dialog = null)} onDone={reloadAll} />
{:else if dialog === 'join'}
	<Join onClose={() => (dialog = null)} onDone={reloadAll} />
{:else if dialog === 'add'}
	<AddNode onClose={() => (dialog = null)} />
{:else if dialog === 'leave'}
	<Leave
		hostname={selfName}
		mode={!clustered ? 'cancel' : activeJoin ? 'reset' : 'leave'}
		onLeave={runLeave}
		onClose={() => (dialog = null)}
	/>
{:else if dialog === 'force'}
	<ForceReset
		nodeId={leaveStatus?.localNodeId || details?.nodeId || ''}
		onClose={() => (dialog = null)}
		onRestart={showRestart}
	/>
{/if}

{#if removing}
	<Remove member={removing} onClose={() => (removing = null)} onDone={reloadAll} />
{/if}

{#if exitingOffline}
	{@const member = exitingOffline}
	<Confirm
		title="Take {member.hostname} Out of Maintenance?"
		icon="icon-[lucide--wrench]"
		action="Exit Maintenance"
		busy="Exiting…"
		onConfirm={async () => {
			await endNodeMaintenance(member.hostname, member.id);
			return { error: '' };
		}}
		onClose={() => (exitingOffline = null)}
	>
		<span class="block">
			Once {member.hostname} leaves maintenance, the cluster may start the protected guests it still owns
			on other nodes, because it’s offline.
		</span>
	</Confirm>
{/if}
