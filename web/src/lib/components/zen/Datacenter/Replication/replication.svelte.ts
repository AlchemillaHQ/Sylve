/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { ReplicationPolicyInput } from '$lib/api/cluster/replication';
import type { ClusterNode, NodeResource } from '$lib/types/cluster/cluster';
import type {
	ReplicationPolicy,
	ReplicationQuarantineListing
} from '$lib/types/cluster/replication';
import type { APIResponse } from '$lib/types/common';
import { clusterForwardError } from '$lib/utils/cluster';
import { CUSTOM, MANUAL, presets, scheduleLabel } from '../Backups/Jobs/jobs.svelte';
import { errorText } from '../Backups/shared';
import type { Tone } from '../Backups/shared';
import { reasonText } from './text.svelte';

export type Guest = {
	type: 'vm' | 'jail';
	id: number;
	name: string;
	nodeId: string;
	node: string;
	filesystem: boolean;
};

export type Replica = {
	nodeId: string;
	node: string;
	weight?: number;
	tone: Tone | 'active';
	label: string;
	verifiedAt?: string;
	readyUntil?: string;
	progress?: string;
	detail?: string;
	state: 'active' | 'ready' | 'failed' | 'stale' | 'pending';
};

export type Protection = { label: string; tone: Tone; busy: boolean; detail: string };

export function schedules(): { value: string; label: string }[] {
	return [{ value: '* * * * *', label: 'Every Minute' }, ...presets()];
}

export function scheduleOf(cron: string): string {
	if (!cron.trim()) return MANUAL;
	return schedules().find((entry) => entry.value === cron.trim())?.value ?? CUSTOM;
}

export function scheduleText(cron: string): string {
	return schedules().find((entry) => entry.value === cron.trim())?.label ?? scheduleLabel(cron);
}

export function failoverModes() {
	return [
		{
			value: 'manual',
			label: 'Manual Only',
			description: 'Nothing moves on its own. An admin decides when and where to move the guest.'
		},
		{
			value: 'auto_safe',
			label: 'Automatic Safe Handoff',
			description:
				'Moves the guest automatically, but only while the active node can still be reached. If it can’t, wait for it or force recovery by hand.'
		},
		{
			value: 'auto_force',
			label: 'Automatic Force Recovery',
			description:
				'Recovers automatically even when a clean handoff isn’t possible. Fastest, but the newest writes may be lost.'
		}
	] as const;
}

export function sourceModes() {
	return [
		{
			value: 'follow_active',
			label: 'Follow the Active Node',
			description: 'After a move, the new active node becomes the source of replication.'
		},
		{
			value: 'pinned_primary',
			label: 'Keep a Preferred Primary',
			description: 'One fixed node stays the source until you change it.'
		}
	] as const;
}

function phaseLabel(state: string): string {
	switch (state) {
		case 'requested':
			return 'Move Requested';
		case 'demoting':
			return 'Stopping on Old Node';
		case 'catchup':
			return 'Catching Up';
		case 'promoting':
			return 'Starting on New Node';
		default:
			return 'Moving';
	}
}

function reasonTexts(): Record<string, string> {
	return {
		cluster_requires_min_three_voters: 'Replication needs at least 3 voting cluster nodes',
		policy_requires_min_one_target: 'Add at least one target node',
		policy_requires_min_two_targets: 'Add at least one target node',
		policy_requires_remote_target: 'Add a target other than the node the guest runs on',
		transition_would_remove_remote_target: 'That move would leave no other node to replicate to',
		quorum_lost: 'The cluster has no quorum',
		backup_job_runner_rebind_pending: 'Backup jobs are still moving to the new active node',
		backup_job_runner_rebind_repair_required: 'A backup job needs repair after the move',
		auto_force_inactive_no_fencing:
			'Automatic failover is inactive: a node it uses has no working fencing',
		reduced_redundancy_one_voter_down: 'A cluster node is offline, so redundancy is reduced'
	};
}

const BLOCKING_REASONS = [
	'quorum_lost',
	'cluster_requires_min_three_voters',
	'policy_requires_min_one_target',
	'policy_requires_min_two_targets',
	'policy_requires_remote_target',
	'transition_would_remove_remote_target'
];

const CLUSTER_REASONS = ['quorum_lost', 'cluster_requires_min_three_voters'];

