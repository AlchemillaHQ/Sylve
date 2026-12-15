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
import type { PCIDevice, PPTDevice } from '$lib/types/system/pci';
import type { VM } from '$lib/types/vm/vm';
import type { Tone } from '../../Datacenter/Backups/shared';

export type State = 'host' | 'ready' | 'detached' | 'unmanaged' | 'waiting' | 'unsupported';

export type DeviceRow = {
	key: string;
	device: PCIDevice;
	address: string;
	name: string;
	vendor: string;
	driver: string;
	mapping: PPTDevice | null;
	users: string[];
	state: State;
};

export const STATES: Record<State, { label: string; tone: Tone; hint: string }> = {
	host: { label: 'Host', tone: 'muted', hint: 'The host uses it' },
	ready: { label: 'Passthrough', tone: 'good', hint: 'Ready for VMs' },
	detached: {
		label: 'Not Attached',
		tone: 'warning',
		hint: 'Sylve manages it, but it isn’t on ppt. Reboot, or disable passthrough'
	},
	unmanaged: {
		label: 'Not Managed',
		tone: 'warning',
		hint: 'It’s on ppt, but Sylve doesn’t manage it. Import it to use it in VMs'
	},
	waiting: {
		label: 'Waiting for Reboot',
		tone: 'warning',
		hint: 'Switches to ppt at the next reboot'
	},
	unsupported: {
		label: 'Unsupported',
		tone: 'muted',
		hint: 'Only PCI domain 0 can be passed through'
	}
};

export function addressOf(device: PCIDevice): string {
	return `${device.bus}/${device.device}/${device.function}`;
}

export function buildRows(
	devices: PCIDevice[],
	mappings: PPTDevice[],
	prepared: string[],
	vms: VM[]
): DeviceRow[] {
	return devices.map((device) => {
		const address = addressOf(device);
		const mapping =
			mappings.find((entry) => entry.domain === device.domain && entry.deviceID === address) ??
			null;
		const attached = device.name.startsWith('ppt');
		const state: State = mapping
			? attached
				? 'ready'
				: 'detached'
			: device.domain !== 0
				? 'unsupported'
				: attached
					? 'unmanaged'
					: prepared.includes(address)
						? 'waiting'
						: 'host';
		return {
			key: `${device.domain}:${address}`,
			device,
			address: device.domain ? `${device.domain}:${address}` : address,
			name: device.names.device || 'Unknown Device',
			vendor: device.names.vendor || 'Unknown Vendor',
			driver: device.name && device.name !== 'none' ? `${device.name}${device.unit}` : '',
			mapping,
			users: mapping
				? vms.filter((vm) => vm.pciDevices?.includes(mapping.id)).map((vm) => vm.name)
				: [],
			state
		};
	});
}

export function hostImpact(device: PCIDevice): string {
	const kind = device.names.class.toLowerCase();
	const sub = device.names.subclass.toLowerCase();
	if (kind.includes('network')) return 'If this node reaches Sylve through it, you’ll lose access.';
	if (kind.includes('storage')) return 'Disks behind it disappear from the host.';
	if (kind.includes('display')) return 'The host console on it stops.';
	if (sub.includes('usb')) return 'USB devices on it disconnect from the host.';
	return '';
}

const REASONS: Record<string, string> = {
	passthrough_device_requires_import: 'It’s already on ppt. Import it instead.',
	passthrough_device_already_managed: 'Sylve already manages it.',
	passthrough_device_not_attached: 'It isn’t attached to ppt.',
	passthrough_device_in_use: 'A VM uses it. Remove it from the VM first.',
	passthrough_device_not_found: 'This device isn’t there anymore.',
	passthrough_device_not_prepared: 'It isn’t waiting for a reboot anymore.',
	unsupported_passthrough_domain: 'Only PCI domain 0 can be passed through.',
	invalid_passthrough_device: 'This device address isn’t valid.'
};

export function passthroughReason(response: APIResponse, fallback: string): string {
	const codes = Array.isArray(response.error) ? response.error : [response.error ?? ''];
	for (const code of codes) {
		if (REASONS[code]) return REASONS[code];
	}
	return fallback;
}
