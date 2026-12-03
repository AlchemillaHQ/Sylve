import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	DHCPConfigSchema,
	DHCPRangeSchema,
	LeasesSchema,
	type DHCPConfig,
	type DHCPConfigRequest,
	type DHCPLeaseRequest,
	type DHCPRange,
	type DHCPRangeRequest,
	type Leases
} from '$lib/types/network/dhcp';
import { apiRequest, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import { z } from 'zod/v4';

export async function getDHCPConfig(
	options?: NodeAPIDataRequestOptions
): Promise<DHCPConfig | APIResponse> {
	return await apiRequest('/network/dhcp/config', DHCPConfigSchema, 'GET', undefined, {
		...options,
		preserveErrors: true
	});
}

export async function updateDHCPConfig(
	payload: DHCPConfigRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest('/network/dhcp/config', APIResponseSchema, 'PUT', payload, options);
}

export async function getDHCPRanges(
	options?: NodeAPIDataRequestOptions
): Promise<DHCPRange[] | APIResponse> {
	return await apiRequest('/network/dhcp/range', z.array(DHCPRangeSchema), 'GET', undefined, {
		...options,
		preserveErrors: true
	});
}

export async function createDHCPRange(
	payload: DHCPRangeRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest('/network/dhcp/range', APIResponseSchema, 'POST', payload, options);
}

export async function updateDHCPRange(
	id: number,
	payload: DHCPRangeRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(`/network/dhcp/range/${id}`, APIResponseSchema, 'PUT', payload, options);
}

export async function deleteDHCPRange(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/dhcp/range/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export async function getLeases(
	options?: NodeAPIDataRequestOptions
): Promise<Leases | APIResponse> {
	return await apiRequest('/network/dhcp/lease', LeasesSchema, 'GET', undefined, {
		...options,
		preserveErrors: true
	});
}

export async function createDHCPLease(
	payload: DHCPLeaseRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest('/network/dhcp/lease', APIResponseSchema, 'POST', payload, options);
}

export async function modifyDHCPLease(
	id: number,
	payload: DHCPLeaseRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(`/network/dhcp/lease/${id}`, APIResponseSchema, 'PUT', payload, options);
}

export async function deleteDHCPLease(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/dhcp/lease/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export async function deleteDynamicDHCPLease(
	identifier: string,
	ip: string,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		'/network/dhcp/lease/dynamic',
		APIResponseSchema,
		'DELETE',
		{ identifier, ip },
		options
	);
}
