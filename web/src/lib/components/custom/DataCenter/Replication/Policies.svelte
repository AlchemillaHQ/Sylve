<script lang="ts">
	import {
		cancelReplicationPolicyDelete,
		createReplicationPolicy,
		deleteReplicationPolicy,
		failoverReplicationPolicy,
		getReplicationHA,
		getReplicationQuarantine,
		listReplicationPolicies,
		runReplicationPolicy,
		updateReplicationPolicy,
		type ReplicationPolicyInput,
		type ReplicationPolicyTargetInput
	} from '$lib/api/cluster/replication';
	import { getSimpleJails } from '$lib/api/jail/jail';
	import { getSimpleVMs } from '$lib/api/vm/vm';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Table from '$lib/components/ui/table/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type {
		ReplicationHAStatus,
		ReplicationPolicy,
		ReplicationQuarantineListing
	} from '$lib/types/cluster/replication';
	import { allowed } from '$lib/stores/permissions.svelte';
	import {
		quarantineBytes,
		replicationError
	} from '$lib/components/zen/Datacenter/Replication/replication';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import Claim from './Claim.svelte';
	import ForceDelete from './ForceDelete.svelte';
	import HAStrip from './HAStrip.svelte';
	import Quarantine from './Quarantine.svelte';
	import type { SimpleJail } from '$lib/types/jail/jail';
	import type { SimpleVm } from '$lib/types/vm/vm';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import { handleAPIError, isRequestCancellation, removeCache, updateCache } from '$lib/utils/http';
	import { convertDbTime, cronToHuman } from '$lib/utils/time';
	import { renderWithIcon } from '$lib/utils/table';
	import { watch } from 'runed';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';

	interface Data {
		policies: ReplicationPolicy[];
		nodes: ClusterNode[];
	}

	type EditableTarget = {
		nodeId: string;
		weight: string;
	};

	type PendingPolicyDelete = {
		id: number;
		name: string;
		protectionState: string;
	};

	type PolicyTargetSyncState = 'active' | 'ready' | 'failed' | 'stale' | 'pending' | 'untargeted';
	type PolicyTargetSync = {
		nodeId: string;
		label: string;
		weight?: number;
		state: PolicyTargetSyncState;
		dotColor: string;
		statusLabel: string;
		verifiedAt?: string;
		readyUntil?: string;
		datasetProgress?: string;
		detail?: string;
	};
	type PolicyTargetSyncDetails = Partial<
		Pick<PolicyTargetSync, 'verifiedAt' | 'readyUntil' | 'datasetProgress' | 'detail'>
	>;
	type PolicyProtectionLabel =
		| 'Unprotected'
		| 'Blocked'
		| 'Deleting'
		| 'Suspended'
		| 'Failed'
		| 'Degraded'
		| 'Syncing'
		| 'Initializing'
		| 'Protected'
		| 'Eligible';

	const targetSyncColors: Record<PolicyTargetSyncState, string> = {
		active: '#3b82f6',
		ready: '#22c55e',
		failed: '#ef4444',
		stale: '#f59e0b',
		pending: '#6b7280',
		untargeted: '#9ca3af'
	};
	const protectionStyles: Record<PolicyProtectionLabel, { icon: string; className: string }> = {
		Unprotected: { icon: 'mdi:shield-off-outline', className: 'text-gray-500' },
		Blocked: { icon: 'mdi:alert-octagon', className: 'text-red-500' },
		Deleting: { icon: 'mdi:delete-clock', className: 'text-amber-500' },
		Suspended: { icon: 'mdi:pause-circle-outline', className: 'text-blue-500' },
		Failed: { icon: 'mdi:close-circle', className: 'text-red-500' },
		Degraded: { icon: 'mdi:alert-circle-outline', className: 'text-amber-500' },
		Syncing: { icon: 'mdi:progress-clock', className: 'text-blue-500' },
		Initializing: { icon: 'mdi:progress-clock', className: 'text-blue-500' },
		Protected: { icon: 'mdi:shield-check', className: 'text-green-500' },
		Eligible: { icon: 'mdi:check-circle', className: 'text-green-500' }
	};

	type PolicyStep = 'workload' | 'failover' | 'targets' | 'advanced' | 'review';

	type FailoverMode = 'safe' | 'force';
	type FailoverModeOption = {
		value: FailoverMode;
		title: string;
		description: string;
		impact: string;
	};

	const FORCE_RECOVERY_CONFIRM_TEXT = 'FORCE';
	const POLICY_SAVE_REFRESH_ATTEMPTS = 6;
	const POLICY_SAVE_REFRESH_DELAY_MS = 250;

	function failoverModeOptions(ownerOnline: boolean): FailoverModeOption[] {
		const options: FailoverModeOption[] = [];
		if (ownerOnline) {
			options.push({
				value: 'safe',
				title: 'Safe move',
				description: 'Move service cleanly to another node.',
				impact: 'Current active node is demoted and data is synced before promotion.'
			});
		}

		options.push({
			value: 'force',
			title: 'Force recovery',
			description: 'Recover quickly when current active node is unreachable.',
			impact: 'May lose the newest writes that never reached other nodes.'
		});

		return options;
	}

	function normalizeFailoverMode(mode: FailoverMode, ownerOnline: boolean): FailoverMode {
		if (!ownerOnline) return 'force';
		return mode;
	}

	function validateFailoverAction(input: {
		mode: FailoverMode;
		ownerOnline: boolean;
		confirmDataLoss: boolean;
		forceConfirmationText: string;
	}): string | null {
		if (input.mode === 'safe' && !input.ownerOnline) {
			return 'Safe move is unavailable because the current active node appears down. Use Force recovery.';
		}

		if (input.mode === 'force' && !input.confirmDataLoss) {
			return 'Force recovery requires data-loss acknowledgement before you can continue.';
		}

		if (
			input.mode === 'force' &&
			String(input.forceConfirmationText || '')
				.trim()
				.toUpperCase() !== FORCE_RECOVERY_CONFIRM_TEXT
		) {
			return `Type ${FORCE_RECOVERY_CONFIRM_TEXT} to confirm Force recovery.`;
		}

		return null;
	}

	function normalizeErrorInput(value: unknown): string {
		if (Array.isArray(value)) {
			return value.map((item) => String(item || '')).join(' ');
		}
		return String(value || '');
	}

	function userFailoverErrorMessage(message: unknown, error: unknown): string {
		const combined = `${normalizeErrorInput(message).toLowerCase()} ${normalizeErrorInput(error).toLowerCase()}`;

		if (combined.includes('cluster_requires_min_three_voters')) {
			return 'Replication HA requires at least 3 configured Raft voters.';
		}
		if (
			combined.includes('policy_requires_min_one_target') ||
			combined.includes('policy_requires_min_two_targets')
		) {
			return 'This policy needs at least one target server.';
		}
		if (combined.includes('policy_requires_remote_target')) {
			return 'At least one target must be different from the effective runner node.';
		}
		if (combined.includes('transition_would_remove_remote_target')) {
			return 'This move would leave no remote target for replication; adjust targets first.';
		}
		if (combined.includes('quorum_lost')) {
			return 'Cluster quorum is unavailable. Bring quorum back before running this action.';
		}

		if (combined.includes('transition_already_running')) {
			return 'A move is already running for this policy. Wait for it to finish and try again.';
		}
		if (combined.includes('safe_failover_requires_online_owner')) {
			return 'Safe move needs the current active node online. Use Force recovery only if the node is down.';
		}
		if (combined.includes('confirm_data_loss_required')) {
			return 'Force recovery needs data-loss confirmation before starting.';
		}
		if (combined.includes('owner_powered_off_confirmation_required')) {
			return 'Confirm that the active node is powered off. It has no armed fencing, so its copy may still be running.';
		}
		if (combined.includes('replication_target_not_configured_for_policy')) {
			return "The selected target server is not in this policy's target list.";
		}
		if (combined.includes('replication_target_node_offline')) {
			return 'The selected target server is offline. Choose an online target.';
		}
		if (combined.includes('no_healthy_target_nodes')) {
			return 'No healthy target server is available for this policy right now.';
		}
		if (combined.includes('replication_target_same_as_owner')) {
			return 'The target server must be different from the current active server.';
		}
		if (combined.includes('promote_unresolved')) {
			return "That target was mid-way through taking a new copy when the active node failed, so it can't be promoted safely.";
		}
		if (combined.includes('no_complete_verified_generation')) {
			return 'No target has a complete, verified copy to recover from yet.';
		}
		if (combined.includes('force_failover_requires_quorum')) {
			return 'Force recovery requires cluster quorum. Bring enough nodes online and try again.';
		}
		if (combined.includes('not_leader')) {
			return 'This node is no longer cluster leader. Retry in a few seconds.';
		}

		return 'Could not start failover. Check cluster status and try again.';
	}

	function userPolicySaveErrorMessage(message: unknown, error: unknown): string {
		const combined = `${normalizeErrorInput(message).toLowerCase()} ${normalizeErrorInput(error).toLowerCase()}`;
		if (combined.includes('cluster_requires_min_three_voters')) {
			return 'Replication HA requires at least 3 configured Raft voters.';
		}
		if (
			combined.includes('policy_requires_min_one_target') ||
			combined.includes('policy_requires_min_two_targets')
		) {
			return 'Add at least one target server.';
		}
		if (combined.includes('policy_requires_remote_target')) {
			return 'At least one target must be different from the effective runner node.';
		}
		if (combined.includes('quorum_lost')) {
			return 'Cluster quorum is unavailable. Retry after quorum is restored.';
		}
		if (combined.includes('cluster_protocol_outdated')) {
			return 'Update Sylve on every node before turning on the DEGRADED handoff.';
		}
		if (combined.includes('auto_force_requires_fencing_on_node')) {
			return 'Auto (force) needs working fencing on every node it uses. Check Fencing on each node summary, or choose Auto (safe).';
		}
		return policyModal.edit ? 'Failed to update policy' : 'Failed to create policy';
	}

	function userPolicyActionErrorMessage(message: unknown, error: unknown): string {
		const combined = `${normalizeErrorInput(message).toLowerCase()} ${normalizeErrorInput(error).toLowerCase()}`;
		if (combined.includes('cluster_requires_min_three_voters')) {
			return 'Replication HA requires at least 3 configured Raft voters.';
		}
		if (
			combined.includes('policy_requires_min_one_target') ||
			combined.includes('policy_requires_min_two_targets')
		) {
			return 'This policy needs at least one target server.';
		}
		if (combined.includes('policy_requires_remote_target')) {
			return 'This policy needs at least one remote target from its effective runner node.';
		}
		if (combined.includes('quorum_lost')) {
			return 'Cluster quorum is unavailable. Retry after quorum is restored.';
		}
		return '';
	}

	function isPolicyDeleteCleanupIncomplete(message: unknown, error: unknown): boolean {
		const combined = `${normalizeErrorInput(message).toLowerCase()} ${normalizeErrorInput(error).toLowerCase()}`;
		return combined.includes('replication_policy_delete_cleanup_incomplete');
	}

	function userPolicyDeleteErrorMessage(message: unknown, error: unknown): string {
		const combined = `${normalizeErrorInput(message).toLowerCase()} ${normalizeErrorInput(error).toLowerCase()}`;

		if (combined.includes('replication_policy_delete_cleanup_incomplete')) {
			return 'Cleanup is incomplete; the policy remains safely disabled. Retry when all cluster nodes are available.';
		}
		if (
			combined.includes('policy_transition_in_progress') ||
			combined.includes('cannot_delete_policy_during_failover') ||
			combined.includes('transition_in_progress')
		) {
			return 'This policy is currently moving between nodes. Wait for that operation to finish, then retry.';
		}
		if (combined.includes('quorum')) {
			return 'Cluster quorum is unavailable. Restore quorum, then retry cleanup.';
		}
		if (
			combined.includes('not_leader') ||
			combined.includes('not the leader') ||
			combined.includes('leadership')
		) {
			return 'The cluster leader changed during deletion. Wait a few seconds, then retry.';
		}
		if (
			combined.includes('node_unavailable') ||
			combined.includes('node_id_unavailable') ||
			combined.includes('node offline') ||
			combined.includes('unreachable') ||
			combined.includes('connection refused') ||
			combined.includes('no route to host')
		) {
			return 'A cluster node is unavailable. Bring all nodes back online, then retry cleanup.';
		}
		if (
			combined.includes('replication_policy_delete_revalidation_failed') ||
			combined.includes('owner_epoch') ||
			combined.includes('cas_conflict')
		) {
			return 'Policy ownership changed during cleanup. Refresh the policy state, then retry.';
		}
		if (
			combined.includes('replication_policy_delete_cleanup_unavailable') ||
			combined.includes('replication_service_unavailable')
		) {
			return 'Replication cleanup is temporarily unavailable. Restore the replication service, then retry.';
		}
		if (
			combined.includes('replication_policy_not_found') ||
			combined.includes('record not found')
		) {
			return 'This policy no longer exists. Refresh the policy list.';
		}
		if (combined.includes('timeout') || combined.includes('deadline exceeded')) {
			return 'Deletion timed out before cleanup was confirmed. Check cluster health, then retry.';
		}
		if (
			combined.includes('request failed') ||
			combined.includes('failed to fetch') ||
			combined.includes('network error') ||
			combined.includes('econnreset') ||
			combined.includes('econnrefused')
		) {
			return 'The delete request could not be completed. Check your connection and cluster status, then retry.';
		}

		return 'Could not delete the policy. Check the reported error and cluster status, then retry.';
	}

	function describePolicyHAReasons(reasons: string[]): string {
		const values = (reasons || []).map((value) =>
			String(value || '')
				.trim()
				.toLowerCase()
		);
		if (values.includes('cluster_requires_min_three_voters')) {
			return 'Replication HA requires at least 3 configured Raft voters.';
		}
		if (
			values.includes('policy_requires_min_one_target') ||
			values.includes('policy_requires_min_two_targets')
		) {
			return 'This policy needs at least one target server.';
		}
		if (values.includes('policy_requires_remote_target')) {
			return 'At least one target must be different from the effective runner node.';
		}
		if (values.includes('transition_would_remove_remote_target')) {
			return 'This move would leave no remote target for replication.';
		}
		if (values.includes('quorum_lost')) {
			return 'Cluster quorum is unavailable.';
		}
		if (values.includes('backup_job_runner_rebind_pending')) {
			return 'Backup jobs are still being assigned to the new active node.';
		}
		if (values.includes('backup_job_runner_rebind_repair_required')) {
			return 'One or more backup jobs require repair after ownership changed.';
		}
		if (values.includes('auto_force_inactive_no_fencing')) {
			return 'Automatic failover is inactive: a node this policy uses has no working fencing.';
		}
		return 'This policy is currently blocked by HA constraints.';
	}

	type SourceModeCard = {
		value: 'follow_active' | 'pinned_primary';
		title: string;
		description: string;
	};

	type FailoverCard = {
		value: 'manual' | 'auto_safe' | 'auto_force';
		title: string;
		description: string;
		impact: string;
		dangerous?: boolean;
	};

	const sourceModeCards: SourceModeCard[] = [
		{
			value: 'follow_active',
			title: 'Stay with whichever node is currently active',
			description: 'After any move, this new active node becomes the new source.'
		},
		{
			value: 'pinned_primary',
			title: 'Keep one preferred primary node',
			description: 'Use one fixed primary node as the source until you change it.'
		}
	];

	const failoverCards: FailoverCard[] = [
		{
			value: 'manual',
			title: 'Manual only',
			description: 'No automatic move when the active node goes down.',
			impact: 'An admin chooses when and where to move the workload.'
		},
		{
			value: 'auto_safe',
			title: 'Automatic safe handoff',
			description: 'Automatically hand off only while the active server is reachable.',
			impact:
				'If the active server is unreachable, wait for it to return or force recovery manually.'
		},
		{
			value: 'auto_force',
			title: 'Automatic force recovery',
			description: 'Automatically recover even when clean handoff is impossible.',
			impact: 'Fastest recovery, but newest writes may be lost.',
			dangerous: true
		}
	];

	let { data }: { data: Data } = $props();

	// svelte-ignore state_referenced_locally
	let nodes = $state(data.nodes);

	let jails = $state<SimpleJail[]>([]);

	let vms = $state<SimpleVm[]>([]);

	let reload = $state(false);
	let query = $state('');
	let activeRows: Row[] | null = $state(null);
	let deleteModalOpen = $state(false);
	let policyDeleting = $state(false);
	let pendingPolicyDelete = $state<PendingPolicyDelete | null>(null);
	let failoverModalOpen = $state(false);
	let policySaving = $state(false);
	let jailsLoading = $state(false);
	let vmsLoading = $state(false);
	let jailsLoadedForNode = $state('');
	let vmsLoadedForNode = $state('');
	let freshnessNow = $state(Date.now());
	let periodicRefreshRunning = false;
	let policyRefreshGeneration = 0;
	let jailLoadGeneration = 0;
	let vmLoadGeneration = 0;
	let jailLoadController: AbortController | null = null;
	let vmLoadController: AbortController | null = null;

	// svelte-ignore state_referenced_locally
	let policies = $state<ReplicationPolicy[]>(data.policies);

	let ha = $state<ReplicationHAStatus | null>(null);
	let quarantine = $state<ReplicationQuarantineListing | null>(null);
	let quarantineOpen = $state(false);
	let claimOpen = $state(false);
	let forceDeleteOpen = $state(false);
	let cancelDeleteOpen = $state(false);
	let pendingCancelDelete = $state<{ id: number; name: string } | null>(null);
	let canModify = $derived(allowed('Sys.Modify', '/'));

	async function refreshHA() {
		const result = await getReplicationHA().catch(() => null);
		if (result) ha = result;
	}

	async function refreshQuarantine() {
		const result = await getReplicationQuarantine().catch(() => null);
		if (result) quarantine = result;
	}

	async function refreshPolicyList() {
		const generation = ++policyRefreshGeneration;
		const refreshedPolicies = await listReplicationPolicies();
		if (generation !== policyRefreshGeneration) return;

		updateCache('replication-policies', refreshedPolicies);
		policies = refreshedPolicies;
	}

	watch(
		() => reload,
		(value) => {
			if (!value) return;
			void refreshPolicyList().catch(() => undefined);
			void refreshHA();
			void refreshQuarantine();
			reload = false;
		}
	);

	onMount(() => {
		void refreshHA();
		void refreshQuarantine();
		const timer = window.setInterval(() => {
			freshnessNow = Date.now();
			void refreshHA();
			void refreshQuarantine();
			if (periodicRefreshRunning || policySaving) return;

			periodicRefreshRunning = true;
			const generation = policyRefreshGeneration;
			const previousPolicies = policies;
			void listReplicationPolicies()
				.then((refreshedPolicies) => {
					if (generation !== policyRefreshGeneration || policySaving) return;

					// Array API failures collapse to an empty array. Do not blank a healthy
					// table during background polling when we cannot distinguish that from
					// a legitimate remote deletion; an explicit reload can reconcile deletions.
					if (previousPolicies.length > 0 && refreshedPolicies?.length === 0) {
						return;
					}

					updateCache('replication-policies', refreshedPolicies);
					policies = refreshedPolicies;
				})
				.catch(() => undefined)
				.finally(() => {
					periodicRefreshRunning = false;
				});
		}, 30_000);

		return () => window.clearInterval(timer);
	});

	let selectedPolicyId = $derived.by(() => {
		if (!activeRows || activeRows.length !== 1) return 0;
		const parsed = Number(activeRows[0].id);
		if (!Number.isFinite(parsed) || parsed <= 0) return 0;
		return parsed;
	});

	let policyModal = $state({
		open: false,
		edit: false,
		name: '',
		description: '',
		guestType: 'vm' as 'vm' | 'jail',
		workloadNodeId: '',
		guestId: '',
		sourceMode: 'follow_active' as 'follow_active' | 'pinned_primary',
		sourceNodeId: '',
		failbackMode: 'manual' as 'manual' | 'auto',
		failoverMode: 'manual' as 'manual' | 'auto_safe' | 'auto_force',
		confirmAutoForce: false,
		cronExpr: '*/15 * * * *',
		enabled: true,
		crashRecovery: true,
		crashRestartMax: 3,
		poolHealthCheck: true,
		poolCapacityPct: 90,
		poolDegradedFailover: false,
		targets: [{ nodeId: '', weight: '100' }] as EditableTarget[]
	});

	const policySteps: Array<{ value: PolicyStep; label: string }> = [
		{ value: 'workload', label: 'Workload' },
		{ value: 'failover', label: 'Failover' },
		{ value: 'targets', label: 'Targets' },
		{ value: 'advanced', label: 'Advanced' },
		{ value: 'review', label: 'Review' }
	];

	let policyStep = $state<PolicyStep>('workload');

	let policyStepIndex = $derived.by(() =>
		Math.max(
			0,
			policySteps.findIndex((step) => step.value === policyStep)
		)
	);

	let isLastPolicyStep = $derived.by(() => policyStepIndex === policySteps.length - 1);
	let maxTargetRows = $derived.by(() => {
		const workloadNodeID = String(policyModal.workloadNodeId || '').trim();
		return Math.max(1, nodes.length - (workloadNodeID ? 1 : 0));
	});
	let canAddTargetRow = $derived.by(() => policyModal.targets.length < maxTargetRows);
	let reviewWorkload = $derived.by(() => {
		const guestId = String(policyModal.guestId || '').trim();
		if (!guestId) return 'None';
		const id = Number.parseInt(guestId, 10);
		const name =
			policyModal.guestType === 'jail'
				? jails.find((jail) => jail.ctId === id)?.name
				: vms.find((vm) => vm.rid === id)?.name;
		const type = policyModal.guestType === 'jail' ? 'Jail' : 'VM';
		return name ? `${type} ${guestId} - ${name}` : `${type} ${guestId}`;
	});
	let reviewSchedule = $derived.by(() => {
		const cron = String(policyModal.cronExpr || '').trim();
		if (!cron) return 'None';
		const human = scheduleLabel(cron);
		if (human === cron) return cron;
		return `${human} (${cron})`;
	});

	let failoverModal = $state({
		mode: 'safe' as 'safe' | 'force',
		targetNodeId: '',
		movePinnedSource: true,
		confirmDataLoss: false,
		forceConfirmText: ''
	});

	let selectedPolicyName = $derived.by(() => {
		if (selectedPolicyId === 0) return '';
		return policies.find((policy) => policy.id === selectedPolicyId)?.name || '';
	});

	let selectedPolicy = $derived.by(() => {
		if (selectedPolicyId === 0) return null;
		return policies.find((policy) => policy.id === selectedPolicyId) || null;
	});

	let nodeNameByID = $derived.by(() => {
		const out: Record<string, string> = {};
		for (const node of nodes) {
			out[node.nodeUUID] = node.hostname || node.nodeUUID;
		}
		return out;
	});

	function workloadKey(guestType: string, guestId: number): string {
		return `${guestType}:${guestId}`;
	}

	let workloadNames = $state<Record<string, string>>({});
	let workloadNameLoadGeneration = 0;

	async function resolveWorkloadNames(signal: AbortSignal): Promise<Record<string, string>> {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const workloadsByNode = new Map<string, ReplicationPolicy[]>();
		for (const policy of policies) {
			const nodeId = String(policy.activeNodeId || policy.sourceNodeId || '').trim();
			const hostname = nodeNameByID[nodeId];
			if (!hostname) continue;
			const workloads = workloadsByNode.get(hostname) || [];
			workloads.push(policy);
			workloadsByNode.set(hostname, workloads);
		}

		const names: Record<string, string> = {};
		await Promise.all(
			Array.from(workloadsByNode.entries()).map(async ([hostname, workloads]) => {
				if (workloads.some((workload) => workload.guestType === 'vm')) {
					try {
						for (const vm of await getSimpleVMs(hostname, signal)) {
							names[workloadKey('vm', vm.rid)] = vm.name;
						}
					} catch {
						// Keep ID-only labels when this node cannot be reached.
					}
				}
				if (workloads.some((workload) => workload.guestType === 'jail')) {
					try {
						for (const jail of await getSimpleJails(hostname, signal)) {
							names[workloadKey('jail', jail.ctId)] = jail.name;
						}
					} catch {
						// Keep ID-only labels when this node cannot be reached.
					}
				}
			})
		);
		return names;
	}

	watch(
		() =>
			policies
				.map((policy) => {
					const nodeId = String(policy.activeNodeId || policy.sourceNodeId || '').trim();
					return `${policy.guestType}:${policy.guestId}:${nodeNameByID[nodeId] || ''}`;
				})
				.sort()
				.join('|'),
		() => {
			const generation = ++workloadNameLoadGeneration;
			const controller = new AbortController();
			void resolveWorkloadNames(controller.signal).then((names) => {
				if (generation === workloadNameLoadGeneration && !controller.signal.aborted) {
					workloadNames = names;
				}
			});
			return () => controller.abort();
		}
	);

	function compactNodeLabel(nodeId: string): string {
		const value = String(nodeId || '').trim();
		if (!value) return '-';
		const known = nodeNameByID[value];
		if (known) return known;
		return value.length > 12 ? `${value.slice(0, 8)}...` : value;
	}

	function escapeHtml(value: unknown): string {
		return String(value ?? '').replace(/[&<>"']/g, (character) => {
			const entities: Record<string, string> = {
				'&': '&amp;',
				'<': '&lt;',
				'>': '&gt;',
				'"': '&quot;',
				"'": '&#39;'
			};
			return entities[character] || character;
		});
	}

	function scheduleLabel(cronExpr: string): string {
		const value = String(cronExpr || '').trim();
		if (!value) return '-';
		try {
			return cronToHuman(value);
		} catch {
			return value;
		}
	}

	function sourceModeSummary(sourceMode: string): string {
		return sourceMode === 'pinned_primary'
			? 'Preferred primary node'
			: 'Follow current active node';
	}

	function failoverModeSummary(failoverMode: string): string {
		if (failoverMode === 'auto_force') return 'Auto force recovery';
		if (failoverMode === 'auto_safe') return 'Auto safe handoff';
		return 'Manual moves only';
	}

	function failbackModeSummary(failbackMode: string): string {
		return failbackMode === 'auto' ? 'Auto move back' : 'Manual move back';
	}

	function pendingReadinessLabel(reason: string): string {
		const normalized = String(reason || '')
			.trim()
			.toLowerCase();
		if (!normalized) return '';
		if (
			normalized === 'replication_generation_commit_in_progress' ||
			normalized.endsWith('_in_progress')
		) {
			return 'Syncing';
		}
		if (
			normalized === 'awaiting_post_transition_validation' ||
			(normalized.startsWith('awaiting_') && normalized.endsWith('_validation'))
		) {
			return 'Validating';
		}
		if (normalized.endsWith('_requires_validation')) {
			return 'Needs sync';
		}
		return '';
	}

	function policyModeSummary(policy: ReplicationPolicy): string {
		return `${failoverModeSummary(policy.failoverMode)} | ${sourceModeSummary(policy.sourceMode)} | ${failbackModeSummary(policy.failbackMode)}`;
	}

	function makeTargetSync(
		nodeId: string,
		label: string,
		weight: number | undefined,
		state: PolicyTargetSyncState,
		statusLabel: string,
		details: PolicyTargetSyncDetails = {}
	): PolicyTargetSync {
		return {
			nodeId,
			label,
			weight,
			state,
			statusLabel,
			dotColor: targetSyncColors[state],
			...details
		};
	}

	function resolvePolicyTargetSync(policy: ReplicationPolicy): PolicyTargetSync[] {
		const ownerNodeID = String(policy.activeNodeId || policy.sourceNodeId || '').trim();
		const orderedTargets = [...(policy.targets || [])].sort(
			(a, b) => Number(b.weight || 0) - Number(a.weight || 0)
		);
		const configuredTargetIDs = orderedTargets
			.map((target) => String(target.nodeId || '').trim())
			.filter((id) => id.length > 0);
		const targetSet = new Set(configuredTargetIDs);
		const targetWeightByID: Record<string, number> = {};
		const targetByID: Record<string, (typeof orderedTargets)[number]> = {};
		for (const t of policy.targets || []) {
			const id = String(t.nodeId || '').trim();
			if (!id) continue;
			targetWeightByID[id] = Number(t.weight) || 0;
			targetByID[id] = t;
		}

		const now = freshnessNow;
		const allNodeIDs = Array.from(
			new Set(
				[ownerNodeID, ...configuredTargetIDs, ...nodes.map((node) => node.nodeUUID)].filter(
					(nodeID) => nodeID.length > 0
				)
			)
		);

		return allNodeIDs.map((nodeID) => {
			const label = compactNodeLabel(nodeID);

			if (nodeID === ownerNodeID) {
				return makeTargetSync(
					nodeID,
					label,
					targetWeightByID[nodeID] ?? undefined,
					'active',
					'Active'
				);
			}

			if (!targetSet.has(nodeID)) {
				return makeTargetSync(nodeID, label, undefined, 'untargeted', 'Not targeted');
			}

			const weight = targetWeightByID[nodeID];
			const target = targetByID[nodeID];
			const lastError = String(target?.lastError || '').trim();
			const lastVerifiedAt = String(target?.lastVerifiedAt || '').trim();
			const readyUntil = String(target?.readyUntil || '').trim();
			const lastVerifiedAtMs = Date.parse(lastVerifiedAt);
			const readyUntilMs = Date.parse(readyUntil);
			const requiredDatasetCount = Number(target?.requiredDatasetCount || 0);
			const completedDatasetCount = Number(target?.completedDatasetCount || 0);
			const datasetProgress =
				requiredDatasetCount > 0
					? `${completedDatasetCount}/${requiredDatasetCount} ${requiredDatasetCount === 1 ? 'dataset' : 'datasets'}`
					: undefined;
			const targetHasReadiness = Boolean(
				target?.ready ||
				String(target?.generationId || '').trim() ||
				lastVerifiedAt ||
				readyUntil ||
				lastError ||
				requiredDatasetCount > 0 ||
				completedDatasetCount > 0
			);
			const targetGenerationReady = Boolean(
				target?.ready &&
				String(target.generationId || '').trim() &&
				Number(target.ownerEpoch || 0) === Number(policy.ownerEpoch || 0) &&
				requiredDatasetCount > 0 &&
				completedDatasetCount === requiredDatasetCount &&
				Number.isFinite(lastVerifiedAtMs) &&
				Number.isFinite(readyUntilMs) &&
				readyUntilMs > now
			);
			const pendingLabel = pendingReadinessLabel(lastError);
			const readinessDetails: PolicyTargetSyncDetails = {
				verifiedAt: lastVerifiedAt || undefined,
				readyUntil: readyUntil || undefined,
				datasetProgress
			};

			if (pendingLabel) {
				return makeTargetSync(nodeID, label, weight, 'pending', pendingLabel, {
					...readinessDetails,
					detail: lastError
				});
			}

			if (lastError) {
				return makeTargetSync(nodeID, label, weight, 'failed', 'Error', {
					...readinessDetails,
					detail: lastError
				});
			}

			if (targetGenerationReady) {
				return makeTargetSync(nodeID, label, weight, 'ready', 'Ready', readinessDetails);
			}

			if (
				targetHasReadiness &&
				(Number.isFinite(lastVerifiedAtMs) ||
					(target?.ready && Number.isFinite(readyUntilMs) && readyUntilMs <= now))
			) {
				return makeTargetSync(nodeID, label, weight, 'stale', 'Stale', readinessDetails);
			}

			if (targetHasReadiness) {
				return makeTargetSync(nodeID, label, weight, 'pending', 'Pending', readinessDetails);
			}

			return makeTargetSync(nodeID, label, weight, 'pending', 'Pending');
		});
	}

	function resolvePolicyProtection(
		policy: ReplicationPolicy,
		targetSync: PolicyTargetSync[]
	): PolicyProtectionLabel {
		const protectionState = String(policy.protectionState || '')
			.trim()
			.toLowerCase();
		if (protectionState === 'deleting') return 'Deleting';
		if (!policy.enabled) return 'Unprotected';
		if (!policy.haEligible) return 'Blocked';
		if (protectionState === 'suspended') return 'Suspended';
		if (protectionState === 'unprotected') return 'Unprotected';

		const targetStates = targetSync
			.filter((target) => target.state !== 'active' && target.state !== 'untargeted')
			.map((target) => target.state);
		const syncing = targetSync.some(
			(target) => target.state === 'pending' && target.statusLabel === 'Syncing'
		);
		if (
			policy.haDegraded ||
			targetStates.some((state) => state === 'failed' || state === 'stale')
		) {
			return 'Degraded';
		}
		if (syncing) return 'Syncing';

		const lastStatus = String(policy.lastStatus || '')
			.trim()
			.toLowerCase();
		if (lastStatus === 'blocked') return 'Blocked';
		if (lastStatus === 'failed') return 'Failed';
		if (lastStatus === 'degraded' || protectionState === 'degraded') return 'Degraded';
		if (
			protectionState === 'initializing' ||
			targetStates.length === 0 ||
			targetStates.some((state) => state === 'pending')
		) {
			return 'Initializing';
		}
		if (protectionState === 'armed' || targetStates.every((state) => state === 'ready')) {
			return 'Protected';
		}

		return 'Eligible';
	}

	let nodeOptions = $derived.by(() =>
		nodes.map((node) => ({
			value: node.nodeUUID,
			label: `${node.hostname} (${node.nodeUUID.slice(0, 8)})`
		}))
	);

	let nodeStatusByID = $derived.by(() => {
		const out: Record<string, string> = {};
		for (const node of nodes) {
			out[node.nodeUUID] = String(node.status || '')
				.trim()
				.toLowerCase();
		}
		return out;
	});

	function isOnlineNode(nodeId: string): boolean {
		return nodeStatusByID[String(nodeId || '').trim()] === 'online';
	}

	let sourceNodeOptions = $derived.by(() => [{ value: '', label: 'None' }, ...nodeOptions]);
	let workloadNodeOptions = $derived.by(() => [...nodeOptions]);
	let selectedPolicyOwnerNodeId = $derived.by(() =>
		String(selectedPolicy?.activeNodeId || selectedPolicy?.sourceNodeId || '').trim()
	);
	let selectedPolicyOwnerOnline = $derived.by(() =>
		selectedPolicyOwnerNodeId ? isOnlineNode(selectedPolicyOwnerNodeId) : true
	);
	let selectedPolicyOwnerFenced = $derived.by(
		() =>
			nodes.find((node) => node.nodeUUID === selectedPolicyOwnerNodeId)?.fence?.state === 'armed'
	);
	let selectedPolicyFreeze = $derived(
		ha?.freezes.find((freeze) => freeze.nodeId === selectedPolicyOwnerNodeId) ?? null
	);

	let failoverNeedsOwnerOff = $derived(
		failoverModal.mode === 'force' && !selectedPolicyOwnerOnline && !selectedPolicyOwnerFenced
	);
	let failoverModeCards = $derived.by(() => failoverModeOptions(selectedPolicyOwnerOnline));

	let failoverTargetOptions = $derived.by(() => {
		const policy = selectedPolicy;
		if (!policy) {
			return [{ value: '', label: 'Auto-pick the best eligible target' }, ...nodeOptions];
		}

		const ownerNodeID = (policy.activeNodeId || policy.sourceNodeId || '').trim();
		const configuredTargets = new Set(
			policy.targets
				.map((target) => String(target.nodeId || '').trim())
				.filter((value) => value.length > 0 && value !== ownerNodeID)
		);
		const scopedOptions = nodeOptions.filter(
			(option) =>
				configuredTargets.has(option.value) &&
				isOnlineNode(option.value) &&
				!nodes.some((node) => node.nodeUUID === option.value && node.maintenance)
		);
		return [{ value: '', label: 'Auto-pick the best eligible target' }, ...scopedOptions];
	});
	let failoverTargetHint = $derived.by(() => {
		if (!selectedPolicy) return '';
		if (failoverTargetOptions.length > 1) return '';
		return 'No online target server is currently available for this policy.';
	});

	let guestOptions = $derived.by(() => {
		const nodeId = String(policyModal.workloadNodeId || '').trim();
		if (!nodeId) return [];
		if (policyModal.guestType === 'vm') {
			if (vmsLoadedForNode !== nodeId) return [];
			return vms.map((vm) => ({ value: String(vm.rid), label: `${vm.name} (RID ${vm.rid})` }));
		}
		if (jailsLoadedForNode !== nodeId) return [];
		return jails.map((jail) => ({
			value: String(jail.ctId),
			label: `${jail.name} (CTID ${jail.ctId})`
		}));
	});

	function policyWorkloadLabel(policy: ReplicationPolicy): string {
		const id = policy.guestId;
		const idPrefix = policy.guestType === 'jail' ? 'CTID' : 'RID';
		const name = workloadNames[workloadKey(policy.guestType, id)];
		return name ? `${name} (${idPrefix} ${id})` : `${idPrefix} ${id}`;
	}

	const policyColumns: Column[] = [
		{ field: 'id', title: 'ID', visible: false },
		{
			field: 'status',
			title: 'Status',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as {
					enabled: boolean;
					lastStatus: string;
					transitionState: string;
					transitionError: string;
					isSyncing: boolean;
					haReasons: string[];
					frozen: boolean;
				};
				const icons = [];
				if (row.enabled) {
					icons.push(renderWithIcon('mdi:check-circle', 'Enabled', 'text-green-500'));
				} else {
					icons.push(renderWithIcon('mdi:close-circle', 'Disabled', 'text-red-500'));
				}
				if (row.frozen) {
					icons.push(
						renderWithIcon(
							'mdi:snowflake',
							'Frozen',
							'text-sky-500',
							'The active node is frozen, so this guest doesn’t fail over'
						)
					);
				}

				const transitionState = String(row.transitionState || 'none');
				if (
					transitionState !== 'none' &&
					transitionState !== 'completed' &&
					transitionState !== 'failed'
				) {
					const phaseLabels: Record<string, string> = {
						demoting: 'Demoting',
						catchup: 'Catching Up',
						promoting: 'Promoting'
					};
					if (transitionState === 'promoting' && row.transitionError) {
						icons.push(
							renderWithIcon(
								'mdi:alert-circle-outline',
								'Can’t Start on New Node',
								'text-red-500',
								row.transitionError
							)
						);
						return `<div class="flex flex-col gap-1">${icons.join(' ')}</div>`;
					}
					icons.push(
						renderWithIcon(
							'mdi:swap-horizontal-bold',
							phaseLabels[transitionState] || transitionState,
							'text-blue-500'
						)
					);
					return `<div class="flex flex-col gap-1">${icons.join(' ')}</div>`;
				}

				const healthReasons = row.haReasons || [];
				if (healthReasons.includes('backup_job_runner_rebind_repair_required')) {
					icons.push(renderWithIcon('mdi:wrench-clock', 'Backup repair required', 'text-red-500'));
				} else if (healthReasons.includes('backup_job_runner_rebind_pending')) {
					icons.push(
						renderWithIcon('mdi:server-network', 'Backup runner pending', 'text-amber-500')
					);
				}
				if (healthReasons.includes('auto_force_inactive_no_fencing')) {
					icons.push(
						renderWithIcon(
							'mdi:alert-circle-outline',
							'Auto failover inactive',
							'text-amber-500',
							'A node this policy uses has no working fencing'
						)
					);
				}

				const lastStatus = String(row.lastStatus || '').toLowerCase();
				if (row.isSyncing) {
					icons.push(renderWithIcon('mdi:progress-clock', 'Syncing', 'text-blue-500'));
				} else if (lastStatus === 'success') {
					icons.push(renderWithIcon('mdi:check-circle', 'Success', 'text-green-500'));
				} else if (lastStatus === 'failed') {
					icons.push(renderWithIcon('mdi:close-circle', 'Failed', 'text-red-500'));
				} else if (lastStatus === 'degraded') {
					icons.push(renderWithIcon('mdi:alert-circle-outline', 'Degraded', 'text-amber-500'));
				} else if (lastStatus === 'blocked') {
					icons.push(renderWithIcon('mdi:alert-octagon', 'Blocked', 'text-red-500'));
				} else if (lastStatus === 'running') {
					icons.push(renderWithIcon('mdi:progress-clock', 'Running', 'text-yellow-500'));
				}

				return `<div class="flex flex-col gap-1">${icons.join(' ')}</div>`;
			}
		},
		{ field: 'name', title: 'Policy' },
		{
			field: 'workload',
			title: 'Workload',
			formatter: (cell: CellComponent) => {
				const data = cell.getRow().getData();
				const icon =
					data.guestType === 'jail' ? 'hugeicons:prison' : 'material-symbols:monitor-outline';
				return renderWithIcon(icon, String(cell.getValue()));
			}
		},
		{ field: 'activeNode', title: 'Active Node' },
		{
			field: 'mode',
			title: 'Behavior',
			formatter: (cell: CellComponent) =>
				`<div class="flex flex-col gap-1">${String(cell.getValue() || '')
					.split(' | ')
					.map((part) => `<span>${escapeHtml(part)}</span>`)
					.join('')}</div>`
		},
		{
			field: 'haState',
			title: 'Protection',
			cellClick: (_event: UIEvent, cell: CellComponent) => {
				if (cell.getValue() !== 'Deleting') return;
				const id = Number(cell.getRow().getData().id);
				openCancelDelete(policies.find((policy) => policy.id === id));
			},
			formatter: (cell: CellComponent) => {
				const label = String(cell.getValue() || 'Eligible') as PolicyProtectionLabel;
				const style = protectionStyles[label] || protectionStyles.Eligible;
				return renderWithIcon(
					style.icon,
					label,
					style.className,
					label === 'Deleting' && canModify ? 'Click to cancel the delete' : ''
				);
			}
		},
		{
			field: 'targets',
			title: 'Targets',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as {
					nodeSyncStatuses: PolicyTargetSync[];
				};
				const statuses = row.nodeSyncStatuses;
				if (!statuses || !statuses.length) return '-';

				const tracked = statuses.filter((s) => s.state !== 'untargeted');

				const nodeHtml = (s: (typeof statuses)[number]) => {
					const roleLabel = s.state === 'active' ? 'Active' : s.statusLabel;
					const priorityLabel = s.weight !== undefined ? `Priority ${s.weight}` : '';
					const verifiedLabel = s.verifiedAt ? `Verified ${convertDbTime(s.verifiedAt)}` : '';
					const readyUntilLabel = s.readyUntil ? `Ready until ${convertDbTime(s.readyUntil)}` : '';
					const progressLabel = s.datasetProgress || '';
					const tooltip = [
						`${s.label}: ${roleLabel}`,
						priorityLabel,
						verifiedLabel,
						readyUntilLabel,
						progressLabel,
						s.detail || ''
					]
						.filter(Boolean)
						.join(' | ');
					const summaryLabel = progressLabel || roleLabel;
					return `<span class="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs" title="${escapeHtml(tooltip)}"><span class="inline-block h-2 w-2 shrink-0 translate-y-px rounded-full" style="background-color:${s.dotColor}"></span><span class="font-medium leading-none">${escapeHtml(s.label)}</span>${s.weight !== undefined ? `<span class="leading-none">(${s.weight})</span>` : ''}<span class="text-muted-foreground leading-none">- ${escapeHtml(summaryLabel)}</span></span>`;
				};

				return `<span class="inline-flex flex-wrap items-center gap-1.5">${tracked.map(nodeHtml).join('')}</span>`;
			}
		},
		{ field: 'schedule', title: 'Schedule' },
		{
			field: 'lastRunAt',
			title: 'Last Run',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return value ? convertDbTime(value) : '-';
			}
		},
		{
			field: 'nextRunAt',
			title: 'Next Run',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return value ? convertDbTime(value) : '-';
			}
		}
	];

	let tableData = $derived.by(() => ({
		rows: policies.map((policy) => {
			const sourceNode = policy.activeNodeId || policy.sourceNodeId || '';
			const sourceLabel = compactNodeLabel(sourceNode);
			const targetsLabel =
				policy.targets
					?.map((target) => `${compactNodeLabel(target.nodeId)} (${target.weight})`)
					.join(' | ') || '-';
			const targetSync = resolvePolicyTargetSync(policy);
			const protection = resolvePolicyProtection(policy, targetSync);

			return {
				id: policy.id,
				status: policy.id,
				enabled: policy.enabled,
				name: policy.name,
				guestType: policy.guestType,
				workload: policyWorkloadLabel(policy),
				activeNode: sourceLabel,
				mode: policyModeSummary(policy),
				haState: protection,
				haEligible: Boolean(policy.haEligible),
				haDegraded: policy.haDegraded,
				haReasons: policy.haReasons || [],
				targets: targetsLabel,
				nodeSyncStatuses: targetSync,
				schedule: scheduleLabel(policy.cronExpr),
				lastStatus: policy.lastStatus,
				isSyncing: targetSync.some(
					(target) => target.state === 'pending' && target.statusLabel === 'Syncing'
				),
				transitionState: policy.transitionState,
				transitionError: policy.transitionError,
				frozen: !!ha?.freezes.some((freeze) => freeze.nodeId === sourceNode),
				lastRunAt: policy.lastRunAt,
				nextRunAt: policy.nextRunAt
			};
		}),
		columns: policyColumns
	}));

	function resetPolicyModal() {
		policyStep = 'workload';
		policyModal.edit = false;
		policyModal.name = '';
		policyModal.description = '';
		policyModal.guestType = 'vm';
		policyModal.workloadNodeId = '';
		policyModal.guestId = '';
		policyModal.sourceMode = 'follow_active';
		policyModal.sourceNodeId = '';
		policyModal.failbackMode = 'manual';
		policyModal.failoverMode = 'manual';
		policyModal.confirmAutoForce = false;
		policyModal.cronExpr = '*/15 * * * *';
		policyModal.enabled = true;
		policyModal.crashRecovery = true;
		policyModal.crashRestartMax = 3;
		policyModal.poolHealthCheck = true;
		policyModal.poolCapacityPct = 90;
		policyModal.poolDegradedFailover = false;
		policyModal.targets = [{ nodeId: '', weight: '100' }];
	}

	function openCreatePolicy() {
		resetPolicyModal();
		policyModal.open = true;
	}

	function openEditPolicy() {
		if (selectedPolicyId === 0) return;
		const policy = policies.find((entry) => entry.id === selectedPolicyId);
		if (!policy) return;

		policyStep = 'workload';
		policyModal.open = true;
		policyModal.edit = true;
		policyModal.name = policy.name;
		policyModal.description = policy.description || '';
		policyModal.guestType = policy.guestType;
		policyModal.workloadNodeId = policy.activeNodeId || policy.sourceNodeId || '';
		policyModal.guestId = String(policy.guestId);
		policyModal.sourceMode = policy.sourceMode;
		policyModal.sourceNodeId = policy.sourceNodeId || '';
		policyModal.failbackMode = policy.failbackMode;
		policyModal.failoverMode = policy.failoverMode || 'manual';
		policyModal.confirmAutoForce = (policy.failoverMode || 'manual') === 'auto_force';
		policyModal.cronExpr = policy.cronExpr || '';
		policyModal.enabled = policy.enabled;
		policyModal.crashRecovery = policy.crashRecovery ?? true;
		policyModal.crashRestartMax = policy.crashRestartMax ?? 3;
		policyModal.poolHealthCheck = policy.poolHealthCheck ?? true;
		policyModal.poolCapacityPct = policy.poolCapacityPct ?? 90;
		policyModal.poolDegradedFailover = policy.poolDegradedFailover ?? false;
		policyModal.targets =
			policy.targets.length > 0
				? policy.targets.map((target) => ({
						nodeId: target.nodeId,
						weight: String(target.weight || 100)
					}))
				: [{ nodeId: '', weight: '100' }];
	}

	function selectedWorkloadHostname(): string {
		const nodeId = policyModal.workloadNodeId.trim();
		if (!nodeId) return '';

		const selectedNode = nodes.find((node) => node.nodeUUID === nodeId);
		if (selectedNode?.hostname) {
			return selectedNode.hostname;
		}

		const nodeByHostname = nodes.find((node) => node.hostname === nodeId);
		return nodeByHostname?.hostname || nodeId;
	}

	async function loadJailsForNode() {
		const nodeId = policyModal.workloadNodeId.trim();
		if (!nodeId) {
			jailLoadController?.abort();
			jailLoadController = null;
			jailLoadGeneration += 1;
			jails = [];
			jailsLoadedForNode = '';
			jailsLoading = false;
			return;
		}
		const hostname = selectedWorkloadHostname();
		if (jailsLoadedForNode === nodeId) return;
		jailLoadController?.abort();
		jailLoadController = new AbortController();
		const controller = jailLoadController;
		const generation = ++jailLoadGeneration;
		jails = [];
		jailsLoadedForNode = '';
		jailsLoading = true;
		try {
			const res = await getSimpleJails(hostname || undefined, controller.signal);
			if (generation !== jailLoadGeneration) return;
			void updateCache('simple-jails', res, hostname || undefined);
			jails = res;
			jailsLoadedForNode = nodeId;
		} catch (error) {
			if (!isRequestCancellation(error)) throw error;
		} finally {
			if (generation === jailLoadGeneration) {
				jailLoadController = null;
				jailsLoading = false;
			}
		}
	}

	async function loadVMsForNode() {
		const nodeId = policyModal.workloadNodeId.trim();
		if (!nodeId) {
			vmLoadController?.abort();
			vmLoadController = null;
			vmLoadGeneration += 1;
			vms = [];
			vmsLoadedForNode = '';
			vmsLoading = false;
			return;
		}
		const hostname = selectedWorkloadHostname();
		if (vmsLoadedForNode === nodeId) return;
		vmLoadController?.abort();
		vmLoadController = new AbortController();
		const controller = vmLoadController;
		const generation = ++vmLoadGeneration;
		vms = [];
		vmsLoadedForNode = '';
		vmsLoading = true;
		try {
			const res = await getSimpleVMs(hostname || undefined, controller.signal);
			if (generation !== vmLoadGeneration) return;
			void updateCache('simple-vms', res, hostname || undefined);
			vms = res;
			vmsLoadedForNode = nodeId;
		} catch (error) {
			if (!isRequestCancellation(error)) throw error;
		} finally {
			if (generation === vmLoadGeneration) {
				vmLoadController = null;
				vmsLoading = false;
			}
		}
	}

	function closePolicyModal() {
		policyModal.open = false;
	}

	function addTargetRow() {
		if (!canAddTargetRow) {
			toast.error('You cannot add more targets than available remote cluster nodes.', {
				position: 'bottom-center'
			});
			return;
		}
		policyModal.targets = [...policyModal.targets, { nodeId: '', weight: '100' }];
	}

	function targetOptionsFor(index: number) {
		const workloadNodeID = String(policyModal.workloadNodeId || '').trim();
		const selectedElsewhere = new Set(
			policyModal.targets
				.map((target, idx) => (idx === index ? '' : String(target.nodeId || '').trim()))
				.filter((value) => value.length > 0)
		);
		return nodeOptions.filter(
			(option) => option.value !== workloadNodeID && !selectedElsewhere.has(option.value)
		);
	}

	function goToNextPolicyStep() {
		const next = Math.min(policyStepIndex + 1, policySteps.length - 1);
		policyStep = policySteps[next].value;
	}

	function removeTargetRow(index: number) {
		if (policyModal.targets.length <= 1) return;
		policyModal.targets = policyModal.targets.filter((_, idx) => idx !== index);
	}

	function parseTargetsInput(targets: EditableTarget[]): ReplicationPolicyTargetInput[] | null {
		const parsedTargets: ReplicationPolicyTargetInput[] = [];

		// eslint-disable-next-line svelte/prefer-svelte-reactivity
		const seen = new Set<string>();

		for (const target of targets) {
			const nodeId = target.nodeId.trim();
			if (!nodeId) {
				continue;
			}
			if (nodeId === String(policyModal.workloadNodeId || '').trim()) {
				toast.error('The active workload node cannot be a replication target.', {
					position: 'bottom-center'
				});
				return null;
			}
			if (seen.has(nodeId)) {
				toast.error('Each target server can be added only once.', { position: 'bottom-center' });
				return null;
			}
			seen.add(nodeId);

			let weight = Number.parseInt(String(target.weight || '100'), 10);
			if (!Number.isFinite(weight) || weight <= 0) {
				weight = 100;
			}

			parsedTargets.push({ nodeId, weight });
		}

		if (parsedTargets.length === 0) {
			toast.error('Add at least one target server.', { position: 'bottom-center' });
			return null;
		}

		return parsedTargets;
	}

	function buildPolicyPayload(): ReplicationPolicyInput | null {
		const name = policyModal.name.trim();
		if (!name) {
			toast.error('Give this policy a name.', { position: 'bottom-center' });
			return null;
		}
		const description = String(policyModal.description || '').trim();
		if (description.length > 1024) {
			toast.error('Description is too long. Keep it within 1024 characters.', {
				position: 'bottom-center'
			});
			return null;
		}

		const guestId = Number.parseInt(policyModal.guestId, 10);
		if (!Number.isFinite(guestId) || guestId <= 0) {
			toast.error('Choose the VM or jail to protect.', { position: 'bottom-center' });
			return null;
		}

		const targets = parseTargetsInput(policyModal.targets);
		if (!targets) return null;

		const sourceNodeId = policyModal.sourceNodeId.trim();
		const distinctTargets = Array.from(
			new Set(targets.map((target) => String(target.nodeId || '').trim()))
		);

		if (policyModal.sourceMode === 'pinned_primary' && !sourceNodeId) {
			toast.error('Pick the preferred primary node for this policy.', {
				position: 'bottom-center'
			});
			return null;
		}

		let effectiveRunnerNodeID = '';
		if (policyModal.sourceMode === 'pinned_primary') {
			effectiveRunnerNodeID = sourceNodeId;
		} else {
			effectiveRunnerNodeID = String(policyModal.workloadNodeId || '').trim() || sourceNodeId;
		}
		if (
			effectiveRunnerNodeID &&
			distinctTargets.every((targetNodeID) => targetNodeID === effectiveRunnerNodeID)
		) {
			toast.error('At least one target must be a remote node from the effective runner.', {
				position: 'bottom-center'
			});
			return null;
		}

		if (policyModal.failoverMode === 'auto_force' && !policyModal.confirmAutoForce) {
			toast.error('Confirm the risk before enabling automatic force recovery.', {
				position: 'bottom-center'
			});
			return null;
		}

		return {
			name,
			description,
			guestType: policyModal.guestType,
			guestId,
			sourceMode: policyModal.sourceMode,
			sourceNodeId,
			failbackMode: policyModal.failbackMode,
			failoverMode: policyModal.failoverMode,
			cronExpr: policyModal.cronExpr.trim(),
			enabled: policyModal.enabled,
			crashRecovery: policyModal.crashRecovery,
			crashRestartMax: Number.parseInt(String(policyModal.crashRestartMax || '3'), 10) || 3,
			poolHealthCheck: policyModal.poolHealthCheck,
			poolCapacityPct: Number.parseInt(String(policyModal.poolCapacityPct || '90'), 10) || 90,
			poolDegradedFailover: policyModal.poolHealthCheck && policyModal.poolDegradedFailover,
			targets
		};
	}

	function policyMatchesSavedInput(
		policy: ReplicationPolicy,
		payload: ReplicationPolicyInput
	): boolean {
		const actualTargets = [...(policy.targets || [])]
			.map((target) => `${String(target.nodeId || '').trim()}:${Number(target.weight || 0)}`)
			.sort();
		const expectedTargets = [...payload.targets]
			.map((target) => `${String(target.nodeId || '').trim()}:${Number(target.weight || 0)}`)
			.sort();
		const pinnedSourceMatches =
			payload.sourceMode !== 'pinned_primary' ||
			String(policy.sourceNodeId || '').trim() === String(payload.sourceNodeId || '').trim();

		return (
			policy.name === payload.name &&
			String(policy.description || '') === String(payload.description || '') &&
			policy.guestType === payload.guestType &&
			Number(policy.guestId) === Number(payload.guestId) &&
			policy.sourceMode === payload.sourceMode &&
			pinnedSourceMatches &&
			policy.failbackMode === payload.failbackMode &&
			policy.failoverMode === payload.failoverMode &&
			String(policy.cronExpr || '').trim() === String(payload.cronExpr || '').trim() &&
			policy.enabled === payload.enabled &&
			policy.crashRecovery === payload.crashRecovery &&
			Number(policy.crashRestartMax) === Number(payload.crashRestartMax) &&
			policy.poolHealthCheck === payload.poolHealthCheck &&
			Number(policy.poolCapacityPct) === Number(payload.poolCapacityPct) &&
			Boolean(policy.poolDegradedFailover) === Boolean(payload.poolDegradedFailover) &&
			actualTargets.length === expectedTargets.length &&
			actualTargets.every((target, index) => target === expectedTargets[index])
		);
	}

	async function refetchSavedPolicy(
		editingPolicy: boolean,
		policyID: number,
		payload: ReplicationPolicyInput,
		generation: number
	): Promise<ReplicationPolicy[] | null> {
		for (let attempt = 0; attempt < POLICY_SAVE_REFRESH_ATTEMPTS; attempt += 1) {
			try {
				const refreshedPolicies = await listReplicationPolicies();
				if (generation !== policyRefreshGeneration) return null;

				const refreshedPolicy = refreshedPolicies.find((policy) =>
					editingPolicy ? policy.id === policyID : policyMatchesSavedInput(policy, payload)
				);
				if (refreshedPolicy && policyMatchesSavedInput(refreshedPolicy, payload)) {
					return refreshedPolicies;
				}
			} catch {
				// Retry transient list failures within the same bounded confirmation window.
			}

			if (attempt < POLICY_SAVE_REFRESH_ATTEMPTS - 1) {
				await new Promise<void>((resolve) =>
					window.setTimeout(resolve, POLICY_SAVE_REFRESH_DELAY_MS)
				);
			}
		}

		return null;
	}

	async function savePolicy() {
		if (policySaving) return;
		const payload = buildPolicyPayload();
		if (!payload) return;
		const editingPolicy = policyModal.edit;
		const policyID = selectedPolicyId;
		const previousPolicies = policies;

		policySaving = true;
		const saveGeneration = ++policyRefreshGeneration;
		try {
			const result = editingPolicy
				? await updateReplicationPolicy(policyID, payload)
				: await createReplicationPolicy(payload);

			if (result.status === 'success') {
				const refreshedPolicies = await refetchSavedPolicy(
					editingPolicy,
					policyID,
					payload,
					saveGeneration
				);
				if (!refreshedPolicies) {
					policies = previousPolicies;
					toast.warning(
						'Policy was saved, but this node could not confirm the updated list. The form remains open; retry Save or reload the page.',
						{ position: 'bottom-center' }
					);
					return;
				}

				updateCache('replication-policies', refreshedPolicies);
				policies = refreshedPolicies;

				toast.success(editingPolicy ? 'Policy updated' : 'Policy created', {
					position: 'bottom-center'
				});
				closePolicyModal();
				return;
			}

			handleAPIError(result);
			toast.error(userPolicySaveErrorMessage(result.message || '', result.error || ''), {
				position: 'bottom-center'
			});
		} finally {
			policySaving = false;
		}
	}

	function openDeletePolicyModal() {
		if (!selectedPolicy) return;
		pendingPolicyDelete = {
			id: selectedPolicy.id,
			name: selectedPolicy.name,
			protectionState: selectedPolicy.protectionState || ''
		};
		deleteModalOpen = true;
	}

	function closeDeletePolicyModal() {
		if (policyDeleting) return;
		deleteModalOpen = false;
		pendingPolicyDelete = null;
	}

	async function removePolicy() {
		const target = pendingPolicyDelete;
		if (policyDeleting || !target) return;

		policyDeleting = true;
		try {
			const result = await deleteReplicationPolicy(target.id);
			if (result.status === 'success') {
				const remainingPolicies = policies.filter((policy) => policy.id !== target.id);
				policyRefreshGeneration += 1;
				policies = remainingPolicies;
				activeRows = [];
				deleteModalOpen = false;
				pendingPolicyDelete = null;
				await Promise.all([
					updateCache('replication-policies', remainingPolicies),
					removeCache('replication-events')
				]);
				toast.success('Policy deleted', { position: 'bottom-center' });
				return;
			}

			handleAPIError(result);
			if (isPolicyDeleteCleanupIncomplete(result.message || '', result.error || '')) {
				pendingPolicyDelete = { ...target, protectionState: 'deleting' };
				reload = true;
			}
			toast.error(userPolicyDeleteErrorMessage(result.message || '', result.error || ''), {
				position: 'bottom-center'
			});
		} catch (error) {
			console.error('Replication policy delete request failed', error);
			toast.error(
				userPolicyDeleteErrorMessage(
					'Request failed',
					error instanceof Error ? error.message : error
				),
				{ position: 'bottom-center' }
			);
		} finally {
			policyDeleting = false;
		}
	}

	function openCancelDelete(policy: ReplicationPolicy | null | undefined) {
		if (!policy || policy.protectionState !== 'deleting' || !canModify) return;
		pendingCancelDelete = { id: policy.id, name: policy.name };
		cancelDeleteOpen = true;
	}

	async function cancelDelete() {
		if (!pendingCancelDelete) return;
		const fallback = 'The delete couldn’t be cancelled.';
		try {
			const result = await cancelReplicationPolicyDelete(pendingCancelDelete.id);
			if (result.status === 'success') {
				toast.success('Delete cancelled', { position: 'bottom-center' });
				return;
			}
			handleAPIError(result);
			toast.error(replicationError(result, fallback), { position: 'bottom-center' });
		} catch {
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			cancelDeleteOpen = false;
			reload = true;
		}
	}

	async function runNow() {
		if (!selectedPolicyId) return;
		if (selectedPolicy && !selectedPolicy.haEligible) {
			toast.error(describePolicyHAReasons(selectedPolicy.haReasons || []), {
				position: 'bottom-center'
			});
			return;
		}
		const result = await runReplicationPolicy(selectedPolicyId);
		if (result.status === 'success') {
			toast.success('Replication run queued', { position: 'bottom-center' });
			reload = true;
			return;
		}

		handleAPIError(result);
		const msg = userPolicyActionErrorMessage(result.message || '', result.error || '');
		toast.error(msg || 'Failed to start replication run', { position: 'bottom-center' });
	}

	function openFailoverModal() {
		if (!selectedPolicy) return;
		if (!selectedPolicy.haEligible) {
			toast.error(describePolicyHAReasons(selectedPolicy.haReasons || []), {
				position: 'bottom-center'
			});
			return;
		}
		failoverModal.mode = normalizeFailoverMode('safe', selectedPolicyOwnerOnline);
		failoverModal.targetNodeId = '';
		failoverModal.movePinnedSource = true;
		failoverModal.confirmDataLoss = false;
		failoverModal.forceConfirmText = '';
		failoverModalOpen = true;
	}

	function closeFailoverModal() {
		failoverModalOpen = false;
	}

	let failoverLoading = $state(false);

	async function failoverNow() {
		if (!selectedPolicyId) return;
		const validationError = validateFailoverAction({
			mode: failoverModal.mode,
			ownerOnline: selectedPolicyOwnerOnline,
			confirmDataLoss: failoverModal.confirmDataLoss,
			forceConfirmationText: failoverModal.forceConfirmText
		});
		if (validationError) {
			toast.error(validationError, { position: 'bottom-center' });
			return;
		}

		failoverLoading = true;

		const result = await failoverReplicationPolicy(selectedPolicyId, {
			targetNodeId: failoverModal.targetNodeId.trim() || undefined,
			mode: failoverModal.mode,
			confirmDataLoss: failoverModal.mode === 'force' ? true : undefined,
			movePinnedSource: failoverModal.movePinnedSource,
			confirmOwnerOff: failoverNeedsOwnerOff ? failoverModal.confirmDataLoss : undefined
		});

		failoverLoading = false;

		if (result.status === 'success') {
			toast.success(
				failoverModal.mode === 'force' ? 'Force recovery requested.' : 'Safe move requested.',
				{ position: 'bottom-center' }
			);
			failoverModalOpen = false;
			reload = true;
			return;
		}

		handleAPIError(result);
		toast.error(userFailoverErrorMessage(result.message || '', result.error || ''), {
			position: 'bottom-center'
		});
	}

	watch(
		[() => policyModal.open, () => policyModal.workloadNodeId, () => policyModal.guestType],
		([isOpen, _workloadNodeId, guestType]) => {
			if (!isOpen) {
				jailLoadController?.abort();
				vmLoadController?.abort();
				jailLoadController = null;
				vmLoadController = null;
				jailLoadGeneration += 1;
				vmLoadGeneration += 1;
				jails = [];
				vms = [];
				jailsLoadedForNode = '';
				vmsLoadedForNode = '';
				jailsLoading = false;
				vmsLoading = false;
				return;
			}
			if (guestType === 'jail') {
				void loadJailsForNode();
				return;
			}
			void loadVMsForNode();
		}
	);

	watch([() => failoverModalOpen, () => selectedPolicyOwnerOnline], ([isOpen, ownerOnline]) => {
		if (!isOpen) return;
		failoverModal.mode = normalizeFailoverMode(failoverModal.mode, ownerOnline);
		if (failoverModal.mode !== 'force') {
			failoverModal.confirmDataLoss = false;
			failoverModal.forceConfirmText = '';
		}
	});

	watch(
		() => policyModal.failoverMode,
		(mode) => {
			if (mode !== 'auto_force') {
				policyModal.confirmAutoForce = false;
			}
		}
	);

	watch(
		() => failoverModal.mode,
		(mode) => {
			if (mode !== 'force') {
				failoverModal.confirmDataLoss = false;
				failoverModal.forceConfirmText = '';
			}
		}
	);

	let humanCron = $derived.by(() => {
		try {
			return cronToHuman(policyModal.cronExpr);
		} catch {
			return '';
		}
	});
