import {
	ReplicationEventProgressSchema,
	ReplicationEventSchema,
	ReplicationHAStatusSchema,
	ReplicationPolicySchema,
	ReplicationQuarantineListingSchema,
	type ReplicationHAStatus,
	type ReplicationFailoverMode,
	type ReplicationFailbackMode,
	type ReplicationGuestType,
	type ReplicationPolicy,
	type ReplicationQuarantineListing,
	type ReplicationSourceMode
} from '$lib/types/cluster/replication';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { apiRequestData, apiRequestResult } from '$lib/utils/http';
import { z } from 'zod/v4';

export type ReplicationPolicyTargetInput = {
	nodeId: string;
	weight: number;
};

export type ReplicationPolicyInput = {
	name: string;
	description?: string;
	guestType: ReplicationGuestType;
	guestId: number;
	enabled: boolean;
	cronExpr: string;
	targets: ReplicationPolicyTargetInput[];
	failbackMode: ReplicationFailbackMode;
	failoverMode: ReplicationFailoverMode;
	sourceMode: ReplicationSourceMode;
	sourceNodeId?: string;
	crashRecovery?: boolean;
	crashRestartMax?: number;
	poolHealthCheck?: boolean;
	poolCapacityPct?: number;
	poolDegradedFailover?: boolean;
};

export type ReplicationPolicyFailoverInput = {
	targetNodeId?: string;
	mode: 'safe' | 'force';
	confirmDataLoss?: boolean;
	movePinnedSource?: boolean;
	confirmOwnerOff?: boolean;
};

export async function listReplicationPolicies(): Promise<ReplicationPolicy[]> {
	return await apiRequestData(
		'/cluster/replication/policies',
		z.array(ReplicationPolicySchema),
		'GET'
	);
}

export async function createReplicationPolicy(input: ReplicationPolicyInput): Promise<APIResponse> {
	return await apiRequestResult('/cluster/replication/policies', APIResponseSchema, 'POST', input);
}

export async function updateReplicationPolicy(
	id: number,
	input: ReplicationPolicyInput
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}`,
		APIResponseSchema,
		'PUT',
		input
	);
}

export async function deleteReplicationPolicy(
	id: number,
	skipOfflineTargets = false
): Promise<APIResponse> {
	const query = skipOfflineTargets ? '?skipOfflineTargets=true' : '';
	return await apiRequestResult(
		`/cluster/replication/policies/${id}${query}`,
		APIResponseSchema,
		'DELETE'
	);
}

export async function runReplicationPolicy(id: number): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}/run`,
		APIResponseSchema,
		'POST',
		{}
	);
}

export async function failoverReplicationPolicy(
	id: number,
	input: ReplicationPolicyFailoverInput
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}/failover`,
		APIResponseSchema,
		'POST',
		input
	);
}

export type ReplicationClaimInput = {
	targetNodeId?: string;
	startGuest?: boolean;
	confirmOwnerOff?: boolean;
};

export type ReplicationHAShutdownPolicy = 'conditional' | 'freeze' | 'handoff';
export type ReplicationHADisarmMode = 'freeze' | 'ignore';

export async function claimReplicationPolicy(
	id: number,
	input: ReplicationClaimInput
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}/claim`,
		APIResponseSchema,
		'POST',
		input
	);
}

export async function getReplicationHA(): Promise<ReplicationHAStatus> {
	return await apiRequestData('/cluster/replication/ha', ReplicationHAStatusSchema, 'GET');
}

export async function disarmReplicationHA(
	mode: ReplicationHADisarmMode,
	reason = ''
): Promise<APIResponse> {
	return await apiRequestResult('/cluster/replication/ha/disarm', APIResponseSchema, 'POST', {
		mode,
		reason
	});
}

export async function armReplicationHA(): Promise<APIResponse> {
	return await apiRequestResult('/cluster/replication/ha/arm', APIResponseSchema, 'POST', {});
}

export async function setReplicationHAShutdownPolicy(
	policy: ReplicationHAShutdownPolicy
): Promise<APIResponse> {
	return await apiRequestResult(
		'/cluster/replication/ha/shutdown-policy',
		APIResponseSchema,
		'PUT',
		{ policy }
	);
}

export async function listReplicationEvents(
	limit: number = 200,
	policyId?: number,
	nodeId?: string
): Promise<z.infer<typeof ReplicationEventSchema>[]> {
	const params = new URLSearchParams();
	params.set('limit', String(limit));
	if (policyId && policyId > 0) {
		params.set('policyId', String(policyId));
	}
	if (nodeId && nodeId.trim() !== '') {
		params.set('nodeId', nodeId.trim());
	}
	return await apiRequestData(
		`/cluster/replication/events?${params.toString()}`,
		z.array(ReplicationEventSchema),
		'GET'
	);
}

export async function getReplicationEvent(
	id: number,
	scope: 'local' | 'transition',
	nodeId?: string
): Promise<z.infer<typeof ReplicationEventSchema>> {
	const params = new URLSearchParams({ scope });
	if (nodeId && nodeId.trim() !== '') {
		params.set('nodeId', nodeId.trim());
	}
	return await apiRequestData(
		`/cluster/replication/events/${id}?${params.toString()}`,
		ReplicationEventSchema,
		'GET'
	);
}

export async function getReplicationEventProgress(
	id: number,
	nodeId?: string
): Promise<z.infer<typeof ReplicationEventProgressSchema>> {
	let url = `/cluster/replication/events/${id}/progress`;
	const params = new URLSearchParams();
	if (nodeId && nodeId.trim() !== '') {
		params.set('nodeId', nodeId.trim());
	}
	if (params.toString()) {
		url += `?${params.toString()}`;
	}
	return await apiRequestData(url, ReplicationEventProgressSchema, 'GET');
}

export async function forceDeleteReplicationPolicy(id: number, reason = ''): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}/force-delete`,
		APIResponseSchema,
		'POST',
		{ confirmOwnerLost: true, reason }
	);
}

export async function cancelReplicationPolicyDelete(id: number): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/replication/policies/${id}/cancel-delete`,
		APIResponseSchema,
		'POST',
		{}
	);
}

export async function getReplicationQuarantine(): Promise<ReplicationQuarantineListing> {
	return await apiRequestData(
		'/cluster/replication/quarantine',
		ReplicationQuarantineListingSchema,
		'GET'
	);
}

export async function purgeReplicationQuarantine(
	nodeId: string,
	dataset: string
): Promise<APIResponse> {
	return await apiRequestResult(
		'/cluster/replication/quarantine/purge',
		APIResponseSchema,
		'POST',
		{
			nodeId,
			dataset
		}
	);
}
