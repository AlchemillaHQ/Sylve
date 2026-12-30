/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { goto, replaceState } from '$app/navigation';
import { resolve } from '$app/paths';
import { page } from '$app/state';
import { languageArr, storage } from '$lib';
import { getNodesResult } from '$lib/api/cluster/cluster';
import { scheduleLeftPanelReload } from '$lib/api/events';
import { failoverReplicationPolicy, listReplicationPolicies } from '$lib/api/cluster/replication';
import { migrateJail, migrateVM, validateMigration } from '$lib/api/migration';
import {
	cancelPowerOperation,
	exitMaintenance,
	forceStopPowerOperation,
	getPowerOperation,
	getPowerHistory,
	getPowerStatus,
	preflightPower,
	resumePowerOperation,
	startPowerGuests,
	startPowerOperation
} from '$lib/api/system/power';
import { getLifecycleTask } from '$lib/api/task/lifecycle';
import { connection, planRestart } from '$lib/stores/api.svelte';
import { allowed, nodePath } from '$lib/stores/permissions.svelte';
import type { ClusterNode } from '$lib/types/cluster/cluster';
import {
	PowerBlockedDataSchema,
	type NodeMaintenance,
	type PowerAction,
	type PowerBlocker,
	type PowerDecision,
	type PowerGuestPlacement,
	type PowerGuestPlan,
	type PowerGuestType,
	type PowerMoveBack,
	type PowerOperation,
	type PowerOperationGuest,
	type PowerOperationSummary,
	type PowerPlannedGuest,
	type PowerPreflight,
	type PowerRCScriptState,
	type PowerStartRequest,
	type PowerStartedGuest,
	type PowerStatus,
	type PowerWarning
} from '$lib/types/system/power';
import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
import { formatMigrationReason, formatMigrationReasons } from '$lib/utils/migration-messages';
import { fillMissingPools } from '$lib/utils/migration-pools';
import { useInterval, watch as watchValue } from 'runed';
import { onMount } from 'svelte';
import { toast } from 'svelte-sonner';
import { format, parseISO } from 'date-fns';

export const powerDialogs = $state({
	confirm: null as { node: string; action: PowerAction } | null,
	operation: null as { node: string; id: number } | null
});

const powerSignal = $state({ pulse: 0 });

function refreshNodeViews() {
	powerSignal.pulse++;
	scheduleLeftPanelReload();
}

const PARAM = 'power';

function readPowerParam(url: URL): { node: string; id: number } | null {
	const value = url.searchParams.get(PARAM) ?? '';
	const at = value.lastIndexOf(':');
	const id = Number(value.slice(at + 1));
	if (at <= 0 || !Number.isSafeInteger(id) || id <= 0) return null;
	return { node: value.slice(0, at), id };
}

function writePowerParam(target: { node: string; id: number } | null) {
	const url = new URL(window.location.href);
	if (target) url.searchParams.set(PARAM, `${target.node}:${target.id}`);
	else url.searchParams.delete(PARAM);
	if (url.href === window.location.href) return;
	// eslint-disable-next-line svelte/no-navigation-without-resolve
	replaceState(url, page.state);
}

export function openPowerConfirm(node: string, action: PowerAction) {
	powerDialogs.confirm = { node, action };
}

export function openPowerOperation(node: string, id: number) {
	powerDialogs.confirm = null;
	powerDialogs.operation = { node, id };
	writePowerParam({ node, id });
}

export function openPowerHistory(node: string) {
	void goto(resolve('/[node]/system/power', { node }));
}

export function closePowerConfirm() {
	powerDialogs.confirm = null;
}

export function closePowerOperation() {
	powerDialogs.operation = null;
	writePowerParam(null);
}

export function dismissPowerDialogs() {
	powerDialogs.confirm = null;
	powerDialogs.operation = null;
}

export const POWER_HOOK_COMMAND = 'sylve host install-hook';

export function powerScriptNeedsHook(state: PowerRCScriptState | undefined): boolean {
	return state === 'modified' || state === 'outdated';
}

export function powerScriptNotice(state: PowerRCScriptState | undefined): string {
	switch (state) {
		case 'package':
			return 'Shutting down from the host’s shell (shutdown -r now, poweroff) won’t stop guests first. Upgrade the sylve package to fix this.';
		case 'modified':
		case 'outdated':
			return 'Shutting down from the host’s shell (shutdown -r now, poweroff) won’t stop guests first, because the rc.d script is out of date. To fix it, run this on the host:';
		default:
			return '';
	}
}

export function restorePowerOperation() {
	const target = readPowerParam(page.url);
	if (target && !powerDialogs.operation) powerDialogs.operation = target;
}

export function canManagePower(node: string): boolean {
	// @wc-ignore
	return allowed('Sys.PowerMgmt', nodePath(node));
}

export function canReadPower(node: string): boolean {
	// @wc-ignore
	return allowed('Sys.Audit', nodePath(node));
}

export function isActivePower(op: Pick<PowerOperationSummary, 'status'> | null | undefined) {
	return op?.status === 'running' || op?.status === 'needs_attention';
}

// @wc-ignore
const UNREACHABLE = [
	'Request failed',
	'Invalid response format',
	'Invalid response data',
	'node_unreachable',
	'node_unavailable'
];

function powerUnreachable(message: string | undefined): boolean {
	return UNREACHABLE.includes(message ?? '');
}

function powerCode(value: string): string {
	return value.split(':', 1)[0].trim();
}

function powerDetail(value: string): string {
	const at = value.indexOf(':');
	return at < 0 ? '' : value.slice(at + 1).trim();
}

