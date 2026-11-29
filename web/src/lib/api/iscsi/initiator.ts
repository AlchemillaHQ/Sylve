import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	ISCSIInitiatorSchema,
	ISCSIStatusSchema,
	type ISCSIInitiator,
	type ISCSIInitiatorInput,
	type ISCSIStatus
} from '$lib/types/iscsi/initiator';
import { apiRequestData, apiRequestResult, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import { z } from 'zod/v4';

export async function getInitiators(): Promise<ISCSIInitiator[]> {
	return await apiRequestData('/iscsi/initiators', z.array(ISCSIInitiatorSchema), 'GET');
}

export async function createInitiator(
	nickname: string,
	targetAddress: string,
	targetName: string,
	initiatorName: string = '',
	authMethod: string = 'None',
	chapName: string = '',
	chapSecret: string = '',
	tgtChapName: string = '',
	tgtChapSecret: string = ''
): Promise<APIResponse> {
	return await apiRequestResult('/iscsi/initiators', APIResponseSchema, 'POST', {
		nickname,
		targetAddress,
		targetName,
		initiatorName,
		authMethod,
		chapName,
		chapSecret,
		tgtChapName,
		tgtChapSecret
	});
}

export async function updateInitiator(
	id: number,
	nickname: string,
	targetAddress: string,
	targetName: string,
	initiatorName: string = '',
	authMethod: string = 'None',
	chapName: string = '',
	chapSecret: string = '',
	tgtChapName: string = '',
	tgtChapSecret: string = ''
): Promise<APIResponse> {
	return await apiRequestResult(`/iscsi/initiators/${id}`, APIResponseSchema, 'PUT', {
		nickname,
		targetAddress,
		targetName,
		initiatorName,
		authMethod,
		chapName,
		chapSecret,
		tgtChapName,
		tgtChapSecret
	});
}

export async function deleteInitiator(id: number): Promise<APIResponse> {
	return await apiRequestResult(`/iscsi/initiators/${id}`, APIResponseSchema, 'DELETE');
}

export async function getISCSIStatus(): Promise<ISCSIStatus> {
	return await apiRequestData('/iscsi/status', ISCSIStatusSchema, 'GET');
}

export async function connectInitiator(id: number): Promise<APIResponse> {
	return await apiRequestResult(`/iscsi/initiators/${id}/connect`, APIResponseSchema, 'POST');
}

export const getInitiatorsResult = (
	options: NodeAPIDataRequestOptions
): Promise<ISCSIInitiator[] | APIResponse> =>
	apiRequestResult('/iscsi/initiators', z.array(ISCSIInitiatorSchema), 'GET', undefined, options);

export const getISCSIStatusResult = (
	options: NodeAPIDataRequestOptions
): Promise<ISCSIStatus | APIResponse> =>
	apiRequestResult('/iscsi/status', ISCSIStatusSchema, 'GET', undefined, options);

export const saveISCSIInitiator = (
	id: number | null,
	input: ISCSIInitiatorInput,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult(
		id === null ? '/iscsi/initiators' : `/iscsi/initiators/${id}`,
		APIResponseSchema,
		id === null ? 'POST' : 'PUT',
		input,
		{ ...options, sensitive: true }
	);

export const deleteISCSIInitiator = (
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult(`/iscsi/initiators/${id}`, APIResponseSchema, 'DELETE', undefined, options);

export const connectISCSIInitiator = (
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> =>
	apiRequestResult(
		`/iscsi/initiators/${id}/connect`,
		APIResponseSchema,
		'POST',
		undefined,
		options
	);
