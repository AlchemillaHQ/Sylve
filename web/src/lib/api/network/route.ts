import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	StaticRouteSchema,
	StaticRouteSuggestionSchema,
	type StaticRoute,
	type StaticRouteSuggestion,
	type StaticRouteUpsertRequest
} from '$lib/types/network/route';
import { apiRequest, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import z from 'zod/v4';

export async function getStaticRoutes(
	options?: NodeAPIDataRequestOptions
): Promise<StaticRoute[] | APIResponse> {
	return await apiRequest('/network/route', StaticRouteSchema.array(), 'GET', undefined, {
		...options,
		preserveErrors: true
	});
}

export async function getStaticRouteFIBs(
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	return await apiRequest(
		'/network/route/fibs',
		z.number().int().positive(),
		'GET',
		undefined,
		options
	);
}

export async function createStaticRoute(
	payload: StaticRouteUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	return await apiRequest('/network/route', z.number().int().positive(), 'POST', payload, options);
}

export async function updateStaticRoute(
	id: number,
	payload: StaticRouteUpsertRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(`/network/route/${id}`, APIResponseSchema, 'PUT', payload, options);
}

export async function deleteStaticRoute(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(`/network/route/${id}`, APIResponseSchema, 'DELETE', undefined, options);
}

export async function suggestStaticRoutesFromNATRule(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<StaticRouteSuggestion[] | APIResponse> {
	return await apiRequest(
		`/network/firewall/nat/${id}/route-suggestions`,
		StaticRouteSuggestionSchema.array(),
		'GET',
		undefined,
		{ ...options, preserveErrors: true }
	);
}
