/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { BackupJobInput } from '$lib/api/cluster/backups';
import type { BackupJob, BackupJobMode } from '$lib/types/cluster/backups';
import type { APIResponse } from '$lib/types/common';
import { parseGuestFromDatasetPath } from '$lib/utils/backup-jobs-page-state';
import { clusterForwardError } from '$lib/utils/cluster';
import { cronToHuman, dateToAgo } from '$lib/utils/time';
import type { BackupData } from '../data.svelte';
import { errorText, type Tone } from '../shared';
import { targetError } from '../Targets/targets';

export type Choice = {
	value: string;
	label: string;
	detail?: string;
	icon: string;
	blocked?: string;
};

export const CUSTOM = 'custom';

export function presets(): { value: string; label: string }[] {
	return [
		{ value: '*/15 * * * *', label: 'Every 15 Minutes' },
		{ value: '0 * * * *', label: 'Every Hour' },
		{ value: '0 */6 * * *', label: 'Every 6 Hours' },
		{ value: '0 0 * * *', label: 'Every Day' },
		{ value: '0 0 * * 0', label: 'Every Week' },
		{ value: '0 0 1 * *', label: 'Every Month' }
	];
}

export function jobModes(): {
	value: BackupJobMode;
	label: string;
	description: string;
	icon: string;
}[] {
	return [
		{
			value: 'dataset',
			label: 'Dataset',
			description: 'A file system or volume',
			icon: 'icon-[eos-icons--file-system]'
		},
		{
			value: 'vm',
			label: 'Virtual Machine',
			description: 'Every disk of one VM',
			icon: 'icon-[material-symbols--monitor-outline]'
		},
		{
			value: 'jail',
			label: 'Jail',
			description: 'The root of one jail',
			icon: 'icon-[hugeicons--prison]'
		},
		{
			value: 'container',
			label: 'Container',
			description: 'Its volumes, or a whole stack',
			icon: 'icon-[lucide--container]'
		}
	];
}

function kindLabel(mode: BackupJobMode): string {
	switch (mode) {
		case 'dataset':
			return 'Dataset';
		case 'vm':
			return 'VM';
		case 'jail':
			return 'Jail';
		default:
			return 'Container';
	}
}

export const MANUAL = 'manual';

export function frequencyOf(cron: string): string {
	if (!cron.trim()) return MANUAL;
	return presets().find((preset) => preset.value === cron.trim())?.value ?? CUSTOM;
}

export function cronOf(frequency: string, cron: string): string {
	if (frequency === CUSTOM) return cron.trim();
	return frequency === MANUAL ? '' : frequency;
}

export function scheduleLabel(cron: string): string {
	const value = cron.trim();
	if (!value) return 'Only When Run Manually';
	const preset = presets().find((choice) => choice.value === value);
	if (preset) return preset.label;
	const text = cronToHuman(value);
	return text && text !== '-' ? text : value;
}

export function cronIssue(expression: string): string {
	const value = expression.trim();
	if (!value) return 'Required';
	if (!value.startsWith('@') && value.split(/\s+/).length !== 5) return 'Use five fields';
	return cronToHuman(value) ? '' : 'Not a valid cron expression';
}

export function countIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (!/^\d+$/.test(value)) return 'Use a whole number';
	return Number(value) > 100000 ? 'At most 100000' : '';
}

export function nameIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	return value.length < 2 ? 'Use at least 2 characters' : '';
}

export type GuestScope = {
	kind: 'vm' | 'jail' | 'container';
	id: number;
	name: string;
	path: string;
	node: string;
	members?: number[];
	stack?: string;
};

export function scopeNoun(scope: GuestScope): string {
	return scope.kind === 'vm'
		? 'VM'
		: scope.kind === 'jail'
			? 'jail'
			: scope.stack
				? 'stack'
				: 'container';
}

export function guestId(job: BackupJob): number {
	return parseGuestFromDatasetPath(job.mode === 'jail' ? job.jailRootDataset : job.sourceDataset)
		.id;
}

export function sourcePath(job: Pick<BackupJob, 'mode' | 'sourceDataset' | 'jailRootDataset'>) {
	return job.mode === 'jail' ? job.jailRootDataset : job.sourceDataset;
}

export function sourceText(job: BackupJob): {
	kind: string;
	icon: string;
	name: string;
	id: string;
} {
	const modes = jobModes();
	const mode = modes.find((choice) => choice.value === job.mode) ?? modes[0];
	if (job.mode === 'dataset') {
		return { kind: 'Dataset', icon: mode.icon, name: '', id: job.sourceDataset };
	}
	const id = guestId(job);
	const friendly = job.friendlySrc.trim();
	return {
		kind: kindLabel(job.mode),
		icon: mode.icon,
		name: friendly && friendly !== String(id) && !friendly.includes('/') ? friendly : '',
		id: id > 0 ? String(id) : sourcePath(job)
	};
}

