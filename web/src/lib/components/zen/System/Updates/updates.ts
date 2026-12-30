/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { JailPackage } from '$lib/types/jail/packages';
import { hostUpdateReason, type HostUpdateJob, type HostUpdates } from '$lib/types/system/updates';
import { cronToHuman, dateToAgo } from '$lib/utils/time';

type Plan = NonNullable<HostUpdateJob['plan']>;
type Change = Plan['transaction']['changes'][number];
type Monitoring = Pick<HostUpdates, 'monitoring' | 'intervalHours' | 'cronExpr'>;

export type Step = { id: 'prepare' | 'pkg' | 'install' | 'restart' | 'audit'; label: string };

const memory = new Map<string, HostUpdates>();

export function recallUpdates(hostname: string): HostUpdates | null {
	return memory.get(hostname) ?? null;
}

export function rememberUpdates(hostname: string, view: HostUpdates) {
	memory.set(hostname, view);
}

export const SUPERUSER_ONLY = 'Only root or admin can change host updates';

const UNREACHABLE = [
	'Request failed',
	'Invalid response format',
	'Invalid response data',
	'node_unreachable'
];

export function unreachable(message: string | undefined): boolean {
	return UNREACHABLE.includes(message ?? '');
}

export function reasonOf(message: string | undefined, fallback: string): string {
	return !message || unreachable(message) ? fallback : hostUpdateReason(message);
}

export function codeOf(error: string): string {
	return error.split('\n', 1)[0].split(':', 1)[0].trim();
}

export function ago(value: string | null | undefined): string {
	if (!value) return '';
	const text = dateToAgo(value);
	return text === 'Just now' ? 'just now' : text;
}

export function availableOf(pkg: JailPackage, view: HostUpdates | null): string {
	return view?.updatesChecked && pkg.available && pkg.available !== pkg.version
		? pkg.available
		: '';
}

export function isSystem(pkg: Pick<JailPackage, 'kind' | 'origin'>): boolean {
	return pkg.kind === 'base' || pkg.kind === 'kernel' || pkg.origin.startsWith('base/');
}

export function selectBlock(pkg: JailPackage): string {
	if (isSystem(pkg)) return 'Base and kernel packages upgrade together with Preview All Upgrades';
	if (pkg.locked) return 'It’s locked';
	if (pkg.kind === 'protected') return 'Protected packages upgrade with Preview All Upgrades';
	return '';
}

export function isRunning(job: Pick<HostUpdateJob, 'status'> | null): boolean {
	return !job || job.status === 'queued' || job.status === 'running';
}

export function jobTitle(action: string | undefined): string {
	switch (action) {
		case 'check':
			return 'Update Check';
		case 'audit':
			return 'Vulnerability Audit';
		case 'packages-preview':
			return 'Upgrade Preview';
		case 'packages-apply':
			return 'Package Upgrade';
		case 'sylve-preview':
			return 'Sylve Update Preview';
		case 'sylve-apply':
			return 'Sylve Update';
		default:
			return 'Update Job';
	}
}

export function jobIcon(action: string | undefined): string {
	if (action === 'audit') return 'icon-[lucide--scan-search]';
	if (action === 'check') return 'icon-[lucide--refresh-cw]';
	if (action?.startsWith('sylve-')) return 'icon-[lucide--download]';
	return 'icon-[lucide--package-check]';
}

export function actorLabel(actor: string): string {
	return actor === 'host-update-monitor' ? 'Scheduled' : actor || 'Unknown';
}

const PHASES: Record<string, string> = {
	queued: 'Waiting to Start',
	reading_inventory: 'Reading Packages',
	auditing: 'Checking for Vulnerabilities',
	refreshing_repositories: 'Updating Repository Catalogs',
	solving: 'Resolving Dependencies',
	checking_release: 'Checking the Release',
	verifying: 'Verifying Packages',
	downloading: 'Downloading Packages',
	snapshotting: 'Creating a Boot Environment',
	upgrading_pkg: 'Upgrading pkg',
	applying: 'Installing Packages',
	restarting: 'Restarting Sylve',
	completed: 'Done',
	cancelled: 'Stopped',
	interrupted: 'Interrupted',
	failed: 'Failed'
};

