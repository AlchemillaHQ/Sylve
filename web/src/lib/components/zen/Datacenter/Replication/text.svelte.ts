/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

function messageTexts(): Record<string, string> {
	return {
		replication_run_started: 'Sync started',
		replication_run_completed: 'Sync finished',
		replication_run_failed: 'Sync failed',
		replication_run_degraded: 'Sync finished with problems',
		node_down_auto_safe_blocked_owner_unreachable:
			'Automatic handoff waited because the active node can’t be reached',
		node_down_auto_force_blocked_no_quorum: 'Automatic recovery waited for cluster quorum',
		no_healthy_failover_target: 'No healthy node to move to',
		failover_failed_rollback_succeeded: 'The move failed and the guest stayed where it was',
		transition_failed: 'The move failed',
		replication_crash_recovery_no_failover_target:
			'The guest kept crashing and had no node to move to'
	};
}

function moves(): [string, string][] {
	return [
		['manual_force_failover', 'Forced move'],
		['manual_failover', 'Manual move'],
		['node_down_auto_force', 'Forced automatic move'],
		['node_down_auto_safe', 'Automatic move'],
		['pool_degraded_handoff', 'Move off a degraded pool'],
		['pool_capacity_handoff', 'Move off a full pool'],
		['maintenance_handoff', 'Maintenance move'],
		['crash_handoff', 'Move after repeated crashes'],
		['auto_failback', 'Automatic move back'],
		['transition_recovery', 'Interrupted move']
	];
}

const STAGES: Record<string, string> = {
	active: 'finished',
	demote_requested: 'stopping the guest on the old node',
	waiting_for_replication_drain: 'waiting for the running sync to finish',
	demote_reconciliation_pending: 'checking that the old node stopped the guest',
	demote_failed: 'the old node couldn’t stop the guest',
	demote_ack: 'guest stopped on the old node',
	catchup_requested: 'sending the latest changes',
	catchup_synced: 'latest changes sent',
	blocked_without_demote_or_catchup:
		'the old node couldn’t stop the guest or send the latest changes',
	waiting_for_previous_owner_fence: 'waiting to fence off the old node',
	fence_barrier_pending: 'waiting to fence off the old node',
	fence_checkpoint_pending: 'waiting to fence off the old node',
	previous_owner_fenced: 'old node fenced off',
	backup_runner_rebind_plan_pending: 'waiting to move the backup jobs',
	promoting: 'starting the guest on the new node',
	ownership_commit_reconciliation_pending: 'checking that the new node took over',
	transition_checkpoint_failed: 'the move’s progress couldn’t be saved',
	runtime_state_failed: 'the guest’s state couldn’t be recorded',
	runtime_state_checkpoint_failed: 'the guest’s state couldn’t be recorded',
	transition_lease_hold_failed: 'the policy couldn’t be held for the move'
};

function moveText(code: string): string | null {
	const match = moves().find(([prefix]) => code === prefix || code.startsWith(prefix + '_'));
	if (!match) return null;
	let stage = code.slice(match[0].length + 1);
	const pending = stage.endsWith('recovery_pending');
	if (pending) stage = stage.slice(0, -'recovery_pending'.length).replace(/_$/, '');
	const label = stage ? (STAGES[stage] ?? humanize(stage).toLowerCase()) : '';
	const text = label ? `${match[1]}: ${label}` : match[1];
	if (!pending) return text;
	return label ? `${text} (waiting to recover)` : `${text}: waiting to recover`;
}

