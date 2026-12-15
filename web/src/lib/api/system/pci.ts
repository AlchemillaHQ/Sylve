import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import {
	PCIDeviceSchema,
	PPTDeviceSchema,
	type PCIDevice,
	type PPTDevice
} from '$lib/types/system/pci';
import { apiRequest } from '$lib/utils/http';
import { z } from 'zod/v4';

export async function getPCIDevices(hostname?: string): Promise<PCIDevice[] | APIResponse> {
	return await apiRequest('/system/pci-devices', PCIDeviceSchema.array(), 'GET', undefined, {
		hostname,
		preserveErrors: true
	});
}

export async function getPPTDevices(hostname?: string): Promise<PPTDevice[] | APIResponse> {
	return await apiRequest('/system/ppt-devices', PPTDeviceSchema.array(), 'GET', undefined, {
		hostname,
		preserveErrors: true
	});
}

export async function getPreparedPPTDevices(hostname?: string): Promise<string[] | APIResponse> {
	return await apiRequest('/system/ppt-devices/prepared', z.array(z.string()), 'GET', undefined, {
		hostname,
		preserveErrors: true
	});
}

export async function addPPTDevice(
	domain: string,
	deviceID: string,
	hostname?: string
): Promise<APIResponse> {
	return await apiRequest(
		'/system/ppt-devices',
		APIResponseSchema,
		'POST',
		{ domain, deviceID },
		{ hostname }
	);
}

export async function preparePPTDevice(
	domain: string,
	deviceID: string,
	hostname?: string
): Promise<APIResponse> {
	return await apiRequest(
		'/system/ppt-devices/prepare',
		APIResponseSchema,
		'POST',
		{ domain, deviceID },
		{ hostname }
	);
}

export async function cancelPreparedPPTDevice(
	deviceID: string,
	hostname?: string
): Promise<APIResponse> {
	return await apiRequest(
		`/system/ppt-devices/prepared?${new URLSearchParams({ deviceID })}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		{ hostname }
	);
}

export async function importPPTDevice(
	domain: string,
	deviceID: string,
	hostname?: string
): Promise<APIResponse> {
	return await apiRequest(
		'/system/ppt-devices/import',
		APIResponseSchema,
		'POST',
		{ domain, deviceID },
		{ hostname }
	);
}

export async function removePPTDevice(mappingID: number, hostname?: string): Promise<APIResponse> {
	return await apiRequest(
		`/system/ppt-devices/${mappingID}`,
		APIResponseSchema,
		'DELETE',
		undefined,
		{ hostname }
	);
}