export function nodeName(nodes: ClusterNode[], id: string): string {
	const value = id.trim();
	if (!value) return '—';
	return nodes.find((node) => node.nodeUUID === value)?.hostname ?? value.slice(0, 8);
}

export function unfencedNodes(nodes: ClusterNode[], ids: string[]): string[] {
	if (!nodes.length) return [];
	return ids
		.map((value) => value.trim())
		.filter((value, index, list) => value && list.indexOf(value) === index)
		.filter((value) => {
			const fence = nodes.find((node) => node.nodeUUID === value)?.fence;
			return (
				!fence || fence.mode === 'none' || fence.state === 'unavailable' || fence.effectiveMs <= 0
			);
		})
		.map((value) => nodeName(nodes, value));
}

export function descriptionTooLong(text: string): boolean {
	return new TextEncoder().encode(text.trim()).length > 1024;
}

export function ownerOf(policy: ReplicationPolicy): string {
	return (policy.activeNodeId || policy.sourceNodeId || '').trim();
}

export function moving(policy: ReplicationPolicy): boolean {
	return !['none', 'completed', 'failed', ''].includes(policy.transitionState);
}

export function guests(resources: NodeResource[]): Guest[] {
	return resources
		.flatMap((node) => [
			...(node.vms ?? []).map((vm) => ({
				type: 'vm' as const,
				id: vm.rid,
				name: vm.name,
				nodeId: node.nodeUUID,
				node: node.hostname,
				filesystem: Boolean(vm.hasEnabledFilesystemStorage)
			})),
			...(node.jails ?? []).map((jail) => ({
				type: 'jail' as const,
				id: jail.ctId,
				name: jail.name,
				nodeId: node.nodeUUID,
				node: node.hostname,
				filesystem: false
			}))
		])
		.sort((a, b) => a.type.localeCompare(b.type) || a.id - b.id);
}

export function guestOf(policy: ReplicationPolicy, resources: NodeResource[]): Guest | undefined {
	return guests(resources).find(
		(guest) => guest.type === policy.guestType && guest.id === policy.guestId
	);
}

export function guestKind(type: string): string {
	return type === 'jail' ? 'Jail' : 'VM';
}

export function guestIcon(type: string): string {
	return type === 'jail' ? 'icon-[hugeicons--prison]' : 'icon-[material-symbols--monitor-outline]';
}

function syncingCode(value: string): boolean {
	return value.endsWith('_in_progress') || value === 'replication_generation_promoting';
}

function pendingLabel(reason: string): string {
	const value = reason.trim().toLowerCase();
	if (!value) return '';
	if (syncingCode(value)) return 'Syncing';
	if (value.startsWith('awaiting_') && value.endsWith('_validation')) return 'Checking';
	if (value.endsWith('_requires_validation')) return 'Needs Sync';
	return '';
}

export function replicas(
	policy: ReplicationPolicy,
	nodes: ClusterNode[],
	now = Date.now()
): Replica[] {
	const owner = ownerOf(policy);
	const targets = [...policy.targets].sort((a, b) => b.weight - a.weight);
	const list: Replica[] = [];
	if (owner) {
		list.push({
			nodeId: owner,
			node: nodeName(nodes, owner),
			tone: 'active',
			label: 'Active',
			state: 'active'
		});
	}
	for (const target of targets) {
		const id = target.nodeId.trim();
		if (!id || id === owner) continue;
		const base = { nodeId: id, node: nodeName(nodes, id), weight: target.weight };
		const verified = target.lastVerifiedAt?.trim() ?? '';
		const until = target.readyUntil?.trim() ?? '';
		const progress =
			target.requiredDatasetCount > 0
				? `${target.completedDatasetCount} of ${target.requiredDatasetCount} ${target.requiredDatasetCount === 1 ? 'dataset' : 'datasets'}`
				: undefined;
		const details = { verifiedAt: verified || undefined, readyUntil: until || undefined, progress };
		const status = targetState(policy, target, now);
		if (status.state === 'pending' && status.syncing) {
			list.push({ ...base, ...details, tone: 'warning', label: status.syncing, state: 'pending' });
		} else if (status.state === 'failed') {
			list.push({
				...base,
				...details,
				tone: 'danger',
				label: 'Error',
				state: 'failed',
				detail: reasonText(target.lastError.trim())
			});
		} else if (status.state === 'ready') {
			list.push({ ...base, ...details, tone: 'good', label: 'Ready', state: 'ready' });
		} else if (status.state === 'stale') {
			list.push({ ...base, ...details, tone: 'warning', label: 'Out of Date', state: 'stale' });
		} else {
			list.push({ ...base, ...details, tone: 'muted', label: 'Waiting', state: 'pending' });
		}
	}
	return list;
}

