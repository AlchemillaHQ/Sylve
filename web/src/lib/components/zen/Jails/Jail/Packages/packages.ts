/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	packageKindLabel,
	type JailPackage,
	type PackageJob,
	type PackageMonitoring,
	type PackageView
} from '$lib/types/jail/packages';
import { cronToHuman } from '$lib/utils/time';

export function checked(pkg: JailPackage, view: PackageView | null): boolean {
	if (pkg.kind === 'base') return Boolean(view?.systemUpdatesChecked);
	return pkg.kind === 'application' && Boolean(view?.updatesChecked);
}

export function availableOf(pkg: JailPackage, view: PackageView | null): string {
	return checked(pkg, view) && pkg.available && pkg.available !== pkg.version ? pkg.available : '';
}

export function selectBlock(pkg: JailPackage): string {
	if (pkg.kind === 'base') return 'Base packages update together with Preview System Upgrade';
	if (pkg.locked) return 'It’s locked';
	if (pkg.protected || pkg.kind !== 'application') {
		return `${packageKindLabel(pkg.kind)} packages can’t be upgraded here`;
	}
	return '';
}

export function isRunning(job: PackageJob | null): boolean {
	return !job || job.status === 'queued' || job.status === 'running';
}

export function jobTitle(job: Pick<PackageJob, 'action' | 'scope'> | null): string {
	const system = job?.scope === 'system';
	switch (job?.action) {
		case 'pkg-preview':
			return system ? 'System Upgrade Preview' : 'Upgrade Preview';
		case 'pkg-upgrade':
			return system ? 'System Upgrade' : 'Package Upgrade';
		case 'pkg-check-updates':
			return 'Update Check';
		case 'pkg-audit':
			return 'Vulnerability Audit';
		default:
			return 'Package Job';
	}
}

export function jobIcon(action: string | undefined): string {
	if (action === 'pkg-audit') return 'icon-[lucide--scan-search]';
	if (action === 'pkg-check-updates') return 'icon-[lucide--refresh-cw]';
	return 'icon-[lucide--package-check]';
}

export const PHASES: Record<string, string> = {
	queued: 'Waiting to Start',
	reading_inventory: 'Reading Packages',
	auditing: 'Checking for Vulnerabilities',
	refreshing_repositories: 'Updating Repository Catalogs',
	solving: 'Resolving Dependencies',
	verifying: 'Downloading and Verifying Packages',
	snapshotting: 'Taking a Snapshot',
	applying: 'Upgrading Packages',
	post_upgrade_audit: 'Checking for Vulnerabilities',
	running: 'Working',
	completed: 'Done',
	failed: 'Failed'
};

export const NEVER = 'never';
export const CUSTOM = 'custom';
export const SCHEDULES = [
	{ value: NEVER, label: 'Off' },
	{ value: '6', label: 'Every 6 Hours' },
	{ value: '12', label: 'Every 12 Hours' },
	{ value: '24', label: 'Every Day' }
];

export function scheduleOf(monitoring: PackageMonitoring): string {
	if (!monitoring.enabled) return NEVER;
	if (monitoring.cronExpr) return CUSTOM;
	const value = String(monitoring.intervalHours);
	return SCHEDULES.some((entry) => entry.value === value) ? value : CUSTOM;
}

export function scheduleText(monitoring: PackageMonitoring): string {
	if (!monitoring.enabled) return 'Off';
	if (monitoring.cronExpr) return cronToHuman(monitoring.cronExpr) || monitoring.cronExpr;
	const preset = SCHEDULES.find((entry) => entry.value === String(monitoring.intervalHours));
	return preset?.label ?? `Every ${monitoring.intervalHours} Hours`;
}