export function powerReason(value: string | undefined, fallback = ''): string {
	if (!value || powerUnreachable(value)) return fallback;
	const detail = powerDetail(value);
	switch (powerCode(value)) {
		case 'power_operation_blocked':
			return 'Something on this node has to finish first. See the list below.';
		case 'power_operation_in_progress':
			return 'Another reboot or shutdown is already running on this node.';
		case 'power_unsupported_jailed':
		case 'sylve_jailed':
			return 'Sylve runs inside a jail here, so it can’t reboot or shut down the host.';
		case 'power_operation_not_active':
			return 'This operation has already finished.';
		case 'power_operation_not_draining':
			return 'Force Stop works only while guests are being stopped.';
		case 'power_operation_not_cancellable':
			return 'It’s too late to cancel: the host is already going down.';
		case 'power_operation_no_decision_pending':
			return 'This operation isn’t waiting for a decision anymore.';
		case 'power_operation_still_running':
			return 'Wait for the operation to finish first.';
		case 'power_operation_not_found':
			return 'This operation no longer exists.';
		case 'invalid_power_action':
		case 'invalid_power_decision':
		case 'invalid_power_operation_id':
			return 'The request was invalid. Refresh and try again.';
		case 'aborted_after_stop_failure':
			return 'Stopped because a guest couldn’t be shut down. The host was left running.';
		case 'guests_still_running':
			return detail
				? `These guests were still running, so the host was left running: ${detail}.`
				: 'Some guests were still running, so the host was left running.';
		case 'host_command_failed':
			return detail ? `The host refused the command: ${detail}` : 'The host refused the command.';
		case 'permission_denied':
			return 'You don’t have permission to do this.';
		case 'interrupted':
			return 'Sylve restarted while this guest was stopping.';
		case 'cancelled_while_moving':
			return 'Cancelled while it was moving. The move may still finish.';
		case 'host_shutting_down':
			return 'The host started shutting down before it could be moved.';
		case 'no_stop_result':
			return 'Sylve didn’t get a result for this guest.';
		case 'lifecycle_service_unavailable':
			return 'Guests can’t be started right now. Try again shortly.';
		case 'node_power_operation_active':
			return 'The node is rebooting or shutting down.';
		case 'node_not_found':
		case 'cluster_node_not_found':
			return 'This node isn’t part of the cluster anymore.';
		case 'maintenance_requires_cluster':
			return 'Maintenance is only for nodes in a cluster.';
		case 'cluster_protocol_outdated':
			return 'A cluster member runs an older Sylve without maintenance support. Upgrade it first.';
		case 'node_already_in_maintenance':
			return 'This node is already in maintenance.';
		case 'node_not_in_maintenance':
			return 'This node isn’t in maintenance anymore.';
		case 'node_in_maintenance':
			return 'This node is in maintenance, so guests can’t be started on it.';
		case 'maintenance_reason_too_long':
			return 'The reason is too long. Keep it under 512 characters.';
		case 'maintenance_exit_node_online':
			return 'This node is online, so take it out of maintenance on the node itself.';
		case 'maintenance_exit_not_permitted':
		case 'power_migration_not_permitted':
			return 'You don’t have permission to do this.';
		case 'invalid_power_guest_plan':
			return 'The plan for a guest changed while you were choosing. Check it and try again.';
		case 'maintenance_enter_failed':
			return detail
				? `The cluster didn’t accept the maintenance mark: ${detail}`
				: 'The cluster didn’t accept the maintenance mark.';
		case 'maintenance_activate_failed':
			return 'Every guest was moved or stopped, but the cluster didn’t record the node as in maintenance.';
		case 'no_handoff_target':
			return 'No other node can take this guest right now.';
		case 'handoff_not_started':
			return 'The cluster leader didn’t start the hand-off.';
		case 'handoff_timed_out':
			return 'The hand-off took too long.';
		case 'handoff_interrupted':
			return 'Sylve stopped waiting for the hand-off.';
		case 'handoff_rolled_back':
			return detail
				? `The hand-off was rolled back, so the guest stays here: ${detail}`
				: 'The hand-off was rolled back, so the guest stays here.';
		case 'handoff_failed':
			return 'The hand-off failed.';
		case 'migration_not_allowed':
			return detail ? `It can’t be migrated: ${detail}` : 'It can’t be migrated.';
		case 'migration_timed_out':
			return 'The migration took too long.';
		case 'migration_interrupted':
			return 'Sylve stopped waiting for the migration.';
		case 'replication_policy_not_found':
			return 'Its replication policy no longer exists.';
		case 'target_node_in_maintenance':
			return 'The node it would move to is in maintenance.';
		case 'replication_target_node_offline':
			return 'The node it would move to is offline.';
		case 'ssh_connection_failed':
			return 'Sylve couldn’t connect to the node it would move to.';
		case 'transition_already_running':
		case 'replication_policy_transition_in_progress':
			return 'Another move of this guest is already running.';
		case 'no_healthy_target_nodes':
			return 'No other node can take this guest right now.';
		case 'quorum_lost':
			return 'The cluster has no quorum right now.';
		case 'not_leader':
			return 'The cluster leader changed. Retry in a few seconds.';
		default:
			return value;
	}
}

export function powerMaintenanceDetail(entry: NodeMaintenance): string {
	const since = format(parseISO(entry.requestedAt), 'MMM d, HH:mm');
	const by = entry.requestedBy;
	let text: string;
	if (entry.state === 'entering') {
		text = by ? `Entering since ${since} by ${by}` : `Entering since ${since}`;
	} else {
		text = by ? `Since ${since} by ${by}` : `Since ${since}`;
	}
	return entry.reason ? [text, entry.reason].join(': ') : text;
}

export function powerExitBlock(
	node: string,
	online: boolean,
	maintenance: NodeMaintenance | null | undefined
): string {
	const local = storage.localHostname ?? '';
	if (!canManagePower(node) || (!online && !canManagePower(local))) {
		return 'You don’t have permission to manage this node’s power';
	}
	if (online && maintenance?.state === 'entering') {
		return 'Wait until it finishes entering maintenance';
	}
	return '';
}

function guestRef(guestType: string, guestId: number): string {
	return [powerGuestTypeLabel(guestType), guestId].join(' ');
}

export function powerBlockerText(blocker: PowerBlocker): string {
	const guest = blocker.guestId ? guestRef(blocker.guestType, blocker.guestId) : '';
	switch (blocker.kind) {
		case 'power_operation_active':
			return 'Another reboot or shutdown is already running on this node.';
		case 'host_update_running':
			return 'A host update is running.';
		case 'cluster_leave_or_readdress':
			return 'This node is leaving the cluster or changing its address.';
		case 'unsupported_jailed':
			return powerReason('sylve_jailed');
		case 'lifecycle_task_active':
			return guest ? `A task for ${guest} is running.` : blocker.message;
		case 'migration_active':
			return guest ? `A migration of ${guest} is running.` : blocker.message;
		case 'restore_running':
			return guest ? `A restore of ${guest} is running.` : 'A restore is running on this node.';
		case 'backup_running':
			return 'A backup is running on this node.';
		case 'replication_running':
			return guest ? `Replication of ${guest} is running.` : 'A replication run is in progress.';
		case 'policy_transition':
			return guest ? `A failover of ${guest} is in progress.` : blocker.message;
		case 'jail_package_operation':
			return guest ? `A package operation is running in ${guest}.` : blocker.message;
		case 'cluster_protocol_outdated': {
			const host = /^(\S+) runs an older Sylve/.exec(blocker.message)?.[1];
			return host
				? `Upgrade ${host} first: it runs an older Sylve without maintenance support.`
				: powerReason(blocker.kind);
		}
		case 'maintenance_requires_cluster':
		case 'node_already_in_maintenance':
			return powerReason(blocker.kind);
		default:
			return blocker.message;
	}
}

export function powerWarningTexts(preflight: PowerPreflight, maintenance: boolean): string[] {
	const texts: string[] = [];
	for (const warning of preflight.warnings) {
		if (warning.kind === 'no_handoff_target') continue;
		if (
			maintenance &&
			(warning.kind === 'protected_guests_no_maintenance' ||
				warning.kind === 'protected_guests_frozen')
		)
			continue;
		texts.push(powerWarningText(warning));
	}
	for (const guest of preflight.guests) {
		if (guest.note !== 'no_handoff_target') continue;
		const name = [powerGuestTypeLabel(guest.guestType), guest.name || guest.guestId].join(' ');
		texts.push(`No other node can take ${name} right now, so it stays here.`);
	}
	return texts;
}

function powerWarningText(warning: PowerWarning): string {
	switch (warning.kind) {
		case 'inventory_unavailable':
			return 'Some guests couldn’t be listed, so they may not be shut down first.';
		case 'node_is_leader':
			return 'This node leads the cluster. Leadership moves to another node first.';
		case 'quorum_loss':
			return 'While this node is down, the cluster has no quorum, so cluster changes stop until it’s back.';
		case 'protected_guests_no_maintenance':
			return 'Protected guests owned here stay down until the node is back. Maintenance would hand them to another node first.';
		case 'protected_guests_frozen':
			return 'Protected guests owned here are frozen while the node is down: other nodes don’t fail them over, and they start again once it’s back. Maintenance would hand them to another node first.';
		default:
			return warning.message;
	}
}

