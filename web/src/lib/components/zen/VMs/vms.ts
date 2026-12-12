/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { actionVm, getVMsResult } from '$lib/api/vm/vm';
import { confirmGuestAction } from '$lib/stores/guest-actions.svelte';
import type { ClusterNode } from '$lib/types/cluster/cluster';
import type { APIResponse } from '$lib/types/common';
import { DomainState, type VM, type VMDomain } from '$lib/types/vm/vm';
import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
import { toast } from 'svelte-sonner';

export type VMsData = { zen: true; hostname: string; vms: VM[] | APIResponse };

export async function loadVMs(node: string): Promise<VMsData> {
	return { zen: true, hostname: node, vms: await asResult(getVMsResult({ hostname: node })) };
}

export type Tone = 'good' | 'idle' | 'bad' | 'off';
export type PowerAction = 'start' | 'shutdown' | 'reboot' | 'stop';

const PENDING: Record<string, { label: string; verb: string }> = {
	start: { label: 'Starting…', verb: 'starting' },
	stop: { label: 'Stopping…', verb: 'stopping' },
	shutdown: { label: 'Shutting Down…', verb: 'shutting down' },
	reboot: { label: 'Rebooting…', verb: 'rebooting' },
	migrate: { label: 'Migrating…', verb: 'migrating' }
};

const ON = [
	DomainState.DomainRunning,
	DomainState.DomainBlocked,
	DomainState.DomainPaused,
	DomainState.DomainShutdown,
	DomainState.DomainPmsuspended
];

export function isOn(vm: VM): boolean {
	return !vm.stateUnknown && !vm.orphaned && ON.includes(vm.state);
}

export function vcpus(vm: VM): number {
	return vm.cpuSockets * vm.cpuCores * vm.cpuThreads;
}

export function uptime(startedAt: string | null, now: number): string {
	const seconds = startedAt ? Math.floor((now - Date.parse(startedAt)) / 1000) : NaN;
	if (!Number.isFinite(seconds) || seconds < 0) return '';
	if (seconds < 60) return '<1m';
	const parts: string[] = [];
	let rest = seconds;
	for (const [unit, label] of [
		[86400, 'd'],
		[3600, 'h'],
		[60, 'm']
	] as const) {
		if (rest >= unit) {
			parts.push(`${Math.floor(rest / unit)}${label}`);
			rest %= unit;
		}
	}
	return parts.slice(0, 2).join(' ');
}

export function vmStatus(vm: VM, now: number): { label: string; tone: Tone } {
	if (vm.pendingAction) {
		const label =
			vm.pendingAction === 'shutdown' && vm.overrideRequested
				? 'Force Stopping…'
				: (PENDING[vm.pendingAction]?.label ?? 'Working…');
		return { label, tone: 'idle' };
	}
	if (vm.stateUnknown) return { label: 'State Unknown', tone: 'bad' };
	if (vm.orphaned) return { label: 'Missing From Libvirt', tone: 'bad' };
	switch (vm.state) {
		case DomainState.DomainRunning:
		case DomainState.DomainBlocked: {
			const up = uptime(vm.startedAt, now);
			return { label: up ? `Running · ${up}` : 'Running', tone: 'good' };
		}
		case DomainState.DomainPaused:
			return { label: 'Paused', tone: 'idle' };
		case DomainState.DomainShutdown:
			return { label: 'Shutting Down…', tone: 'idle' };
		case DomainState.DomainShutoff:
			return { label: 'Stopped', tone: 'off' };
		case DomainState.DomainCrashed:
			return { label: 'Crashed', tone: 'bad' };
		case DomainState.DomainPmsuspended:
			return { label: 'Suspended', tone: 'idle' };
		default:
			return { label: 'No State', tone: 'off' };
	}
}

function waiting(vm: VM): string {
	return `Wait until it finishes ${PENDING[vm.pendingAction]?.verb ?? 'its current action'}`;
}

export function powerBlock(vm: VM, action: PowerAction, canPower: boolean): string {
	if (!canPower) return 'You can’t power this VM on or off';
	if (vm.stateUnknown) return 'Libvirt isn’t reachable right now';
	if (vm.orphaned) return 'Its libvirt definition is missing. Re-register it first.';
	if (action === 'stop' && vm.pendingAction === 'shutdown' && !vm.overrideRequested) return '';
	if (vm.pendingAction) return waiting(vm);
	if (action === 'start') return isOn(vm) ? 'It’s already running' : '';
	if (!isOn(vm)) return 'It isn’t running';
	if (action === 'reboot' && vm.state === DomainState.DomainShutdown) return 'It’s shutting down';
	return '';
}