</script>

{#snippet actionButtons(type: string)}
	{#if type === 'failover' && selectedPolicyId > 0}
		<Button
			onclick={openFailoverModal}
			size="sm"
			variant="outline"
			class="h-6"
			disabled={Boolean(
				selectedPolicy &&
				(!selectedPolicy.haEligible ||
					(selectedPolicy.transitionState !== 'none' &&
						selectedPolicy.transitionState !== 'completed' &&
						selectedPolicy.transitionState !== 'failed'))
			)}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--swap-horizontal-bold] mr-1 h-4 w-4"></span>
				<span>Move Active</span>
			</div>
		</Button>
	{/if}

	{#if type === 'claim' && selectedPolicyId > 0 && !selectedPolicyOwnerOnline && ha?.supported}
		<Button
			onclick={() => (claimOpen = true)}
			size="sm"
			variant="outline"
			class="h-6"
			disabled={!canModify || ha.state !== 'armed' || !selectedPolicy?.enabled}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--hand-back-right-outline] mr-1 h-4 w-4"></span>
				<span>Claim</span>
			</div>
		</Button>
	{/if}

	{#if type === 'run' && selectedPolicyId > 0}
		<Button
			onclick={runNow}
			size="sm"
			variant="outline"
			class="h-6"
			disabled={Boolean(
				selectedPolicy &&
				(!selectedPolicy.haEligible ||
					(selectedPolicy.transitionState !== 'none' &&
						selectedPolicy.transitionState !== 'completed' &&
						selectedPolicy.transitionState !== 'failed'))
			)}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--play] mr-1 h-4 w-4"></span>
				<span>Sync Now</span>
			</div>
		</Button>
	{/if}

	{#if type === 'edit' && selectedPolicyId > 0}
		<Button onclick={openEditPolicy} size="sm" variant="outline" class="h-6">
			<div class="flex items-center">
				<span class="icon-[mdi--note-edit] mr-1 h-4 w-4"></span>
				<span>Edit</span>
			</div>
		</Button>
	{/if}

	{#if type === 'delete' && selectedPolicyId > 0}
		<Button onclick={openDeletePolicyModal} size="sm" variant="outline" class="h-6">
			<div class="flex items-center">
				<span class="icon-[mdi--delete] mr-1 h-4 w-4"></span>
				<span>Delete</span>
			</div>
		</Button>
	{/if}

	{#if type === 'force-delete' && selectedPolicyId > 0 && !selectedPolicyOwnerOnline}
		<Button
			onclick={() => (forceDeleteOpen = true)}
			size="sm"
			variant="outline"
			class="h-6"
			disabled={!canModify}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--delete-alert-outline] mr-1 h-4 w-4"></span>
				<span>Force Delete</span>
			</div>
		</Button>
	{/if}

	{#if type === 'cancel-delete' && selectedPolicy?.protectionState === 'deleting'}
		<Button
			onclick={() => openCancelDelete(selectedPolicy)}
			size="sm"
			variant="outline"
			class="h-6"
			disabled={!canModify}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--delete-restore] mr-1 h-4 w-4"></span>
				<span>Cancel Delete</span>
			</div>
		</Button>
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button onclick={openCreatePolicy} size="sm" class="h-6">
			<div class="flex items-center">
				<span class="icon-[gg--add] mr-1 h-4 w-4"></span>
				<span>New</span>
			</div>
		</Button>

		{@render actionButtons('failover')}
		{@render actionButtons('claim')}
		{@render actionButtons('run')}
		{@render actionButtons('edit')}
		{@render actionButtons('delete')}
		{@render actionButtons('force-delete')}
		{@render actionButtons('cancel-delete')}

		<Button
			onclick={() => {
				quarantineOpen = true;
				void refreshQuarantine();
			}}
			size="sm"
			variant="outline"
			class="ml-auto h-6"
			title={quarantine?.entries.length
				? `${quarantine.entries.length} quarantined, ${formatBytesBinary(quarantineBytes(quarantine))} in total`
				: 'Quarantined Data'}
		>
			<div class="flex items-center">
				<span class="icon-[mdi--archive-alert-outline] mr-1 h-4 w-4"></span>
				<span>Quarantine</span>
				{#if quarantine?.entries.length}
					<span
						class="ml-1.5 inline-flex items-center rounded border border-amber-400/50 px-1 font-mono text-xs leading-tight text-amber-400"
						>{quarantine.entries.length}</span
					>
				{/if}
			</div>
		</Button>
	</div>

	{#if ha?.supported}
		<HAStrip {ha} {nodes} {canModify} onChange={refreshHA} />
	{/if}

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={tableData}
			name="replication-policies-tt"
			bind:query
			bind:parentActiveRow={activeRows}
			multipleSelect={false}
			dataTree={false}
		/>
	</div>
</div>

<Dialog.Root bind:open={policyModal.open}>
	<Dialog.Content
		class="fixed left-1/2 top-1/2 flex h-[74vh] w-[88%] -translate-x-1/2 -translate-y-1/2 transform flex-col gap-0 overflow-hidden p-6 transition-all duration-300 ease-in-out sm:w-[80%] lg:h-[74vh] lg:w-[64%] lg:max-w-2xl xl:h-[62vh] 2xl:h-[54vh]"
		onClose={closePolicyModal}
	>
		<Dialog.Header>
			<Dialog.Title class="flex items-center justify-between">
				{#if policyModal.edit}
					<SpanWithIcon
						icon="icon-[carbon--ibm-data-replication]"
						size="w-4 h-4"
						gap="gap-2"
						title="Edit Replication Policy"
					/>
				{:else}
					<SpanWithIcon
						icon="icon-[carbon--ibm-data-replication]"
						size="w-4 h-4"
						gap="gap-2"
						title="New Replication Policy"
					/>
				{/if}
			</Dialog.Title>
		</Dialog.Header>

		<div class="mt-6 min-h-0 flex-1 overflow-hidden">
			<Tabs.Root bind:value={policyStep} class="flex h-full flex-col overflow-hidden">
				<Tabs.List class="grid w-full grid-cols-5 p-0">
					{#each policySteps as step (step.label)}
						<Tabs.Trigger value={step.value} class="border-b text-xs md:text-sm">
							{step.label}
						</Tabs.Trigger>
					{/each}
				</Tabs.List>

				<div class="min-h-0 h-full flex-1 overflow-y-auto pr-1">
					<Tabs.Content value="workload">
						<div class="space-y-2">
							<CustomValueInput
								label="Policy name"
								placeholder="Highly Available Alpine VM"
								bind:value={policyModal.name}
								classes="space-y-1"
							/>

							<CustomValueInput
								label="Description"
								placeholder="Optional description for this policy"
								type="textarea"
								textAreaClasses="min-h-18 xl:min-h-24"
								bind:value={policyModal.description}
								classes="space-y-1"
							/>

							<div class="grid grid-cols-1 gap-3 md:grid-cols-3">
								<SimpleSelect
									label="Protect"
									value={policyModal.guestType}
									options={[
										{ value: 'vm', label: 'Virtual machine (VM)' },
										{ value: 'jail', label: 'Jail (container)' }
									]}
									onChange={(value) => {
										policyModal.guestType = (value || 'vm') as 'vm' | 'jail';
										policyModal.guestId = '';
									}}
								/>

								<SimpleSelect
									label="Find workload on"
									value={policyModal.workloadNodeId}
									options={workloadNodeOptions}
									onChange={(value) => {
										policyModal.workloadNodeId = value;
										policyModal.guestId = '';
									}}
								/>

								<SimpleSelect
									label="Workload to protect"
									value={policyModal.guestId}
									options={guestOptions}
									placeholder={policyModal.guestType === 'vm' ? 'Choose VM' : 'Choose Jail'}
									disabled={policyModal.guestType === 'vm'
										? vmsLoading || guestOptions.length === 0
										: jailsLoading || guestOptions.length === 0}
									onChange={(value) => {
										policyModal.guestId = value;
									}}
									title={policyModal.guestType === 'vm'
										? vmsLoading
											? 'Loading VMs...'
											: guestOptions.length === 0
												? 'No VMs available on the selected node.'
												: ''
										: jailsLoading
											? 'Loading Jails...'
											: guestOptions.length === 0
												? 'No Jails available on the selected node.'
												: ''}
								/>
							</div>
							<CustomCheckbox
								label="Enable"
								bind:checked={policyModal.enabled}
								classes="flex items-center gap-2 mt-4"
							/>
						</div>
					</Tabs.Content>

					<Tabs.Content value="failover" class="space-y-3">
						<div class="rounded-md border p-2.5">
							<div class="mb-2">
								<p class="text-sm font-medium">Automatic recovery behavior</p>
								<p class="text-muted-foreground text-xs">
									Choose when Sylve may move the workload without an administrator.
								</p>
							</div>
							<RadioGroup.Root bind:value={policyModal.failoverMode} class="gap-2">
								{#each failoverCards as card (card.value)}
									<label
										for={`policy-failover-${card.value}`}
										class={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${
											policyModal.failoverMode === card.value
												? 'border-primary bg-muted/30'
												: 'border-border'
										} ${card.dangerous ? 'border-red-500/40' : ''}`}
									>
										<RadioGroup.Item
											value={card.value}
											id={`policy-failover-${card.value}`}
											class="mt-1"
										/>
										<div class="space-y-1">
											<p class="text-sm font-medium">{card.title}</p>
											<p class="text-muted-foreground text-xs">{card.description}</p>
											<p
												class={`text-xs ${card.dangerous ? 'text-red-300' : 'text-muted-foreground'}`}
											>
												{card.impact}
											</p>
										</div>
									</label>
								{/each}
							</RadioGroup.Root>
							{#if policyModal.failoverMode === 'auto_force'}
								<div class="mt-3 rounded-md border border-red-500/40 bg-red-500/10 p-2">
									<CustomCheckbox
										label="I understand automatic force recovery can lose the newest writes."
										bind:checked={policyModal.confirmAutoForce}
										classes="flex items-start gap-2"
									/>
									<p class="text-muted-foreground mt-2 text-xs">
										Every node it uses needs working fencing. Without it, the old copy may still be
										running, so Sylve won't recover the guest automatically.
									</p>
								</div>
							{/if}
						</div>
					</Tabs.Content>

					<Tabs.Content value="targets" class="space-y-3">
						<div class="rounded-md border p-2.5">
							<div class="mb-2 flex items-start justify-between gap-3">
								<div class="min-w-0">
									<p class="text-sm font-medium">Target servers</p>
									<p class="text-muted-foreground text-xs">
										Forced recovery selects the freshest complete replica; priority breaks ties.
									</p>
									<p class="text-muted-foreground mt-1 text-xs">
										{policyModal.targets.length}/{maxTargetRows} targets configured
									</p>
								</div>
								<Button
									size="sm"
									variant="outline"
									class="h-6 shrink-0"
									onclick={addTargetRow}
									disabled={!canAddTargetRow}
								>
									<div class="flex items-center">
										<span class="icon-[gg--add] mr-1 h-4 w-4"></span>
										<span>Add target</span>
									</div>
								</Button>
							</div>

							<div class="max-h-[34vh] space-y-2 overflow-y-auto pr-1">
								{#each policyModal.targets as target, idx (idx)}
									<div class="grid grid-cols-1 items-end gap-2 md:grid-cols-[1fr_140px_auto]">
										<SimpleSelect
											label={idx === 0 ? 'Target server' : ''}
											value={target.nodeId}
											options={targetOptionsFor(idx)}
											placeholder="Choose target"
											onChange={(value) => {
												policyModal.targets[idx].nodeId = value;
											}}
										/>

										<CustomValueInput
											label={idx === 0 ? 'Priority' : ''}
											placeholder="100"
											type="number"
											bind:value={policyModal.targets[idx].weight}
											classes="space-y-1"
										/>

										<Button
											size="sm"
											variant="outline"
											class="h-9 w-9 shrink-0"
											disabled={policyModal.targets.length <= 1}
											onclick={() => removeTargetRow(idx)}
										>
											<span class="icon-[mdi--delete] h-5 w-5"></span>
										</Button>
									</div>
								{/each}
							</div>
						</div>
					</Tabs.Content>

					<Tabs.Content value="advanced" class="space-y-3">
						<div class="rounded-md border p-2.5">
							<div class="mb-2">
								<p class="text-sm font-medium">Normal source behavior</p>
								<p class="text-muted-foreground text-xs">
									Choose whether the source follows the active node or stays pinned to one preferred
									node.
								</p>
							</div>
							<RadioGroup.Root bind:value={policyModal.sourceMode} class="gap-2">
								{#each sourceModeCards as card (card.value)}
									<label
										for={`policy-source-${card.value}`}
										class={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${
											policyModal.sourceMode === card.value
												? 'border-primary bg-muted/30'
												: 'border-border'
										}`}
									>
										<RadioGroup.Item
											value={card.value}
											id={`policy-source-${card.value}`}
											class="mt-1"
										/>
										<div class="space-y-1">
											<p class="text-sm font-medium">{card.title}</p>
											<p class="text-muted-foreground text-xs">{card.description}</p>
										</div>
									</label>
								{/each}
							</RadioGroup.Root>
						</div>

						<div class="rounded-md border p-2.5">
							<div class="grid grid-cols-1 gap-3 md:grid-cols-2">
								<SimpleSelect
									label="Preferred primary node"
									value={policyModal.sourceNodeId}
									options={sourceNodeOptions}
									disabled={policyModal.sourceMode !== 'pinned_primary'}
									onChange={(value) => {
										policyModal.sourceNodeId = value;
									}}
								/>

								<SimpleSelect
									label="When preferred primary comes back"
									value={policyModal.failbackMode}
									options={[
										{ value: 'manual', label: 'Stay on current active node until admin moves it' },
										{ value: 'auto', label: 'Automatically move back to preferred primary node' }
									]}
									onChange={(value) => {
										policyModal.failbackMode = (value || 'manual') as 'manual' | 'auto';
									}}
								/>
							</div>

							<div class="mt-3">
								<CustomValueInput
									label="Sync schedule (Cron)"
									placeholder="*/15 * * * *"
									bind:value={policyModal.cronExpr}
									classes="space-y-1"
								/>
							</div>
							<p class="text-muted-foreground mt-2 text-xs">
								{humanCron
									? `Current schedule: ${humanCron}.`
									: 'Enter a valid cron schedule, for example: */15 * * * *'}
							</p>
						</div>

						<div class="rounded-md border p-2.5 space-y-2">
							<div class="mb-2">
								<p class="text-sm font-medium">Crash recovery</p>
								<p class="text-muted-foreground text-xs">
									Detect crashed guests and restart locally. After repeated failures, initiate
									failover.
								</p>
							</div>
							<CustomCheckbox
								label="Auto-detect and restart crashed guests"
								bind:checked={policyModal.crashRecovery}
								classes="flex items-center gap-2"
							/>
							<div class="ml-6">
								<CustomValueInput
									label="Max local restart attempts before failover"
									type="number"
									bind:value={policyModal.crashRestartMax}
									placeholder="3"
									classes="space-y-1"
								/>
							</div>
						</div>

						<div class="rounded-md border p-2.5 space-y-2">
							<div class="mb-2">
								<p class="text-sm font-medium">Pool health monitoring</p>
								<p class="text-muted-foreground text-xs">
									Warns when a pool is DEGRADED. Auto modes move the guest off a pool that stays too
									full; Auto (force) also fails over from a broken pool, losing the newest writes.
									Manual mode only warns.
								</p>
							</div>
							<CustomCheckbox
								label="Monitor ZFS pool health"
								bind:checked={policyModal.poolHealthCheck}
								classes="flex items-center gap-2"
							/>
							<div class="ml-6 space-y-3">
								<CustomValueInput
									label="Capacity threshold (%)"
									type="number"
									bind:value={policyModal.poolCapacityPct}
									placeholder="90"
									classes="space-y-1"
								/>
								<CustomCheckbox
									label="Also hand off when the pool is DEGRADED"
									bind:checked={policyModal.poolDegradedFailover}
									disabled={!policyModal.poolHealthCheck}
									classes="flex items-center gap-2"
								/>
							</div>
						</div>
					</Tabs.Content>

					<Tabs.Content value="review" class="space-y-3">
						<div class="overflow-hidden rounded-md border">
							<Table.Root>
								<Table.Body>
									<Table.Row>
										<Table.Cell class="text-muted-foreground w-44">Policy</Table.Cell>
										<Table.Cell>{policyModal.name.trim() || '-'}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground w-44">Description</Table.Cell>
										<Table.Cell>{policyModal.description.trim() || '-'}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Workload</Table.Cell>
										<Table.Cell>{reviewWorkload}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Failover</Table.Cell>
										<Table.Cell>{failoverModeSummary(policyModal.failoverMode)}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Source Mode</Table.Cell>
										<Table.Cell>{sourceModeSummary(policyModal.sourceMode)}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Failback</Table.Cell>
										<Table.Cell>{failbackModeSummary(policyModal.failbackMode)}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Targets</Table.Cell>
										<Table.Cell>{policyModal.targets.length}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Schedule</Table.Cell>
										<Table.Cell>{reviewSchedule}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Enabled</Table.Cell>
										<Table.Cell>{policyModal.enabled ? 'Yes' : 'No'}</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Crash Recovery</Table.Cell>
										<Table.Cell>
											{policyModal.crashRecovery
												? `Yes (max ${String(policyModal.crashRestartMax || 3)} restarts)`
												: 'No'}
										</Table.Cell>
									</Table.Row>
									<Table.Row>
										<Table.Cell class="text-muted-foreground">Pool Health Check</Table.Cell>
										<Table.Cell>
											{policyModal.poolHealthCheck
												? `Yes (move at ${String(policyModal.poolCapacityPct || 90)}%${policyModal.poolDegradedFailover ? ', also on DEGRADED' : ''})`
												: 'No'}
										</Table.Cell>
									</Table.Row>
								</Table.Body>
							</Table.Root>
						</div>
					</Tabs.Content>
				</div>
			</Tabs.Root>
		</div>

		<Dialog.Footer class="flex items-center justify-between">
			<div class="flex items-center gap-2">
				{#if !isLastPolicyStep}
					<Button onclick={goToNextPolicyStep} disabled={policySaving}>Next</Button>
				{:else}
					<Button onclick={savePolicy} disabled={policySaving}>
						{policySaving ? 'Saving...' : 'Save'}
					</Button>
				{/if}
			</div>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

{#if claimOpen && selectedPolicy}
	<Claim
		bind:open={claimOpen}
		policy={selectedPolicy}
		{nodes}
		freeze={selectedPolicyFreeze}
		onDone={() => (reload = true)}
	/>
{/if}

{#if forceDeleteOpen && selectedPolicy}
	<ForceDelete
		bind:open={forceDeleteOpen}
		policy={selectedPolicy}
		{nodes}
		onDone={() => {
			activeRows = [];
			reload = true;
		}}
	/>
{/if}

<AlertDialog
	bind:open={cancelDeleteOpen}
	title="Cancel Delete"
	description={`${pendingCancelDelete?.name || ''} goes back to Initializing. Every target is re-seeded from scratch on the next run.`}
	confirmLabel="Cancel Delete"
	loadingLabel="Cancelling"
	keepOpenOnConfirm
	actions={{
		onConfirm: cancelDelete,
		onCancel: () => (cancelDeleteOpen = false)
	}}
/>

<Dialog.Root bind:open={failoverModalOpen}>
	<Dialog.Content
		class="flex max-h-[85vh] w-[90%] max-w-xl flex-col overflow-hidden p-5"
		showCloseButton={true}
		onClose={closeFailoverModal}
	>
		<Dialog.Header>
			<Dialog.Title>Move Active Workload</Dialog.Title>
		</Dialog.Header>

		<div class="min-h-0 flex-1 overflow-y-auto pr-1">
			<div class="grid gap-4 py-0">
				<p class="text-muted-foreground text-sm">
					Choose how to move policy <span class="font-medium">{selectedPolicyName || '-'}</span>.
				</p>

				{#if !selectedPolicyOwnerOnline}
					<div
						class="rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-200"
					>
						Safe move is unavailable because the current active node appears down.
					</div>
				{/if}

				<div class="rounded-md border p-3">
					<div class="mb-2">
						<p class="text-sm font-medium">Move type</p>
						<p class="text-muted-foreground text-xs">
							Use Safe move when possible. Use Force recovery only for hard-down owner scenarios.
						</p>
					</div>
					<RadioGroup.Root bind:value={failoverModal.mode} class="gap-2">
						{#each failoverModeCards as card (card.value)}
							<label
								for={`failover-mode-${card.value}`}
								class={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${
									failoverModal.mode === card.value ? 'border-primary bg-muted/30' : 'border-border'
								} ${card.value === 'force' ? 'border-red-500/40' : ''}`}
							>
								<RadioGroup.Item
									value={card.value}
									id={`failover-mode-${card.value}`}
									class="mt-1"
								/>
								<div class="space-y-1">
									<p class="text-sm font-medium">{card.title}</p>
									<p class="text-muted-foreground text-xs">{card.description}</p>
									<p
										class={`text-xs ${card.value === 'force' ? 'text-red-300' : 'text-muted-foreground'}`}
									>
										{card.impact}
									</p>
								</div>
							</label>
						{/each}
					</RadioGroup.Root>
				</div>

				<SimpleSelect
					label="Move to (optional)"
					value={failoverModal.targetNodeId}
					options={failoverTargetOptions}
					disabled={failoverTargetOptions.length <= 1}
					onChange={(value) => {
						failoverModal.targetNodeId = value;
					}}
				/>
				{#if failoverTargetHint}
					<p class="text-xs text-amber-300">{failoverTargetHint}</p>
				{/if}

				{#if selectedPolicy?.sourceMode === 'pinned_primary'}
					<CustomCheckbox
						label="Also set this target as the new preferred primary (prevents bounce-back)"
						bind:checked={failoverModal.movePinnedSource}
						classes="flex items-center gap-2"
					/>
				{/if}

				{#if failoverModal.mode === 'force'}
					<div class="rounded-md border border-red-500/40 bg-red-500/10 p-3">
						<div class="space-y-3">
							<CustomCheckbox
								label={failoverNeedsOwnerOff
									? `I have checked that ${nodeNameByID[selectedPolicyOwnerNodeId] || 'the current active node'} is powered off, and I accept losing its newest writes.`
									: 'I understand Force recovery may lose the newest writes from the old active node.'}
								bind:checked={failoverModal.confirmDataLoss}
								classes="flex items-start gap-2"
							/>
							<CustomValueInput
								label={`Type ${FORCE_RECOVERY_CONFIRM_TEXT} to continue`}
								placeholder={FORCE_RECOVERY_CONFIRM_TEXT}
								bind:value={failoverModal.forceConfirmText}
								classes="space-y-1"
							/>
						</div>
					</div>
				{/if}
			</div>
		</div>

		<Dialog.Footer>
			<Button variant="outline" onclick={closeFailoverModal}>Cancel</Button>
			<Button
				variant={failoverModal.mode === 'force' ? 'destructive' : 'default'}
				onclick={failoverNow}
				disabled={failoverLoading || failoverTargetOptions.length <= 1}
			>
				{#if failoverLoading}
					<div class="flex items-center gap-1">
						<span class="icon-[mdi--loading] animate-spin h-4 w-4"></span>
						<span>Requesting</span>
					</div>
				{:else}
					<span>{failoverModal.mode === 'force' ? 'Force recovery' : 'Safe move'}</span>
				{/if}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<AlertDialog
	bind:open={deleteModalOpen}
	customTitle={pendingPolicyDelete?.protectionState === 'deleting'
		? `Replication policy <span class="font-semibold">${escapeHtml(pendingPolicyDelete.name)}</span> is already disabled for deletion. Retry cleanup of its standby replicas and policy-owned HA snapshots. The active VM or jail data will be preserved.`
		: `This will permanently delete replication policy <span class="font-semibold">${escapeHtml(pendingPolicyDelete?.name || '')}</span>, its standby replicas, and HA snapshots owned by this policy. The active VM or jail data will be preserved.`}
	confirmLabel={pendingPolicyDelete?.protectionState === 'deleting'
		? 'Retry cleanup'
		: 'Delete policy'}
	loading={policyDeleting}
	loadingLabel="Cleaning replicas on all nodes..."
	actions={{
		onConfirm: removePolicy,
		onCancel: closeDeletePolicyModal
	}}
/>

<Quarantine
	bind:open={quarantineOpen}
	listing={quarantine}
	{nodes}
	{canModify}
	onChange={refreshQuarantine}
/>