function powerGuestSummary(guests: PowerOperationGuest[]): string {
	let stopped = 0;
	let forced = 0;
	let skipped = 0;
	let handedOff = 0;
	let migrated = 0;
	for (const guest of guests) {
		if (guest.status === 'skipped') skipped++;
		else if (guest.status !== 'done') continue;
		else if (guest.result === 'handed_off') handedOff++;
		else if (guest.result === 'migrated') migrated++;
		else {
			stopped++;
			if (guest.result === 'forced') forced++;
		}
	}
	if (!stopped && !skipped && !handedOff && !migrated) return 'No guests were running.';
	const parts: string[] = [];
	if (handedOff) {
		parts.push(handedOff === 1 ? 'Handed off 1 guest.' : `Handed off ${handedOff} guests.`);
	}
	if (migrated) parts.push(migrated === 1 ? 'Migrated 1 guest.' : `Migrated ${migrated} guests.`);
	if (stopped && forced) {
		parts.push(
			stopped === 1
				? 'Forced off 1 guest.'
				: `Stopped ${stopped} guests, ${forced} of them forced off.`
		);
	} else if (stopped) {
		parts.push(stopped === 1 ? 'Stopped 1 guest.' : `Stopped ${stopped} guests.`);
	}
	if (skipped) parts.push(skipped === 1 ? 'Skipped 1 guest.' : `Skipped ${skipped} guests.`);
	return parts.join(' ');
}

function interruptedMessage(op: PowerOperationSummary): string {
	const text = op.message.startsWith('The host went down')
		? 'The host went down before every guest was stopped.'
		: op.message.startsWith('Sylve restarted')
			? 'Sylve restarted before the operation finished; the host wasn’t restarted.'
			: '';
	if (!text) return op.message;
	if (!op.maintenance) return text;
	return [
		text,
		'The node stays in maintenance. Start maintenance again to move or stop the remaining guests.'
	].join(' ');
}

export function powerOperationMessage(
	op: PowerOperationSummary & { guests?: PowerOperationGuest[] }
): string {
	switch (op.status) {
		case 'cancelled':
			return op.maintenance
				? 'Cancelled. Guests already moved or stopped stay that way, and the node stays in maintenance.'
				: 'Cancelled. Guests that were already stopped stay stopped.';
		case 'interrupted':
			return interruptedMessage(op);
		default:
			return op.message && op.guests ? powerGuestSummary(op.guests) : op.message;
	}
}

export function powerWaitingText(
	guest: PowerOperationGuest,
	nodeName: (id: string) => string
): string {
	const name = [guest.name || guest.guestId, `(${powerGuestTypeLabel(guest.guestType)})`].join(' ');
	switch (guest.plan) {
		case 'handoff':
			return `Couldn’t hand off ${name} to ${nodeName(guest.targetNodeId)}`;
		case 'migrate':
			return `Couldn’t migrate ${name} to ${nodeName(guest.targetNodeId)}`;
		default:
			return `Couldn’t stop ${name}`;
	}
}

export function powerStartError(value: string): string {
	return powerCode(value) === 'permission_denied'
		? 'You don’t have permission to start this guest.'
		: powerReason(value, 'It couldn’t be started.');
}

function powerActionLabel(action: string): string {
	switch (action) {
		case 'reboot':
			return 'Reboot';
		case 'poweroff':
			return 'Shut Down';
		case 'host_shutdown':
			return 'Console Shutdown';
		case 'drain':
			return 'Stop All Guests';
		case 'maintenance':
			return 'Enter Maintenance';
		default:
			return action;
	}
}

export function powerOperationLabel(op: Pick<PowerOperationSummary, 'action' | 'maintenance'>) {
	if (op.maintenance && op.action === 'reboot') return 'Reboot with Maintenance';
	if (op.maintenance && op.action === 'poweroff') return 'Shut Down with Maintenance';
	return powerActionLabel(op.action);
}

export function powerActionIcon(action: string, zen = false): string {
	if (action === 'maintenance') return zen ? 'icon-[lucide--wrench]' : 'icon-[mdi--wrench-outline]';
	if (zen) return action === 'reboot' ? 'icon-[lucide--rotate-ccw]' : 'icon-[lucide--power]';
	return action === 'reboot' ? 'icon-[mdi--restart]' : 'icon-[mdi--power]';
}

export function powerSourceLabel(
	op: Pick<PowerOperationSummary, 'source' | 'requestedBy'>
): string {
	switch (op.source) {
		case 'rc_shutdown':
			return 'Host console shutdown';
		case 'console':
			return op.requestedBy && op.requestedBy !== 'console'
				? `Console (${op.requestedBy})`
				: 'Console';
		default:
			return op.requestedBy || 'Unknown';
	}
}

export function powerStatusLabel(status: string): string {
	switch (status) {
		case 'running':
			return 'Running';
		case 'needs_attention':
			return 'Needs attention';
		case 'success':
			return 'Done';
		case 'failed':
			return 'Failed';
		case 'cancelled':
			return 'Cancelled';
		case 'interrupted':
			return 'Interrupted';
		default:
			return status;
	}
}

export function powerGuestTypeLabel(type: PowerGuestType | string): string {
	switch (type) {
		case 'vm':
			return 'VM';
		case 'jail':
			return 'Jail';
		case 'container':
			return 'Container';
		default:
			return type;
	}
}

export function powerGuestHref(node: string, guest: { guestType: string; guestId: number }) {
	return `/${node}/${guest.guestType}/${guest.guestId}/summary`;
}

function durationPart(value: number, unit: 'hour' | 'minute' | 'second'): string {
	const locale = languageArr.find((entry) => entry.value === storage.language)?.value ?? 'en';
	return new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'short' }).format(value);
}

export function powerDuration(seconds: number): string {
	if (seconds < 60) return durationPart(seconds, 'second');
	const minutes = Math.floor(seconds / 60);
	if (minutes >= 60) {
		const rest = minutes % 60;
		const hours = durationPart(Math.floor(minutes / 60), 'hour');
		return rest ? [hours, durationPart(rest, 'minute')].join(' ') : hours;
	}
	const rest = seconds % 60;
	const head = durationPart(minutes, 'minute');
	return rest ? [head, durationPart(rest, 'second')].join(' ') : head;
}

export function powerConfirmSummary(
	action: PowerAction,
	preflight: PowerPreflight | null,
	maintenance = false
): string {
	if (action === 'maintenance') {
		return 'Protected guests move to other nodes and the rest shut down. Until you exit maintenance, nothing starts here and the cluster doesn’t move guests here.';
	}
	if (maintenance) {
		return action === 'reboot'
			? 'Enters maintenance first: protected guests move to other nodes and the rest shut down, then the host reboots.'
			: 'Enters maintenance first: protected guests move to other nodes and the rest shut down, then the host powers off. It stays off until someone powers it on.';
	}
	const count = preflight?.guests.length;
	if (action === 'reboot') {
		if (count === 0) return 'No guests are running, so the host reboots right away.';
		const after = 'Guests set to start at boot start again.';
		if (count === undefined) return `Stops every running guest, then reboots the host. ${after}`;
		return count === 1
			? `Stops 1 running guest, then reboots the host. ${after}`
			: `Stops ${count} running guests, then reboots the host. ${after}`;
	}
	const after = 'It stays off until someone powers it on.';
	if (count === 0) return `No guests are running, so the host powers off right away. ${after}`;
	if (count === undefined) return `Stops every running guest, then powers off the host. ${after}`;
	return count === 1
		? `Stops 1 running guest, then powers off the host. ${after}`
		: `Stops ${count} running guests, then powers off the host. ${after}`;
}

export function powerConfirmCaption(preflight: PowerPreflight): string {
	const moves = preflight.guests.some((guest) => guest.plan === 'handoff');
	const stops = `Shutting guests down takes up to ${powerDuration(preflight.estimatedSeconds)}; any still running after their timeout are forced off.`;
	return moves ? `Hand-offs and migrations run one at a time. ${stops}` : stops;
}

