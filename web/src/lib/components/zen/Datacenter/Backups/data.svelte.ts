/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { storage } from '$lib';
import { listBackupJobsResult, listBackupTargetsResult } from '$lib/api/cluster/backups';
import { getDetails, getNodesResult } from '$lib/api/cluster/cluster';
import { reload } from '$lib/stores/api.svelte';
import { allowed } from '$lib/stores/permissions.svelte';
import {
	BackupJobSchema,
	BackupTargetSchema,
	type BackupJob,
	type BackupTarget
} from '$lib/types/cluster/backups';
import {
	ClusterDetailsSchema,
	ClusterNodeSchema,
	type ClusterDetails,
	type ClusterNode
} from '$lib/types/cluster/cluster';
import { getQuorumStatus } from '$lib/utils/cluster';
import { isAPIResponse, removeCache, updateCache } from '$lib/utils/http';
import { useInterval, watch } from 'runed';
import { onDestroy } from 'svelte';
import { z } from 'zod/v4';
import { completeSnapshot } from '../Cluster/cluster';
import type { Seeds } from './shared';

type Snapshot = {
	targets: BackupTarget[] | null;
	jobs: BackupJob[] | null;
	details: ClusterDetails | null;
	nodes: ClusterNode[] | null;
};

let remembered: Snapshot | null = null;

function parsed<T>(schema: z.ZodType<T>, value: unknown): T | null {
	const result = schema.safeParse(value);
	return result.success ? result.data : null;
}

function hostnames(nodes: ClusterNode[]): ReadonlyMap<string, string> {
	return new Map(nodes.map((node) => [node.nodeUUID, node.hostname]));
}

export type Gate = { reason: string; failure: boolean };

export class BackupData {
	targets = $state.raw<BackupTarget[] | null>(null);
	jobs = $state.raw<BackupJob[] | null>(null);
	details = $state.raw<ClusterDetails | null>(null);
	nodes = $state.raw<ClusterNode[] | null>(null);
	failed = $state({ targets: false, jobs: false, details: false, nodes: false });
	refreshing = $state(false);
	destroyed = false;

	clustered = $derived(this.details?.cluster.enabled === true);
	running = $derived((this.jobs ?? []).some((job) => job.lastStatus === 'running'));
	names = $derived(hostnames(this.nodes ?? []));
	canModify = $derived(allowed('Sys.Modify', '/'));
	gate = $derived.by((): Gate => {
		const members = 'Sylve couldn’t check every cluster member, so changes are off until it can.';
		const details = this.details;
		if (!details) {
			return this.failed.details
				? {
						reason: 'Sylve couldn’t check the cluster state, so changes are off until it can.',
						failure: true
					}
				: { reason: 'Checking the cluster state…', failure: false };
		}
		if (details.cluster.enabled) {
			if (!this.nodes) {
				return this.failed.nodes
					? { reason: members, failure: true }
					: { reason: 'Checking the cluster members…', failure: false };
			}
			if (this.failed.nodes || details.partial) return { reason: members, failure: true };
			if (getQuorumStatus(details, this.nodes) === 'error') {
				return {
					reason: 'The cluster has no quorum, so changes are off until enough voters are back.',
					failure: true
				};
			}
		}
		if (this.failed.targets && this.targets) {
			return {
				reason: 'The targets couldn’t be refreshed, so changes are off until a refresh works.',
				failure: true
			};
		}
		if (this.failed.jobs && this.jobs) {
			return {
				reason: 'The jobs couldn’t be refreshed, so changes are off until a refresh works.',
				failure: true
			};
		}
		return { reason: '', failure: false };
	});

	constructor(seeds: Seeds) {
		const initial = remembered ?? {
			targets: parsed(z.array(BackupTargetSchema), seeds.targets),
			jobs: parsed(z.array(BackupJobSchema), seeds.jobs),
			details: parsed(ClusterDetailsSchema, seeds.cluster),
			nodes: parsed(z.array(ClusterNodeSchema), seeds.nodes)
		};
		this.targets = initial.targets;
		this.jobs = initial.jobs;
		this.details = initial.details;
		this.nodes = initial.nodes;
	}

	#remember() {
		remembered = {
			targets: this.targets,
			jobs: this.jobs,
			details: this.details,
			nodes: this.nodes
		};
	}

	async loadTargets() {
		const result = await listBackupTargetsResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.targets = result;
			this.failed.targets = false;
			void updateCache('backup-targets', result);
		} else {
			this.failed.targets = true;
		}
		this.#remember();
	}

	async loadJobs() {
		const result = await listBackupJobsResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.jobs = result;
			this.failed.jobs = false;
			void updateCache('backup-jobs', result);
		} else {
			this.failed.jobs = true;
		}
		this.#remember();
	}

	async loadDetails() {
		const result = await getDetails().catch(() => null);
		if (this.destroyed) return;
		if (result && !isAPIResponse(result)) {
			this.details = result;
			this.failed.details = false;
			void updateCache('cluster-info', result);
		} else {
			this.failed.details = true;
		}
		this.#remember();
	}

	async loadNodes() {
		const result = await getNodesResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.nodes = result;
			this.failed.nodes = false;
			if (completeSnapshot(this.details, result)) void updateCache('cluster-nodes', result);
			else void removeCache('cluster-nodes');
		} else {
			this.failed.nodes = true;
		}
		this.#remember();
	}

	async refresh() {
		if (this.refreshing) return;
		this.refreshing = true;
		await Promise.allSettled([
			this.loadTargets(),
			this.loadJobs(),
			this.loadDetails(),
			this.loadNodes()
		]);
		if (!this.destroyed) this.refreshing = false;
	}
}

export function useBackupData(seeds: Seeds): BackupData {
	const data = new BackupData(seeds);
	void data.refresh();
	const interval = useInterval(() => (data.running ? 5_000 : storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible) void data.refresh();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) void data.refresh();
		},
		{ lazy: true }
	);
	watch(
		[() => reload.datacenterNodesPulse, () => reload.datacenterDetailsPulse],
		() => void Promise.allSettled([data.loadDetails(), data.loadNodes()]),
		{ lazy: true }
	);
	onDestroy(() => {
		data.destroyed = true;
		interval.pause();
	});
	return data;
}