export function phaseLabel(job: Pick<HostUpdateJob, 'action' | 'phase'>): string {
	if (job.action.startsWith('sylve-')) {
		if (job.phase === 'verifying') return 'Verifying the Release';
		if (job.phase === 'downloading') return 'Downloading the Release';
		if (job.phase === 'applying') return 'Installing Sylve';
	}
	return PHASES[job.phase] ?? 'Working';
}

export function restartsSylve(plan: Plan | null | undefined): boolean {
	return (
		plan?.kind === 'sylve' ||
		Boolean(plan?.transaction.changes.some((change) => change.name === 'sylve'))
	);
}

export function stepsOf(job: HostUpdateJob | null): Step[] {
	if (!job?.action.endsWith('-apply')) return [];
	const sylve = job.plan?.kind === 'sylve';
	const steps: Step[] = [{ id: 'prepare', label: 'Prepare' }];
	if (job.plan?.manager?.changes.length) steps.push({ id: 'pkg', label: 'Upgrade pkg' });
	steps.push({ id: 'install', label: sylve ? 'Install Sylve' : 'Install Packages' });
	if (restartsSylve(job.plan)) steps.push({ id: 'restart', label: 'Restart Sylve' });
	if (!sylve) steps.push({ id: 'audit', label: 'Check for Vulnerabilities' });
	return steps;
}

export function stepOf(phase: string): Step['id'] {
	switch (phase) {
		case 'upgrading_pkg':
			return 'pkg';
		case 'applying':
			return 'install';
		case 'restarting':
			return 'restart';
		case 'auditing':
			return 'audit';
		default:
			return 'prepare';
	}
}

function touchesSystem(change: Change): boolean {
	return change.name.startsWith('FreeBSD-') || /-kmod(-|$)/.test(change.name);
}

export function impactOf(plan: Plan | null | undefined, executable = ''): string[] {
	if (!plan) return [];
	const changes = plan.transaction.changes;
	const impact: string[] = [];
	if (restartsSylve(plan)) {
		impact.push(
			'Sylve restarts, so this page disconnects for a moment. Replication-protected guests keep running and don’t fail over.'
		);
	}
	if (plan.kind === 'sylve') {
		impact.push(
			`There’s no automatic rollback. The current build is kept as ${executable || 'sylve'}.prev.`
		);
	}
	if (changes.some(touchesSystem)) {
		impact.push('Base system and kernel changes take effect after a reboot. Sylve doesn’t reboot.');
	}
	if (changes.some((change) => change.action === 'remove' || change.action === 'downgrade')) {
		impact.push('Some packages are removed or downgraded.');
	}
	return impact;
}

export const CHANNELS = [
	{
		value: 'rolling',
		label: 'Rolling (Recommended)',
		name: 'Rolling',
		summary: 'Every commit on main',
		description: 'Every commit on the main branch, as soon as it builds.'
	},
	{
		value: 'tagged',
		label: 'Tagged',
		name: 'Tagged',
		summary: 'Versioned releases only',
		description: 'Versioned releases only. Updates come less often.'
	}
] as const;

export function channelOf(value: string) {
	return CHANNELS.find((entry) => entry.value === value) ?? CHANNELS[0];
}

export const NEVER = 'never';
export const CUSTOM = 'custom';
export const SCHEDULES = [
	{ value: NEVER, label: 'Off' },
	{ value: '6', label: 'Every 6 Hours' },
	{ value: '12', label: 'Every 12 Hours' },
	{ value: '24', label: 'Every Day' }
];

export function scheduleOf(monitoring: Monitoring): string {
	if (!monitoring.monitoring) return NEVER;
	if (monitoring.cronExpr) return CUSTOM;
	const value = String(monitoring.intervalHours);
	return SCHEDULES.some((entry) => entry.value === value) ? value : CUSTOM;
}

export function scheduleText(monitoring: Monitoring): string {
	if (!monitoring.monitoring) return 'Off';
	if (monitoring.cronExpr) return cronToHuman(monitoring.cronExpr) || monitoring.cronExpr;
	const preset = SCHEDULES.find((entry) => entry.value === String(monitoring.intervalHours));
	return preset?.label ?? `Every ${monitoring.intervalHours} Hours`;
}

export function cronProblem(expression: string): string {
	const value = expression.trim();
	if (!value) return 'Required';
	if (value.length > 256) return 'Use at most 256 characters';
	if (value.split(/\s+/).length !== 5) return 'Use five fields';
	return cronToHuman(value) ? '' : 'Not a valid cron expression';
}
