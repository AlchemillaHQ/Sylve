import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	FirewallAdvancedPendingSchema,
	FirewallAdvancedSettingsSchema,
	FirewallLiveHitsResponseSchema,
	FirewallNATRuleCounterSchema,
	FirewallNATRuleSchema,
	FirewallStatesResetSchema,
	FirewallTrafficRuleCounterSchema,
	FirewallTrafficRuleSchema,
	RenderedConfigSchema,
	type FirewallAdvancedPending,
	type FirewallAdvancedSettings,
	type FirewallLiveHitsResponse,
	type FirewallNATRuleCounter,
	type FirewallNATRule,
	type FirewallTrafficRuleCounter,
	type FirewallTrafficRule,
	type RenderedConfig
} from '$lib/types/network/firewall';
import { apiRequest, isAPIResponse, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import z from 'zod/v4';

export interface FirewallReorderRequest {
	id: number;
	priority: number;
}

export interface FirewallTrafficRuleUpsertRequest {
	name: string;
	description?: string;
	enabled?: boolean;
	log?: boolean;
	quick?: boolean;
	priority?: number;
	kind?: 'standard' | 'advanced';
	rawPF?: string;
	statePolicy?: 'default' | 'keep' | 'none';
	blockResponse?: 'default' | 'drop' | 'return';
	icmpTypes?: string[];
	action?: 'pass' | 'block';
	direction?: 'in' | 'out';
	protocol?: 'any' | 'tcp' | 'udp' | 'tcp_udp' | 'icmp' | 'icmp6';
	ingressInterfaces?: string[];
	egressInterfaces?: string[];
	family?: 'any' | 'inet' | 'inet6';
	sourceRaw?: string;
	sourceObjId?: number | null;
	destRaw?: string;
	destObjId?: number | null;
	srcPortsRaw?: string;
	srcPortObjId?: number | null;
	dstPortsRaw?: string;
	dstPortObjId?: number | null;
}

export interface FirewallNATRuleUpsertRequest {
	name: string;
	description?: string;
	enabled?: boolean;
	log?: boolean;
	priority?: number;
	natType: 'snat' | 'dnat' | 'binat';
	passRedirectedTraffic?: boolean;
	targetAddressScope?: 'all' | 'private' | 'public';
	targetHandling?: 'single' | 'round_robin';
	policyRoutingEnabled?: boolean;
	policyRouteGateway?: string;
	ingressInterfaces: string[];
	egressInterfaces: string[];
	family: 'any' | 'inet' | 'inet6';
	protocol: 'any' | 'tcp' | 'udp' | 'tcp_udp' | 'icmp' | 'icmp6';
	sourceRaw: string;
	sourceObjId: number | null;
	destRaw: string;
	destObjId: number | null;
	translateMode?: 'interface' | 'address';
	translateToRaw: string;
	translateToObjId: number | null;
	dnatTargetRaw: string;
	dnatTargetObjId: number | null;
	dstPortsRaw: string;
	dstPortObjId: number | null;
	redirectPortsRaw: string;
	redirectPortObjId: number | null;
}

export interface FirewallAdvancedRequest {
	preRules: string;
	preNatDecl: string;
	postNatDecl: string;
	preTrafficAnchor: string;
	postTrafficAnchor: string;
	postRules: string;
	autoRevert?: boolean;
}

export async function getFirewallTrafficRules(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallTrafficRule[] | APIResponse> {
	return await apiRequest(
		'/network/firewall/traffic',
		FirewallTrafficRuleSchema.array(),
		'GET',
		undefined,
		{
			...options,
			preserveErrors: true
		}
	);
}

export async function getFirewallTrafficRuleCounters(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallTrafficRuleCounter[] | APIResponse> {
	const response = await apiRequest(
		'/network/firewall/traffic/counters',
		APIResponseSchema,
		'GET',
		undefined,
		{ ...options, raw: true }
	);

	if (!isAPIResponse(response)) {
		return {
			status: 'error',
			message: 'invalid_response',
			error: 'invalid_response_shape'
		};
	}

	if (response.status !== 'success') {
		return response;
	}

	const parsed = FirewallTrafficRuleCounterSchema.array().safeParse(response.data);
	if (!parsed.success) {
		return {
			status: 'error',
			message: 'invalid_firewall_traffic_counter_response',
			error: parsed.error.issues.map((issue) => issue.message)
		};
	}

	return parsed.data;
}

export async function createFirewallTrafficRule(
	payload: FirewallTrafficRuleUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	return await apiRequest(
		'/network/firewall/traffic',
		z.number().int().positive(),
		'POST',
		payload,
		options
	);
}

export async function updateFirewallTrafficRule(
	id: number,
	payload: FirewallTrafficRuleUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/firewall/traffic/${id}`,
		APIResponseSchema,
		'PUT',
		payload,
		options
	);
}

export async function deleteFirewallTrafficRule(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/firewall/traffic/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export async function bulkDeleteFirewallTrafficRules(
	ids: number[],
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/firewall/traffic',
		APIResponseSchema,
		'DELETE',
		{ ids },
		options
	);
}

export async function reorderFirewallTrafficRules(
	payload: FirewallReorderRequest[],
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/firewall/traffic/reorder',
		APIResponseSchema,
		'PUT',
		payload,
		options
	);
}

export async function getFirewallNATRules(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallNATRule[] | APIResponse> {
	return await apiRequest(
		'/network/firewall/nat',
		FirewallNATRuleSchema.array(),
		'GET',
		undefined,
		{
			...options,
			preserveErrors: true
		}
	);
}

export async function createFirewallNATRule(
	payload: FirewallNATRuleUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	return await apiRequest(
		'/network/firewall/nat',
		z.number().int().positive(),
		'POST',
		payload,
		options
	);
}

export async function getFirewallNATRuleCounters(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallNATRuleCounter[] | APIResponse> {
	const response = await apiRequest(
		'/network/firewall/nat/counters',
		APIResponseSchema,
		'GET',
		undefined,
		{ ...options, raw: true }
	);

	if (!isAPIResponse(response)) {
		return {
			status: 'error',
			message: 'invalid_response',
			error: 'invalid_response_shape'
		};
	}

	if (response.status !== 'success') {
		return response;
	}

	const parsed = FirewallNATRuleCounterSchema.array().safeParse(response.data);
	if (!parsed.success) {
		return {
			status: 'error',
			message: 'invalid_firewall_nat_counter_response',
			error: parsed.error.issues.map((issue) => issue.message)
		};
	}

	return parsed.data;
}

export async function updateFirewallNATRule(
	id: number,
	payload: FirewallNATRuleUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/firewall/nat/${id}`,
		APIResponseSchema,
		'PUT',
		payload,
		options
	);
}

export async function deleteFirewallNATRule(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/firewall/nat/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export async function bulkDeleteFirewallNATRules(
	ids: number[],
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest('/network/firewall/nat', APIResponseSchema, 'DELETE', { ids }, options);
}

export async function reorderFirewallNATRules(
	payload: FirewallReorderRequest[],
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/firewall/nat/reorder',
		APIResponseSchema,
		'PUT',
		payload,
		options
	);
}

export async function getFirewallAdvancedSettings(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallAdvancedSettings | APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced',
		FirewallAdvancedSettingsSchema,
		'GET',
		undefined,
		options
	);
}

export async function previewRenderedConfig(
	fields: FirewallAdvancedRequest,
	options?: NodeAPIDataRequestOptions
): Promise<RenderedConfig | APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced/preview',
		RenderedConfigSchema,
		'POST',
		fields,
		{
			...options,
			skipAuditLog: true
		}
	);
}