export type TargetState = {
	state: 'ready' | 'failed' | 'stale' | 'pending';
	syncing: string;
};

export function targetState(
	policy: ReplicationPolicy,
	target: ReplicationPolicy['targets'][number],
	now = Date.now()
): TargetState {
	const verifiedMs = Date.parse(target.lastVerifiedAt?.trim() ?? '');
	const untilMs = Date.parse(target.readyUntil?.trim() ?? '');
	const error = target.lastError.trim();
	const syncing = pendingLabel(error);
	if (syncing) return { state: 'pending', syncing };
	if (error) return { state: 'failed', syncing: '' };
	const ready =
		target.ready &&
		target.generationId.trim() !== '' &&
		target.ownerEpoch === policy.ownerEpoch &&
		target.requiredDatasetCount > 0 &&
		target.completedDatasetCount === target.requiredDatasetCount &&
		Number.isFinite(verifiedMs) &&
		Number.isFinite(untilMs) &&
		untilMs > now;
	if (ready) return { state: 'ready', syncing: '' };
	if (Number.isFinite(verifiedMs) || (target.ready && untilMs <= now)) {
		return { state: 'stale', syncing: '' };
	}
	return { state: 'pending', syncing: '' };
}

export function haReason(reasons: string[], fallback = 'Blocked by cluster requirements'): string {
	const texts = reasonTexts();
	const values = reasons.map((reason) => reason.trim().toLowerCase());
	const known =
		BLOCKING_REASONS.find((reason) => values.includes(reason)) ??
		values.find((reason) => texts[reason]);
	return known ? texts[known] : fallback;
}

export function clusterBlock(policy: ReplicationPolicy): string {
	const values = policy.haReasons.map((reason) => reason.trim().toLowerCase());
	const blocking = CLUSTER_REASONS.find((reason) => values.includes(reason));
	return !policy.haEligible && blocking ? reasonTexts()[blocking] : '';
}

export function createBlock(policies: ReplicationPolicy[], nodes: ClusterNode[]): string {
	const reason = policies.map(clusterBlock).find(Boolean);
	if (reason) return reason;
	return nodes.length && nodes.length < 3 ? reasonTexts().cluster_requires_min_three_voters : '';
}

