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
import { containerAction, getContainer, getContainers } from '$lib/api/container/container';
import { getActiveLifecycleTasks } from '$lib/api/task/lifecycle';
import { confirmGuestAction } from '$lib/stores/guest-actions.svelte';
import type { ClusterNode } from '$lib/types/cluster/cluster';
import type { APIResponse } from '$lib/types/common';
import type {
	ContainerAction,
	ContainerDetail,
	ContainerListItem
} from '$lib/types/container/container';
import { describeContainerError } from '$lib/utils/container/errors';
import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
import { toast } from 'svelte-sonner';
import { uptime, type Tone } from '../VMs/vms';
import { rememberContainer } from './Container/cache';

export type ContainersData = {
	zen: true;
	hostname: string;
	containers: ContainerListItem[] | APIResponse;
};

export type Live = {
	pending: string;
	cpu: number | null;
	memory: number | null;
	ips: string[];
	startedAt: string;
};

export type Item = ContainerListItem;

export type Entry =
	| { kind: 'container'; id: string; container: Item; children?: undefined }
	| {
			kind: 'stack';
			id: string;
			stack: string;
			title: string;
			members: Item[];
			children: Entry[];
	  };

export async function loadContainers(node: string): Promise<ContainersData> {
	return {
		zen: true,
		hostname: node,
		containers: await asResult(getContainers(node))
	};
}

export async function liveStates(
	hostname: string,
	containers: Item[],
	signal: AbortSignal
): Promise<Map<number, Live>> {
	const tasks = await getActiveLifecycleTasks('container', undefined, hostname, signal).catch(
		() => null
	);
	const pending = new Map<number, string>();
	if (Array.isArray(tasks)) {
		for (const task of tasks) pending.set(task.guestId, task.action);
	}
	const states = new Map<number, Live>();
	for (const container of containers) {
		states.set(container.ocId, {
			pending: pending.get(container.ocId) ?? '',
			cpu: null,
			memory: null,
			ips: [],
			startedAt: ''
		});
	}
	await Promise.all(
		containers
			.filter((container) => container.state === 'running')
			.map(async (container) => {
				const result = await getContainer(container.ocId, { hostname, signal }).catch(() => null);
				const live = states.get(container.ocId);
				if (!live || !result || isAPIResponse(result)) return;
				live.cpu = result.cpuUsage;
				live.memory = result.memoryUsage;
				live.ips = result.runtime?.ips ?? [];
				live.startedAt = result.runtime?.startedAt ?? '';
				rememberContainer(hostname, result, live.pending);
			})
	);
	return states;
}

export function entries(containers: Item[]): Entry[] {
	const stacks = new Map<string, Item[]>();
	const list: Entry[] = [];
	for (const container of containers) {
		if (!container.stack) {
			list.push({ kind: 'container', id: String(container.ocId), container });
			continue;
		}
		const members = stacks.get(container.stack);
		if (members) members.push(container);
		else stacks.set(container.stack, [container]);
	}
	for (const [stack, members] of stacks) {
		const sorted = [...members].sort((a, b) => a.ocId - b.ocId);
		list.push({
			kind: 'stack',
			id: `stack:${stack}`,
			stack,
			title: sorted.find((member) => member.stackTitle)?.stackTitle || stack,
			members: sorted,
			children: sorted.map((container) => ({
				kind: 'container',
				id: String(container.ocId),
				container
			}))
		});
	}
	return list;
}

const PENDING: Record<string, { label: string; verb: string }> = {
	start: { label: 'Starting…', verb: 'starting' },
	stop: { label: 'Stopping…', verb: 'stopping' },
	restart: { label: 'Restarting…', verb: 'restarting' },
	kill: { label: 'Killing…', verb: 'being killed' },
	create: { label: 'Creating…', verb: 'being created' },
	'create-stack': { label: 'Creating…', verb: 'being created' },
	update: { label: 'Applying Changes…', verb: 'applying its changes' },
	upgrade: { label: 'Updating…', verb: 'updating' },
	'upgrade-stack': { label: 'Updating Stack…', verb: 'updating its stack' },
	delete: { label: 'Deleting…', verb: 'being deleted' },
	snapshot: { label: 'Taking Snapshot…', verb: 'taking a snapshot' },
	rollback: { label: 'Rolling Back…', verb: 'rolling back' },
	'delete-snapshot': { label: 'Deleting Snapshot…', verb: 'deleting a snapshot' },
	migrate: { label: 'Migrating…', verb: 'migrating' }
};

export function isRunning(container: Item): boolean {
	return container.state === 'running';
}

export function pendingLabel(action: string): string {
	return PENDING[action]?.label ?? 'Working…';
}

