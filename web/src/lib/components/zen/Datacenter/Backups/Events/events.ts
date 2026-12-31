/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { BackupEvent, BackupJob, BackupTarget } from '$lib/types/cluster/backups';
import { jobError, jobModes } from '../Jobs/jobs.svelte';
import type { Tone } from '../shared';

export type EventRow = BackupEvent & { node: string };

export type Status = { tone: Tone; label: string; busy: boolean };

export const STATUS_FILTERS: { value: string; label: string; statuses: string[] }[] = [
	{ value: 'all', label: 'All Statuses', statuses: [] },
	{ value: 'failed', label: 'Failed', statuses: ['failed', 'interrupted'] },
	{ value: 'running', label: 'Running', statuses: ['running', 'queued'] },
	{ value: 'success', label: 'Succeeded', statuses: ['success'] }
];

export function active(status: string): boolean {
	return status === 'running' || status === 'queued';
}

export function statusOf(status: string): Status {
	switch (status) {
		case 'success':
			return { tone: 'good', label: 'Succeeded', busy: false };
		case 'failed':
			return { tone: 'danger', label: 'Failed', busy: false };
		case 'interrupted':
			return { tone: 'warning', label: 'Interrupted', busy: false };
		case 'queued':
			return { tone: 'muted', label: 'Queued', busy: true };
		case 'running':
			return { tone: 'warning', label: 'Running', busy: true };
		default:
			return { tone: 'muted', label: status || 'Unknown', busy: false };
	}
}

export function endpoint(raw: string): { host: string; dataset: string; snapshot: string } {
	const value = raw.trim();
	let host = '';
	let rest = value;
	const bracketed = value.match(/^([^@/[\]]*@)?\[([^\]]+)\]:(.*)$/);
	const colon = value.indexOf(':');
	if (bracketed) {
		host = `${bracketed[1] ?? ''}${bracketed[2]}`;
		rest = bracketed[3];
	} else if (colon > 0 && !value.slice(0, colon).includes('/')) {
		host = value.slice(0, colon);
		rest = value.slice(colon + 1);
	}
	const at = rest.lastIndexOf('@');
	return at > 0
		? { host, dataset: rest.slice(0, at), snapshot: rest.slice(at + 1) }
		: { host, dataset: rest, snapshot: '' };
}

export function ends(event: BackupEvent): { local: string; remote: string } {
	return event.mode === 'restore'
		? { local: event.targetEndpoint, remote: event.sourceDataset }
		: { local: event.sourceDataset, remote: event.targetEndpoint };
}

export function subject(
	event: BackupEvent,
	job: BackupJob | undefined
): { kind: string; icon: string; name: string; id: string } {
	const local = endpoint(ends(event).local).dataset;
	const match = local.match(/(?:^|\/)(jails|virtual-machines|containers)\/(\d+)(?:$|\/)/);
	const kind =
		job?.mode ??
		(match
			? match[1] === 'jails'
				? 'jail'
				: match[1] === 'containers'
					? 'container'
					: 'vm'
			: 'dataset');
	const modes = jobModes();
	const icon = (modes.find((mode) => mode.value === kind) ?? modes[0]).icon;
	if (kind !== 'dataset' && match) {
		const friendly = job?.friendlySrc.trim() ?? '';
		const name =
			friendly && !friendly.includes('/') && friendly !== match[2]
				? friendly
				: kind === 'vm'
					? 'VM'
					: kind === 'container'
						? 'Container'
						: 'Jail';
		return { kind, icon, name, id: match[2] };
	}
	return { kind: 'dataset', icon, name: '', id: job?.sourceDataset || local || '—' };
}

export function targetName(
	event: BackupEvent,
	job: BackupJob | undefined,
	targets: BackupTarget[]
): string {
	if (job) {
		const target = targets.find((entry) => entry.id === job.targetId) ?? job.target;
		if (target?.name) return target.name;
	}
	const { host, dataset } = endpoint(ends(event).remote);
	const target = targets.find(
		(entry) =>
			(!host || entry.sshHost === host) &&
			(dataset === entry.backupRoot || dataset.startsWith(`${entry.backupRoot}/`))
	);
	return target?.name || host || '—';
}

export function jobName(event: BackupEvent, job: BackupJob | undefined): string {
	if (!event.jobId) return 'No job';
	return job?.name || 'Deleted job';
}

export function actionLabel(event: BackupEvent): string {
	return event.mode === 'restore' ? 'Restore' : 'Backup';
}

export function restorePoint(event: BackupEvent): string {
	if (event.mode !== 'restore') return '';
	const snapshot = endpoint(event.sourceDataset).snapshot;
	if (!snapshot) return '';
	const legacy = snapshot.startsWith('zelta_') ? snapshot.slice(6) : snapshot;
	if (/^\d{4}-\d{2}-\d{2}_\d{2}\.\d{2}\.\d{2}$/.test(legacy)) {
		return legacy.replace('_', ' ').replace(/\./g, ':');
	}
	const token = snapshot.toLowerCase().split('_').pop() ?? '';
	const time = /^[0-9a-z]+$/.test(token) ? Number.parseInt(token, 36) : Number.NaN;
	const date = new Date(time);
	if (!snapshot.includes('_') || Number.isNaN(date.getTime()) || time <= 0) return legacy;
	return date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

export function duration(event: BackupEvent, now = Date.now()): string {
	const end = event.completedAt ? Date.parse(event.completedAt) : active(event.status) ? now : NaN;
	const seconds = Math.max(0, Math.round((end - Date.parse(event.startedAt)) / 1000));
	if (!Number.isFinite(seconds)) return '—';
	if (seconds < 60) return `${seconds}s`;
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `${minutes}m ${seconds % 60}s`;
	return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
}

export function reason(error: string): string {
	const text = error.trim();
	if (!text) return '';
	const friendly = jobError({ message: '', error: text }, '');
	if (friendly) return friendly;
	const code = text.split(':')[0].trim();
	if (!/^[a-z0-9_]+$/.test(code)) return text;
	const words = code.replace(/_/g, ' ');
	return words.charAt(0).toUpperCase() + words.slice(1);
}

export function when(value: string | null | undefined): string {
	if (!value) return '—';
	const date = new Date(value);
	return Number.isNaN(date.getTime())
		? value
		: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}
