import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	WireGuardClientSchema,
	WireGuardServerSchema,
	type WireGuardClient,
	type WireGuardServer
} from '$lib/types/network/wireguard';
import { apiRequest, isAPIResponse, type NodeAPIDataRequestOptions } from '$lib/utils/http';

export type WireGuardServerRequest = {
	port: number;
	addresses: string[];
	mtu?: number;
	privateKey?: string;
	allowWireGuardPort?: boolean;
	masqueradeIPv4Interface?: string;
	masqueradeIPv6Interface?: string;
};

export type WireGuardServerPeerRequest = {
	name: string;
	enabled?: boolean;
	persistentKeepalive?: boolean;
	privateKey?: string;
	preSharedKey?: string;
	clientIPs: string[];
	routableIPs?: string[];
	routeIPs?: boolean;
};

export type WireGuardClientRequest = {
	name: string;
	enabled?: boolean;
	endpointHost: string;
	endpointPort: number;
	listenPort?: number;
	privateKey: string;
	peerPublicKey: string;
	preSharedKey?: string;
	allowedIPs: string[];
	routeAllowedIPs?: boolean;
	addresses: string[];
	mtu?: number;
	metric?: number;
	fib?: number;
	persistentKeepalive?: boolean;
};

export async function getWireGuardServer(
	options?: NodeAPIDataRequestOptions
): Promise<WireGuardServer | APIResponse> {
	const response = await apiRequest(
		'/network/wireguard/server',
		APIResponseSchema,
		'GET',
		undefined,
		{ ...options, raw: true }
	);
	if (!isAPIResponse(response)) {
		return {
			status: 'error',
			message: 'invalid_response',
			error: 'invalid_response_shape'
		};
	}

	if (response.status !== 'success') {
		return response;
	}

	if (response.message === 'wireguard_server_not_initialized' || !response.data) {
		return response;
	}

	const parsed = WireGuardServerSchema.safeParse(response.data);
	if (!parsed.success) {
		return {
			status: 'error',
			message: 'invalid_wireguard_server_response',
			error: parsed.error.issues.map((issue) => issue.message)
		};
	}

	return parsed.data;
}

export async function initWireGuardServer(
	payload: WireGuardServerRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return apiRequest('/network/wireguard/server', APIResponseSchema, 'POST', payload, options);
}

export async function editWireGuardServer(
	payload: WireGuardServerRequest,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return apiRequest('/network/wireguard/server', APIResponseSchema, 'PUT', payload, options);
}

export async function setWireGuardServerEnabled(
	enabled: boolean,
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return apiRequest('/network/wireguard/server', APIResponseSchema, 'PATCH', { enabled }, options);
}

export async function deinitWireGuardServer(
	options?: NodeAPIDataRequestOptions
): Promise<APIResponse> {
	return apiRequest('/network/wireguard/server', APIResponseSchema, 'DELETE', undefined, options);
}

export const wireGuardServerPeers = {
	async add(
		payload: WireGuardServerPeerRequest,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest(
			'/network/wireguard/server/peer',
			APIResponseSchema,
			'POST',
			payload,
			options
		);
	},

	async edit(
		id: number,
		payload: WireGuardServerPeerRequest,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/server/peer/${id}`,
			APIResponseSchema,
			'PUT',
			payload,
			options
		);
	},

	async remove(id: number, options?: NodeAPIDataRequestOptions): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/server/peer/${id}`,
			APIResponseSchema,
			'DELETE',
			undefined,
			options
		);
	},

	async setEnabled(
		id: number,
		enabled: boolean,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/server/peer/${id}`,
			APIResponseSchema,
			'PATCH',
			{ enabled },
			options
		);
	}
};

export async function getWireGuardClients(
	options?: NodeAPIDataRequestOptions
): Promise<WireGuardClient[] | APIResponse> {
	const response = await apiRequest(
		'/network/wireguard/clients',
		APIResponseSchema,
		'GET',
		undefined,
		{ ...options, raw: true }
	);
	if (!isAPIResponse(response)) {
		return {
			status: 'error',
			message: 'invalid_response',
			error: 'invalid_response_shape'
		};
	}

	if (response.status !== 'success') {
		return response;
	}

	const parsed = WireGuardClientSchema.array().safeParse(response.data);
	if (!parsed.success) {
		return {
			status: 'error',
			message: 'invalid_wireguard_clients_response',
			error: parsed.error.issues.map((issue) => issue.message)
		};
	}

	return parsed.data;
}

export const wireGuardClients = {
	async create(
		payload: WireGuardClientRequest,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest('/network/wireguard/clients', APIResponseSchema, 'POST', payload, options);
	},

	async edit(
		id: number,
		payload: WireGuardClientRequest,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/clients/${id}`,
			APIResponseSchema,
			'PUT',
			payload,
			options
		);
	},

	async remove(id: number, options?: NodeAPIDataRequestOptions): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/clients/${id}`,
			APIResponseSchema,
			'DELETE',
			undefined,
			options
		);
	},

	async setEnabled(
		id: number,
		enabled: boolean,
		options?: NodeAPIDataRequestOptions
	): Promise<APIResponse> {
		return apiRequest(
			`/network/wireguard/clients/${id}`,
			APIResponseSchema,
			'PATCH',
			{ enabled },
			options
		);
	}
};
