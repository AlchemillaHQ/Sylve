/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { BackupJob } from '$lib/types/cluster/backups';
import type { ClusterDetails, ClusterNode, NodeResource } from '$lib/types/cluster/cluster';
import type { ReplicationPolicy } from '$lib/types/cluster/replication';
import type { SimpleContainer } from '$lib/types/container/container';
import type { BasicInfo } from '$lib/types/info/basic';
import type { CPUInfo } from '$lib/types/info/cpu';
import type { RAMInfo } from '$lib/types/info/ram';
import type { SimpleJail } from '$lib/types/jail/jail';
import { DomainState, type SimpleVm } from '$lib/types/vm/vm';
import type { PoolsDiskUsage } from '$lib/types/zfs/pool';
import { getQuorumStatus } from '$lib/utils/cluster';
import { protection, replicas } from './Replication/replication';

export type NodeRow = {
	id: string;
	hostname: string;
	online: boolean;
	local: boolean;
	leader: boolean;
	cpus: number | null;
	cpu: number | null;
	memory: number | null;
	memoryUsed: number | null;
	disk: number | null;
	diskUsed: number | null;
	guests: number | null;
	version: string;
	seen: string | null;
};

export type Local = {
	hostname: string;
	version: string;
	cpus: number | null;
	cpu: number | null;
	memory: number | null;
	memoryUsed: number | null;
	disk: number | null;
	diskUsed: number | null;
};

export type Guests = {
	vms: SimpleVm[] | null;
	jails: SimpleJail[] | null;
	containers: SimpleContainer[] | null;
};

export type Protection = {
	jobs: BackupJob[] | null;
	policies: ReplicationPolicy[] | null;
	targets: number | null;
};

export type Snapshot = {
	version: 1;
	details: ClusterDetails | null;
	nodes: ClusterNode[];
	resources: NodeResource[] | null;
	cpu: CPUInfo | null;
	ram: RAMInfo | null;
	disk: PoolsDiskUsage | null;
	basic: BasicInfo | null;
	guests: Guests | null;
	protection: Protection | null;
};

export function emptySnapshot(): Snapshot {
	return {
		version: 1,
		details: null,
		nodes: [],
		resources: null,
		cpu: null,
		ram: null,
		disk: null,
		basic: null,
		guests: null,
		protection: null
	};
}

export function readSnapshot(value: unknown): Snapshot | null {
	if (!value || typeof value !== 'object') return null;
	const snapshot = value as Partial<Snapshot>;
	return snapshot.version === 1 && Array.isArray(snapshot.nodes) ? (snapshot as Snapshot) : null;
}

function clamp(value: number | null | undefined): number {
	const number = Number(value ?? 0);
	return Number.isFinite(number) ? Math.min(100, Math.max(0, number)) : 0;
}

function known(value: number | null | undefined): number | null {
	return value === null || value === undefined ? null : clamp(value);
}

export function guestCount(resource: NodeResource | undefined): number | null {
	if (!resource) return null;
	return (
		(resource.vms?.length ?? 0) + (resource.jails?.length ?? 0) + (resource.containers?.length ?? 0)
	);
}

export function clusterRows(
	nodes: ClusterNode[],
	details: ClusterDetails,
	resources: NodeResource[],
	local: Local | null
): NodeRow[] {
	const leader = details.leaderId || details.nodes.find((node) => node.isLeader === true)?.id || '';
	return nodes
		.map((node) => {
			const mine = node.nodeUUID === details.nodeId;
			const resource = resources.find((entry) => entry.nodeUUID === node.nodeUUID);
			return {
				id: node.nodeUUID,
				hostname: node.hostname,
				online: node.status.toLowerCase() === 'online',
				local: mine,
				leader: node.nodeUUID === leader,
				cpus: mine && local?.cpus && node.cpu <= 0 ? local.cpus : node.cpu,
				cpu: clamp(
					mine && local?.cpu !== null && local?.cpu !== undefined ? local.cpu : node.cpuUsage
				),
				memory: node.memory,
				memoryUsed: clamp(node.memoryUsage),
				disk: node.disk,
				diskUsed: clamp(node.diskUsage),
				guests: guestCount(resource) ?? node.guestIDs?.length ?? null,
				version: node.sylveVersion,
				seen: node.lastSeenAt ?? null
			};
		})
		.sort((a, b) => a.hostname.localeCompare(b.hostname));
}

export function localRow(local: Local, guests: number | null): NodeRow {
	return {
		id: 'local',
		hostname: local.hostname,
		online: true,
		local: true,
		leader: false,
		cpus: local.cpus,
		cpu: known(local.cpu),
		memory: local.memory,
		memoryUsed: known(local.memoryUsed),
		disk: local.disk,
		diskUsed: known(local.diskUsed),
		guests,
		version: local.version,
		seen: null
	};
}