export type PowerGuestState =
	| 'waiting'
	| 'stopping'
	| 'moving'
	| 'stopped'
	| 'forced'
	| 'already'
	| 'handed_off'
	| 'migrated'
	| 'failed'
	| 'skipped';

export function powerGuestState(guest: PowerOperationGuest): PowerGuestState {
	switch (guest.status) {
		case 'pending':
			return 'waiting';
		case 'running':
			return guest.plan === 'stop' ? 'stopping' : 'moving';
		case 'failed':
			return 'failed';
		case 'skipped':
			return 'skipped';
	}
	if (guest.result === 'handed_off') return 'handed_off';
	if (guest.result === 'migrated') return 'migrated';
	if (guest.result === 'forced') return 'forced';
	if (guest.result === 'already_stopped') return 'already';
	return 'stopped';
}

export function powerGuestStatusText(
	guest: PowerOperationGuest,
	nodeName: (id: string) => string
): string {
	const state = powerGuestState(guest);
	const target = guest.targetNodeId ? nodeName(guest.targetNodeId) : '';
	switch (state) {
		case 'moving':
			return guest.plan === 'migrate' ? `Migrating to ${target}` : `Handing off to ${target}`;
		case 'handed_off':
			return target ? `Handed off to ${target}` : 'Handed off';
		case 'migrated':
			return target ? `Migrated to ${target}` : 'Migrated';
		case 'skipped':
			return guest.plan === 'stop' ? powerGuestStateLabel(state) : 'Not moved';
		default:
			return powerGuestStateLabel(state);
	}
}

function powerGuestStateLabel(state: PowerGuestState): string {
	switch (state) {
		case 'waiting':
			return 'Waiting';
		case 'stopping':
			return 'Shutting down';
		case 'moving':
			return 'Moving';
		case 'handed_off':
			return 'Handed off';
		case 'migrated':
			return 'Migrated';
		case 'stopped':
			return 'Shut down';
		case 'forced':
			return 'Forced off';
		case 'already':
			return 'Already stopped';
		case 'failed':
			return 'Failed';
		case 'skipped':
			return 'Not stopped';
	}
}

const PHASES = [
	'planning',
	'entering_maintenance',
	'leadership_transfer',
	'handoff',
	'migrate',
	'drain_containers',
	'drain_vms',
	'drain_jails',
	'maintenance_active',
	'host_command',
	'waiting_for_host',
	'completed'
];

const HOST_PHASES = ['host_command', 'waiting_for_host'];

function powerPhaseIndex(phase: string): number {
	return PHASES.indexOf(phase);
}

function powerHostPhase(phase: string): boolean {
	return HOST_PHASES.includes(phase);
}

export function powerPhaseLabel(op: Pick<PowerOperationSummary, 'action' | 'phase'>): string {
	switch (op.phase) {
		case 'planning':
			return 'Checking guests';
		case 'entering_maintenance':
			return 'Entering maintenance';
		case 'leadership_transfer':
			return 'Moving cluster leadership to another node';
		case 'handoff':
			return 'Handing off protected guests';
		case 'migrate':
			return 'Migrating guests';
		case 'drain_containers':
			return 'Stopping containers';
		case 'drain_vms':
			return 'Stopping VMs';
		case 'drain_jails':
			return 'Stopping jails';
		case 'maintenance_active':
			return 'In maintenance';
		case 'host_command':
		case 'waiting_for_host':
			switch (op.action) {
				case 'reboot':
					return 'Rebooting the host';
				case 'poweroff':
					return 'Powering off the host';
				case 'host_shutdown':
					return 'The host is shutting down';
				default:
					return 'Finishing';
			}
		case 'completed':
			return 'Completed';
		default:
			return op.phase;
	}
}

const PHASE_GUESTS: Record<string, (guest: PowerOperationGuest) => boolean> = {
	handoff: (guest) => guest.plan === 'handoff',
	migrate: (guest) => guest.plan === 'migrate',
	drain_containers: (guest) => guest.plan === 'stop' && guest.guestType === 'container',
	drain_vms: (guest) => guest.plan === 'stop' && guest.guestType === 'vm',
	drain_jails: (guest) => guest.plan === 'stop' && guest.guestType === 'jail'
};

const SETTLED = ['done', 'failed', 'skipped'];

function powerPhaseCounts(op: PowerOperation): { done: number; total: number } | null {
	const match = PHASE_GUESTS[op.phase];
	const guests = match ? op.guests.filter(match) : [];
	if (!guests.length) return null;
	return {
		done: guests.filter((guest) => SETTLED.includes(guest.status)).length,
		total: guests.length
	};
}

export function powerProgressLabel(op: PowerOperation): string {
	if (op.status === 'needs_attention') return powerStatusLabel(op.status);
	const counts = powerPhaseCounts(op);
	const phase = powerPhaseLabel(op);
	return counts ? `${phase} ${counts.done}/${counts.total}` : phase;
}

export type PowerStepState = 'done' | 'current' | 'attention' | 'pending' | 'failed' | 'stopped';

interface PowerStep {
	id: string;
	label: string;
	detail: string;
	state: PowerStepState;
}

interface StepRange {
	id: string;
	label: string;
	from: string;
	until: string;
	detail?: string;
}

const GUEST_STEPS: { id: string; phase: string; label: string }[] = [
	{ id: 'handoff', phase: 'handoff', label: 'Hand off protected guests' },
	{ id: 'migrate', phase: 'migrate', label: 'Migrate guests' },
	{ id: 'containers', phase: 'drain_containers', label: 'Stop containers' },
	{ id: 'vms', phase: 'drain_vms', label: 'Stop VMs' },
	{ id: 'jails', phase: 'drain_jails', label: 'Stop jails' }
];

function hostSteps(action: string): StepRange[] {
	switch (action) {
		case 'reboot':
			return [
				{ id: 'host', from: 'host_command', until: 'host_command', label: 'Reboot the host' },
				{ id: 'back', from: 'waiting_for_host', until: 'waiting_for_host', label: 'Host is back' }
			];
		case 'poweroff':
			return [
				{ id: 'host', from: 'host_command', until: 'waiting_for_host', label: 'Power off the host' }
			];
		case 'host_shutdown':
			return [
				{ id: 'host', from: 'host_command', until: 'waiting_for_host', label: 'Host shuts down' }
			];
		default:
			return [];
	}
}

export function powerSteps(op: PowerOperation): PowerStep[] {
	const settled =
		op.guests.length > 0 && op.guests.every((guest) => SETTLED.includes(guest.status));
	const current = powerPhaseIndex(
		op.phase === 'leadership_transfer' && settled ? 'maintenance_active' : op.phase
	);
	const entries: StepRange[] = [];
	if (op.maintenance) {
		entries.push({
			id: 'enter',
			from: 'entering_maintenance',
			until: 'leadership_transfer',
			label: 'Enter maintenance'
		});
	}
	for (const step of GUEST_STEPS) {
		const guests = op.guests.filter(PHASE_GUESTS[step.phase]);
		if (!guests.length) continue;
		const done = guests.filter((guest) => guest.status === 'done').length;
		entries.push({
			id: step.id,
			label: step.label,
			from: step.phase,
			until: step.phase,
			detail: `${done}/${guests.length}`
		});
	}
	if (op.action === 'maintenance') {
		entries.push({
			id: 'active',
			from: 'maintenance_active',
			until: 'maintenance_active',
			label: 'Node is in maintenance'
		});
	}
	entries.push(...hostSteps(op.action));
	return entries.map((entry) => {
		const from = powerPhaseIndex(entry.from);
		const until = powerPhaseIndex(entry.until);
		let state: PowerStepState;
		if (op.status === 'success' || current > until) state = 'done';
		else if (current < from) state = 'pending';
		else if (isActivePower(op)) state = op.status === 'needs_attention' ? 'attention' : 'current';
		else state = op.status === 'cancelled' ? 'stopped' : 'failed';
		return { id: entry.id, label: entry.label, detail: entry.detail ?? '', state };
	});
}

