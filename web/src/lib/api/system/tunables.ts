import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { TunablesPageSchema } from '$lib/types/system/tunables';
import { apiRequest, apiRequestResult, type NodeAPIRequestOptions } from '$lib/utils/http';

export interface TunablesQuery {
	page: number;
	size: number;
	sortField: string;
	sortDir: 'asc' | 'desc';
	search: string;
	configuredOnly: boolean;
}

export function listTunables(query: TunablesQuery, options: NodeAPIRequestOptions = {}) {
	const params = new URLSearchParams({
		page: String(query.page),
		size: String(query.size),
		'sort[0][field]': query.sortField,
		'sort[0][dir]': query.sortDir,
		search: query.search,
		configuredOnly: String(query.configuredOnly)
	});
	return apiRequestResult(
		`/system/tunables/remote?${params}`,
		TunablesPageSchema,
		'GET',
		undefined,
		options
	);
}

export async function setTunable(
	name: string,
	value: string,
	options: NodeAPIRequestOptions = {}
): Promise<APIResponse> {
	return apiRequest('/system/tunables', APIResponseSchema, 'PUT', { name, value }, options);
}

export async function removeTunable(
	name: string,
	options: NodeAPIRequestOptions = {}
): Promise<APIResponse> {
	return apiRequest(
		`/system/tunables?${new URLSearchParams({ name })}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}
