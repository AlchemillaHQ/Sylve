/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { ClusterDetails, ClusterNode, PeerRemovalConflict } from '$lib/types/cluster/cluster';
import type { APIResponse } from '$lib/types/common';
import type { NodeMaintenance } from '$lib/types/system/power';
import { fenceSummary, withFreeze, type FenceSummary } from '$lib/utils/system/fencing.svelte';
import { getClusterJoinErrorMessage } from '$lib/utils/cluster';

export type Member = {
	id: string;
	hostname: string;
	address: string;
	suffrage: string;
	role: string;
	leader: boolean;
	local: boolean;
	online: boolean;
	version: string;
	commit: string;
	guests: number;
	maintenance: NodeMaintenance | null;
	fence: FenceSummary;
};

const ROLES: Record<string, string> = {
	voter: 'Voter',
	nonvoter: 'Non-voter',
	staging: 'Staging'
};

export function roleLabel(suffrage: string): string {
	return ROLES[suffrage.trim().toLowerCase()] ?? 'Unknown';
}

export function buildLabel(version: string, commit: string): string {
	const release = version.trim();
	const build = commit.trim();
	if (!release) return '';
	return build && build.toLowerCase() !== 'unknown' ? `${release} · ${build.slice(0, 8)}` : release;
}

export function members(details: ClusterDetails, nodes: ClusterNode[]): Member[] {
	const health = new Map(nodes.map((node) => [node.nodeUUID, node]));
	return (details.nodes ?? []).map((node) => {
		const known = health.get(node.id);
		return {
			id: node.id,
			hostname: known?.hostname ?? '',
			address: node.address,
			suffrage: node.suffrage,
			role: roleLabel(node.suffrage),
			leader: node.isLeader,
			local: node.id === details.nodeId,
			online: known?.status === 'online',
			version: buildLabel(known?.sylveVersion ?? '', known?.sylveCommit ?? ''),
			commit: known?.sylveCommit?.trim() ?? '',
			guests: node.guestIDs?.length ?? known?.guestIDs?.length ?? 0,
			maintenance: known?.maintenance ?? null,
			fence: withFreeze(fenceSummary(known?.fence), known?.freeze)
		};
	});
}

export function completeSnapshot(details: ClusterDetails | null, nodes: ClusterNode[]): boolean {
	if (!details?.cluster?.enabled) return true;
	const raft = details.nodes ?? [];
	return raft.length > 0 && raft.every((node) => nodes.some((entry) => entry.nodeUUID === node.id));
}

export function roleCounts(list: Member[]): string {
	const counts = new Map<string, number>();
	for (const member of list) counts.set(member.role, (counts.get(member.role) ?? 0) + 1);
	const plural: Record<string, string> = {
		Voter: 'Voters',
		'Non-voter': 'Non-voters',
		Staging: 'Staging',
		Unknown: 'Unknown'
	};
	return [...counts.entries()]
		.map(([role, count]) => `${count} ${count === 1 ? role : (plural[role] ?? role)}`)
		.join(' · ');
}

export const DEPENDENCIES: Record<string, string> = {
	guest: 'Guest',
	backup_job: 'Backup Job',
	replication_policy: 'Replication Policy',
	replication_lease: 'Replication Lease',
	backup_operation: 'Backup Operation',
	replication_operation: 'Replication Operation',
	restore_operation: 'Restore Operation',
	guest_operation: 'Guest Operation',
	runner_rebind: 'Runner Rebind',
	lifecycle_task: 'Lifecycle Task'
};

const RESOLUTIONS: Record<string, string> = {
	claim_or_force_delete: 'Claim it on a target or force delete it',
	edit_policy: 'Change the policy’s source first',
	wait_for_transition: 'Wait for its transition to finish',
	remove_target: 'Remove this node from the policy’s targets',
	move_or_delete: 'Move its guest to another node or delete the policy'
};

export function dependencyLine(dependency: PeerRemovalConflict['dependencies'][number]): string {
	const resolution =
		dependency.kind === 'replication_policy' ? RESOLUTIONS[dependency.resolution ?? ''] : '';
	return [dependency.name, dependency.role, dependency.state, resolution]
		.filter(Boolean)
		.join(' · ');
}

export function guestOnly(conflict: PeerRemovalConflict | null): boolean {
	return (
		conflict !== null &&
		conflict.dependencies.length > 0 &&
		conflict.dependencies.every((dependency) => dependency.kind === 'guest')
	);
}

export function errorDetail(response: APIResponse): string {
	if (Array.isArray(response.error)) return response.error.join(', ');
	return String(response.error || response.message || '');
}

const JOIN_FALLBACK = getClusterJoinErrorMessage('', false);

export function setupError(response: APIResponse, fallback: string): string {
	const message = getClusterJoinErrorMessage(
		`${response.message ?? ''} ${errorDetail(response)}`,
		false
	);
	return message === JOIN_FALLBACK ? fallback : message;
}

export type LeaveResult =
	| { kind: 'done' }
	| { kind: 'guests'; conflict: PeerRemovalConflict }
	| { kind: 'error'; message: string; detail: string };
