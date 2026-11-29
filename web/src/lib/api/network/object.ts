import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	NetworkObjectResolvedSchema,
	NetworkObjectSchema,
	type NetworkObject,
	type NetworkObjectInput,
	type NetworkObjectResolved
} from '$lib/types/network/object';
import { apiRequest, apiRequestResult, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import z from 'zod/v4';

export async function getNetworkObjects(hostname?: string): Promise<NetworkObject[] | APIResponse> {
	return await apiRequest('/network/object', NetworkObjectSchema.array(), 'GET', undefined, {
		hostname,
		preserveErrors: true
	});
}

export async function createNetworkObject(
	name: string,
	type: string,
	values: string[]
): Promise<number | APIResponse> {
	const body = { name, type, values };
	return await apiRequest('/network/object', z.number().int().positive(), 'POST', body);
}

export async function updateNetworkObject(
	id: number,
	name: string,
	type: string,
	values: string[]
): Promise<APIResponse> {
	const body = {
		name,
		type,
		values
	};

	return await apiRequest(`/network/object/${id}`, APIResponseSchema, 'PUT', body);
}

export async function deleteNetworkObject(id: number): Promise<APIResponse> {
	return await apiRequest(`/network/object/${id}`, APIResponseSchema, 'DELETE');
}

export async function bulkDeleteNetworkObjects(ids: number[]): Promise<APIResponse> {
	return await apiRequest('/network/object', APIResponseSchema, 'DELETE', { ids });
}

export const getNetworkObjectsResult = (
	options: NodeAPIDataRequestOptions
): Promise<NetworkObject[] | APIResponse> =>
	apiRequestResult('/network/object', NetworkObjectSchema.array(), 'GET', undefined, options);

export const getNetworkObjectResolved = (
	id: number,
	options: NodeAPIDataRequestOptions
): Promise<NetworkObjectResolved | APIResponse> =>
	apiRequestResult(
		`/network/object/${id}/resolved`,
		NetworkObjectResolvedSchema,
		'GET',
		undefined,
		options
	);

export const saveNetworkObject = (
	id: number | null,
	input: NetworkObjectInput,
	options: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult(
		id === null ? '/network/object' : `/network/object/${id}`,
		APIResponseSchema,
		id === null ? 'POST' : 'PUT',
		input,
		options
	);

export const deleteNetworkObjectResult = (
	id: number,
	options: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult(`/network/object/${id}`, APIResponseSchema, 'DELETE', undefined, options);

export const bulkDeleteNetworkObjectsResult = (
	ids: number[],
	options: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult('/network/object', APIResponseSchema, 'DELETE', { ids }, options);