export function containerStatus(container: Item, live: Live | undefined, now: number) {
	if (live?.pending) return { label: pendingLabel(live.pending), tone: 'idle' as Tone };
	if (container.state === 'creating') return { label: 'Creating…', tone: 'idle' as Tone };
	if (isRunning(container)) {
		const up = uptime(live?.startedAt || null, now);
		return { label: up ? `Running · ${up}` : 'Running', tone: 'good' as Tone };
	}
	return { label: 'Stopped', tone: 'off' as Tone };
}

export function stackStatus(members: Item[], live: Map<number, Live>) {
	const pending = members.map((member) => live.get(member.ocId)?.pending).find(Boolean);
	if (pending) return { label: pendingLabel(pending), tone: 'idle' as Tone };
	if (members.some((member) => member.state === 'creating')) {
		return { label: 'Creating…', tone: 'idle' as Tone };
	}
	const running = members.filter(isRunning).length;
	if (running === members.length) {
		return { label: `All ${members.length} running`, tone: 'good' as Tone };
	}
	if (running === 0) return { label: `All ${members.length} stopped`, tone: 'off' as Tone };
	return { label: `${running} of ${members.length} running`, tone: 'idle' as Tone };
}

function waiting(live: Live): string {
	return `Wait until it finishes ${PENDING[live.pending]?.verb ?? 'its current action'}`;
}

function busyBlock(container: Item, live: Live | undefined): string {
	if (live?.pending) return waiting(live);
	if (container.state === 'creating') return 'It’s still being created';
	return '';
}

export function powerBlock(
	container: Item,
	live: Live | undefined,
	action: 'start' | 'stop' | 'restart' | 'kill',
	canPower: boolean
): string {
	if (!canPower) return 'You can’t start or stop this container';
	const busy = busyBlock(container, live);
	if (busy) return busy;
	if (action === 'start') return isRunning(container) ? 'It’s already running' : '';
	return isRunning(container) ? '' : 'It isn’t running';
}

export function updateBlock(container: Item, live: Live | undefined, canPower: boolean): string {
	if (!canPower) return 'You can’t update this container';
	const busy = busyBlock(container, live);
	if (busy) return busy;
	return container.updateDigest ? '' : 'It already runs the newest image';
}

export function editBlock(container: Item, live: Live | undefined, canEdit: boolean): string {
	if (!canEdit) return 'You can’t change this container';
	return busyBlock(container, live);
}

export function itemOf(detail: ContainerDetail): Item {
	const state = detail.creationPending
		? 'creating'
		: detail.runtime?.state === 'running'
			? 'running'
			: 'stopped';
	return { ...detail, state };
}

export function liveOf(detail: ContainerDetail, pending: string): Live {
	return {
		pending,
		cpu: detail.cpuUsage,
		memory: detail.memoryUsage,
		ips: detail.runtime?.ips ?? [],
		startedAt: detail.runtime?.startedAt ?? ''
	};
}

export function deleteBlock(container: Item, live: Live | undefined, canAllocate: boolean): string {
	if (!canAllocate) return 'You can’t delete this container';
	return busyBlock(container, live);
}

function stackBusy(members: Item[], live: Map<number, Live>): string {
	if (members.some((member) => live.get(member.ocId)?.pending || member.state === 'creating')) {
		return 'Wait until its containers finish their current actions';
	}
	return '';
}

export function stackPowerBlock(
	members: Item[],
	live: Map<number, Live>,
	action: 'start' | 'stop',
	canPower: boolean
): string {
	if (!canPower) return 'You can’t start or stop all of its containers';
	const busy = stackBusy(members, live);
	if (busy) return busy;
	if (action === 'start') {
		return members.some((member) => !isRunning(member)) ? '' : 'They’re all running';
	}
	return members.some(isRunning) ? '' : 'None of them are running';
}

export function stackUpdateBlock(
	members: Item[],
	live: Map<number, Live>,
	canPower: boolean
): string {
	if (!canPower) return 'You can’t update all of its containers';
	const busy = stackBusy(members, live);
	if (busy) return busy;
	return members.some((member) => member.updateDigest)
		? ''
		: 'Its containers already run the newest images';
}

export function stackDeleteBlock(
	members: Item[],
	live: Map<number, Live>,
	canAllocate: boolean
): string {
	if (!canAllocate) return 'You can’t delete all of its containers';
	return stackBusy(members, live);
}

function migrationBlock(nodes: ClusterNode[], hostname: string, clustered: boolean | null): string {
	if (clustered === false) return 'This node isn’t in a cluster';
	const target = nodes.some(
		(node) =>
			node.nodeUUID &&
			node.status === 'online' &&
			node.hostname.toLowerCase() !== hostname.toLowerCase()
	);
	return target ? '' : 'No other node in the cluster is online';
}

