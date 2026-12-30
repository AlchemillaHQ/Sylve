/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { apiRequestResult, type NodeAPIRequestOptions } from '$lib/utils/http';
import { FencingStatusSchema } from '$lib/types/system/fencing';
import { APIResponseSchema } from '$lib/types/common';

export const getFencingStatus = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/fencing', FencingStatusSchema, 'GET', undefined, options);

export const takeOverWatchdogd = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/fencing/watchdogd-takeover', FencingStatusSchema, 'POST', {}, options);

export const startFencingTest = (options: NodeAPIRequestOptions = {}) =>
	apiRequestResult('/system/fencing/test', APIResponseSchema, 'POST', {}, options);
