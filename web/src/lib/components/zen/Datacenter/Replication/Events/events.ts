/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { ClusterNode } from '$lib/types/cluster/cluster';
import type { ReplicationEvent, ReplicationPolicy } from '$lib/types/cluster/replication';
import type { Tone } from '../../Backups/shared';
import { nodeName, ownerOf } from '../replication';
import { humanize, reasonText } from '../text';

export type EventRow = ReplicationEvent & { node: string };

export type Outcome = { nodeId: string; ok: boolean; detail: string };

export const TYPE_FILTERS = [
	{ value: 'all', label: 'All Types' },
	{ value: 'sync', label: 'Syncs' },
	{ value: 'move', label: 'Moves' }
];

export const STATUS_FILTERS = [
	{ value: 'all', label: 'All Statuses' },
	{ value: 'failed', label: 'Failed' },
	{ value: 'running', label: 'Running' },
	{ value: 'success', label: 'Succeeded' }
];

const BUSY = ['running', 'demoting', 'catchup', 'promoting', 'rolling_back'];

function outcome(nodeId: string, ok: boolean, raw: string): Outcome {
	const datasets = /completed_datasets=(\d+)\s+required_datasets=(\d+)/.exec(raw);
	return {
		nodeId,
		ok,
		detail: ok
			? datasets && datasets[1] !== datasets[2]
				? `Copied ${datasets[1]} of ${datasets[2]} datasets`
				: 'Copied'
			: reasonText(raw) || 'Failed'
	};
}

export function outcomes(event: ReplicationEvent): Outcome[] {
	if (event.targetResults.length > 0) {
		return event.targetResults.map((result) =>
			outcome(result.nodeId, result.succeeded, result.detail)
		);
	}
	const found = new Map<string, Outcome>();
	for (const line of event.output.split('\n')) {
		const match =
			/^\[target=([^\]]+)\]\s+replication_target_attempt_(succeeded|failed)(?::\s*(.*))?$/.exec(
				line.trim()
			);
		if (!match) continue;
		found.set(match[1], outcome(match[1], match[2] === 'succeeded', match[3] ?? ''));
	}
	return [...found.values()];
}

export function problem(event: ReplicationEvent, nodes: ClusterNode[]): string {
	const failed = outcomes(event).filter((outcome) => !outcome.ok);
	if (failed.length === 0) return reasonText(event.error);
	const first = `${nodeName(nodes, failed[0].nodeId)}: ${failed[0].detail}`;
	return failed.length > 1 ? `${first} (+${failed.length - 1} more)` : first;
}

export function isMove(event: ReplicationEvent): boolean {
	return event.scope === 'transition' || event.eventType !== 'replication';
}

export function typeLabel(event: ReplicationEvent): string {
	switch (event.eventType) {
		case 'replication':
			return 'Sync';
		case 'failover':
			return 'Move';
		case 'failback':
			return 'Move Back';
		case 'demotion':
			return 'Stop on Old Node';
		default:
			return humanize(event.eventType) || 'Event';
	}
}

export function busy(event: ReplicationEvent): boolean {
	return BUSY.includes(event.status) || (event.status === 'active' && !event.completedAt);
}

export function statusOf(event: ReplicationEvent): { tone: Tone; label: string; busy: boolean } {
	switch (event.status) {
		case 'success':
			return { tone: 'good', label: 'Succeeded', busy: false };
		case 'active':
			return event.completedAt
				? { tone: 'good', label: 'Succeeded', busy: false }
				: { tone: 'warning', label: 'Running', busy: true };
		case 'failed':
			return { tone: 'danger', label: 'Failed', busy: false };
		case 'degraded':
			return { tone: 'warning', label: 'Degraded', busy: false };
		case 'interrupted':
			return { tone: 'warning', label: 'Interrupted', busy: false };
		case 'running':
			return { tone: 'warning', label: 'Running', busy: true };
		case 'demoting':
			return { tone: 'warning', label: 'Stopping on Old Node', busy: true };
		case 'catchup':
			return { tone: 'warning', label: 'Catching Up', busy: true };
		case 'promoting':
			return { tone: 'warning', label: 'Starting on New Node', busy: true };
		case 'rolling_back':
			return { tone: 'warning', label: 'Rolling Back', busy: true };
		default:
			return { tone: 'muted', label: humanize(event.status) || 'Unknown', busy: false };
	}
}

export function matchesStatus(event: ReplicationEvent, filter: string): boolean {
	switch (filter) {
		case 'failed':
			return ['failed', 'degraded', 'interrupted'].includes(event.status);
		case 'running':
			return busy(event);
		case 'success':
			return (
				event.status === 'success' || (event.status === 'active' && Boolean(event.completedAt))
			);
		default:
			return true;
	}
}

export function matchesType(event: ReplicationEvent, filter: string): boolean {
	if (filter === 'sync') return !isMove(event);
	if (filter === 'move') return isMove(event);
	return true;
}

export function route(
	event: ReplicationEvent,
	policy: ReplicationPolicy | undefined,
	nodes: ClusterNode[]
): { from: string; to: string } {
	const source = (event.sourceNodeId || (policy ? ownerOf(policy) : '')).trim();
	const direct = event.targetNodeId.trim();
	const targets = direct
		? [direct]
		: event.eventType === 'replication' && policy
			? [...policy.targets]
					.sort((a, b) => b.weight - a.weight)
					.map((target) => target.nodeId.trim())
			: [];
	const destinations = [...new Set(targets.filter((id) => id && id !== source))].map((id) =>
		nodeName(nodes, id)
	);
	return {
		from: source ? nodeName(nodes, source) : '—',
		to: destinations.length ? destinations.join(', ') : '—'
	};
}

export function duration(event: ReplicationEvent, now = Date.now()): string {
	const end = event.completedAt ? Date.parse(event.completedAt) : busy(event) ? now : Number.NaN;
	const seconds = Math.max(0, Math.round((end - Date.parse(event.startedAt)) / 1000));
	if (!Number.isFinite(seconds)) return '—';
	if (seconds < 60) return `${seconds}s`;
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `${minutes}m ${seconds % 60}s`;
	return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
}

export function when(value: string | null | undefined): string {
	if (!value) return '—';
	const date = new Date(value);
	return Number.isNaN(date.getTime())
		? value
		: date.toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
}

export function collect(
	results: (ReplicationEvent[] | null)[],
	ids: string[]
): { rows: EventRow[]; failed: string[] } {
	const seen = new Set<string>();
	const rows: EventRow[] = [];
	const failed: string[] = [];
	results.forEach((result, index) => {
		if (!result) {
			failed.push(ids[index]);
			return;
		}
		for (const event of result) {
			const row = { ...event, node: ids[index] };
			const key = rowKey(row);
			if (seen.has(key)) continue;
			seen.add(key);
			rows.push(row);
		}
	});
	return { rows: rows.sort((a, b) => b.startedAt.localeCompare(a.startedAt)), failed };
}

export function rowKey(event: EventRow): string {
	return event.scope === 'transition'
		? `transition:${event.id}`
		: `${event.node}:local:${event.id}`;
}