export function migrateBlock(
	container: Item,
	live: Live | undefined,
	nodes: ClusterNode[],
	hostname: string,
	canMigrate: boolean,
	clustered: boolean | null
): string {
	if (!canMigrate) return 'You can’t migrate this container';
	return migrationBlock(nodes, hostname, clustered) || busyBlock(container, live);
}

export function stackMigrateBlock(
	members: Item[],
	live: Map<number, Live>,
	nodes: ClusterNode[],
	hostname: string,
	canMigrate: boolean,
	clustered: boolean | null
): string {
	if (!canMigrate) return 'You can’t migrate all of its containers';
	return migrationBlock(nodes, hostname, clustered) || stackBusy(members, live);
}

export function webUrl(container: Item, live: Live | undefined, hostname: string): string {
	if (!isRunning(container) || !container.webPort) return '';
	const scheme = container.webHttps ? 'https' : 'http';
	const host = hostname === storage.localHostname ? location.hostname : hostname;
	if (!container.network) return `${scheme}://${host}:${container.webPort}`;
	if (container.network.switchId) {
		const ip = (live?.ips[0] || container.ip).split('/')[0];
		return ip ? `${scheme}://${ip}:${container.webPort}` : '';
	}
	const port = container.ports.find(
		(entry) => entry.containerPort === container.webPort && entry.protocol === 'tcp'
	);
	if (!port) return '';
	const address = port.hostIp && port.hostIp !== '0.0.0.0' ? port.hostIp : host;
	return `${scheme}://${address}:${port.hostPort}`;
}

export function webBlock(container: Item, live: Live | undefined, hostname: string): string {
	if (!container.webPort) return 'It has no web interface';
	if (!isRunning(container)) return 'It isn’t running';
	return webUrl(container, live, hostname) ? '' : 'Its web port isn’t reachable from outside';
}

export function networkLabel(container: Item): string {
	if (!container.network) return 'Host Network';
	return container.network.name === 'default' ? 'Default' : container.network.name;
}

export function imageParts(image: string): { name: string; registry: string } {
	const slash = image.lastIndexOf('/');
	if (slash < 0) return { name: image, registry: '' };
	return { name: image.slice(slash + 1), registry: image.slice(0, slash) };
}

const STARTED: Record<ContainerAction, string> = {
	start: 'Starting',
	stop: 'Stopping',
	restart: 'Restarting',
	kill: 'Killing',
	upgrade: 'Updating',
	'upgrade-stack': 'Updating'
};

export function confirmAction(
	ocId: number,
	name: string,
	action: ContainerAction,
	hostname: string
): Promise<boolean> {
	return confirmGuestAction({
		guestType: 'container',
		guestId: ocId,
		name,
		hostname,
		action: action === 'upgrade' || action === 'upgrade-stack' ? 'update' : action
	});
}

export function toastProblem(fallback: string, response?: string | APIResponse) {
	const problem = response ? describeContainerError(response) : null;
	toast.error(problem?.title || fallback, {
		description: problem?.detail || undefined,
		position: 'bottom-center'
	});
}

export async function sendAction(
	ocId: number,
	name: string,
	action: ContainerAction,
	hostname: string,
	quiet = false
): Promise<boolean> {
	const fallback = `${name} couldn’t be ${action === 'kill' ? 'killed' : 'changed'}.`;
	try {
		const result = await containerAction(ocId, action, hostname);
		if (isAPIResponse(result)) {
			toastProblem(fallback, result);
			return false;
		}
		if (!quiet) toast.success(`${STARTED[action]} ${name}`, { position: 'bottom-center' });
		return true;
	} catch (error) {
		if (!isRequestCancellation(error)) toastProblem(fallback);
		return false;
	}
}

export type UsedBy = { key: string; label: string; href: string | null; count: number };

export function usedBy(list: Item[], hostname: string): UsedBy[] {
	const users: UsedBy[] = [];
	for (const container of list) {
		if (container.stack) {
			const key = `stack:${container.stack}`;
			const stack = users.find((user) => user.key === key);
			if (stack) stack.count++;
			else
				users.push({ key, label: container.stackTitle || container.stack, href: null, count: 1 });
			continue;
		}
		users.push({
			key: `container:${container.ocId}`,
			label: container.title || container.name,
			href: `/${hostname}/container/${container.ocId}/summary`,
			count: 1
		});
	}
	return users.sort((a, b) => a.label.localeCompare(b.label));
}

export function usedByReason(users: UsedBy[], noun: string): string {
	const total = users.reduce((sum, user) => sum + user.count, 0);
	if (!total) return '';
	if (users.length === 1 && !users[0].href) return `The ${users[0].label} stack uses this ${noun}`;
	if (total === 1) return `${users[0].label} uses this ${noun}`;
	return `${total} containers use this ${noun}`;
}
