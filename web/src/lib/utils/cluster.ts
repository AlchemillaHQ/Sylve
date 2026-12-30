/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { ClusterDetails, ClusterNode } from '$lib/types/cluster/cluster';

export interface ClusterJoinPhaseMeta {
	label: string;
	description: string;
}

export interface ClusterLeavePhaseMeta {
	label: string;
	description: string;
}

export function getClusterJoinPhaseMeta(phase: string): ClusterJoinPhaseMeta {
	switch (phase.trim().toLowerCase()) {
		case 'submitting':
			return {
				label: 'Contacting Leader',
				description: 'Requesting membership from the cluster leader.'
			};
		case 'catching_up':
			return {
				label: 'Catching Up',
				description: 'Synchronizing cluster state before promotion.'
			};
		case 'voter':
			return {
				label: 'Join Complete',
				description: 'This node is a voting cluster member.'
			};
		default:
			return {
				label: 'Joining Cluster',
				description: 'Sylve is preparing this node for cluster membership.'
			};
	}
}

export function getClusterJoinErrorMessage(error: string, retrying: boolean): string {
	const value = error.trim().toLowerCase();
	const contains = (...markers: string[]) => markers.some((marker) => value.includes(marker));

	if (contains('cluster_version_mismatch', 'version mismatch')) {
		return 'This node must run the same Sylve version as the node that issued the key and the rest of the cluster.';
	}
	if (contains('cluster_join_clock_drift')) {
		return 'The clocks on this node and the node that issued the key differ too much for a secure join. Synchronize time on both systems, then retry.';
	}
	if (contains('cluster_join_key_node_mismatch')) {
		return 'The node at this address did not issue the join key. Enter the address shown with the key.';
	}
	if (contains('cluster_join_key_invalid')) {
		return 'This is not a join key. Copy the whole key from the node that generated it.';
	}
	if (contains('invalid_cluster_key', 'unauthorized', 'authentication failed')) {
		return 'The join key was rejected. A key admits one node; generate a new one on a cluster node and try again.';
	}
	if (contains('joining_node_hostname_taken')) {
		return 'A cluster node already has this hostname. Rename this node, then join again.';
	}
	if (contains('joining_node_users_taken')) {
		const names = error.split('joining_node_users_taken:')[1]?.trim();
		return names
			? `The cluster already has local users named ${names}. Rename or delete them on this node, then join again.`
			: 'The cluster already has local users with names this node uses. Rename or delete them here, then join again.';
	}
	if (contains('joining_node_id_already_in_use', 'joining_node_id_conflicts_with_leader')) {
		return 'This node ID is already in use in the cluster. Check the existing member before retrying.';
	}
	if (contains('joining_node_address_already_in_use')) {
		return 'This node address is already in use in the cluster. Choose a different Node IP before retrying.';
	}
	if (contains('guest_identity_inventory_conflict', 'guest_identity_conflict')) {
		return 'A VM or jail ID conflicts with the cluster. Change the conflicting local guest ID before joining.';
	}
	if (contains('not_leader')) {
		return retrying
			? 'The cluster leader changed. Sylve will locate the current leader and retry.'
			: 'The contacted node is no longer the leader. Use the current leader and try again.';
	}
	if (contains('cluster_join_outcome_uncertain')) {
		return 'The leader did not confirm the outcome. Sylve will verify membership before retrying.';
	}
	if (
		value === 'eof' ||
		contains(
			'context deadline exceeded',
			'client.timeout',
			'connection refused',
			'connection reset',
			'no route to host',
			'network is unreachable',
			'i/o timeout',
			'tls handshake',
			'x509:'
		)
	) {
		return 'The nodes cannot communicate reliably. Check bidirectional routing, firewalls, and cluster ports 8180 and 8184.';
	}
	if (
		contains(
			'cluster_consensus_unavailable',
			'add_nonvoter_failed',
			'get_config_failed',
			'leadership lost',
			'quorum'
		)
	) {
		return 'The leader cannot update membership right now. Restore cluster quorum and connectivity.';
	}
	if (contains('ip_family_mismatch')) {
		return 'A cluster uses one address family. Give this node an address of the same family (IPv4 or IPv6) as the cluster nodes.';
	}
	if (contains('invalid_leader_ip')) {
		return 'Sylve cannot join through the Cluster Node IP. Enter the IPv4 or IPv6 address of a cluster node, without a port.';
	}
	if (contains('failed_to_bind_to_port', 'failed_to_bind_raft_port', 'invalid_ip_address')) {
		return 'Sylve cannot use the selected node IP or Raft port 8180. Check the address and existing listeners.';
	}
	if (contains('cluster_ssh_start_failed')) {
		return 'The cluster SSH listener could not start on port 8183. Check the address and existing listeners.';
	}
	if (contains('cluster_listener_start_failed')) {
		return 'The cluster API listener could not start on port 8184. Check the address and existing listeners.';
	}
	if (contains('failed_to_create_', 'failed_to_clean_raft_dir', 'raft_path_', 'no_raft_path')) {
		return 'Sylve could not prepare local Raft storage. Check disk space, permissions, and the data path.';
	}
	if (contains('clustered_already', 'raft_already_initialized', 'raft_state_already_exists')) {
		return 'This node already has active cluster state. Reset it before joining another cluster.';
	}
	if (contains('node_leave_fenced')) {
		return 'This node is currently leaving or resetting its cluster. Finish that operation first.';
	}

	return retrying
		? 'The join is temporarily delayed. Sylve will retry automatically.'
		: 'The join could not continue. Review the cluster settings and try again.';
}