function isLocalNode(node: string): boolean {
	return !!storage.localHostname && node === storage.localHostname;
}

let restartNode: string | null = null;

function planHostRestart(node: string, action: string) {
	if (!isLocalNode(node) || (action !== 'reboot' && action !== 'poweroff')) return;
	const owns =
		action === 'reboot'
			? planRestart(`Rebooting ${node}. This page reloads when it’s back.`, `Rebooting ${node}`)
			: planRestart(
					`Shutting down ${node}. This page reloads if it starts again.`,
					`Shutting Down ${node}`
				);
	if (owns) restartNode = node;
}

function releaseHostRestart(node: string) {
	if (restartNode !== node) return;
	restartNode = null;
	if (connection.plannedRestart && !connection.plannedRestart.disconnectObserved) {
		connection.plannedRestart = null;
	}
}

export class PowerStatusWatch {
	status = $state.raw<PowerStatus | null>(null);
	exiting = $state(false);
	#busy = false;
	#controller = new AbortController();

	constructor(readonly node: string) {}

	async refresh() {
		if (this.#busy || this.#controller.signal.aborted || !canReadPower(this.node)) return;
		this.#busy = true;
		try {
			const result = await getPowerStatus({
				hostname: this.node,
				signal: this.#controller.signal
			});
			if (this.#controller.signal.aborted || isAPIResponse(result)) return;
			const settled = this.status?.activeOperation?.maintenance && !result.activeOperation;
			this.status = result;
			if (settled) scheduleLeftPanelReload();
		} catch (cause) {
			if (!isRequestCancellation(cause)) throw cause;
		} finally {
			this.#busy = false;
		}
	}

	async exitMaintenance() {
		this.exiting = true;
		try {
			await endNodeMaintenance(this.node);
			await this.refresh();
		} finally {
			this.exiting = false;
		}
	}

	dispose() {
		this.#controller.abort();
	}
}

function useReveal(ready: () => boolean) {
	let slow = $state(false);
	onMount(() => {
		const timer = setTimeout(() => (slow = true), 300);
		return () => clearTimeout(timer);
	});
	return {
		get open() {
			return slow || ready();
		}
	};
}

export function usePowerStatus(node: string): PowerStatusWatch {
	const watch = new PowerStatusWatch(node);
	onMount(() => {
		void watch.refresh();
		return () => watch.dispose();
	});
	useInterval(5000, {
		callback: () => {
			if (document.visibilityState === 'visible') void watch.refresh();
		}
	});
	watchValue(
		() => powerSignal.pulse,
		() => void watch.refresh(),
		{ lazy: true }
	);
	return watch;
}

interface PowerPlanChoice {
	plan: PowerGuestPlan;
	targetNodeId: string;
}

interface PowerPlanOption {
	value: string;
	label: string;
}

export interface PowerPoolCheck {
	targetNodeId: string;
	guestPools: string[];
	targetNodePools: string[];
	targetPools: Record<string, string>;
	checking: boolean;
	reasons: string[];
	warnings: string[];
	error: string;
}

export function powerPlanValue(choice: PowerPlanChoice): string {
	return choice.plan === 'stop' ? 'stop' : `${choice.plan}:${choice.targetNodeId}`;
}

export function powerPlanFromValue(value: string): PowerPlanChoice {
	const at = value.indexOf(':');
	if (at < 0) return { plan: 'stop', targetNodeId: '' };
	return { plan: value.slice(0, at) as PowerGuestPlan, targetNodeId: value.slice(at + 1) };
}

export function powerGuestKey(guest: { guestType: string; guestId: number }): string {
	return `${guest.guestType}:${guest.guestId}`;
}

function canMigrateGuest(guest: { guestType: string; guestId: number }): boolean {
	// @wc-ignore
	return allowed('Guest.Migrate', `/${guest.guestType}/${guest.guestId}`);
}

export class PowerPreflightCheck {
	preflight = $state.raw<PowerPreflight | null>(null);
	error = $state('');
	loading = $state(false);
	starting = $state(false);
	maintenance = $state(false);
	exitAfterBoot = $state(false);
	reason = $state('');
	choices = $state.raw<Record<string, PowerPlanChoice>>({});
	pools = $state.raw<Record<string, PowerPoolCheck>>({});
	#decided = false;
	#sequence = 0;
	#poolSequence: Record<string, number> = {};
	#controller = new AbortController();

	constructor(
		readonly node: string,
		readonly action: PowerAction
	) {
		this.maintenance = action === 'maintenance';
		this.exitAfterBoot = action === 'reboot';
		this.#decided = action === 'maintenance';
	}

	get withMaintenance(): boolean {
		return this.action === 'maintenance' || this.maintenance;
	}

	get ready(): boolean {
		return (
			!!this.preflight &&
			this.preflight.supported &&
			this.preflight.blockers.length === 0 &&
			this.preflight.maintenance === this.withMaintenance &&
			!this.migrationsPending
		);
	}

	get migrationsPending(): boolean {
		return (this.preflight?.guests ?? []).some((guest) => {
			if (this.choice(guest).plan !== 'migrate') return false;
			const check = this.poolCheck(guest);
			return !check || check.checking || !!check.error || check.reasons.length > 0;
		});
	}

	#options() {
		return { hostname: this.node, signal: this.#controller.signal };
	}

	setMaintenance(on: boolean) {
		this.#decided = true;
		if (this.maintenance === on || this.action === 'maintenance') return;
		this.maintenance = on;
		this.choices = {};
		this.pools = {};
		void this.refresh(true);
	}

	choice(guest: PowerPlannedGuest): PowerPlanChoice {
		const chosen = this.choices[powerGuestKey(guest)];
		if (chosen && this.#valid(guest, chosen)) return chosen;
		return { plan: guest.plan as PowerGuestPlan, targetNodeId: guest.targetNodeId };
	}

	choose(guest: PowerPlannedGuest, choice: PowerPlanChoice) {
		this.choices = { ...this.choices, [powerGuestKey(guest)]: choice };
		if (choice.plan !== 'migrate') return;
		const current = this.poolCheck(guest);
		if (!current || current.error || current.reasons.length) {
			void this.#checkMigration(guest, choice.targetNodeId, current?.targetPools ?? {});
		}
	}

	poolCheck(guest: PowerPlannedGuest): PowerPoolCheck | undefined {
		const check = this.pools[powerGuestKey(guest)];
		const choice = this.choice(guest);
		return choice.plan === 'migrate' && check?.targetNodeId === choice.targetNodeId
			? check
			: undefined;
	}

	choosePool(guest: PowerPlannedGuest, source: string, target: string) {
		const check = this.poolCheck(guest);
		if (!check) return;
		void this.#checkMigration(guest, check.targetNodeId, {
			...check.targetPools,
			[source]: target
		});
	}

	#setPools(key: string, check: PowerPoolCheck) {
		this.pools = { ...this.pools, [key]: check };
	}