function usedBy(by: string): string {
	const [kind, name] = by.split(':');
	switch (kind) {
		case 'container':
			return `container ${name}`;
		case 'jail':
			return `jail ${name}`;
		case 'vm':
			return `VM ${name}`;
		case 'samba':
			return `the Samba share ${name}`;
		case 'nfs':
			return 'an NFS share';
		case 'downloads':
			return 'downloads';
		default:
			return 'Sylve';
	}
}

export function skippedText(skipped: { source: string; reason: string; by?: string }): string {
	switch (skipped.reason) {
		case 'path':
			return `${skipped.source}: a folder on the host`;
		case 'shared':
			return `${skipped.source}: shared with ${usedBy(skipped.by ?? '')}`;
		default:
			return `${skipped.source}: outside Sylve; back it up with a Dataset job`;
	}
}

export type Run = { tone: Tone; label: string; detail: string; error: string; busy: boolean };

export function lastRun(job: BackupJob): Run {
	const when = job.lastRunAt ? dateToAgo(job.lastRunAt) : '';
	const error = job.lastError.trim();
	const base = { detail: when, error, busy: false };
	switch (job.lastStatus) {
		case 'running':
			return { ...base, tone: 'warning', label: 'Running', detail: '', busy: true };
		case 'success':
			return { ...base, tone: 'good', label: 'Succeeded' };
		case 'failed':
			return { ...base, tone: 'danger', label: 'Failed' };
		case 'blocked':
			return { ...base, tone: 'warning', label: 'Blocked' };
		case 'runner_rebind_pending':
			return {
				...base,
				tone: 'warning',
				label: 'Moving',
				detail: 'Following its guest to another node'
			};
		case 'repair_required':
			return {
				...base,
				tone: 'danger',
				label: 'Needs Repair',
				detail: 'Its guest moved to another node'
			};
		default:
			return { ...base, tone: 'muted', label: 'Never Run', detail: '' };
	}
}

function clock(at: number): string {
	const time = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit' }).format(at);
	if (new Date(at).toDateString() === new Date().toDateString()) return time;
	return `${new Intl.DateTimeFormat([], { month: 'short', day: 'numeric' }).format(at)}, ${time}`;
}

export function nextRun(job: BackupJob, now = Date.now()): { text: string; overdue: boolean } {
	if (!job.enabled) return { text: 'Paused while disabled', overdue: false };
	if (!job.nextRunAt) return { text: '', overdue: false };
	const next = Date.parse(job.nextRunAt);
	if (Number.isNaN(next)) return { text: '', overdue: false };
	if (next < now - 5 * 60_000 && job.lastStatus !== 'running') {
		return { text: `Overdue since ${clock(next)}`, overdue: true };
	}
	return { text: `Next ${clock(next)}`, overdue: false };
}

export function retention(job: BackupJob): { label: string; detail: string; tone: Tone | '' } {
	const keep = job.pruneKeepLast;
	const generations =
		job.pruneTarget && job.pruneKeepGenerations > 0
			? ` · ${job.pruneKeepGenerations} archived kept`
			: '';
	if (keep <= 0) {
		return {
			label: 'Keep All',
			detail: generations ? `Snapshots never pruned${generations}` : 'Never pruned',
			tone: 'warning'
		};
	}
	return {
		label: `Keep ${keep}`,
		detail: `${job.pruneTarget ? 'Here and on the target' : 'Here only'}${generations}`,
		tone: ''
	};
}

export function jobInput(job: BackupJob, change: Partial<BackupJobInput> = {}): BackupJobInput {
	return {
		name: job.name,
		targetId: job.targetId,
		runnerNodeId: job.runnerNodeId,
		mode: job.mode,
		sourceDataset: job.sourceDataset,
		jailRootDataset: job.jailRootDataset,
		pruneKeepLast: job.pruneKeepLast,
		pruneKeepGenerations: job.pruneKeepGenerations,
		pruneTarget: job.pruneTarget,
		stopBeforeBackup: job.stopBeforeBackup,
		includeImages: job.includeImages,
		recursive: job.recursive,
		cronExpr: job.cronExpr,
		enabled: job.enabled,
		...change
	};
}

