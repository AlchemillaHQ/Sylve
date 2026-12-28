/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { NodeFence } from '$lib/types/system/fencing';

export type FenceTone = 'ok' | 'muted' | 'warn' | 'danger';

export interface FenceSummary {
	label: string;
	tone: FenceTone;
	detail: string;
	icon: string;
}

export function fenceReason(reason: string): string {
	switch (reason) {
		case 'watchdogd_running':
			return 'watchdogd is running and owns the watchdog';
		case 'watchdog_in_use':
			return 'another program has armed the watchdog';
		case 'watchdog_device_missing':
			return 'this host has no watchdog device';
		case 'watchdog_soft_mode_failed':
			return 'the kernel refused the software watchdog';
		case 'watchdog_panic_action_failed':
			return "the kernel refused the watchdog's panic action";
		case 'fence_helper_unreachable':
			return 'the fence helper is not running';
		case 'kernel_untested':
			return 'this FreeBSD version is not on the tested list; run Test fencing';
		case '':
			return '';
		default:
			return reason.replaceAll('_', ' ');
	}
}

export function fenceModeLabel(mode: string, drivers: string | string[]): string {
	const list = (Array.isArray(drivers) ? drivers : drivers.split(','))
		.map((driver) => driver.trim())
		.filter(Boolean);
	switch (mode) {
		case 'hardware':
			return list.length ? `Hardware (${list.join(', ')})` : 'Hardware';
		case 'software':
			return 'Software';
		default:
			return 'None';
	}
}

export function fenceStateLabel(state: string): string {
	switch (state) {
		case 'armed':
			return 'Armed';
		case 'standby':
			return 'Standby';
		case 'disarming':
			return 'Disarming';
		case 'disarmed':
			return 'Disarmed';
		default:
			return 'Unavailable';
	}
}

export function fenceSeconds(effectiveMs: number): string {
	return `${Math.round(effectiveMs / 100) / 10} s`;
}

export function fenceSummary(fence: NodeFence | null | undefined): FenceSummary {
	if (!fence) {
		return {
			label: 'Unknown',
			tone: 'muted',
			detail: 'This node has not reported fencing yet.',
			icon: 'icon-[mdi--shield-alert-outline]'
		};
	}
	const mode = fenceModeLabel(fence.mode, fence.drivers);
	const resets = `Resets about ${fenceSeconds(fence.effectiveMs)} after Sylve loses its lease.`;
	switch (fence.state) {
		case 'armed':
			return {
				label: `${mode} · Armed`,
				tone: 'ok',
				detail: resets,
				icon: 'icon-[mdi--shield-check]'
			};
		case 'standby':
			return {
				label: `${mode} · Standby`,
				tone: 'muted',
				detail: 'Arms while this node runs a guest with Auto (force) failover.',
				icon: 'icon-[mdi--shield-outline]'
			};
		case 'disarming':
			return {
				label: `${mode} · Disarming`,
				tone: 'warn',
				detail: 'Stopping guests before disarming.',
				icon: 'icon-[mdi--shield-sync-outline]'
			};
		case 'disarmed':
			return {
				label: `${mode} · Disarmed`,
				tone: 'muted',
				detail: 'Sylve stopped and disarmed the watchdog.',
				icon: 'icon-[mdi--shield-outline]'
			};
		default:
			return {
				label: 'Unavailable',
				tone: 'warn',
				detail: fenceReason(fence.reason) || 'Fencing is not available on this node.',
				icon: 'icon-[mdi--shield-off-outline]'
			};
	}
}