export function actionBlock(vm: VM, allowed: boolean, denied: string): string {
	if (!allowed) return denied;
	if (vm.stateUnknown) return 'Libvirt isn’t reachable right now';
	if (vm.orphaned) return 'Its libvirt definition is missing. Re-register it first.';
	if (vm.pendingAction) return waiting(vm);
	return '';
}

export function editBlock(vm: VM, allowed: boolean, denied = 'You can’t change this'): string {
	const block = actionBlock(vm, allowed, denied);
	if (block) return block;
	return vm.state !== DomainState.DomainShutoff ? 'Shut it down first' : '';
}

export function deleteBlock(vm: VM, canAllocate: boolean): string {
	if (!canAllocate) return 'You can’t delete this VM';
	if (vm.orphaned) return 'Its libvirt definition is missing. Remove the stale entry instead.';
	if (vm.pendingAction) return waiting(vm);
	if (isOn(vm)) return 'Shut it down first';
	return '';
}

export function orphanBlock(vm: VM, canAllocate: boolean): string {
	if (!canAllocate) return 'You can’t change this VM';
	if (vm.pendingAction) return waiting(vm);
	return '';
}

export function storageSummary(vm: VM): { disks: number; size: number; extras: string[] } {
	const disks = vm.storages.filter((storage) => storage.type === 'zvol' || storage.type === 'raw');
	const media = vm.storages.filter((storage) => storage.type === 'image').length;
	const folders = vm.storages.filter((storage) => storage.type === 'filesystem').length;
	const extras: string[] = [];
	if (media) extras.push(media === 1 ? '1 image' : `${media} images`);
	if (folders) extras.push(folders === 1 ? '1 shared folder' : `${folders} shared folders`);
	return {
		disks: disks.length,
		size: disks.reduce((total, disk) => total + (disk.size ?? 0), 0),
		extras
	};
}

export function networkLabels(vm: VM): { label: string; off: boolean }[] {
	return vm.networks.map((network) => ({
		label:
			network.switchType === 'slirp'
				? 'User Mode (SLIRP)'
				: (network.standardSwitch?.name ?? network.manualSwitch?.name ?? 'Missing Switch'),
		off: !network.enable
	}));
}

const MESSAGES: Record<string, string> = {
	vm_not_found: 'The VM no longer exists.',
	domain_state_not_shutoff: 'Shut it down first.',
	domain_not_shutoff: 'Shut it down first.',
	lifecycle_task_in_progress: 'Another action is already running on it.',
	vm_operation_in_progress: 'Another action is already running on it.',
	migration_in_progress: 'It’s being migrated.',
	replication_lease_not_owned: 'Another node owns this VM right now.',
	guest_identity_claim_conflict: 'Another node owns this VM right now.',
	guest_delete_requires_backup_jobs_removed: 'Remove its backup jobs first.',
	guest_delete_requires_replication_policy_removed: 'Remove its replication policy first.',
	replication_storage_topology_change_requires_policy_disabled:
		'Turn off its replication policy first.',
	vm_delete_dependency_not_ready: 'The cluster isn’t ready yet. Try again in a moment.',
	cluster_consensus_unavailable: 'The cluster isn’t ready yet. Try again in a moment.',
	guest_identity_cluster_formation_in_progress:
		'The cluster isn’t ready yet. Try again in a moment.',
	libvirt_connection_unavailable: 'Libvirt isn’t reachable right now.',
	libvirt_service_not_initialized: 'Libvirt isn’t reachable right now.',
	vm_not_orphaned: 'It already has a libvirt definition.',
	vm_orphan_check_unavailable: 'Sylve couldn’t check its libvirt definition. Try again.'
};

export const GUARDS = new Set([
	'guest_delete_requires_backup_jobs_removed',
	'guest_delete_requires_replication_policy_removed',
	'replication_storage_topology_change_requires_policy_disabled',
	'replication_lease_not_owned',
	'guest_identity_claim_conflict',
	'vm_operation_in_progress',
	'lifecycle_task_in_progress',
	'migration_in_progress',
	'vm_not_found'
]);