export async function getRenderedConfigOnDisk(
	options?: NodeAPIDataRequestOptions
): Promise<RenderedConfig | APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced/rendered',
		RenderedConfigSchema,
		'GET',
		undefined,
		options
	);
}

export async function updateFirewallAdvancedSettings(
	fields: FirewallAdvancedRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest('/network/firewall/advanced', APIResponseSchema, 'PUT', fields, options);
}

export async function getFirewallAdvancedPending(
	options?: NodeAPIDataRequestOptions
): Promise<FirewallAdvancedPending | null | APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced/pending',
		FirewallAdvancedPendingSchema.nullable(),
		'GET',
		undefined,
		{ ...options, preserveErrors: true }
	);
}

export async function keepFirewallAdvancedChange(
	token: string,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced/keep',
		APIResponseSchema,
		'POST',
		{ token },
		options
	);
}

export async function revertFirewallAdvancedChange(
	token: string,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/firewall/advanced/revert',
		APIResponseSchema,
		'POST',
		{ token },
		options
	);
}

export async function resetFirewallStates(
	options?: NodeAPIDataRequestOptions
): Promise<z.infer<typeof FirewallStatesResetSchema> | APIResponse> {
	return await apiRequest(
		'/network/firewall/states/reset',
		FirewallStatesResetSchema,
		'POST',
		undefined,
		options
	);
}

export type FirewallLiveLogsQuery = {
	recent?: boolean;
	ruleType?: 'traffic' | 'nat' | 'advanced';
	ruleId?: number;
	action?: string;
	direction?: 'in' | 'out';
	query?: string;
};

export async function getFirewallLiveLogs(
	cursor: number,
	limit: number = 200,
	filters: FirewallLiveLogsQuery = {},
	options?: NodeAPIDataRequestOptions
): Promise<FirewallLiveHitsResponse | APIResponse> {
	const query = new URLSearchParams({
		cursor: String(cursor),
		limit: String(limit)
	});
	for (const [key, value] of Object.entries(filters)) {
		if (value !== undefined && value !== '' && value !== false) query.set(key, String(value));
	}
	const response = await apiRequest(
		`/network/firewall/logs/live?${query.toString()}`,
		APIResponseSchema,
		'GET',
		undefined,
		{ ...options, raw: true }
	);

	if (!isAPIResponse(response)) {
		return {
			status: 'error',
			message: 'invalid_response',
			error: 'invalid_response_shape'
		};
	}

	if (response.status !== 'success') {
		return response;
	}

	const parsed = FirewallLiveHitsResponseSchema.safeParse(response.data);
	if (!parsed.success) {
		return {
			status: 'error',
			message: 'invalid_firewall_live_hits_response',
			error: parsed.error.issues.map((issue) => issue.message)
		};
	}

	return parsed.data;
}
