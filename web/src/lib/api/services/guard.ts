import { z } from 'zod/v4';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	GuardBanSchema,
	GuardProtectionSchema,
	GuardSettingsSchema,
	type GuardBan,
	type GuardBanRequest,
	type GuardProtection,
	type GuardProtectionName,
	type GuardProtectionRequest,
	type GuardSettings,
	type GuardSettingsRequest
} from '$lib/types/services/guard';
import { apiRequestData, apiRequestResult, type NodeAPIDataRequestOptions } from '$lib/utils/http';

export async function getGuardSettings(
	options?: NodeAPIDataRequestOptions
): Promise<GuardSettings> {
	return await apiRequestData('/guard/config', GuardSettingsSchema, 'GET', undefined, options);
}

export async function setGuardSettings(
	config: GuardSettingsRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult('/guard/config', APIResponseSchema, 'PUT', config, options);
}

export async function getGuardProtections(
	options?: NodeAPIDataRequestOptions
): Promise<GuardProtection[]> {
	return await apiRequestData(
		'/guard/protections',
		z.array(GuardProtectionSchema),
		'GET',
		undefined,
		options
	);
}

export async function setGuardProtection(
	name: GuardProtectionName,
	protection: GuardProtectionRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult(
		`/guard/protections/${name}`,
		APIResponseSchema,
		'PUT',
		protection,
		options
	);
}

export async function getGuardBans(options?: NodeAPIDataRequestOptions): Promise<GuardBan[]> {
	return await apiRequestData('/guard/bans', z.array(GuardBanSchema), 'GET', undefined, options);
}

export async function createGuardBan(
	ban: GuardBanRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult('/guard/bans', APIResponseSchema, 'POST', ban, options);
}

export async function deleteGuardBan(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequestResult(
		`/guard/bans/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}