export function getClusterLeavePhaseMeta(phase: string): ClusterLeavePhaseMeta {
	switch (phase.trim().toLowerCase()) {
		case 'fenced':
			return {
				label: 'Fencing Node',
				description: 'Blocking new work and waiting for active operations to finish.'
			};
		case 'removing':
			return {
				label: 'Removing Membership',
				description: 'Removing this node from Raft and confirming the committed membership.'
			};
		case 'cleaning':
			return {
				label: 'Cleaning Local State',
				description: 'Clearing local cluster state before restarting as a standalone node.'
			};
		default:
			return {
				label: 'Leaving Cluster',
				description: 'Safely removing this node from the cluster.'
			};
	}
}

export function getClusterLeaveErrorMessage(error: string): string {
	const value = error.trim().toLowerCase();
	const contains = (...markers: string[]) => markers.some((marker) => value.includes(marker));

	if (contains('cluster_leave_active_mutations')) {
		return 'Active work is still using this node. Close open consoles or wait for running operations, then retry.';
	}
	if (contains('cluster_leave_membership_unconfirmed')) {
		return 'Cluster membership could not be confirmed. Keep the node isolated while Sylve retries.';
	}
	if (contains('cluster_force_reset_not_needed')) {
		return 'This node can still leave the cluster normally. Use Leave instead of a forced reset.';
	}
	if (contains('cluster_leave_already_removed')) {
		return 'The leader already removed this node, so the leave can’t be cancelled. Sylve is finishing it.';
	}
	if (contains('cluster_leave_leadership_transfer')) {
		return 'Leadership could not move to another voter. Restore connectivity to another voter and retry.';
	}
	if (contains('peer_removal_blocked')) {
		return 'This node still owns cluster resources. If they are only guests, use Leave and keep guests.';
	}
	if (contains('not_leader', 'leadership_changed')) {
		return 'The cluster leader changed. Sylve will use the current leader on the next attempt.';
	}
	if (contains('connection refused', 'no route to host', 'network is unreachable', 'i/o timeout')) {
		return 'The nodes cannot communicate reliably. Check bidirectional routing and cluster ports 8180 and 8184.';
	}

	return 'The node could not finish leaving the cluster. Review the technical details before retrying or forcing a reset.';
}

const FORWARD_REASONS: [RegExp, string][] = [
	[/leader_unknown/, 'The cluster has no leader right now. Try again once it has one.'],
	[/node_unreachable/, 'Sylve couldn’t reach the node that handles this. Check that it’s online.'],
	[/node_unavailable/, 'The node that handles this is offline']
];

export function clusterForwardError(text: string): string {
	const raw = text.toLowerCase();
	return FORWARD_REASONS.find(([pattern]) => pattern.test(raw))?.[1] ?? '';
}

export function isVoter(suffrage: string | null | undefined): boolean {
	return (suffrage ?? 'voter').toLowerCase() === 'voter';
}

export function voterCounts(
	details: ClusterDetails,
	nodes: ClusterNode[]
): { total: number; online: number } {
	const voters = details.nodes.filter((member) => isVoter(member.suffrage));
	return {
		total: voters.length,
		online: voters.filter((member) =>
			nodes.some((n) => n.nodeUUID === member.id && n.status.toLowerCase() === 'online')
		).length
	};
}

export function getQuorumStatus(
	details: ClusterDetails,
	nodes: ClusterNode[]
): 'ok' | 'warning' | 'error' {
	const { total: totalVoters, online: onlineVoters } = voterCounts(details, nodes);

	if (totalVoters === 0) return 'error';

	const quorum = Math.floor(totalVoters / 2) + 1;
	const hasLeader = Boolean(details.leaderId) || details.nodes.some((n) => n.isLeader === true);

	if (!hasLeader) return 'error';

	if (onlineVoters < quorum) {
		return 'error';
	}

	if (onlineVoters < totalVoters) {
		return 'warning';
	}

	return 'ok';
}
