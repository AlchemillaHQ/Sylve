/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { SwitchListSchema, type SwitchList, type VLANPortPolicy } from '$lib/types/network/switch';
import { apiRequest, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import z from 'zod/v4';

export async function getSwitches(
	hostname?: string,
	signal?: AbortSignal
): Promise<SwitchList | APIResponse> {
	return await apiRequest('/network/switch', SwitchListSchema, 'GET', undefined, {
		hostname,
		signal
	});
}

export async function createManualSwitch(
	name: string,
	bridge: string,
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	const body = {
		name,
		bridge
	};

	return await apiRequest(
		'/network/switch/manual',
		z.number().int().positive(),
		'POST',
		body,
		options
	);
}

export async function updateManualSwitch(
	id: number,
	bridge: string,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/switch/manual/${id}`,
		APIResponseSchema,
		'PUT',
		{ bridge },
		options
	);
}

export async function deleteManualSwitch(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/switch/manual/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export type StandardSwitchAddressSource = { objectId: number } | { cidr: string };

export type StandardSwitchMACSource =
	| { mode: 'port'; port: string }
	| { mode: 'object'; macObjectId: number };

export type StandardSwitchVLANConfig = {
	vlanFiltering: boolean;
	defaultAccessVlan: number | null;
	hostVlan: number | null;
	portPolicies: Record<string, VLANPortPolicy>;
};

export type StandardSwitchConfig = {
	mtu: number;
	vlan: number;
	addresses4: StandardSwitchAddressSource[];
	addresses6: StandardSwitchAddressSource[];
	gateway4: number;
	gateway4Manual: string;
	gateway6: number;
	gateway6Manual: string;
	private: boolean;
	ports: string[];
	bridgeMac?: StandardSwitchMACSource;
	disableIPv6: boolean;
	slaac: boolean;
	dhcp: boolean;
	defaultRoute: boolean;
	defaultRoute6: boolean;
	disableBridgeOffloads: boolean;
	vlanConfig: StandardSwitchVLANConfig;
	confirmRCConflicts?: boolean;
	confirmHostLayer3Removal?: boolean;
};

export type CreateStandardSwitchRequest = StandardSwitchConfig & { name: string };

function standardSwitchRequestBody<T extends StandardSwitchConfig>(request: T) {
	const {
		vlanConfig,
		confirmRCConflicts = false,
		confirmHostLayer3Removal = false,
		...config
	} = request;
	return {
		...config,
		vlanFiltering: vlanConfig.vlanFiltering,
		defaultAccessVlan: vlanConfig.defaultAccessVlan,
		hostVlan: vlanConfig.hostVlan,
		portPolicies: vlanConfig.portPolicies,
		confirmRCConflicts,
		confirmHostLayer3Removal
	};
}

export async function createSwitch(
	request: CreateStandardSwitchRequest,
	options?: NodeAPIDataRequestOptions
): Promise<number | APIResponse> {
	return await apiRequest(
		'/network/switch/standard',
		z.number().int().positive(),
		'POST',
		standardSwitchRequestBody(request),
		options
	);
}

export async function deleteSwitch(
	id: number,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/switch/standard/${id}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		options
	);
}

export async function updateSwitch(
	id: number,
	request: StandardSwitchConfig,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return await apiRequest(
		`/network/switch/standard/${id}`,
		APIResponseSchema,
		'PUT',
		standardSwitchRequestBody(request),
		options
	);
}