	async #checkMigration(
		guest: PowerPlannedGuest,
		targetNodeId: string,
		targetPools: Record<string, string>
	) {
		const key = powerGuestKey(guest);
		const sequence = (this.#poolSequence[key] ?? 0) + 1;
		this.#poolSequence[key] = sequence;
		const stale = () => this.#controller.signal.aborted || this.#poolSequence[key] !== sequence;
		const previous = this.pools[key]?.targetNodeId === targetNodeId ? this.pools[key] : undefined;
		const check: PowerPoolCheck = {
			targetNodeId,
			guestPools: previous?.guestPools ?? [],
			targetNodePools: previous?.targetNodePools ?? [],
			targetPools,
			checking: true,
			reasons: [],
			warnings: [],
			error: ''
		};
		this.#setPools(key, check);
		try {
			const result = await validateMigration(
				guest.guestType,
				guest.guestId,
				targetNodeId,
				targetPools,
				this.node
			);
			if (stale()) return;
			if (isAPIResponse(result)) {
				const detail = typeof result.error === 'string' ? result.error : result.message;
				this.#setPools(key, {
					...check,
					checking: false,
					error: formatMigrationReasons(detail ?? '') || 'The migration couldn’t be checked.'
				});
				return;
			}
			const filled = fillMissingPools(result.guestPools, result.targetNodePools, targetPools);
			if (filled) {
				void this.#checkMigration(guest, targetNodeId, filled);
				return;
			}
			this.#setPools(key, {
				...check,
				guestPools: result.guestPools,
				targetNodePools: result.targetNodePools,
				checking: false,
				reasons: result.allowed ? [] : result.reasons.map(formatMigrationReason),
				warnings: result.warnings.map(formatMigrationReason)
			});
		} catch (cause) {
			if (stale() || isRequestCancellation(cause)) return;
			this.#setPools(key, {
				...check,
				checking: false,
				error: 'The migration couldn’t be checked.'
			});
		}
	}

	migrationTargets(guest: PowerPlannedGuest) {
		if (guest.policyId != null || !guest.running || guest.guestType === 'container') return [];
		if (!canMigrateGuest(guest)) return [];
		return this.preflight?.targetNodes ?? [];
	}

	#valid(guest: PowerPlannedGuest, choice: PowerPlanChoice): boolean {
		switch (choice.plan) {
			case 'stop':
				return true;
			case 'handoff':
				return guest.policyId != null && guest.handoffTargets.includes(choice.targetNodeId);
			case 'migrate':
				return this.migrationTargets(guest).some((node) => node.id === choice.targetNodeId);
		}
	}

	placements(): PowerGuestPlacement[] {
		const placements: PowerGuestPlacement[] = [];
		for (const guest of this.preflight?.guests ?? []) {
			const choice = this.choice(guest);
			if (choice.plan === guest.plan && choice.targetNodeId === guest.targetNodeId) continue;
			const targetPools = this.poolCheck(guest)?.targetPools ?? {};
			placements.push({
				guestType: guest.guestType,
				guestId: guest.guestId,
				plan: choice.plan,
				...(choice.plan === 'stop' ? {} : { targetNodeId: choice.targetNodeId }),
				...(Object.keys(targetPools).length ? { targetPools } : {})
			});
		}
		return placements;
	}

	planOptions(guest: PowerPlannedGuest): PowerPlanOption[] {
		const name = (id: string) =>
			this.preflight?.targetNodes.find((node) => node.id === id)?.hostname ?? id.slice(0, 8);
		if (guest.policyId != null) {
			return [
				...guest.handoffTargets.map((id) => ({
					value: powerPlanValue({ plan: 'handoff', targetNodeId: id }),
					label: guest.running ? `Hand off to ${name(id)}` : `Hand off to ${name(id)}, stopped`
				})),
				{ value: 'stop', label: guest.running ? 'Shut down here' : 'Leave here, stopped' }
			];
		}
		return [
			{ value: 'stop', label: 'Shut down' },
			...this.migrationTargets(guest).map((node) => ({
				value: powerPlanValue({ plan: 'migrate', targetNodeId: node.id }),
				label: `Migrate to ${node.hostname}`
			}))
		];
	}

	get moving(): boolean {
		return (this.preflight?.guests ?? []).some((guest) => this.choice(guest).plan !== 'stop');
	}

	async refresh(force = false) {
		if ((this.loading && !force) || this.starting || this.#controller.signal.aborted) return;
		const sequence = ++this.#sequence;
		const current = () => !this.#controller.signal.aborted && sequence === this.#sequence;
		this.loading = true;
		try {
			let result = await preflightPower(this.action, this.withMaintenance, this.#options());
			if (!current()) return;
			if (!isAPIResponse(result) && !this.#decided) {
				this.#decided = true;
				const protectedHere = result.warnings.some(
					(warning) => warning.kind === 'protected_guests_no_maintenance'
				);
				const handoff = result.shutdownPolicy ? result.suggestHandoff : protectedHere;
				if (result.clustered && handoff) {
					this.maintenance = true;
					result = await preflightPower(this.action, true, this.#options());
					if (!current()) return;
				}
			}
			if (isAPIResponse(result)) {
				this.error = powerUnreachable(result.message)
					? `No answer from ${this.node}. Retrying…`
					: powerReason(result.message, 'The check couldn’t run.');
				return;
			}
			this.preflight = result;
			this.error = '';
		} catch (cause) {
			if (!isRequestCancellation(cause) && current()) this.error = 'The check couldn’t run.';
		} finally {
			if (sequence === this.#sequence) this.loading = false;
		}
	}

	#request(): PowerStartRequest {
		const request: PowerStartRequest = { action: this.action };
		if (!this.withMaintenance) return request;
		if (this.action === 'maintenance') {
			const reason = this.reason.trim();
			if (reason) request.reason = reason;
		} else {
			request.maintenance = true;
			request.exitAfterBoot = this.action === 'reboot' && this.exitAfterBoot;
		}
		const guests = this.placements();
		if (guests.length) request.guests = guests;
		return request;
	}

	async start() {
		if (!this.ready || this.starting) return;
		this.starting = true;
		planHostRestart(this.node, this.action);
		try {
			const result = await startPowerOperation(this.#request(), this.#options());
			if (this.#controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				releaseHostRestart(this.node);
				const blocked = PowerBlockedDataSchema.safeParse(result.data);
				if (powerCode(result.message ?? '') === 'power_operation_blocked' && blocked.success) {
					if (this.preflight)
						this.preflight = { ...this.preflight, blockers: blocked.data.blockers };
					this.error = '';
				} else {
					this.error = powerReason(result.message, 'The operation couldn’t start.');
				}
				return;
			}
			powerSignal.pulse++;
			openPowerOperation(this.node, result.id);
		} catch (cause) {
			releaseHostRestart(this.node);
			if (!isRequestCancellation(cause)) this.error = 'The operation couldn’t start.';
		} finally {
			this.starting = false;
		}
	}

	dispose() {
		this.#controller.abort();
	}
}

export function usePowerPreflight(node: string, action: PowerAction) {
	const check = new PowerPreflightCheck(node, action);
	const reveal = useReveal(() => !!check.preflight || !!check.error);
	onMount(() => {
		void check.refresh();
		return () => check.dispose();
	});
	useInterval(5000, {
		callback: () => {
			if (!check.starting && document.visibilityState === 'visible') void check.refresh();
		}
	});
	return { check, reveal };
}

async function exitMaintenanceError(node: string, nodeId: string): Promise<string> {
	try {
		const result = await exitMaintenance(nodeId, nodeId ? {} : { hostname: node });
		if (result.status === 'success') {
			refreshNodeViews();
			return '';
		}
		const code = typeof result.message === 'string' ? result.message : '';
		if (powerUnreachable(code)) return `No answer from ${node}.`;
		if (powerCode(code) === 'power_operation_in_progress') {
			return 'A maintenance operation is still running on this node. Wait for it to finish first.';
		}
		return powerReason(code, 'Maintenance couldn’t be ended.');
	} catch {
		return 'Maintenance couldn’t be ended.';
	}
}

export async function endNodeMaintenance(node: string, nodeId = ''): Promise<boolean> {
	const error = await exitMaintenanceError(node, nodeId);
	if (error) {
		toast.error(error, { position: 'bottom-center' });
		return false;
	}
	toast.success(`Maintenance ended on ${node}`, { position: 'bottom-center' });
	return true;
}

type PowerBusy = '' | 'force' | 'cancel' | PowerDecision | 'start';

export type PowerMoveState = 'waiting' | 'moving' | 'back' | 'failed';

interface PowerMove {
	state: PowerMoveState;
	error: string;
}

const MOVE_POLL_MS = 2000;
const MOVE_TIMEOUT_MS = 6 * 60 * 60 * 1000;

const pause = (ms: number) => new Promise((done) => setTimeout(done, ms));

const powerMoveRuns = $state<
	Record<string, { running: boolean; moves: Record<string, PowerMove> }>
>({});

function moveRunKey(node: string, id: number): string {
	return `${node}:${id}`;
}

async function waitBack(check: () => Promise<true | string | null>): Promise<string> {
	const signedOut = 'Sylve stopped checking because you signed out.';
	const deadline = Date.now() + MOVE_TIMEOUT_MS;
	while (Date.now() < deadline) {
		await pause(MOVE_POLL_MS);
		if (!storage.token) return signedOut;
		const outcome = await check().catch(() => null);
		if (outcome === true) return '';
		if (typeof outcome === 'string') return outcome;
	}
	return 'It took too long.';
}

async function moveGuestBack(
	guest: PowerMoveBack,
	home: string,
	nodes: ClusterNode[]
): Promise<string> {
	const fallback = 'It couldn’t be moved back.';
	try {
		if (guest.kind === 'failover') {
			const policyId = guest.policyId;
			if (policyId == null) return fallback;
			const before = (await listReplicationPolicies()).find((policy) => policy.id === policyId);
			const result = await failoverReplicationPolicy(policyId, {
				mode: 'safe',
				targetNodeId: home,
				movePinnedSource: false
			});
			if (result.status !== 'success') {
				return powerReason(
					typeof result.error === 'string' ? result.error : result.message,
					fallback
				);
			}
			return await waitBack(async () => {
				const policy = (await listReplicationPolicies()).find((entry) => entry.id === policyId);
				if (!policy) return 'Its replication policy no longer exists.';
				if (policy.transitionRunId === before?.transitionRunId) return null;
				if (policy.transitionState === 'failed') {
					return policy.transitionError || 'The failover back failed.';
				}
				if (policy.transitionState !== 'completed') return null;
				return policy.activeNodeId === home ? true : 'The failover back was rolled back.';
			});
		}
		const current = nodes.find((node) => node.nodeUUID === guest.currentNodeId);
		if (!current) return 'The node it’s on isn’t in the cluster anymore.';
		const result =
			guest.guestType === 'vm'
				? await migrateVM(guest.guestId, home, guest.targetPools, current.hostname)
				: await migrateJail(guest.guestId, home, guest.targetPools, current.hostname);
		if (isAPIResponse(result)) {
			return powerReason(
				typeof result.error === 'string' ? result.error : result.message,
				fallback
			);
		}
		return await waitBack(async () => {
			const task = await getLifecycleTask(result.taskId, current.hostname);
			if (isAPIResponse(task)) return null;
			if (task.status === 'failed')
				return task.error || task.message || 'The migration back failed.';
			return task.status === 'success' ? true : null;
		});
	} catch {
		return fallback;
	}
}

async function movePowerGuestsBack(node: string, id: number, queue: PowerMoveBack[]) {
	const key = moveRunKey(node, id);
	if (powerMoveRuns[key]?.running || !queue.length) return;
	powerMoveRuns[key] = {
		running: true,
		moves: Object.fromEntries(
			queue.map((guest) => [powerGuestKey(guest), { state: 'waiting' as const, error: '' }])
		)
	};
	const run = powerMoveRuns[key];
	const failed: { name: string; error: string }[] = [];
	try {
		const nodes = await getNodesResult().catch(() => null);
		const home = Array.isArray(nodes)
			? nodes.find((entry) => entry.hostname === node)?.nodeUUID
			: undefined;
		if (!Array.isArray(nodes) || !home) {
			delete powerMoveRuns[key];
			toast.error(
				Array.isArray(nodes)
					? `The cluster’s node list doesn’t include ${node}.`
					: 'The cluster’s node list couldn’t be loaded.',
				{ position: 'bottom-center' }
			);
			return;
		}
		for (const guest of queue) {
			const guestKey = powerGuestKey(guest);
			run.moves[guestKey] = { state: 'moving', error: '' };
			const error = await moveGuestBack(guest, home, nodes);
			run.moves[guestKey] = { state: error ? 'failed' : 'back', error };
			if (error) failed.push({ name: guest.name || String(guest.guestId), error });
		}
	} finally {
		run.running = false;
	}
	refreshNodeViews();
	const position = 'bottom-center';
	if (!failed.length) {
		toast.success(
			queue.length === 1
				? `Moved 1 guest back to ${node}`
				: `Moved ${queue.length} guests back to ${node}`,
			{ position }
		);
	} else if (failed.length === 1) {
		toast.error(`Couldn’t move ${failed[0].name} back to ${node}`, {
			description: failed[0].error,
			position
		});
	} else {
		toast.error(`Couldn’t move ${failed.length} guests back to ${node}`, {
			description: failed.map((entry) => entry.name).join(', '),
			position
		});
	}
}

export class PowerOperationWatch {
	op = $state.raw<PowerOperation | null>(null);
	error = $state('');
	actionError = $state('');
	unavailable = $state(false);
	unreachable = $state(false);
	busy = $state<PowerBusy>('');
	started = $state.raw<PowerStartedGuest[] | null>(null);
	nodes = $state.raw<ClusterNode[]>([]);
	homeKnown = $state(false);
	exiting = $state(false);
	#nodesSequence = 0;
	#loading = false;
	#failures = 0;
	#retryAt = 0;
	#controller = new AbortController();

	constructor(
		readonly node: string,
		readonly id: number
	) {}

	get active(): boolean {
		return isActivePower(this.op);
	}

	get hostGoingDown(): boolean {
		return this.active && powerHostPhase(this.op?.phase ?? '');
	}

	get draining(): boolean {
		return this.op?.status === 'running' && (this.op?.phase ?? '').startsWith('drain_');
	}

	get cancellable(): boolean {
		return this.active && !powerHostPhase(this.op?.phase ?? '');
	}

	get waitingGuest(): PowerOperationGuest | null {
		if (this.op?.status !== 'needs_attention') return null;
		return this.op.guests.find((guest) => guest.status === 'failed') ?? null;
	}

	get startable(): PowerOperationGuest[] {
		if (!this.op || this.active) return [];
		return this.op.guests.filter((guest) => guest.wasRunning && guest.plan === 'stop');
	}

	get counts(): { done: number; total: number } | null {
		return this.op && this.draining ? powerPhaseCounts(this.op) : null;
	}

	get due(): boolean {
		return Date.now() >= this.#retryAt;
	}

	get awayGuests(): PowerMoveBack[] {
		return this.active ? [] : (this.op?.moveBack ?? []);
	}

	get homeMaintenance(): NodeMaintenance | null {
		return this.nodes.find((node) => node.hostname === this.node)?.maintenance ?? null;
	}

	get inMaintenance(): boolean {
		return !this.homeKnown || !!this.homeMaintenance;
	}

	get movable(): PowerMoveBack[] {
		return this.awayGuests.filter((guest) => !guest.automatic);
	}

	get moves(): Record<string, PowerMove> {
		return powerMoveRuns[moveRunKey(this.node, this.id)]?.moves ?? {};
	}

	get movingBack(): boolean {
		return powerMoveRuns[moveRunKey(this.node, this.id)]?.running ?? false;
	}

	get showStart(): boolean {
		return (
			this.startable.length > 0 && !this.started && !(this.op?.maintenance && this.inMaintenance)
		);
	}

	get showAway(): boolean {
		return !!this.op && !this.active && (this.movable.length > 0 || !!this.homeMaintenance);
	}

	get message(): string {
		return !this.op || this.waitingGuest ? '' : powerOperationMessage(this.op);
	}

	awayNote(guest: PowerOperationGuest): { state: PowerMoveState | 'away'; text: string } | null {
		if (guest.plan === 'stop' || guest.status !== 'done') return null;
		const key = powerGuestKey(guest);
		const move = this.moves[key];
		if (move) {
			const text =
				move.state === 'failed'
					? move.error
					: move.state === 'waiting'
						? 'Waiting to move back'
						: move.state === 'moving'
							? 'Moving back…'
							: `Back on ${this.node}`;
			return { state: move.state, text };
		}
		const found = this.awayGuests.find((entry) => powerGuestKey(entry) === key);
		if (!found) return null;
		if (found.automatic) return { state: 'away', text: 'Comes back by itself after maintenance' };
		if (found.currentNodeId !== guest.targetNodeId) {
			return { state: 'away', text: `Now on ${this.nodeName(found.currentNodeId)}` };
		}
		return null;
	}

	nodeName = (id: string): string =>
		this.nodes.find((node) => node.nodeUUID === id)?.hostname || id.slice(0, 8);

	async loadNodes() {
		const sequence = ++this.#nodesSequence;
		const result = await getNodesResult(this.#controller.signal).catch(() => null);
		if (this.#controller.signal.aborted || sequence !== this.#nodesSequence) return;
		if (!Array.isArray(result)) return;
		this.nodes = result;
		this.homeKnown = true;
	}

	async moveBack() {
		if (this.busy || this.movingBack || !this.movable.length) return;
		this.actionError = '';
		await movePowerGuestsBack(this.node, this.id, this.movable);
		if (!this.#controller.signal.aborted) await this.refresh();
	}

	async exitMaintenance() {
		this.exiting = true;
		try {
			if (await endNodeMaintenance(this.node)) await this.loadNodes();
		} finally {
			this.exiting = false;
		}
	}

	#options() {
		return { hostname: this.node, signal: this.#controller.signal };
	}

	#track(op: PowerOperation) {
		if (isActivePower(op)) planHostRestart(this.node, op.action);
		else releaseHostRestart(this.node);
	}

	#apply(op: PowerOperation): boolean {
		const settled = this.active && !isActivePower(op);
		this.op = op;
		this.#track(op);
		if (op.maintenance && (settled || !this.homeKnown)) {
			if (settled) this.homeKnown = false;
			void this.loadNodes();
		}
		if (settled && op.maintenance) refreshNodeViews();
		else if (settled) powerSignal.pulse++;
		return settled;
	}

	async refresh() {
		if (this.#loading || this.#controller.signal.aborted) return;
		this.#loading = true;
		try {
			const result = await getPowerOperation(this.id, this.#options());
			if (this.#controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				this.#failures++;
				this.unreachable = powerUnreachable(result.message);
				this.unavailable =
					!this.op &&
					['power_operation_not_found', 'invalid_power_operation_id'].includes(
						result.message ?? ''
					);
				this.error = this.unreachable
					? ''
					: powerReason(result.message, 'This operation couldn’t be read.');
				const wait =
					this.unreachable && this.op?.action === 'poweroff' && this.hostGoingDown ? 30_000 : 2000;
				this.#retryAt =
					Date.now() + (this.unreachable ? wait : Math.min(2000 * 2 ** this.#failures, 30_000));
				return;
			}
			this.#failures = 0;
			this.#retryAt = 0;
			this.unreachable = false;
			this.error = '';
			this.#apply(result);
		} catch (cause) {
			if (!isRequestCancellation(cause)) this.error = 'This operation couldn’t be read.';
		} finally {
			this.#loading = false;
		}
	}

	async #act(kind: PowerBusy, request: () => Promise<PowerOperation | unknown>, fallback: string) {
		if (this.busy) return;
		this.busy = kind;
		this.actionError = '';
		try {
			const result = await request();
			if (this.#controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				this.actionError = powerReason(result.message, fallback);
				return;
			}
			const op = result && typeof result === 'object' && 'guests' in result ? result : null;
			if (!op || !this.#apply(op as PowerOperation)) powerSignal.pulse++;
		} catch (cause) {
			if (!isRequestCancellation(cause)) this.actionError = fallback;
		} finally {
			this.busy = '';
		}
	}

	forceStop() {
		return this.#act(
			'force',
			() => forceStopPowerOperation(this.id, this.#options()),
			'The remaining guests couldn’t be forced off.'
		);
	}

	cancel() {
		return this.#act(
			'cancel',
			() => cancelPowerOperation(this.id, this.#options()),
			'The operation couldn’t be cancelled.'
		);
	}

	resume(decision: PowerDecision) {
		return this.#act(
			decision,
			() => resumePowerOperation(this.id, decision, this.#options()),
			'The decision couldn’t be sent.'
		);
	}

	startGuests() {
		return this.#act(
			'start',
			async () => {
				const result = await startPowerGuests(this.id, this.#options());
				if (!isAPIResponse(result)) this.started = result;
				return result;
			},
			'The guests couldn’t be started.'
		);
	}

	dispose() {
		this.#controller.abort();
	}
}

export function usePowerOperation(node: string, id: number) {
	const watch = new PowerOperationWatch(node, id);
	const reveal = useReveal(() => !!watch.op || watch.unavailable || !!watch.error);
	onMount(() => {
		void watch.refresh();
		return () => watch.dispose();
	});
	useInterval(2000, {
		callback: () => {
			if (
				(watch.active || !watch.op) &&
				!watch.unavailable &&
				!watch.busy &&
				watch.due &&
				document.visibilityState === 'visible'
			)
				void watch.refresh();
		}
	});
	useInterval(5000, {
		callback: () => {
			if (
				watch.op?.maintenance &&
				!watch.active &&
				!watch.busy &&
				document.visibilityState === 'visible'
			) {
				void watch.loadNodes();
				void watch.refresh();
			}
		}
	});
	return { watch, reveal };
}

export class PowerHistoryList {
	operations = $state.raw<PowerOperationSummary[] | null>(null);
	error = $state('');
	loading = $state(false);
	#controller = new AbortController();

	constructor(readonly node: string) {}

	async refresh() {
		if (this.loading || this.#controller.signal.aborted) return;
		this.loading = true;
		try {
			const operations: PowerOperationSummary[] = [];
			for (let page = 1; page <= 10; page++) {
				const result = await getPowerHistory(page, 500, {
					hostname: this.node,
					signal: this.#controller.signal
				});
				if (this.#controller.signal.aborted) return;
				if (isAPIResponse(result)) {
					this.error = powerReason(result.message, 'The history couldn’t be loaded.');
					return;
				}
				operations.push(...result.data);
				if (page >= result.last_page) break;
			}
			this.operations = operations;
			this.error = '';
		} catch (cause) {
			if (!isRequestCancellation(cause)) this.error = 'The history couldn’t be loaded.';
		} finally {
			this.loading = false;
		}
	}

	dispose() {
		this.#controller.abort();
	}
}