function reasons(): [RegExp, string][] {
	return [
		[
			/backup_receive_in_progress/,
			'The target was still receiving an earlier run. It retries in a few minutes.'
		],
		[/quota exceeded/, 'The target dataset is over its quota'],
		[/cannot receive[^\n]*(out of space|no space left)/, 'The target is out of space'],
		[/out of space|no space left/, 'A pool is out of space'],
		[/dataset is busy/, 'A dataset was busy. Try again shortly.'],
		[/backup_manifest_/, 'Sylve couldn’t verify the backup on the target'],
		[
			/permission denied(?! \(|, please)/,
			'The target user isn’t allowed to run a ZFS command Sylve needs'
		],
		[
			/reserved_managed_scope/,
			'Pool roots and Sylve’s own datasets can’t be backed up as a dataset'
		],
		[/contains_managed_guest/, 'It holds a jail, VM or container. Back that up instead.'],
		[/_backup_requires_recursive/, 'This backup has to include child datasets'],
		[
			/requires_registered_canonical_root|_root_dataset_unresolved/,
			'Sylve can’t find that guest’s dataset on the node'
		],
		[/managed_\w+_inventory_(failed|unavailable)/, 'The node couldn’t list its guests. Try again.'],
		[/restore_guest_id_conflict/, 'Another node has a guest with the same ID'],
		[/restore_guest_identity_unavailable/, 'The cluster can’t check guest IDs right now'],
		[/restore_encryption_key_register_failed/, 'The passphrase couldn’t be used'],
		[
			/snapshot_invalid|snapshot_required/,
			'That backup point isn’t valid anymore. Reload the list.'
		],
		[
			/restore_precheck_failed|restore_observability_unavailable/,
			'Sylve couldn’t prepare the restore'
		],
		[/backup_target_disabled/, 'The target is disabled. Enable it first.'],
		[/backup_job_already_running|backup_job_running/, 'It’s already running'],
		[/dest_suffix_already_in_use/, 'Another job already uses that destination on the target'],
		[/_immutable/, 'The source, node and target can’t change. Create a new job instead.'],
		[/invalid_cron_expr/, 'The schedule isn’t a valid cron expression'],
		[/source_dataset|jail_root_dataset/, 'The source isn’t a valid dataset'],
		[/invalid_prune/, 'The retention values aren’t valid'],
		[/not_raft_voter|not_raft_member/, 'Only voting cluster members can run backups'],
		[
			/not_guest_owner|placement|owner_epoch/,
			'The guest isn’t on that node. Refresh and pick again.'
		],
		[
			/runner_rebind_pending|guest_transition|guest_operation/,
			'Its guest is busy or moving. Try again later.'
		],
		[/repair_required/, 'It needs repair because its guest moved'],
		[/backup_job_not_found/, 'This job no longer exists'],
		[/backup_target_not_found/, 'The target no longer exists'],
		[
			/runner_inventory_unavailable|consensus_unavailable|cluster_leadership_changed|raft|leader_not/,
			'The cluster can’t handle this right now. Try again shortly.'
		],
		[
			/backup_runner_validation|runner_validation_request_failed/,
			'The node couldn’t check the source'
		]
	];
}

export function jobError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const raw = errorText(response).toLowerCase();
	const forwarded = clusterForwardError(raw);
	if (forwarded) return forwarded;
	for (const [pattern, message] of reasons()) if (pattern.test(raw)) return message;
	if (/ssh|backup_root|backup_pool|host_key|target_readiness|target_validation/.test(raw)) {
		const reason = targetError(raw);
		// @wc-ignore
		const generic = 'The connection test failed';
		return reason === generic ? 'The node couldn’t reach the target' : reason;
	}
	return fallback;
}

export type Runner = { id: string; name: string; host: string; blocked: string };

type Cluster = Pick<BackupData, 'names' | 'details' | 'nodes' | 'clustered'>;

export function nodeNameOf(data: Cluster, localName: string, id: string): string {
	return data.names.get(id) || (id === data.details?.nodeId ? localName : id.slice(0, 8));
}

export function runnersOf(data: Cluster, localName: string): Runner[] {
	const details = data.details;
	if (!details) return [];
	if (!data.clustered) return [{ id: details.nodeId, name: localName, host: '', blocked: '' }];
	return details.nodes
		.filter((node) => node.suffrage === 'voter')
		.map((node) => {
			const health = data.nodes?.find((entry) => entry.nodeUUID === node.id);
			return {
				id: node.id,
				name: nodeNameOf(data, localName, node.id),
				host: health?.hostname ?? '',
				blocked: health && health.status !== 'online' ? 'Offline' : ''
			};
		})
		.sort((a, b) => Number(b.id === details.nodeId) - Number(a.id === details.nodeId));
}

export function nodeIdOf(data: Cluster, hostname: string): string {
	if (!data.clustered) return data.details?.nodeId ?? '';
	return data.nodes?.find((node) => node.hostname === hostname)?.nodeUUID ?? '';
}