export type Total = { size: number; used: number; percent: number } | null;

function total(
	rows: NodeRow[],
	size: (row: NodeRow) => number | null,
	percent: (row: NodeRow) => number | null
): Total {
	const measured = rows.filter((row) => size(row) !== null && percent(row) !== null);
	if (measured.length === 0) return null;
	const all = measured.reduce((sum, row) => sum + Math.max(0, size(row) ?? 0), 0);
	const used = measured.reduce(
		(sum, row) => sum + (Math.max(0, size(row) ?? 0) * (percent(row) ?? 0)) / 100,
		0
	);
	return { size: all, used, percent: all > 0 ? clamp((used / all) * 100) : 0 };
}

export function totals(rows: NodeRow[]) {
	const online = rows.filter((row) => row.online);
	return {
		online: online.length,
		cpu: total(
			online,
			(row) => row.cpus,
			(row) => row.cpu
		),
		memory: total(
			online,
			(row) => row.memory,
			(row) => row.memoryUsed
		),
		disk: total(
			online,
			(row) => row.disk,
			(row) => row.diskUsed
		)
	};
}

export type Tone = 'success' | 'warning' | 'danger';
export type Health = { tone: Tone; label: string };

export function healthOf(
	details: ClusterDetails | null,
	nodes: ClusterNode[],
	clustered: boolean
): Health {
	if (!details) return { tone: 'warning', label: 'Unavailable' };
	if (!clustered) return { tone: 'success', label: 'Single Node' };
	if (nodes.length === 0) return { tone: 'warning', label: 'Waiting' };
	const quorum = getQuorumStatus(details, nodes);
	if (quorum === 'ok') return { tone: 'success', label: 'Quorate' };
	if (quorum === 'warning') return { tone: 'warning', label: 'Degraded' };
	return { tone: 'danger', label: 'No Quorum' };
}

export type Workload = { label: string; icon: string; total: number; running: number };

export function workloadsOf(
	vms: SimpleVm[] | null,
	jails: SimpleJail[] | null,
	containers: SimpleContainer[] | null
): Workload[] {
	return [
		{
			label: 'Virtual Machines',
			icon: 'icon-[lucide--monitor]',
			states: vms?.map((vm) => vm.state === DomainState.DomainRunning)
		},
		{
			label: 'Jails',
			icon: 'icon-[lucide--box]',
			states: jails?.map((jail) => jail.state === 'ACTIVE')
		},
		{
			label: 'Containers',
			icon: 'icon-[lucide--container]',
			states: containers?.map((container) => container.state === 'running')
		}
	].flatMap(({ label, icon, states }) =>
		states ? [{ label, icon, total: states.length, running: states.filter(Boolean).length }] : []
	);
}

export type Schedule = {
	name: string;
	enabled: boolean;
	lastStatus: string;
	nextRunAt?: string | null;
};

export type ProtectionLine = {
	count: number;
	failed: string[];
	blocked: string[];
	degraded: string[];
	running: number;
	next: { name: string; at: Date } | null;
};

export function protectionOf(items: Schedule[]): ProtectionLine {
	const status = (item: Schedule) => item.lastStatus.trim().toLowerCase();
	const upcoming = items
		.filter((item) => item.enabled && item.nextRunAt)
		.map((item) => ({ name: item.name, at: new Date(item.nextRunAt as string) }))
		.filter((item) => !Number.isNaN(item.at.getTime()))
		.sort((a, b) => a.at.getTime() - b.at.getTime());
	return {
		count: items.length,
		failed: items.filter((item) => status(item) === 'failed').map((item) => item.name),
		blocked: items.filter((item) => status(item) === 'blocked').map((item) => item.name),
		degraded: [],
		running: items.filter((item) => status(item) === 'running').length,
		next: upcoming[0] ?? null
	};
}

export function replicationProtectionOf(
	policies: ReplicationPolicy[],
	nodes: ClusterNode[]
): ProtectionLine {
	const states = policies.map((policy) => ({
		name: policy.name,
		state: protection(policy, replicas(policy, nodes))
	}));
	const names = (keep: (state: (typeof states)[number]['state']) => boolean) =>
		states.filter((entry) => keep(entry.state)).map((entry) => entry.name);
	return {
		...protectionOf(policies),
		failed: names((state) => state.tone === 'danger' && state.label !== 'Blocked'),
		blocked: names((state) => state.label === 'Blocked'),
		degraded: names((state) => ['Degraded', 'Unprotected', 'Suspended'].includes(state.label))
	};
}