export function protection(policy: ReplicationPolicy, list: Replica[]): Protection {
	if (moving(policy)) {
		if (policy.transitionState === 'promoting' && policy.transitionError) {
			return {
				label: 'Can’t Start on New Node',
				tone: 'danger',
				busy: true,
				detail: `Retrying: ${reasonText(policy.transitionError)}`
			};
		}
		return {
			label: phaseLabel(policy.transitionState),
			tone: 'warning',
			busy: true,
			detail: 'Moving the active guest'
		};
	}
	const state = policy.protectionState.trim().toLowerCase();
	if (state === 'deleting') {
		return { label: 'Deleting', tone: 'warning', busy: true, detail: 'Cleaning up replicas' };
	}
	if (!policy.enabled)
		return { label: 'Off', tone: 'muted', busy: false, detail: 'The policy is disabled' };
	if (!policy.haEligible) {
		return { label: 'Blocked', tone: 'danger', busy: false, detail: haReason(policy.haReasons) };
	}
	if (state === 'suspended') {
		return { label: 'Suspended', tone: 'muted', busy: false, detail: 'Paused by the cluster' };
	}
	if (state === 'unprotected') {
		return { label: 'Unprotected', tone: 'muted', busy: false, detail: 'No usable replica yet' };
	}
	const states = list.filter((entry) => entry.state !== 'active').map((entry) => entry.state);
	const syncing = list.some((entry) => entry.state === 'pending' && entry.label === 'Syncing');
	const status = policy.lastStatus.trim().toLowerCase();
	const reason = policy.haReasons.length ? haReason(policy.haReasons, '') : '';
	if (policy.haDegraded || states.some((entry) => entry === 'failed' || entry === 'stale')) {
		const failed = list.filter((entry) => entry.state === 'failed' || entry.state === 'stale');
		return {
			label: 'Degraded',
			tone: 'warning',
			busy: false,
			detail:
				reason ||
				(failed.length === 1
					? failed[0].detail
						? `${failed[0].node}: ${failed[0].detail}`
						: `${failed[0].node} needs attention`
					: failed.length
						? `${failed.map((entry) => entry.node).join(', ')} need attention`
						: 'Some replicas need attention')
		};
	}
	if (syncing || status === 'running') {
		return { label: 'Syncing', tone: 'warning', busy: true, detail: 'Copying the latest changes' };
	}
	if (status === 'blocked')
		return { label: 'Blocked', tone: 'danger', busy: false, detail: reason || 'Blocked' };
	if (status === 'failed') {
		return {
			label: 'Failed',
			tone: 'danger',
			busy: false,
			detail: reasonText(policy.lastError) || 'The last sync failed'
		};
	}
	if (state === 'degraded' || status === 'degraded') {
		return {
			label: 'Degraded',
			tone: 'warning',
			busy: false,
			detail: reason || 'Some replicas need attention'
		};
	}
	if (
		state === 'initializing' ||
		states.length === 0 ||
		states.some((entry) => entry === 'pending')
	) {
		return {
			label: 'Starting',
			tone: 'muted',
			busy: false,
			detail: 'Waiting for the first full copy'
		};
	}
	const ready = list.filter((entry) => entry.state === 'ready').length;
	return {
		label: 'Protected',
		tone: 'good',
		busy: false,
		detail: ready === 1 ? '1 replica ready' : `${ready} replicas ready`
	};
}

export function busyPolicy(policy: ReplicationPolicy): boolean {
	return (
		moving(policy) ||
		policy.lastStatus === 'running' ||
		policy.targets.some((target) => syncingCode(target.lastError.trim().toLowerCase()))
	);
}

export function inputOf(
	policy: ReplicationPolicy,
	change: Partial<ReplicationPolicyInput> = {}
): ReplicationPolicyInput {
	return {
		name: policy.name,
		description: policy.description,
		guestType: policy.guestType,
		guestId: policy.guestId,
		enabled: policy.enabled,
		cronExpr: policy.cronExpr,
		targets: policy.targets.map((target) => ({ nodeId: target.nodeId, weight: target.weight })),
		failbackMode: policy.failbackMode,
		failoverMode: policy.failoverMode,
		sourceMode: policy.sourceMode,
		sourceNodeId: policy.sourceNodeId,
		crashRecovery: policy.crashRecovery,
		crashRestartMax: policy.crashRestartMax,
		poolHealthCheck: policy.poolHealthCheck,
		poolCapacityPct: policy.poolCapacityPct,
		poolDegradedFailover: policy.poolDegradedFailover,
		...change
	};
}

