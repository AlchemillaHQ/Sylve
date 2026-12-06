import { z } from 'zod/v4';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	MdnsSettingsSchema,
	type MdnsSettings,
	type MdnsSettingsRequest,
	MdnsRecordWithManagedSchema,
	type MdnsRecordWithManaged,
	type MdnsRecord
} from '$lib/types/network/mdns';
import { apiRequestData, apiRequestResult, type NodeAPIDataRequestOptions } from '$lib/utils/http';

export async function getMdnsSettings(options?: NodeAPIDataRequestOptions): Promise<MdnsSettings> {
	return await apiRequestData('/mdns/config', MdnsSettingsSchema, 'GET', undefined, options);
}

export async function setMdnsSettings(
	config: MdnsSettingsRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult('/mdns/config', APIResponseSchema, 'PUT', config, options);
}

export async function getMdnsRecords(
	options?: NodeAPIDataRequestOptions
): Promise<MdnsRecordWithManaged[]> {
	return await apiRequestData(
		'/mdns/records',
		z.array(MdnsRecordWithManagedSchema),
		'GET',
		undefined,
		options
	);
}

export async function createMdnsRecord(
	record: Partial<MdnsRecord>,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult('/mdns/records', APIResponseSchema, 'POST', record, options);
}

export async function updateMdnsRecord(
	id: number,
	record: Partial<MdnsRecord>,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult(`/mdns/records/${id}`, APIResponseSchema, 'PUT', record, options);
}

export async function deleteMdnsRecord(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult(
		`/mdns/records/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}
