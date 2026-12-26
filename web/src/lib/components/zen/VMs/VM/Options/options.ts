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
import type { VM } from '$lib/types/vm/vm';
import { requestError, vmCode } from '../../vms';

export type Field =
	| 'startOrder'
	| 'waitTime'
	| 'clock'
	| 'bootRom'
	| 'userData'
	| 'metaData'
	| 'networkConfig'
	| 'extra';
export type Problem = { field?: Field; message: string };

export const CLOCKS = [
	{ value: 'utc', label: 'UTC' },
	{ value: 'localtime', label: 'Local Time' }
] as const;

export function clockLabel(value: string): string {
	return value === 'utc' ? 'UTC' : 'Local Time';
}

export function seconds(value: number): string {
	return `${value} ${value === 1 ? 'Second' : 'Seconds'}`;
}

export function hasCloudInit(vm: VM): boolean {
	return Boolean(vm.cloudInitData || vm.cloudInitMetaData || vm.cloudInitNetworkConfig);
}

function yamlValue(text: string, key: string): string {
	const match = text.match(new RegExp(`^${key}:[ \\t]*(.*)$`, 'm'));
	return match ? match[1].trim().replace(/^(['"])(.*)\1$/, '$2') : '';
}

export function cloudInitFacts(vm: VM) {
	const meta = vm.cloudInitMetaData ?? '';
	return {
		hostname: yamlValue(meta, 'local-hostname') || yamlValue(meta, 'hostname'),
		instance: yamlValue(meta, 'instance-id'),
		lines: (vm.cloudInitData ?? '').split('\n').filter((line) => line.trim()).length,
		network: Boolean(vm.cloudInitNetworkConfig?.trim())
	};
}

export function extraLines(value: string): string[] {
	return value
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

const encoder = new TextEncoder();

export function extraIssue(lines: string[]): string {
	if (lines.length > 128) return 'Max 128 lines';
	if (lines.some((line) => encoder.encode(line).length > 4096)) return 'Max 4096 bytes per line';
	if (lines.reduce((total, line) => total + encoder.encode(line).length, 0) > 65536) {
		return 'Max 64 KiB in total';
	}
	return '';
}

const PROBLEMS: Record<string, Problem> = {
	start_order_must_be_greater_than_or_equal_to_0: { field: 'startOrder', message: 'Use 0 or more' },
	shutdown_wait_time_out_of_range: { field: 'waitTime', message: 'Use 1–3600' },
	invalid_time_offset: { field: 'clock', message: 'Pick UTC or Local Time' },
	invalid_boot_rom: { field: 'bootRom', message: 'Pick one of the listed options' },
	csmwrap_requires_two_vcpus: { field: 'bootRom', message: 'UEFI + CSM needs at least 2 vCPUs' },
	csmwrap_only_available_on_amd64: { field: 'bootRom', message: 'Only amd64 nodes have it' },
	uboot_only_available_on_arm64: { field: 'bootRom', message: 'Only ARM64 nodes have it' },
	uefi_firmware_not_available_on_arm64: { field: 'bootRom', message: 'ARM64 nodes don’t have it' },
	csmwrap_pci_slot_in_use: {
		field: 'bootRom',
		message: 'A passed-through device uses the slot it needs'
	},
	both_data_and_metadata_must_be_provided: {
		message: 'Fill in both user data and meta data, or turn Cloud-Init off.'
	},
	invalid_yaml_in_cloud_init_data_or_metadata: {
		message: 'The user data or meta data isn’t valid YAML.'
	},
	invalid_yaml_in_cloud_init_network_config: {
		field: 'networkConfig',
		message: 'The YAML isn’t valid'
	},
	too_many_extra_bhyve_options: { field: 'extra', message: 'Max 128 lines' },
	extra_bhyve_option_too_long: { field: 'extra', message: 'Max 4096 bytes per line' },
	extra_bhyve_options_too_large: { field: 'extra', message: 'Max 64 KiB in total' },
	invalid_extra_bhyve_option: { field: 'extra', message: 'Remove the null characters' },
	filesystem_dataset_mountpoint_not_usable: {
		message: 'A shared folder isn’t mounted where the VM can use it.'
	}
};

export function optionProblem(response: APIResponse, fallback: string): Problem {
	return PROBLEMS[vmCode(response)] ?? { message: requestError(response, fallback) };
}

export type Step = { label: string; run: () => Promise<APIResponse> };

function listOf(labels: string[]): string {
	if (labels.length < 2) return labels.join('');
	return `${labels.slice(0, -1).join(', ')} and ${labels.at(-1)}`;
}

export function partlySaved(steps: Step[], failedAt: number): string {
	const saved = steps.slice(0, failedAt).map((step) => step.label);
	const unsaved = steps.slice(failedAt).map((step) => step.label);
	if (saved.length === 0) return '';
	const text = `${listOf(saved)} ${saved.length === 1 ? 'was' : 'were'} saved, but ${listOf(unsaved)} ${unsaved.length === 1 ? 'wasn’t' : 'weren’t'}.`;
	return text.charAt(0).toUpperCase() + text.slice(1);
}