function messages(): [string, string][] {
	return [
		[
			'previous_owner_frozen',
			'The active node is frozen for planned downtime, so Force Recovery is off. Use Claim once you’ve checked the node.'
		],
		['replication_ha_disarmed', 'HA isn’t armed. Re-arm it, or wait until re-arming finishes.'],
		[
			'replication_ha_disarm_transition_in_progress',
			'A guest is moving between nodes. Wait for that to finish, then disarm HA.'
		],
		['replication_ha_arm_requires_arming', 'HA isn’t being re-armed. Try again.'],
		['invalid_replication_ha_mode', 'Choose how guests behave while HA is disarmed.'],
		['invalid_ha_shutdown_policy', 'Choose a shutdown policy.'],
		['replication_claim_owner_online_use_move', 'The active node is online. Use Move instead.'],
		[
			'replication_claim_owner_not_offline_long_enough',
			'The active node hasn’t been offline long enough for its fencing to have reset it. Wait about a minute, or tick the box confirming it’s powered off.'
		],
		[
			'replication_claim_owner_powered_off_confirmation_required',
			'Confirm that the active node is powered off. Its guests may still be running.'
		],
		[
			'replication_claim_target_promote_partial',
			'That target was taking a new copy when the active node failed, and only part of it changed. Pick another target, or clean it up by hand.'
		],
		['replication_policy_owner_missing', 'This policy has no active node recorded.'],
		[
			'invalid_target_is_active_node',
			'The active node can’t also be a target. Remove it from the targets.'
		],
		[
			'replication_force_delete_owner_online_use_delete',
			'The active node is online. Use Delete instead.'
		],
		[
			'force_delete_requires_quorum',
			'Force delete needs cluster quorum. Bring enough nodes back online and try again.'
		],
		['force_delete_quorum_check_failed', 'Sylve couldn’t check the cluster quorum. Try again.'],
		['confirm_owner_lost_required', 'Confirm that the active node is lost.'],
		[
			'replication_policy_busy',
			'Another action is running on this policy. Wait for it to finish, then try again.'
		],
		['replication_policy_not_deleting', 'This policy is no longer being deleted.'],
		[
			'replication_policy_delete_in_progress',
			'The delete is still running. Wait for it to finish, then try again.'
		],
		[
			'replication_quarantine_clone_conflict',
			'Another dataset is a clone of this one. Purge that one first.'
		],
		[
			'replication_quarantine_not_found',
			'That quarantined data is no longer on the node. It may already be purged.'
		],
		[
			'replication_claim_guest_operation_held_by_live_node',
			'A restore or migration of this guest is still running on another node.'
		],
		[
			'replication_guest_operation_holder_still_active',
			'A restore or migration of this guest is still running on another node.'
		],
		['cluster_requires_min_three_voters', 'Replication needs at least 3 voting cluster nodes.'],
		['policy_requires_min_one_target', 'Add at least one target node.'],
		['policy_requires_min_two_targets', 'Add at least one target node.'],
		['policy_requires_remote_target', 'Add a target other than the node the guest runs on.'],
		[
			'transition_would_remove_remote_target',
			'That move would leave no other node to replicate to. Change the targets first.'
		],
		['quorum_lost', 'The cluster has no quorum. Bring enough nodes back online and try again.'],
		[
			'force_failover_requires_quorum',
			'Force recovery needs cluster quorum. Bring enough nodes back online and try again.'
		],
		[
			'transition_already_running',
			'A move is already running for this policy. Wait for it to finish.'
		],
		[
			'replication_policy_transition_in_progress',
			'The guest is moving between nodes. Wait for that to finish.'
		],
		['transition_in_progress', 'The guest is moving between nodes. Wait for that to finish.'],
		['already_running', 'A sync is already running for this policy.'],
		[
			'safe_failover_requires_online_owner',
			'A safe move needs the active node online. Use Force Recovery only if it’s down.'
		],
		[
			'auto_force_requires_fencing_on_node',
			'Auto (force) needs working fencing on every node it uses. Check Fencing on each node’s summary, or choose Auto (safe).'
		],
		[
			'owner_powered_off_confirmation_required',
			'Confirm that the active node is powered off. It has no armed fencing, so its copy may still be running.'
		],
		[
			'previous_owner_not_fenced',
			'The active node had no armed fencing, so Sylve didn’t start the guest elsewhere.'
		],
		[
			'confirm_data_loss_required',
			'Force recovery needs you to accept that recent writes may be lost.'
		],
		[
			'replication_target_not_configured_for_policy',
			'That node isn’t one of this policy’s targets.'
		],
		['replication_target_node_offline', 'That node is offline. Choose an online target.'],
		['no_healthy_target_nodes', 'No healthy target node is available right now.'],
		[
			'promote_unresolved',
			'That target was mid-way through taking a new copy when the active node failed, so it can’t be promoted safely.'
		],
		['cluster_protocol_outdated', 'Update Sylve on every node first.'],
		[
			'no_complete_verified_generation',
			'No target has a complete, verified copy yet. Wait for a sync to finish.'
		],
		['replication_target_same_as_owner', 'Choose a node other than the active one.'],
		[
			'replication_policy_delete_owner_cleanup_failed',
			'The active node couldn’t clean up, so the policy can’t be deleted past offline targets. Try again once it answers.'
		],
		[
			'replication_policy_delete_failed_target_online',
			'A target that couldn’t be cleaned up is online, so Sylve won’t skip it. Retry the cleanup once it answers.'
		],
		[
			'replication_policy_delete_cleanup_incomplete',
			'Cleanup didn’t finish, so the policy stays disabled. Try again when every node is online, or delete it past the offline targets.'
		],
		[
			'cannot_delete_policy_during_failover',
			'The guest is moving between nodes. Wait for that to finish.'
		],
		[
			'replication_policy_delete_revalidation_failed',
			'The policy’s active node changed during cleanup. Refresh and try again.'
		],
		[
			'replication_policy_delete_cleanup_unavailable',
			'Replication cleanup isn’t available right now. Try again shortly.'
		],
		[
			'replication_service_unavailable',
			'Replication isn’t available on this node right now. Try again shortly.'
		],
		['replication_claim_requires_unsafe_transition', 'Sylve couldn’t start the claim. Try again.'],
		['guest_owner_node_not_found', 'The node that has this guest isn’t in the cluster.'],
		['replication_policy_deleting', 'This policy is being deleted.'],
		['replication_policy_not_found', 'This policy no longer exists.'],
		['replication_policy_guest_identity_immutable', 'The guest of a policy can’t change.'],
		['guest_already_protected_by_policy', 'Another policy already protects this guest.'],
		['guest_not_found', 'That guest wasn’t found on any node.'],
		[
			'guest_owner_ambiguous',
			'That guest exists on more than one node, so Sylve can’t tell which one to protect.'
		],
		[
			'replication_vm_filesystem_storage_not_supported',
			'VMs with filesystem storage can’t be replicated.'
		],
		[
			'replication_vm_storage_eligibility',
			'Sylve couldn’t check the VM’s storage. Make sure its node is online.'
		],
		['invalid_cron_expr', 'That schedule isn’t a valid cron expression.'],
		['duplicate_target_node', 'Each node can be a target only once.'],
		[
			'target_node_not_voter',
			'One of the target nodes is still joining the cluster. Try again once it’s a voting member.'
		],
		['target_node_not_found', 'One of the target nodes isn’t in the cluster.'],
		['targets_required', 'Add at least one target node.'],
		['source_node_required_for_pinned_mode', 'Choose the preferred primary node.'],
		[
			'invalid_pinned_source_not_target',
			'The preferred primary must be the node the guest runs on or one of its targets.'
		],
		[
			'source_node_not_voter',
			'The preferred primary node is still joining the cluster. Try again once it’s a voting member.'
		],
		['source_node_not_found', 'The preferred primary node isn’t in the cluster.'],
		['description_too_long', 'The description can be up to 1024 bytes.'],
		['name_required', 'Give the policy a name.'],
		['invalid_policy_name_length', 'Policy names are 2 to 128 characters long.'],
		['invalid_crash_restart_max', 'Restart attempts must be a whole number from 1 to 100.'],
		['invalid_pool_capacity_pct', 'The capacity threshold must be a whole number from 11 to 99.'],
		['runner_rebind', 'Backup jobs are still moving to the new active node. Try again shortly.'],
		['not_leader', 'The cluster leader just changed. Try again in a few seconds.'],
		['_disabled', 'Enable the policy first.'],
		['timeout', 'The cluster didn’t answer in time. Check its health and try again.'],
		['deadline exceeded', 'The cluster didn’t answer in time. Check its health and try again.']
	];
}

export function replicationError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const missingPool = /invalid_target_missing_pool: (\S+) has no pool (\S+)/.exec(
		errorText(response)
	);
	if (missingPool) {
		return `The node ${missingPool[1]} has no pool named ${missingPool[2]}, which the guest uses. Choose another target or create the pool there.`;
	}
	const text = errorText(response).toLowerCase();
	return (
		clusterForwardError(text) || (messages().find(([code]) => text.includes(code))?.[1] ?? fallback)
	);
}

export function attentionOf(
	policy: ReplicationPolicy,
	nodes: ClusterNode[]
): 'failed' | 'blocked' | 'degraded' | '' {
	const state = protection(policy, replicas(policy, nodes));
	if (state.label === 'Blocked') return 'blocked';
	if (state.tone === 'danger') return 'failed';
	return ['Degraded', 'Unprotected', 'Suspended'].includes(state.label) ? 'degraded' : '';
}

export function quarantineBytes(listing: ReplicationQuarantineListing | null): number {
	return (listing?.entries ?? []).reduce((total, entry) => total + entry.usedBytes, 0);
}
