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
	dismissContainerImagePull,
	getContainerImagePulls,
	startContainerImagePull
} from '$lib/api/container/resources';
import type { ContainerImagePull } from '$lib/types/container/container';
import { describeContainerError } from '$lib/utils/container/errors';
import { isAPIResponse } from '$lib/utils/http';
import { toast } from 'svelte-sonner';
import { SvelteMap, SvelteSet } from 'svelte/reactivity';

export type Pull = ContainerImagePull & { hostname: string; key: string };
export type Outcome = { error: string; detail: string };

const records = new SvelteMap<string, Pull>();
const watched = new SvelteSet<string>();
const polling = new SvelteSet<string>();
let listeners: ((pull: Pull) => void)[] = [];

function keyOf(hostname: string, id: string): string {
	return `${hostname}\u0000${id}`;
}

function of(hostname: string): Pull[] {
	return [...records.values()]
		.filter((pull) => pull.hostname === hostname)
		.sort((a, b) => a.startedAt.localeCompare(b.startedAt));
}

export const pulls = {
	running(hostname: string): Pull[] {
		return of(hostname).filter((pull) => pull.status === 'running');
	},
	failed(hostname: string): Pull[] {
		return of(hostname).filter((pull) => pull.status === 'failed');
	},
	has(hostname: string, pool: string, image: string): boolean {
		return of(hostname).some(
			(pull) => pull.status === 'running' && pull.pool === pool && pull.image === image
		);
	},
	listen(listener: (pull: Pull) => void): () => void {
		listeners = [...listeners, listener];
		return () => {
			listeners = listeners.filter((entry) => entry !== listener);
		};
	}
};

function finished(pull: Pull) {
	if (pull.status === 'success') {
		toast.success(`Pulled ${pull.image}`, { position: 'bottom-center' });
	} else if (pull.status === 'failed') {
		const problem = describeContainerError(pull.error);
		toast.error(`${pull.image} couldn’t be pulled`, {
			description: problem.detail || problem.title,
			position: 'bottom-center'
		});
	}
	for (const listener of listeners) listener(pull);
}

export function syncPulls(hostname: string, pool: string, list: ContainerImagePull[]) {
	const present = list.map((pull) => keyOf(hostname, pull.id));
	for (const [key, pull] of records) {
		if (pull.hostname !== hostname || pull.pool !== pool || present.includes(key)) continue;
		records.delete(key);
		if (!watched.delete(key)) continue;
		toast.warning(`${pull.image} stopped before it finished`, { position: 'bottom-center' });
		for (const listener of listeners) listener(pull);
	}
	for (const entry of list) {
		const key = keyOf(hostname, entry.id);
		const pull = { ...entry, hostname, key };
		records.set(key, pull);
		if (pull.status === 'running') watched.add(key);
		else if (watched.delete(key)) finished(pull);
	}
	if (pulls.running(hostname).length) follow(hostname);
}

function follow(hostname: string) {
	if (polling.has(hostname)) return;
	polling.add(hostname);
	const tick = async () => {
		const pools = [...new Set(pulls.running(hostname).map((pull) => pull.pool))];
		if (!pools.length) {
			polling.delete(hostname);
			return;
		}
		await Promise.all(
			pools.map(async (pool) => {
				const list = await getContainerImagePulls(pool, hostname).catch(() => null);
				if (list) syncPulls(hostname, pool, list);
			})
		);
		setTimeout(() => void tick(), 3000);
	};
	setTimeout(() => void tick(), 3000);
}

function outcomeOf(result: unknown): Outcome {
	if (!result) return { error: 'Sylve couldn’t be reached.', detail: '' };
	if (isAPIResponse(result)) {
		const problem = describeContainerError(result);
		return { error: problem.title, detail: problem.detail };
	}
	return { error: '', detail: '' };
}

export async function startPull(
	hostname: string,
	pool: string,
	image: string,
	os: string
): Promise<Outcome> {
	const result = await startContainerImagePull(pool, image, os, hostname).catch(() => null);
	if (!result || isAPIResponse(result)) return outcomeOf(result);
	const key = keyOf(hostname, result.id);
	records.set(key, { ...result, hostname, key });
	if (result.status === 'running') watched.add(key);
	follow(hostname);
	return outcomeOf(result);
}

export async function dismissPull(pull: Pull): Promise<Outcome> {
	const result = await dismissContainerImagePull(pull.pool, pull.id, pull.hostname).catch(
		() => null
	);
	const gone =
		result?.status === 'success' ||
		(isAPIResponse(result) && result.message === 'container_image_pull_not_found');
	if (!gone) return outcomeOf(result);
	records.delete(pull.key);
	watched.delete(pull.key);
	for (const listener of listeners) listener(pull);
	return { error: '', detail: '' };
}
