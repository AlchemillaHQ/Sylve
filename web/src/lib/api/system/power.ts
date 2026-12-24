/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { z } from 'zod/v4';
import { apiRequestResult, type NodeAPIRequestOptions } from '$lib/utils/http';
import {
	PowerHistoryPageSchema,
	PowerOperationSchema,
	PowerPreflightSchema,
	PowerStartedGuestSchema,
	PowerStatusSchema,
	type PowerAction,
	type PowerDecision,
	type PowerStartRequest
} from '$lib/types/system/power';
import { APIResponseSchema } from '$lib/types/common';

export const getPowerStatus = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/power', PowerStatusSchema, 'GET', undefined, options);

export const preflightPower = (
	action: PowerAction,
	maintenance: boolean,
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		'/system/power/preflight',
		PowerPreflightSchema,
		'POST',
		{ action, maintenance },
		{
			...options,
			skipAuditLog: true
		}
	);

export const startPowerOperation = (
	request: PowerStartRequest,
	options: NodeAPIRequestOptions = {}
) => apiRequestResult('/system/power/operations', PowerOperationSchema, 'POST', request, options);

export const exitMaintenance = (nodeId = '', options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		'/system/power/maintenance/exit',
		APIResponseSchema,
		'POST',
		nodeId ? { nodeId } : {},
		options
	);

export const getPowerHistory = (page: number, size: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/power/operations?page=${page}&size=${size}&sort[0][field]=id&sort[0][dir]=desc`,
		PowerHistoryPageSchema,
		'GET',
		undefined,
		options
	);

export const getPowerOperation = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/power/operations/${id}`,
		PowerOperationSchema,
		'GET',
		undefined,
		options
	);

export const forceStopPowerOperation = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/power/operations/${id}/force-stop`,
		PowerOperationSchema,
		'POST',
		undefined,
		options
	);

export const cancelPowerOperation = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/power/operations/${id}/cancel`,
		PowerOperationSchema,
		'POST',
		undefined,
		options
	);

export const resumePowerOperation = (
	id: number,
	decision: PowerDecision,
	options: NodeAPIRequestOptions = {}
) =>
	apiRequestResult(
		`/system/power/operations/${id}/resume`,
		PowerOperationSchema,
		'POST',
		{ decision },
		options
	);

export const startPowerGuests = (id: number, options: NodeAPIRequestOptions = {}) =>
	apiRequestResult(
		`/system/power/operations/${id}/start-guests`,
		z.array(PowerStartedGuestSchema),
		'POST',
		undefined,
		options
	);