function reasonTexts(): Record<string, string> {
	return {
		replication_target_offline: 'The target node is offline',
		replication_target_node_offline: 'The target node is offline',
		replication_target_ssh_identity_missing: 'The cluster SSH identity is missing',
		replication_target_invalidated: 'The target’s copy was invalidated',
		replication_vm_filesystem_storage_not_supported:
			'VMs with filesystem storage can’t be replicated',
		replication_vm_metadata_refresh_failed: 'The VM’s settings couldn’t be refreshed',
		replication_target_pre_transfer_readiness_invalidation_failed:
			'The target couldn’t be prepared for the sync',
		clear_replication_target_readiness_before_commit_failed:
			'The target couldn’t be prepared to save the copy',
		publish_replication_target_readiness_failed: 'The target’s readiness couldn’t be updated',
		replication_target_readonly_hardening_required: 'The target needs read-only protection first',
		replication_target_readonly_hardening_failed:
			'Read-only protection couldn’t be applied on the target',
		replication_source_snapshot_clone_dependency:
			'A clone of a source snapshot is in the way. Remove or promote it, then try again',
		replication_target_dataset_lookup_failed: 'The target’s dataset couldn’t be read',
		replication_lease_expired: 'The node’s hold on this policy expired',
		replication_policy_disabled: 'The policy is disabled',
		replication_policy_not_owned_by_local_node: 'Another node now runs this guest',
		no_healthy_failover_target: 'No healthy node to move to',
		replication_all_targets_failed: 'Every target failed',
		replication_degraded: 'Some targets failed',
		no_eligible_replication_targets: 'No target was available',
		no_replication_transfers_executed: 'Nothing was sent',
		replication_target_network_check_failed: 'The target’s networks couldn’t be checked'
	};
}

const WRAPPERS = [
	'replication_target_attempt_failed',
	'replication_target_network_compatibility_failed',
	'replication_policy_local_ownership_invalid'
];

function unwrap(text: string): string {
	let value = text.trim();
	for (;;) {
		const lower = value.toLowerCase();
		const wrapper = WRAPPERS.find((code) => lower.startsWith(`${code}:`));
		if (!wrapper) return value;
		value = value.slice(wrapper.length + 1).trim();
	}
}

function networkText(detail: string): string {
	return detail
		.split(';')
		.map((part) => part.trim())
		.filter(Boolean)
		.map((part) => {
			const [kind, ...rest] = part.split('=');
			const name = rest.join('=').trim();
			if (kind === 'missing_switch') return `Missing the network switch “${name}”`;
			if (kind === 'incompatible_switch')
				return `The network switch “${name}” is set up differently`;
			return humanize(part);
		})
		.join('. ');
}

export function humanize(text: string): string {
	const value = text.trim().replace(/[_-]+/g, ' ').replace(/\s+/g, ' ');
	return value ? value.charAt(0).toUpperCase() + value.slice(1) : '';
}

export function informative(message: string): boolean {
	const code = message.trim().toLowerCase();
	return Boolean(code) && !code.startsWith('replication_run_');
}

export function messageText(message: string): string {
	const value = message.trim();
	const code = value.toLowerCase();
	return messageTexts()[code] ?? moveText(code) ?? humanize(value);
}

function nested(text: string, code: string): string | null {
	const at = text.toLowerCase().indexOf(`${code}:`);
	return at < 0 ? null : text.slice(at + code.length + 1).trim();
}

export function reasonText(error: string): string {
	const text = unwrap(error);
	if (!text) return '';
	const network = nested(text, 'replication_target_network_incompatible');
	if (network !== null) return networkText(network);
	const boot = nested(text, 'replication_target_boot_incompatible');
	if (boot !== null) return `Can’t boot this VM: ${boot}`;
	const barrier = nested(text, 'replication_force_promotion_barrier_not_elapsed');
	if (barrier !== null) return `Waiting to fence off the old node: ${barrier}`;
	const clone = nested(text, 'replication_source_snapshot_clone_dependency');
	const reasons = reasonTexts();
	if (clone !== null) {
		return clone
			? `${reasons.replication_source_snapshot_clone_dependency}: ${clone}`
			: reasons.replication_source_snapshot_clone_dependency;
	}
	const messages = messageTexts();
	for (const part of text.split(/[:;]/)) {
		const code = part.trim().toLowerCase();
		if (!/^[a-z0-9_]+$/.test(code)) continue;
		const known = reasons[code] ?? messages[code] ?? moveText(code);
		if (known) return known;
	}
	const code = text.split(/[:;]/)[0].trim().toLowerCase();
	return /^[a-z0-9_]+$/.test(code) ? humanize(code) : text;
}
