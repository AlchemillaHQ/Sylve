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
import type { CPUPin, VM } from '$lib/types/vm/vm';
import { requestError, vmCode } from '../../vms';

export type Problem<F extends string> = { field?: F; message: string };

const PINNING_FIT = 'The pinning doesn’t fit this node’s CPUs';

const CPU: Record<string, Problem<'cpu' | 'pinning'>> = {
	cpu_topology_must_be_positive: { field: 'cpu', message: 'Use whole numbers of 1 or more' },
	cpu_topology_overflow: { field: 'cpu', message: 'That’s more vCPUs than bhyve allows' },
	csmwrap_requires_two_vcpus: { field: 'cpu', message: 'UEFI + CSM needs at least 2 vCPUs' },
	cpu_pinning_exceeds_vcpu_count: { field: 'pinning', message: 'Pin no more cores than vCPUs' },
	core_conflict: { field: 'pinning', message: 'Another VM is pinned to some of these cores' },
	cpu_pinning_exceeds_logical_cores: { field: 'pinning', message: PINNING_FIT },
	socket_capacity_exceeded: { field: 'pinning', message: PINNING_FIT },
	socket_index_out_of_range: { field: 'pinning', message: PINNING_FIT },
	core_index_out_of_range: { field: 'pinning', message: PINNING_FIT },
	calculated_core_out_of_range: { field: 'pinning', message: PINNING_FIT },
	invalid_host_socket_count: { field: 'pinning', message: PINNING_FIT },
	invalid_host_logical_cores: { field: 'pinning', message: PINNING_FIT },
	duplicate_socket_in_request: { field: 'pinning', message: PINNING_FIT },
	duplicate_core_within_socket: { field: 'pinning', message: PINNING_FIT },
	duplicate_core_across_sockets: { field: 'pinning', message: PINNING_FIT },
	empty_core_list_for_socket: { field: 'pinning', message: PINNING_FIT }
};

export const HOST_RESERVE = 1024 * 1024 * 1024;
export const HOST_RESERVE_PROBLEM = 'It leaves less than 1 GiB for the host';

const MEMORY: Record<string, Problem<'memory'>> = {
	memory_must_be_at_least_128mb: { field: 'memory', message: 'Use at least 128 MiB' },
	memory_must_be_greater_than_128mb: { field: 'memory', message: 'Use at least 128 MiB' },
	memory_limit_exceeds_host_capacity: { field: 'memory', message: HOST_RESERVE_PROBLEM }
};

const RESOLUTION = { field: 'vncResolution', message: 'Pick a resolution' } as const;

const DISPLAY: Record<string, Problem<'vncPort' | 'vncBind' | 'vncPassword' | 'vncResolution'>> = {
	invalid_vnc_bind_ip: { field: 'vncBind', message: 'Use an IPv4 or IPv6 address' },
	vnc_port_must_be_between_1_and_65535: { field: 'vncPort', message: 'Use 1–65535' },
	vnc_port_already_in_use_by_another_vm: { field: 'vncPort', message: 'Another VM uses this port' },
	vnc_port_already_in_use_by_another_service: {
		field: 'vncPort',
		message: 'Something else on this node uses this port'
	},
	vnc_password_cannot_contain_commas: { field: 'vncPassword', message: 'Leave out commas' },
	invalid_vnc_resolution_format: RESOLUTION,
	invalid_vnc_resolution_width: RESOLUTION,
	invalid_vnc_resolution_height: RESOLUTION,
	vnc_resolution_out_of_range: RESOLUTION
};

const GONE = 'One of these devices is no longer set up for passthrough.';

const PASSTHROUGH: Record<string, Problem<never>> = {
	passthrough_device_not_found: { message: GONE },
	passthrough_device_does_not_exist: { message: GONE },
	invalid_passthrough_device_id: { message: GONE },
	duplicate_passthrough_device: { message: 'A device is listed twice. Reload and try again.' },
	no_free_passthrough_indices: { message: 'No PCI slots are left for more devices.' }
};

function explain<F extends string>(
	table: Record<string, Problem<F>>,
	response: APIResponse,
	fallback: string
): Problem<F> {
	return table[vmCode(response)] ?? { message: requestError(response, fallback) };
}

export const cpuProblem = (response: APIResponse) =>
	explain(CPU, response, 'The CPU settings couldn’t be saved.');
export const memoryProblem = (response: APIResponse) =>
	explain(MEMORY, response, 'The memory couldn’t be changed.');
export const displayProblem = (response: APIResponse) =>
	explain(DISPLAY, response, 'The display settings couldn’t be saved.');
export const passthroughProblem = (response: APIResponse) =>
	explain(PASSTHROUGH, response, 'The passthrough devices couldn’t be saved.');

export function saved(response: APIResponse): boolean {
	return response.status === 'success';
}

export function pinsOf(vm: VM): CPUPin[] {
	return (vm.cpuPinning ?? []).map((pin) => ({
		socket: pin.hostSocket,
		cores: [...pin.hostCpu]
	}));
}

export function pinKey(pins: CPUPin[]): string {
	return JSON.stringify(
		[...pins]
			.filter((pin) => pin.cores.length > 0)
			.map((pin) => ({ socket: pin.socket, cores: [...pin.cores].sort((a, b) => a - b) }))
			.sort((a, b) => a.socket - b.socket)
	);
}

export type PinGroup = { socket: number; cores: string; count: number };

export function coreRanges(cores: number[]): string {
	const sorted = [...new Set(cores)].sort((a, b) => a - b);
	const parts: string[] = [];
	for (let start = 0; start < sorted.length; ) {
		let end = start;
		while (end + 1 < sorted.length && sorted[end + 1] === sorted[end] + 1) end += 1;
		if (end - start >= 2) parts.push(`${sorted[start]}–${sorted[end]}`);
		else for (let index = start; index <= end; index += 1) parts.push(String(sorted[index]));
		start = end + 1;
	}
	return parts.join(', ');
}

export function pinGroups(pins: CPUPin[]): PinGroup[] {
	return pins
		.filter((pin) => pin.cores.length > 0)
		.sort((a, b) => a.socket - b.socket)
		.map((pin) => ({
			socket: pin.socket,
			cores: coreRanges(pin.cores),
			count: new Set(pin.cores).size
		}));
}

export function pinLabel(groups: PinGroup[]): string {
	return groups.map((group) => `Socket ${group.socket}: ${group.cores}`).join(' · ') || 'None';
}
