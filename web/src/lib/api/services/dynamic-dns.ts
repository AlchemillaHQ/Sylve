import { z } from 'zod/v4';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	DynamicDNSEntrySchema,
	type DynamicDNSEntry,
	type DynamicDNSEntryInput
} from '$lib/types/services/dynamic-dns';
import { apiRequest } from '$lib/utils/http';

export async function getDynamicDNSEntries(
	hostname?: string,
	signal?: AbortSignal,
	preserveErrors = false
): Promise<DynamicDNSEntry[] | APIResponse> {
	return await apiRequest(
		'/dynamic-dns/entries',
		z.array(DynamicDNSEntrySchema),
		'GET',
		undefined,
		{
			hostname,
			signal,
			preserveErrors
		}
	);
}

export async function createDynamicDNSEntry(
	input: DynamicDNSEntryInput,
	hostname?: string
): Promise<DynamicDNSEntry | APIResponse> {
	return await apiRequest('/dynamic-dns/entries', DynamicDNSEntrySchema, 'POST', input, {
		hostname
	});
}

export async function updateDynamicDNSEntry(
	id: number,
	input: DynamicDNSEntryInput,
	hostname?: string
): Promise<DynamicDNSEntry | APIResponse> {
	return await apiRequest(`/dynamic-dns/entries/${id}`, DynamicDNSEntrySchema, 'PUT', input, {
		hostname
	});
}

export async function deleteDynamicDNSEntry(id: number, hostname?: string): Promise<APIResponse> {
	return await apiRequest(`/dynamic-dns/entries/${id}`, APIResponseSchema, 'DELETE', undefined, {
		hostname
	});
}

export async function syncDynamicDNSEntry(
	id: number,
	hostname?: string
): Promise<DynamicDNSEntry | APIResponse> {
	return await apiRequest(
		`/dynamic-dns/entries/${id}/sync`,
		DynamicDNSEntrySchema,
		'POST',
		undefined,
		{ hostname }
	);
}
