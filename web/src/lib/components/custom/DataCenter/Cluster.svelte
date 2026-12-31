<script lang="ts">
	import {
		cancelLeave,
		getDetails,
		getJoinStatus,
		getLeaveStatus,
		getNodes,
		refreshClusterAfterLifecycleChange,
		resetCluster
	} from '$lib/api/cluster/cluster';
	import Create from '$lib/components/custom/Cluster/Create.svelte';
	import ForceReset from '$lib/components/custom/Cluster/ForceReset.svelte';
	import Join from '$lib/components/custom/Cluster/Join.svelte';
	import JoinInformation from '$lib/components/custom/Cluster/JoinInformation.svelte';
	import JoinProgress from '$lib/components/custom/Cluster/JoinProgress.svelte';
	import LeaveProgress from '$lib/components/custom/Cluster/LeaveProgress.svelte';
	import RemovePeer from '$lib/components/custom/Cluster/RemovePeer.svelte';
	import { peerRemovalHint } from '$lib/components/custom/Cluster/peer-removal';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import type {
		ClusterDetails,
		ClusterJoinStatus,
		ClusterLeaveStatus,
		ClusterNode
	} from '$lib/types/cluster/cluster';
	import { PeerRemovalConflictSchema } from '$lib/types/cluster/cluster';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import { connection, planClusterLeaveRestart, reload } from '$lib/stores/api.svelte';
	import { isSuperuser } from '$lib/stores/permissions.svelte';
	import { endNodeMaintenance, powerExitBlock } from '$lib/stores/power.svelte';
	import { getClusterLeaveErrorMessage } from '$lib/utils/cluster';
	import { fenceSummary, withFreeze, type FenceSummary } from '$lib/utils/system/fencing.svelte';
	import { handleAPIError, isAPIResponse, removeCache, updateCache } from '$lib/utils/http';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';
	import { onMount } from 'svelte';
	import { resource, watch } from 'runed';

	interface Data {
		cluster: ClusterDetails;
	}

	let { data }: { data: Data } = $props();
	let reloadFlag = $state(false);

	// svelte-ignore state_referenced_locally
	const datacenter = resource(
		() => 'cluster-info',
		async () => {
			const res = await getDetails();
			if (isAPIResponse(res)) {
				return data.cluster;
			}

			updateCache('cluster-info', res);
			return res;
		},
		{ initialValue: data.cluster }
	);

	let pendingRecoveryTimer: ReturnType<typeof setTimeout> | null = null;
	let pendingJoinTimer: ReturnType<typeof setTimeout> | null = null;
	let pendingLeaveTimer: ReturnType<typeof setTimeout> | null = null;
	let joinStatus = $state<ClusterJoinStatus | null>(null);
	let leaveStatus = $state<ClusterLeaveStatus | null>(null);
	let leaveRestarting = $state(false);
	let leaveRequestPending = $state(false);
	let guestOnlyLeaveConflict = $state(false);
	let activeJoinStatus = $derived(
		joinStatus && joinStatus.phase !== 'voter' && joinStatus.phase !== 'not_started'
			? joinStatus
			: null
	);
	let joinStatusPollingActive = false;
	let leaveStatusPollingActive = false;
	let recoveryAttempts = 0;
	let recoveryActive = false;

	function hasCompleteClusterNodeSnapshot(
		details: ClusterDetails | null | undefined,
		clusterNodes: ClusterNode[]
	): boolean {
		if (!details?.cluster?.enabled) return true;

		const raftNodes = details.nodes ?? [];
		return (
			raftNodes.length > 0 &&
			raftNodes.every((raftNode) =>
				clusterNodes.some((clusterNode) => clusterNode.nodeUUID === raftNode.id)
			)
		);
	}

	async function recoverClusterSnapshot() {
		if (!recoveryActive || hasCompleteClusterNodeSnapshot(datacenter.current, nodes.current)) {
			return;
		}

		recoveryAttempts += 1;
		await Promise.allSettled([datacenter.refetch(), nodes.refetch()]);

		if (
			!recoveryActive ||
			hasCompleteClusterNodeSnapshot(datacenter.current, nodes.current) ||
			recoveryAttempts >= 8
		) {
			return;
		}

		pendingRecoveryTimer = setTimeout(() => {
			void recoverClusterSnapshot();
		}, 1000);
	}

	function startRecovery() {
		stopRecovery();
		recoveryActive = true;
		recoveryAttempts = 0;
		void recoverClusterSnapshot();
	}

	function stopRecovery() {
		recoveryActive = false;
		if (pendingRecoveryTimer) {
			clearTimeout(pendingRecoveryTimer);
			pendingRecoveryTimer = null;
		}
	}

	function formatSylveBuild(version: unknown, commit: unknown): string {
		const normalizedVersion = String(version ?? '').trim();
		const normalizedCommit = String(commit ?? '').trim();
		if (!normalizedVersion) return '—';
		if (!normalizedCommit || normalizedCommit.toLowerCase() === 'unknown') return normalizedVersion;
		return `${normalizedVersion} - ${normalizedCommit}`;
	}

	async function refreshJoinStatus() {
		if (!joinStatusPollingActive) return;
		// A join that failed before clustering started leaves the node disabled,
		// so its status still has to be shown.
		if (datacenter.current.cluster.raftBootstrap === true) {
			joinStatus = null;
			return;
		}

		const result = await getJoinStatus();
		if (!isAPIResponse(result)) {
			joinStatus = result;
		}
		if (joinStatusPollingActive && (isAPIResponse(result) || joinStatus?.retrying)) {
			pendingJoinTimer = setTimeout(() => {
				void refreshJoinStatus();
			}, 3000);
		}
	}

	function stopJoinStatusPolling() {
		joinStatusPollingActive = false;
		if (pendingJoinTimer) {
			clearTimeout(pendingJoinTimer);
			pendingJoinTimer = null;
		}
	}

	function startJoinStatusPolling() {
		stopJoinStatusPolling();
		joinStatusPollingActive = true;
		void refreshJoinStatus();
	}

	function showClusterLeaveRestart() {
		planClusterLeaveRestart();
		leaveRestarting = true;
		stopRecovery();
		stopJoinStatusPolling();
		stopLeaveStatusPolling();
	}

	async function refreshLeaveStatus() {
		if (!leaveStatusPollingActive) return;
		const wasActive = Boolean(leaveStatus?.phase);
		const result = await getLeaveStatus();
		if (!isAPIResponse(result)) {
			leaveStatus = result;
			if (result.phase) {
				planClusterLeaveRestart();
			} else if (!result.enabled && datacenter.current.cluster.enabled) {
				showClusterLeaveRestart();
			} else if (!leaveRestarting && connection.plannedRestart) {
				connection.plannedRestart = null;
			}
			if (
				wasActive !== Boolean(result.phase) ||
				result.enabled !== datacenter.current.cluster.enabled
			) {
				await Promise.allSettled([datacenter.refetch(), nodes.refetch()]);
			}
		}
		// Idle nodes don't need polling: any leave or removal rewrites the
		// cluster record, whose SSE refresh restarts this loop.
		if (leaveStatusPollingActive && (isAPIResponse(result) || leaveStatus?.phase)) {
			pendingLeaveTimer = setTimeout(() => {
				void refreshLeaveStatus();
			}, 3000);
		}
	}

	function stopLeaveStatusPolling() {
		leaveStatusPollingActive = false;
		if (pendingLeaveTimer) {
			clearTimeout(pendingLeaveTimer);
			pendingLeaveTimer = null;
		}
	}

	function startLeaveStatusPolling() {
		stopLeaveStatusPolling();
		leaveStatusPollingActive = true;
		void refreshLeaveStatus();
	}

	watch(
		() => reloadFlag,
		() => {
			if (reloadFlag) {
				reloadFlag = false;
				if (leaveRestarting) return;
				void datacenter.refetch().then(() => {
					startJoinStatusPolling();
					startLeaveStatusPolling();
				});
				void nodes.refetch();
				startRecovery();
			}
		}
	);

	watch(
		() => reload.datacenterDetailsPulse,
		() => {
			if (leaveRestarting) return;
			void datacenter.refetch().then(() => {
				startJoinStatusPolling();
				startLeaveStatusPolling();
			});
			void nodes.refetch();
			startRecovery();
		}
	);

	watch(
		() => reload.datacenterNodesPulse,
		() => {
			if (leaveRestarting) return;
			void Promise.allSettled([datacenter.refetch(), nodes.refetch()]);
		}
	);

	onMount(() => {
		startJoinStatusPolling();
		startLeaveStatusPolling();
		return () => {
			stopRecovery();
			stopJoinStatusPolling();
			stopLeaveStatusPolling();
		};
	});

	let canReset = $derived(datacenter.current.cluster.enabled === true || activeJoinStatus !== null);
	let canCreate = $derived(
		datacenter.current.cluster.raftBootstrap === null &&
			datacenter.current.cluster.enabled === false &&
			activeJoinStatus === null
	);

	// A failed join can be replaced by a new one; a running one can't.
	let canJoin = $derived(
		datacenter.current.cluster.raftBootstrap !== true &&
			datacenter.current.cluster.enabled === false &&
			!activeJoinStatus?.retrying
	);

	let isLeaderUi = $derived(datacenter.current.leaderId === datacenter.current.nodeId);
	let activeRows = $state<Array<Row & { leader: boolean }> | null>(null);
	let selectedPeerRow = $derived<(Row & { leader: boolean }) | null>(activeRows?.[0] ?? null);

	let canRemovePeer = $derived(
		isLeaderUi && !leaveStatus?.phase && selectedPeerRow !== null && !selectedPeerRow.leader
	);

	let superBlock = $derived(isSuperuser() ? '' : 'Only superusers can change the cluster');
	let pendingJoin = $derived(
		datacenter.current.cluster.enabled !== true && activeJoinStatus !== null
	);
	let resetDescription = $derived(
		pendingJoin
			? 'This stops the join. Nothing on this node changes: its notes, backup targets, jobs, guests and users stay as they are.'
			: 'This clears the cluster data on THIS node: notes, backup targets and jobs, replication policies, encryption keys it only got from other nodes, cluster SSH keys, maintenance state, guest ID claims and events. Queued and running guest tasks are marked as failed. Guests, users and permissions stay. This action cannot be undone.'
	);
	let leaveGuests = $state<string[]>([]);
	let leavePolicies = $state<{ id: string; name: string; hint: string }[]>([]);

	let nodes = resource(
		() => 'cluster-nodes',
		async (key, prevKey, { signal }) => {
			const result = await getNodes(signal);
			if (hasCompleteClusterNodeSnapshot(datacenter.current, result)) {
				await updateCache('cluster-nodes', result);
			} else {
				await removeCache('cluster-nodes');
			}
			return result;
		},
		{ initialValue: [] as ClusterNode[] }
	);

	let selectedNode = $derived(
		nodes.current.find((node) => node.nodeUUID === selectedPeerRow?.id) ?? null
	);
	let canExitMaintenance = $derived(
		!!selectedNode?.maintenance &&
			!powerExitBlock(
				selectedNode.hostname || selectedNode.nodeUUID,
				selectedNode.status === 'online',
				selectedNode.maintenance
			)
	);
	let exitingMaintenance = $state(false);
	let offlineExit = $state<ClusterNode | null>(null);
	let offlineExitOpen = $state(false);
	let offlineExitName = $derived(offlineExit ? offlineExit.hostname || offlineExit.nodeUUID : '');

	async function exitMaintenance(node: ClusterNode) {
		if (node.status !== 'online') {
			offlineExit = node;
			offlineExitOpen = true;
			return;
		}
		exitingMaintenance = true;
		try {
			await endNodeMaintenance(node.hostname);
		} finally {
			exitingMaintenance = false;
		}
	}

	function esc(value: unknown): string {
		return String(value ?? '')
			.replace(/&/g, '&amp;')
			.replace(/</g, '&lt;')
			.replace(/>/g, '&gt;')
			.replace(/"/g, '&quot;')
			.replace(/'/g, '&#39;');
	}

	function usageCell(cell: CellComponent): string {
		const percent = Math.min(100, Math.max(0, Number(cell.getValue()) || 0));
		return `<div class="flex items-center gap-1.5"><div class="h-1.5 w-12 overflow-hidden rounded bg-muted"><div class="h-full rounded bg-primary" style="width:${Math.round(percent)}%"></div></div><span class="text-muted-foreground text-xs">${Math.round(percent)}%</span></div>`;
	}

	let modals = $state({
		create: {
			open: false
		},
		view: {
			open: false
		},
		join: {
			open: false
		},
		reset: {
			open: false
		},
		forceReset: {
			open: false
		},
		remove: {
			open: false
		}
	});

	let query = $state('');

	let table = $derived.by(() => {
		const rows: Row[] = [];
		const columns: Column[] = [
			{
				field: 'hostname',
				title: 'Hostname',
				formatter: (cell: CellComponent) => {
					const data = cell.getRow().getData() as Row & {
						leader?: boolean;
						status?: string;
						hostname?: string;
						maintenance?: boolean;
					};

					const online = data.status === 'online';
					const icon = online ? 'mdi--server' : 'mdi--server-off';
					const iconCls = data.maintenance
						? 'text-amber-500'
						: online
							? 'text-green-500'
							: 'text-muted-foreground';
					const tip = data.maintenance ? ` title="${esc('In maintenance')}"` : '';
					const name = data.hostname || String(data.id ?? '');
					const nameHtml = data.leader
						? `<span class="inline-flex items-center gap-1"><span class="icon-[mdi--crown] h-3.5 w-3.5 text-muted-foreground"></span><span>${esc(name)}</span></span>`
						: esc(name);
					return `<span class="inline-flex items-center gap-1.5"><span class="icon-[${icon}] h-4 w-4 ${iconCls}"${tip}></span><span>${nameHtml}</span></span>`;
				}
			},
			{
				field: 'status',
				title: 'Status',
				formatter: (cell: CellComponent) => {
					const data = cell.getRow().getData() as Row;
					const online = data.status === 'online';
					const icon = online ? 'mdi--check-circle' : 'mdi--close-circle';
					const iconCls = online ? 'text-green-500' : 'text-muted-foreground';
					return `<span class="inline-flex items-center gap-1"><span class="icon-[${icon}] h-4 w-4 ${iconCls}"></span><span class="text-muted-foreground">${online ? 'Online' : 'Offline'}</span></span>`;
				}
			},
			{
				field: 'suffrage',
				title: 'Suffrage',
				formatter: (cell: CellComponent) => {
					let value = '';
					switch (cell.getValue()) {
						case 'voter':
							value = 'Voter';
							break;
						case 'nonvoter':
							value = 'Non Voter';
							break;
						case 'staging':
							value = 'Staging';
							break;
						default:
							value = 'Unknown';
					}

					return value;
				}
			},
			{
				field: 'sylveVersion',
				title: 'Sylve Version',
				formatter: (cell: CellComponent) => {
					const data = cell.getRow().getData() as Row;
					return `<span class="font-mono text-xs">${esc(formatSylveBuild(cell.getValue(), data.sylveCommit))}</span>`;
				}
			},
			{
				field: 'fence',
				title: 'Fencing',
				minWidth: 170,
				formatter: (cell: CellComponent) => {
					const summary = cell.getValue() as FenceSummary | undefined;
					if (!summary) return '';
					const tone =
						summary.tone === 'ok'
							? 'text-green-500'
							: summary.tone === 'warn'
								? 'text-amber-500'
								: 'text-muted-foreground';
					return `<span class="inline-flex items-center gap-1.5" title="${esc(summary.detail)}"><span class="${summary.icon} h-4 w-4 shrink-0 -translate-y-px ${tone}"></span><span>${esc(summary.label)}</span></span>`;
				}
			},
			{
				field: 'address',
				title: 'Address',
				formatter: (cell: CellComponent) => {
					return `<span class="font-mono text-xs">${esc(cell.getValue())}</span>`;
				}
			},
			{
				field: 'guestCount',
				title: 'Guests',
				formatter: (cell: CellComponent) => {
					return String(cell.getValue() ?? 0);
				}
			},
			{
				field: 'cpuUsage',
				title: 'CPU',
				formatter: usageCell
			},
			{
				field: 'memoryUsage',
				title: 'RAM',
				formatter: usageCell
			},
			{
				field: 'diskUsage',
				title: 'Disk',
				formatter: usageCell
			},
			{
				field: 'id',
				title: 'Node ID',
				formatter: (cell: CellComponent) => {
					return `<span class="font-mono text-xs">${esc(cell.getValue())}</span>`;
				}
			}
		];

		const nodesById = new Map(nodes.current.map((node) => [node.nodeUUID, node]));

		for (const node of datacenter.current.nodes ?? []) {
			const health = nodesById.get(node.id);

			rows.push({
				id: node.id,
				leader: node.isLeader,
				address: node.address,
				suffrage: node.suffrage,
				hostname: health?.hostname ?? '',
				sylveVersion: health?.sylveVersion ?? '',
				sylveCommit: health?.sylveCommit ?? '',
				status: health?.status ?? 'offline',
				maintenance: !!health?.maintenance,
				fence: withFreeze(fenceSummary(health?.fence), health?.freeze),
				guestCount: node.guestIDs?.length ?? health?.guestIDs?.length ?? 0,
				cpuUsage: health?.cpuUsage ?? 0,
				memoryUsage: health?.memoryUsage ?? 0,
				diskUsage: health?.diskUsage ?? 0
			});
		}

		return {
			rows,
			columns
		};
	});

	async function runLeave(retainGuests?: boolean) {
		if (leaveRequestPending) return;
		leaveRequestPending = true;
		const ownsRestartPlan = planClusterLeaveRestart();
		stopLeaveStatusPolling();
		try {
			const response = await resetCluster(retainGuests);
			if (response.error) {
				if (ownsRestartPlan) connection.plannedRestart = null;
				reloadFlag = true;
				startLeaveStatusPolling();
				if (response.message === 'peer_removal_blocked') {
					const parsed = PeerRemovalConflictSchema.safeParse(response.data);
					guestOnlyLeaveConflict =
						parsed.success &&
						parsed.data.dependencies.length > 0 &&
						parsed.data.dependencies.every((dep) => dep.kind === 'guest');
					leaveGuests = parsed.success
						? parsed.data.dependencies.map((dep) => dep.name || String(dep.id))
						: [];
					leavePolicies = parsed.success
						? parsed.data.dependencies
								.filter((dep) => dep.kind === 'replication_policy')
								.map((dep) => ({
									id: dep.id,
									name: dep.name || dep.id,
									hint: peerRemovalHint(dep.resolution)
								}))
						: [];
				} else {
					guestOnlyLeaveConflict = false;
					leavePolicies = [];
				}
				if (!guestOnlyLeaveConflict) {
					handleAPIError(response);
					const detail = Array.isArray(response.error)
						? response.error.join(', ')
						: String(response.error || response.message);
					toast.error(getClusterLeaveErrorMessage(`${response.message}: ${detail}`), {
						position: 'bottom-center'
					});
				}
				modals.reset.open = false;
				return;
			}
			guestOnlyLeaveConflict = false;
			leavePolicies = [];
			if (response.message === 'cluster_join_cancelled') {
				if (ownsRestartPlan) connection.plannedRestart = null;
				modals.reset.open = false;
				reloadFlag = true;
				startJoinStatusPolling();
				toast.success('Join cancelled', { position: 'bottom-center' });
				return;
			}
			showClusterLeaveRestart();
			await refreshClusterAfterLifecycleChange();
			modals.reset.open = false;
			toast.success('Cluster leave completed. Sylve is restarting…', {
				position: 'bottom-center'
			});
		} finally {
			leaveRequestPending = false;
		}
	}

	async function cancelLeaveRequest() {
		const response = await cancelLeave();
		if (response.error) {
			handleAPIError(response);
			toast.error(getClusterLeaveErrorMessage(String(response.message)), {
				position: 'bottom-center'
			});
			return;
		}
		if (connection.plannedRestart) connection.plannedRestart = null;
		reloadFlag = true;
		toast.success('Cluster leave cancelled', { position: 'bottom-center' });
	}
</script>

<svelte:head><title>Cluster · Data Center</title></svelte:head>

{#snippet button(type: string, icon: string, title: string, disabled: boolean, blocked = '')}
	<Button
		onclick={() => {
			switch (type) {
				case 'create':
					modals.create.open = true;
					break;
				case 'join':
					modals.join.open = true;
					break;
				case 'reset':
					modals.reset.open = true;
					break;
				case 'force-reset':
					modals.forceReset.open = true;
					break;
				case 'remove':
					modals.remove.open = true;
					break;
				case 'exit-maintenance':
					if (selectedNode) void exitMaintenance(selectedNode);
					break;
			}
		}}
		size="sm"
		variant="outline"
		class="h-6.5 disabled:pointer-events-auto!"
		disabled={disabled || !!blocked}
		title={blocked || undefined}
	>
		<div class="flex items-center">
			<span class="icon-[{icon}] mr-1 h-4 w-4"></span>
			<span>{title}</span>
		</div>
	</Button>
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		{#if !leaveRestarting}
			<Search bind:query />
			{#if activeJoinStatus}
				<JoinProgress status={activeJoinStatus} />
			{/if}
			{#if leaveStatus?.phase}
				<LeaveProgress
					status={leaveStatus}
					onRetry={() => (modals.reset.open = true)}
					onCancel={cancelLeaveRequest}
					onForceReset={() => (modals.forceReset.open = true)}
					blocked={superBlock}
				/>
			{/if}

			{#if datacenter.current.cluster.enabled}
				<Button onclick={() => (modals.view.open = true)} size="sm" class="h-6  ">
					<div class="flex items-center">
						<span class="icon-[mdi--eye] mr-1 h-4 w-4"></span>

						<span>View Join Information</span>
					</div>
				</Button>
			{/if}

			{#if canCreate}
				{@render button(
					'create',
					'oui--ml-create-population-job',
					'Create Cluster',
					!canCreate,
					superBlock
				)}
			{/if}

			{#if canJoin}
				{@render button('join', 'grommet-icons--cluster', 'Join Cluster', !canJoin, superBlock)}
			{/if}

			{#if canReset && !leaveStatus?.phase}
				{@render button(
					'reset',
					pendingJoin ? 'mdi--close' : 'mdi--refresh',
					pendingJoin ? 'Cancel Join' : 'Leave / Reset Cluster',
					!canReset,
					superBlock
				)}
			{/if}

			{#if canRemovePeer}
				{@render button('remove', 'mdi--account-remove-outline', 'Remove Peer', false, superBlock)}
			{/if}

			{#if canExitMaintenance}
				{@render button(
					'exit-maintenance',
					'mdi--wrench-check-outline',
					'Exit Maintenance',
					exitingMaintenance
				)}
			{/if}
		{/if}
	</div>
	{#if guestOnlyLeaveConflict && !leaveRestarting}
		<div class="m-3 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
			<p class="font-medium">These guests still belong to this node</p>
			<p class="text-muted-foreground mt-1 text-xs break-words">{leaveGuests.join(', ')}</p>
			<p class="text-muted-foreground mt-2">
				Leave anyway to keep them on this node as standalone guests.
			</p>
			<div class="mt-3 flex items-center gap-2">
				<Button
					size="sm"
					disabled={leaveRequestPending || !!superBlock}
					onclick={() => runLeave(true)}
				>
					{leaveRequestPending ? 'Leaving…' : 'Leave and keep guests'}
				</Button>
				<Button
					size="sm"
					variant="outline"
					disabled={leaveRequestPending}
					onclick={() => (guestOnlyLeaveConflict = false)}
				>
					Cancel
				</Button>
			</div>
		</div>
	{/if}
	{#if leavePolicies.length > 0 && !leaveRestarting}
		<div class="m-3 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
			<p class="font-medium">These replication policies still use this node</p>
			<ul class="text-muted-foreground mt-1 space-y-0.5 text-xs break-words">
				{#each leavePolicies as policy (policy.id)}
					<li>
						<span class="text-foreground font-medium">{policy.name}</span>{policy.hint
							? ` · ${policy.hint}`
							: ''}
					</li>
				{/each}
			</ul>
			<div class="mt-3 flex items-center gap-2">
				<Button size="sm" variant="outline" onclick={() => (leavePolicies = [])}>Close</Button>
			</div>
		</div>
	{/if}

	{#if leaveRestarting}
		<div class="flex flex-1 flex-col items-center justify-center gap-2 text-center">
			<span class="icon-[mdi--restart] h-10 w-10 animate-spin text-muted-foreground"></span>
			<p class="font-medium">Restarting Sylve</p>
			<p class="text-sm text-muted-foreground">
				This node left the cluster. The page will refresh automatically.
			</p>
		</div>
	{:else}
		<TreeTable
			data={table}
			name="cluster-nodes-tt"
			bind:query
			bind:parentActiveRow={activeRows}
			multipleSelect={false}
			dataTree={false}
		/>
	{/if}
</div>

<Create bind:open={modals.create.open} bind:reload={reloadFlag} />

<JoinInformation bind:open={modals.view.open} />

<Join bind:open={modals.join.open} bind:reload={reloadFlag} />

<RemovePeer bind:open={modals.remove.open} bind:reload={reloadFlag} node={selectedPeerRow} />

<AlertDialog
	open={modals.reset.open}
	description={resetDescription}
	confirmLabel={pendingJoin ? 'Cancel Join' : 'Continue'}
	actions={{
		onConfirm: async () => {
			await runLeave();
		},
		onCancel: () => {
			modals.reset.open = false;
		}
	}}
></AlertDialog>

<AlertDialog
	open={offlineExitOpen}
	title={`Take ${offlineExitName} out of maintenance?`}
	description={`Once ${offlineExitName} leaves maintenance, the cluster may start the protected guests it still owns on other nodes, because it’s offline.`}
	confirmLabel="Exit Maintenance"
	loadingLabel="Exiting…"
	keepOpenOnConfirm
	onOpenChange={(open) => {
		if (!open) offlineExitOpen = false;
	}}
	actions={{
		onConfirm: async () => {
			if (offlineExit) await endNodeMaintenance(offlineExitName, offlineExit.nodeUUID);
			offlineExitOpen = false;
		},
		onCancel: () => {
			offlineExitOpen = false;
		}
	}}
></AlertDialog>

<ForceReset
	bind:open={modals.forceReset.open}
	nodeId={leaveStatus?.localNodeId || datacenter.current.nodeId}
	onRestart={showClusterLeaveRestart}
/>
