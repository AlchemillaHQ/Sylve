import { z } from 'zod/v4';
import { apiRequestResult, type NodeAPIRequestOptions } from '$lib/utils/http';
import {
	HostUpdatesSchema,
	HostUpdateJobSchema,
	HostUpdateMonitoringSchema,
	HostUpdateOperationSchema,
	SylveReleaseSchema,
	type HostUpdateAction,
	type HostUpdateRequest
} from '$lib/types/system/updates';

export const getHostUpdates = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/updates', HostUpdatesSchema, 'GET', undefined, options);
export const getHostUpdateHistory = (
	page: number,
	size: number,
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		`/system/updates/history?page=${page}&size=${size}&sort[0][field]=id&sort[0][dir]=desc`,
		z.object({ last_page: z.number(), data: z.array(HostUpdateOperationSchema) }),
		'GET',
		undefined,
		options
	);
export const getSylveRelease = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/updates/sylve/release', SylveReleaseSchema, 'GET', undefined, options);
export const checkSylveRelease = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		'/system/updates/sylve/release/check',
		SylveReleaseSchema,
		'POST',
		undefined,
		options
	);
export const startHostUpdate = (
	action: HostUpdateAction,
	request: HostUpdateRequest = {},
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		`/system/updates/actions/${action}`,
		HostUpdateJobSchema,
		'POST',
		request,
		options
	);
export const getHostUpdateJob = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(`/system/updates/jobs/${id}`, HostUpdateJobSchema, 'GET', undefined, options);
export const cancelHostUpdate = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/updates/jobs/${id}/cancel`,
		HostUpdateJobSchema,
		'POST',
		undefined,
		options
	);
export const getHostUpdateLogs = (
	id: number,
	offset: number,
	options: NodeAPIRequestOptions = {},
	tail = 0
) =>
	apiRequestResult(
		`/system/updates/jobs/${id}/logs?offset=${offset}&tail=${tail}`,
		z.object({ text: z.string(), start: z.number().default(offset), next: z.number() }),
		'GET',
		undefined,
		options
	);
export const setHostUpdateMonitoring = (
	enabled: boolean,
	intervalHours: number,
	cronExpr = '',
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		'/system/updates/monitoring',
		HostUpdateMonitoringSchema,
		'PUT',
		{ enabled, intervalHours, cronExpr },
		options
	);
export const setSylveReleaseChannel = (
	channel: 'rolling' | 'tagged',
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		'/system/updates/sylve/channel',
		HostUpdateMonitoringSchema,
		'PUT',
		{ channel },
		options
	);
