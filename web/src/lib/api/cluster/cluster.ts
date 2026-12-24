/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	ClusterDetailsSchema,
	ClusterJoinStatusSchema,
	ClusterLeaveStatusSchema,
	ClusterNodeSchema,
	NodeResourceSchema,
	type ClusterDetails,
	type ClusterJoinStatus,
	type ClusterLeaveStatus,
	type ClusterNode,
	type NodeResource
} from '$lib/types/cluster/cluster';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { reload } from '$lib/stores/api.svelte';
import {
	apiRequest,
	apiRequestData,
	apiRequestResult,
	removeCache,
	type NodeAPIDataRequestOptions
} from '$lib/utils/http';
import { z } from 'zod/v4';

const JoinKeySchema = z.object({
	key: z.string().min(1),
	address: z.string()
});

const clusterLifecycleCacheKeys = [
	'cluster-info',
	'cluster-details',
	'cluster-nodes',
	'cluster-notes',
	'backup-targets',
	'replication-policies',
	'replication-events'
];

export async function refreshClusterAfterLifecycleChange(): Promise<void> {
	await Promise.all(clusterLifecycleCacheKeys.map((key) => removeCache(key)));
	reload.clusterDetails = true;
	reload.datacenterDetailsPulse += 1;
	reload.datacenterNodesPulse += 1;
}

export async function getDetails(): Promise<ClusterDetails | APIResponse> {
	return await apiRequestResult('/cluster', ClusterDetailsSchema, 'GET');
}

export async function getDetailsData(options?: NodeAPIDataRequestOptions): Promise<ClusterDetails> {
	return await apiRequestData('/cluster', ClusterDetailsSchema, 'GET', undefined, options);
}

export async function generateJoinKey(): Promise<z.infer<typeof JoinKeySchema> | APIResponse> {
	return await apiRequestResult('/cluster/join-key', JoinKeySchema, 'POST');
}

export async function getJoinStatus(): Promise<ClusterJoinStatus | APIResponse> {
	return await apiRequestResult('/cluster/join-status', ClusterJoinStatusSchema, 'GET');
}

export async function getLeaveStatus(): Promise<ClusterLeaveStatus | APIResponse> {
	return await apiRequestResult('/cluster/leave-status', ClusterLeaveStatusSchema, 'GET');
}

export async function cancelLeave(): Promise<APIResponse> {
	return await apiRequest('/cluster/leave/cancel', APIResponseSchema, 'POST', undefined, {
		raw: true
	});
}

export async function createCluster(ip: string): Promise<APIResponse> {
	return await apiRequest(
		'/cluster',
		APIResponseSchema,
		'POST',
		{
			ip: ip
		},
		{ raw: true }
	);
}

export async function joinCluster(
	nodeId: string,
	nodeIp: string,
	leaderIp: string,
	clusterKey: string
): Promise<APIResponse> {
	return await apiRequest('/cluster/join', APIResponseSchema, 'POST', {
		nodeId: nodeId,
		nodeIp: nodeIp,
		leaderIp: leaderIp,
		clusterKey: clusterKey
	});
}

export async function resetCluster(retainGuests?: boolean): Promise<APIResponse> {
	return await apiRequest(
		'/cluster/reset-node',
		APIResponseSchema,
		'DELETE',
		retainGuests === undefined ? undefined : { retainGuests },
		{
			raw: true
		}
	);
}

export async function forceResetCluster(
	nodeId: string,
	remoteMembershipAcknowledged: boolean,
	workloadsExternallyFenced: boolean
): Promise<APIResponse> {
	return await apiRequest(
		'/cluster/reset-node/force',
		APIResponseSchema,
		'DELETE',
		{ nodeId, remoteMembershipAcknowledged, workloadsExternallyFenced },
		{ raw: true }
	);
}

export async function removePeer(nodeId: string, retainGuests: boolean): Promise<APIResponse> {
	return await apiRequest(
		'/cluster/remove-node',
		APIResponseSchema,
		'POST',
		{ nodeId, retainGuests },
		{ raw: true }
	);
}

export async function forceRemovePeer(nodeId: string): Promise<APIResponse> {
	return await apiRequest(
		'/cluster/remove-node/force',
		APIResponseSchema,
		'POST',
		{ nodeId, targetExternallyFenced: true },
		{ raw: true }
	);
}

export async function getNodes(signal?: AbortSignal): Promise<ClusterNode[]> {
	return await apiRequestData('/cluster/nodes', z.array(ClusterNodeSchema), 'GET', undefined, {
		signal
	});
}

export async function getNextGuestID(): Promise<number> {
	const result = await apiRequestResult('/cluster/guest-ids/next', z.number(), 'GET');
	return typeof result === 'number' ? result : 100;
}

export async function getNodesResult(signal?: AbortSignal): Promise<ClusterNode[] | APIResponse> {
	return await apiRequestResult('/cluster/nodes', z.array(ClusterNodeSchema), 'GET', undefined, {
		signal
	});
}

export async function containerNodeOf(
	ocId: number,
	except: string,
	signal?: AbortSignal
): Promise<string> {
	const resources = await getClusterResourcesResult(signal).catch(() => null);
	if (!Array.isArray(resources)) return '';
	const holder = resources.find(
		(node) =>
			node.hostname !== except &&
			(node.containers ?? []).some((container) => container.ocId === ocId)
	);
	return holder?.hostname ?? '';
}

export async function getClusterResourcesResult(
	signal?: AbortSignal
): Promise<NodeResource[] | APIResponse> {
	return await apiRequestResult(
		'/cluster/resources',
		z.array(NodeResourceSchema),
		'GET',
		undefined,
		{
			signal
		}
	);
}
