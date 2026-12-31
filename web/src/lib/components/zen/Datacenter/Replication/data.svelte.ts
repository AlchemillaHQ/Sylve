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
import { getClusterResourcesResult, getNodesResult } from '$lib/api/cluster/cluster';
import {
	getReplicationHA,
	getReplicationQuarantine,
	listReplicationPolicies
} from '$lib/api/cluster/replication';
import { allowed } from '$lib/stores/permissions.svelte';
import {
	ClusterNodeSchema,
	NodeResourceSchema,
	type ClusterNode,
	type NodeResource
} from '$lib/types/cluster/cluster';
import {
	ReplicationPolicySchema,
	type ReplicationHAStatus,
	type ReplicationPolicy,
	type ReplicationQuarantineListing
} from '$lib/types/cluster/replication';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, updateCache } from '$lib/utils/http';
import { useInterval, watch } from 'runed';
import { onDestroy } from 'svelte';
import { z } from 'zod/v4';
import { busyPolicy } from './replication.svelte';

export type ReplicationSeeds = { policies: unknown; nodes: unknown; resources: unknown };

type Snapshot = {
	policies: ReplicationPolicy[] | null;
	nodes: ClusterNode[] | null;
	resources: NodeResource[] | null;
};

let remembered: Snapshot | null = null;

function cached(key: string): Promise<unknown> {
	return cachedFetch<unknown>(key, async () => null, SEVEN_DAYS, true).catch(() => null);
}

function parsed<T>(schema: z.ZodType<T>, value: unknown): T | null {
	const result = schema.safeParse(value);
	return result.success ? result.data : null;
}

export async function replicationSeeds(): Promise<ReplicationSeeds> {
	const [policies, nodes, resources] = await Promise.all([
		cached('replication-policies'),
		cached('cluster-nodes'),
		cached('permission-resources')
	]);
	return { policies, nodes, resources };
}

export class ReplicationData {
	policies = $state.raw<ReplicationPolicy[] | null>(null);
	nodes = $state.raw<ClusterNode[] | null>(null);
	resources = $state.raw<NodeResource[] | null>(null);
	ha = $state.raw<ReplicationHAStatus | null>(null);
	quarantine = $state.raw<ReplicationQuarantineListing | null>(null);
	failed = $state({ policies: false, nodes: false, resources: false });
	refreshing = $state(false);
	destroyed = false;
	private readonly withQuarantine: boolean;
	private quarantineRun = 0;
	private quarantineLoading = false;

	canModify = $derived(allowed('Sys.Modify', '/'));
	busy = $derived((this.policies ?? []).some(busyPolicy));

	constructor(seeds: ReplicationSeeds, withQuarantine: boolean) {
		const initial = remembered ?? {
			policies: parsed(z.array(ReplicationPolicySchema), seeds.policies),
			nodes: parsed(z.array(ClusterNodeSchema), seeds.nodes),
			resources: parsed(z.array(NodeResourceSchema), seeds.resources)
		};
		this.policies = initial.policies;
		this.nodes = initial.nodes;
		this.resources = initial.resources;
		this.withQuarantine = withQuarantine;
	}

	#remember() {
		remembered = { policies: this.policies, nodes: this.nodes, resources: this.resources };
	}

	async loadPolicies() {
		const result = await listReplicationPolicies().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.policies = result;
			this.failed.policies = false;
			void updateCache('replication-policies', result);
		} else {
			this.failed.policies = true;
		}
		this.#remember();
	}

	async loadNodes() {
		const result = await getNodesResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.nodes = result;
			this.failed.nodes = false;
		} else {
			this.failed.nodes = true;
		}
		this.#remember();
	}

	async loadResources() {
		const result = await getClusterResourcesResult().catch(() => null);
		if (this.destroyed) return;
		if (Array.isArray(result)) {
			this.resources = result;
			this.failed.resources = false;
			void updateCache('permission-resources', result);
		} else {
			this.failed.resources = true;
		}
		this.#remember();
	}

	async loadHA() {
		const result = await getReplicationHA().catch(() => null);
		if (this.destroyed || !result) return;
		this.ha = result;
	}

	async loadQuarantine(force = false) {
		if (this.quarantineLoading && !force) return;
		const run = ++this.quarantineRun;
		this.quarantineLoading = true;
		const result = await getReplicationQuarantine().catch(() => null);
		if (run !== this.quarantineRun) return;
		this.quarantineLoading = false;
		if (!this.destroyed && result) this.quarantine = result;
	}

	async refresh() {
		if (this.refreshing) return;
		this.refreshing = true;
		if (this.withQuarantine) void this.loadQuarantine();
		await Promise.allSettled([
			this.loadPolicies(),
			this.loadNodes(),
			this.loadResources(),
			this.loadHA()
		]);
		if (!this.destroyed) this.refreshing = false;
	}
}

export function useReplicationData(
	seeds: ReplicationSeeds,
	{ quarantine = false }: { quarantine?: boolean } = {}
): ReplicationData {
	const data = new ReplicationData(seeds, quarantine);
	void data.refresh();
	const interval = useInterval(() => (storage.idle ? 120_000 : data.busy ? 5_000 : 30_000), {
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
	onDestroy(() => {
		data.destroyed = true;
		interval.pause();
	});
	return data;
}
