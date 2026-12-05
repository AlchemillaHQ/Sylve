/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import type { Leases } from '$lib/types/network/dhcp';
import { APIRequestError, updateCache, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import { resource, type ResourceFetcher, type ResourceReturn } from 'runed';

export function isLeases(value: unknown): value is Leases {
	return (
		typeof value === 'object' &&
		value !== null &&
		Array.isArray((value as Leases).file) &&
		Array.isArray((value as Leases).db)
	);
}

export function isList<T>(value: unknown): value is T[] {
	return Array.isArray(value);
}

export function nodeResource<T>(options: {
	hostname: string;
	lifetime: AbortSignal;
	load: (request: NodeAPIDataRequestOptions) => Promise<T | APIResponse>;
	valid: (value: unknown) => value is T;
	initial: unknown;
	fallback: T;
	fresh: boolean;
	cache?: string;
}) {
	const { hostname, lifetime, load, valid, initial, fallback, fresh, cache } = options;
	const fetcher: ResourceFetcher<string, unknown> = async (node, _previous, { signal }) => {
		const requestSignal = AbortSignal.any([signal, lifetime]);
		let result: T | APIResponse;
		try {
			result = await load({ hostname: node, signal: requestSignal });
		} catch (error) {
			requestSignal.throwIfAborted();
			throw error;
		}
		requestSignal.throwIfAborted();
		if (!valid(result)) throw new APIRequestError(result as APIResponse);
		if (cache) void updateCache(cache, result, node);
		return result;
	};
	return resource(() => hostname, fetcher, {
		initialValue: valid(initial) ? initial : fallback,
		lazy: fresh && valid(initial)
	}) as ResourceReturn<T, unknown, true>;
}