export function vmCode(response: Pick<APIResponse, 'message'>): string {
	return typeof response.message === 'string' ? response.message.split(':')[0].trim() : '';
}

export function requestError(response: APIResponse, fallback: string): string {
	return MESSAGES[vmCode(response)] ?? fallback;
}

const DOMAIN_STATES: Record<string, DomainState> = {
	'no state': DomainState.DomainNostate,
	running: DomainState.DomainRunning,
	blocked: DomainState.DomainBlocked,
	paused: DomainState.DomainPaused,
	shutdown: DomainState.DomainShutdown,
	shutoff: DomainState.DomainShutoff,
	crashed: DomainState.DomainCrashed,
	pmsuspended: DomainState.DomainPmsuspended
};

export function withDomain(vm: VM, domain: VMDomain | null, unreachable: boolean): VM {
	if (unreachable) {
		return { ...vm, state: DomainState.DomainNostate, stateUnknown: true, orphaned: false };
	}
	if (!domain) return vm;
	const status = domain.status.toLowerCase();
	return {
		...vm,
		state: DOMAIN_STATES[status] ?? DomainState.DomainNostate,
		stateUnknown: false,
		orphaned: status === 'orphan',
		pendingAction: domain.pendingAction,
		overrideRequested: domain.overrideRequested,
		usage: status === 'running' ? vm.usage : null
	};
}

const PROMPT = {
	start: 'start',
	shutdown: 'shutdown',
	reboot: 'reboot',
	stop: 'force-stop'
} as const;
const STARTED: Record<PowerAction, string> = {
	start: 'Starting',
	shutdown: 'Shutting down',
	reboot: 'Rebooting',
	stop: 'Force stopping'
};
const FAILED: Record<PowerAction, string> = {
	start: 'started',
	shutdown: 'shut down',
	reboot: 'rebooted',
	stop: 'force stopped'
};

export function confirmPower(vm: VM, action: PowerAction, hostname: string): Promise<boolean> {
	return confirmGuestAction({
		guestType: 'vm',
		guestId: vm.rid,
		name: vm.name,
		hostname,
		action: PROMPT[action]
	});
}

export async function sendPower(vm: VM, action: PowerAction, hostname: string): Promise<void> {
	const fallback = `${vm.name} couldn’t be ${FAILED[action]}.`;
	try {
		const result = await actionVm(vm.rid, action, hostname);
		if (isAPIResponse(result)) {
			toast.error(requestError(result, fallback), { position: 'bottom-center' });
		} else if (result.outcome === 'force_stop_requested') {
			toast.warning(`${vm.name} is being forced off`, { position: 'bottom-center' });
		} else {
			toast.success(`${STARTED[action]} ${vm.name}`, { position: 'bottom-center' });
		}
	} catch (error) {
		if (!isRequestCancellation(error)) toast.error(fallback, { position: 'bottom-center' });
	}
}

export function sourceNode(nodes: ClusterNode[], hostname: string, rid: number): string {
	const owner = nodes.find((node) => node.guestIDs?.includes(rid));
	if (owner) return owner.nodeUUID;
	return (
		nodes.find((node) => node.hostname.toLowerCase() === hostname.toLowerCase())?.nodeUUID ?? ''
	);
}

export function migrateBlock(
	vm: VM,
	nodes: ClusterNode[],
	hostname: string,
	canMigrate: boolean,
	clustered: boolean | null
): string {
	if (clustered === false) return 'This node isn’t in a cluster';
	if (!canMigrate) return 'You can’t migrate this VM';
	const source = sourceNode(nodes, hostname, vm.rid);
	const targets = nodes.filter(
		(node) =>
			node.nodeUUID &&
			node.status === 'online' &&
			node.nodeUUID !== source &&
			node.hostname.toLowerCase() !== hostname.toLowerCase()
	);
	if (!targets.length) return 'No other node in the cluster is online';
	if (vm.orphaned) return 'Its libvirt definition is missing. Re-register it first.';
	if (vm.stateUnknown) return 'Libvirt isn’t reachable right now';
	if (vm.pendingAction) return waiting(vm);
	return '';
}
