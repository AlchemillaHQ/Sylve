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
import type { ContainerListItem, ContainerNetwork } from '$lib/types/container/container';
import type { NetworkSwitch, SwitchList } from '$lib/types/network/switch';
import { describeContainerError } from '$lib/utils/container/errors';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4 } from '$lib/utils/string';

export type Memory = {
	networks: ContainerNetwork[];
	containers: ContainerListItem[];
	switches: SwitchList | null;
};

const memory = new Map<string, Memory>();

export function recallNetworks(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberNetworks(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export function membersOf(
	network: ContainerNetwork,
	containers: ContainerListItem[]
): ContainerListItem[] {
	return containers.filter((container) => container.network?.id === network.id);
}

export function allSwitches(switches: SwitchList | null): NetworkSwitch[] {
	return switches ? [...switches.standard, ...switches.manual] : [];
}

export function switchOf(
	network: ContainerNetwork,
	switches: SwitchList | null
): NetworkSwitch | null {
	if (network.switchId === null || !switches) return null;
	const list = network.switchType === 'manual' ? switches.manual : switches.standard;
	return list.find((entry) => entry.id === network.switchId) ?? null;
}

export function bridgeOf(entry: NetworkSwitch): string {
	return 'bridgeName' in entry ? entry.bridgeName : entry.bridge;
}

export function switchDefaults(entry: NetworkSwitch): { subnet: string; gateway: string } {
	if (!('bridgeName' in entry)) return { subnet: '', gateway: '' };
	const subnet = entry.networkObj?.entries?.[0]?.value ?? entry.networkManual ?? '';
	const gateway = entry.gatewayAddressObj?.entries?.[0]?.value ?? entry.gatewayManual ?? '';
	return {
		subnet: isValidIPv4(subnet, true) ? canonical(subnet) : '',
		gateway: isValidIPv4(gateway) ? gateway : ''
	};
}

function toNumber(address: string): number {
	return address.split('.').reduce((total, part) => total * 256 + Number(part), 0);
}

function toAddress(value: number): string {
	return [24, 16, 8, 0].map((shift) => Math.floor(value / 2 ** shift) % 256).join('.');
}

function bounds(subnet: string): { first: number; size: number } | null {
	const [base, bits] = subnet.split('/');
	const prefix = Number(bits);
	if (!isValidIPv4(base) || !Number.isInteger(prefix) || prefix < 0 || prefix > 32) return null;
	const size = 2 ** (32 - prefix);
	return { first: Math.floor(toNumber(base) / size) * size, size };
}

export function canonical(subnet: string): string {
	const range = bounds(subnet);
	if (!range) return subnet;
	return `${toAddress(range.first)}/${subnet.split('/')[1]}`;
}

function contains(subnet: string, address: string): boolean {
	const range = bounds(subnet);
	if (!range) return true;
	const value = toNumber(address);
	return value >= range.first && value < range.first + range.size;
}

function overlaps(a: string, b: string): boolean {
	const one = bounds(a);
	const two = bounds(b);
	if (!one || !two) return false;
	return one.first < two.first + two.size && two.first < one.first + one.size;
}

export type Form = {
	name: string;
	kind: 'nat' | 'switch';
	switch: string;
	subnet: string;
	gateway: string;
	rangeStart: string;
	rangeEnd: string;
};

export type Field = 'name' | 'switch' | 'subnet' | 'gateway' | 'rangeStart' | 'rangeEnd';

const NAME = /^[A-Za-z0-9][A-Za-z0-9-]{0,62}$/;

export function problems(form: Form, networks: ContainerNetwork[]): Partial<Record<Field, string>> {
	const issues: Partial<Record<Field, string>> = {};
	const name = form.name.trim();
	if (!name) issues.name = 'Required';
	else if (!NAME.test(name)) issues.name = 'Letters, digits and hyphens';
	else if (name === 'host') issues.name = 'host is the node’s own network';
	else if (networks.some((network) => network.name === name))
		issues.name = 'Another network uses this name';

	const onSwitch = form.kind === 'switch';
	if (onSwitch && !form.switch) issues.switch = 'Required';
	const subnet = form.subnet.trim();
	if (!subnet) {
		if (onSwitch) issues.subnet = 'Required';
	} else if (!isValidIPv4(subnet, true)) issues.subnet = 'An IPv4 subnet in CIDR form';
	else if (canonical(subnet) !== subnet) issues.subnet = `Use ${canonical(subnet)}`;
	else if (!onSwitch) {
		const other = networks.find(
			(network) => network.switchId === null && overlaps(network.subnet, subnet)
		);
		if (other) issues.subnet = `Overlaps ${other.name} (${other.subnet})`;
	}
	const usable = subnet && !issues.subnet;

	const address = (field: 'gateway' | 'rangeStart' | 'rangeEnd', required: boolean) => {
		const value = form[field].trim();
		if (!value) {
			if (required) issues[field] = 'Required';
			return;
		}
		if (!isValidIPv4(value)) issues[field] = 'An IPv4 address';
		else if (usable && !contains(subnet, value)) issues[field] = `An address in ${subnet}`;
	};
	address('gateway', onSwitch);
	address('rangeStart', false);
	address('rangeEnd', false);
	const start = form.rangeStart.trim();
	const end = form.rangeEnd.trim();
	if (!issues.rangeStart && !issues.rangeEnd && start && end && toNumber(start) > toNumber(end)) {
		issues.rangeEnd = 'After the first address';
	}
	return issues;
}

export function serverProblem(
	response: APIResponse,
	form: Form
): { field: Field | null; message: string; detail: string } {
	const text = getAPIErrorText(response).trim();
	const [code, ...rest] = text.split(':');
	const detail = rest.join(':').trim();
	const general = describeContainerError(response);
	switch (code) {
		case 'invalid_network_name':
			return { field: 'name', message: 'Letters, digits and hyphens', detail: '' };
		case 'invalid_subnet':
			return { field: 'subnet', message: 'An IPv4 subnet in CIDR form', detail: '' };
		case 'subnet_in_use': {
			const other = detail.split(' overlaps ')[1];
			return {
				field: 'subnet',
				message: other ? `Overlaps ${other} on this node` : 'Already in use on this node',
				detail: ''
			};
		}
		case 'no_free_subnet':
			return { field: 'subnet', message: 'No free subnet is left. Enter one.', detail: '' };
		case 'switch_not_found':
			return { field: 'switch', message: 'This switch no longer exists', detail: '' };
		case 'switch_network_requires_subnet_and_gateway':
			return { field: form.subnet.trim() ? 'gateway' : 'subnet', message: 'Required', detail: '' };
		case 'invalid_address_outside_subnet': {
			const field = (['gateway', 'rangeStart', 'rangeEnd'] as const).find(
				(entry) => form[entry].trim() === detail
			);
			return field
				? { field, message: 'Outside the subnet', detail: '' }
				: { field: null, message: general.title, detail: general.detail };
		}
	}
	if (/UNIQUE constraint failed/i.test(text)) {
		return { field: 'name', message: 'Another network uses this name', detail: '' };
	}
	return { field: null, message: general.title, detail: general.detail };
}

export function rangeLabel(network: ContainerNetwork): string {
	if (!network.rangeStart && !network.rangeEnd) return '';
	return `${network.rangeStart || 'Start'} – ${network.rangeEnd || 'End'}`;
}
