/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getJailsResult, getJailState, getSimpleJails, jailAction } from '$lib/api/jail/jail';
import { getActiveLifecycleTasks } from '$lib/api/task/lifecycle';
import { confirmGuestAction } from '$lib/stores/guest-actions.svelte';
import type { APIResponse } from '$lib/types/common';
import type { Jail, JailLifecycleAction } from '$lib/types/jail/jail';
import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
import { toast } from 'svelte-sonner';
import { uptime, type Tone } from '../VMs/vms';

export type JailsData = { zen: true; hostname: string; jails: Jail[] | APIResponse };

export type Live = {
	state: 'ACTIVE' | 'INACTIVE' | 'UNKNOWN';
	pending: string;
	pcpu: number | null;
	memory: number | null;
};

export async function loadJails(node: string): Promise<JailsData> {
	return { zen: true, hostname: node, jails: await asResult(getJailsResult({ hostname: node })) };
}

export async function liveStates(
	hostname: string,
	signal: AbortSignal
): Promise<Map<number, Live> | null> {
	const [simple, tasks] = await Promise.all([
		getSimpleJails(hostname).catch(() => null),
		getActiveLifecycleTasks('jail', undefined, hostname, signal).catch(() => null)
	]);
	if (!Array.isArray(simple)) return null;
	const pending = new Map<number, string>();
	if (Array.isArray(tasks)) {
		for (const task of tasks) pending.set(task.guestId, task.action);
	}
	const states = new Map<number, Live>();
	for (const jail of simple) {
		const state = jail.state === 'ACTIVE' || jail.state === 'INACTIVE' ? jail.state : 'UNKNOWN';
		states.set(jail.ctId, {
			state,
			pending: pending.get(jail.ctId) ?? '',
			pcpu: null,
			memory: null
		});
	}
	await Promise.all(
		[...states.entries()]
			.filter(([, live]) => live.state === 'ACTIVE')
			.map(async ([ctId, live]) => {
				const result = await getJailState(ctId, { hostname, signal }).catch(() => null);
				if (result && !isAPIResponse(result)) {
					live.pcpu = result.pcpu;
					live.memory = result.memory;
					if (result.pendingAction) live.pending = result.pendingAction;
				}
			})
	);
	return states;
}

const PENDING: Record<string, { label: string; verb: string }> = {
	start: { label: 'Starting…', verb: 'starting' },
	stop: { label: 'Stopping…', verb: 'stopping' },
	restart: { label: 'Restarting…', verb: 'restarting' },
	create: { label: 'Creating…', verb: 'being created' },
	migrate: { label: 'Migrating…', verb: 'migrating' }
};

export function isRunning(live: Live | undefined): boolean {
	return live?.state === 'ACTIVE';
}

export function jailStatus(jail: Jail, live: Live | undefined, now: number) {
	if (live?.pending) {
		return { label: PENDING[live.pending]?.label ?? 'Working…', tone: 'idle' as Tone };
	}
	if (!live || live.state === 'UNKNOWN') return { label: 'State Unknown', tone: 'bad' as Tone };
	if (live.state === 'ACTIVE') {
		const up = uptime(jail.startedAt, now);
		return { label: up ? `Running · ${up}` : 'Running', tone: 'good' as Tone };
	}
	return { label: 'Stopped', tone: 'off' as Tone };
}

function waiting(live: Live): string {
	return `Wait until it finishes ${PENDING[live.pending]?.verb ?? 'its current action'}`;
}

export function powerBlock(
	live: Live | undefined,
	action: JailLifecycleAction,
	canPower: boolean
): string {
	if (!canPower) return 'You can’t start or stop this jail';
	if (!live || live.state === 'UNKNOWN') return 'Its state is unknown right now';
	if (live.pending) return waiting(live);
	if (action === 'start') return live.state === 'ACTIVE' ? 'It’s already running' : '';
	return live.state === 'ACTIVE' ? '' : 'It isn’t running';
}

export function deleteBlock(live: Live | undefined, canAllocate: boolean): string {
	if (!canAllocate) return 'You can’t delete this jail';
	if (live?.pending) return waiting(live);
	return '';
}

const MESSAGES: Record<string, string> = {
	jail_not_found: 'The jail no longer exists.',
	lifecycle_task_in_progress: 'Another action is already running on it.',
	migration_in_progress: 'It’s being migrated.',
	replication_lease_not_owned: 'Another node owns this jail right now.',
	guest_identity_claim_conflict: 'Another node owns this jail right now.',
	guest_delete_requires_backup_jobs_removed: 'Remove its backup jobs first.',
	guest_delete_requires_replication_policy_removed: 'Remove its replication policy first.',
	replication_storage_topology_change_requires_policy_disabled:
		'Turn off its replication policy first.',
	jail_delete_state_conflict: 'It couldn’t be stopped before deleting. Try again.',
	cluster_consensus_unavailable: 'The cluster isn’t ready yet. Try again in a moment.',
	guest_identity_cluster_formation_in_progress:
		'The cluster isn’t ready yet. Try again in a moment.'
};

export function jailError(response: Pick<APIResponse, 'message' | 'error'>, fallback: string) {
	const code = typeof response.message === 'string' ? response.message.trim() : '';
	return MESSAGES[code] ?? fallback;
}

const PROMPT: Record<JailLifecycleAction, 'start' | 'stop' | 'restart'> = {
	start: 'start',
	stop: 'stop',
	restart: 'restart'
};

const STARTED: Record<JailLifecycleAction, string> = {
	start: 'Starting',
	stop: 'Stopping',
	restart: 'Restarting'
};

const FAILED: Record<JailLifecycleAction, string> = {
	start: 'started',
	stop: 'stopped',
	restart: 'restarted'
};

export function confirmPower(
	jail: Jail,
	action: JailLifecycleAction,
	hostname: string
): Promise<boolean> {
	return confirmGuestAction({
		guestType: 'jail',
		guestId: jail.ctId,
		name: jail.name,
		hostname,
		action: PROMPT[action]
	});
}

export async function sendPower(
	jail: Jail,
	action: JailLifecycleAction,
	hostname: string
): Promise<void> {
	const fallback = `${jail.name} couldn’t be ${FAILED[action]}.`;
	try {
		const result = await jailAction(jail.ctId, action, hostname);
		if (isAPIResponse(result)) {
			toast.error(jailError(result, fallback), { position: 'bottom-center' });
		} else {
			toast.success(`${STARTED[action]} ${jail.name}`, { position: 'bottom-center' });
		}
	} catch (error) {
		if (!isRequestCancellation(error)) toast.error(fallback, { position: 'bottom-center' });
	}
}

export function networkLabels(jail: Jail): string[] {
	const labels = jail.networks.map((network) => {
		if (network.switchType === 'host_interface') return network.hostInterface || 'Host Interface';
		return network.standardSwitch?.name ?? network.manualSwitch?.name ?? 'Missing Switch';
	});
	if (jail.inheritIPv4 || jail.inheritIPv6) {
		const families = [jail.inheritIPv4 ? 'IPv4' : '', jail.inheritIPv6 ? 'IPv6' : '']
			.filter(Boolean)
			.join(', ');
		labels.push(`Host Network (${families})`);
	}
	return labels;
}

export function rootPool(jail: Jail): string {
	return jail.storages.find((storage) => storage.isBase)?.pool ?? jail.storages[0]?.pool ?? '';
}

export const TYPES: Record<string, string> = { freebsd: 'FreeBSD', linux: 'Linux' };
