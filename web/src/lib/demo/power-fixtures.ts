/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type {
	NodeMaintenance,
	PowerGuestPlacement,
	PowerMoveBack,
	PowerOperation,
	PowerOperationGuest,
	PowerPlannedGuest
} from '$lib/types/system/power';

export interface DemoPowerGuest {
	guestType: 'vm' | 'jail';
	guestId: number;
	name: string;
	running: boolean;
	startAtBoot: boolean;
	startOrder: number;
}

export interface DemoPowerPeer {
	id: string;
	hostname: string;
}

interface DemoRun {
	node: string;
	op: PowerOperation;
	began: number;
	starts: Map<number, number>;
	movesEnd: number;
	drainEnd: number;
}

interface DemoAway {
	node: string;
	operationId: number;
	guest: PowerMoveBack;
	returnsAt: number | null;
	taskId: number | null;
}

interface DemoPolicy {
	id: number;
	name: string;
	guestType: 'vm' | 'jail';
	guestId: number;
	home: string;
	activeNodeId: string;
	sourceNodeId: string;
	transitionState: string;
	transitionRunId: string;
	pendingTarget: string;
	doneAt: number;
}

const PLANNING_MS = 1000;
const ENTER_MS = 1500;
const STEP_MS = 3000;
const COMMAND_MS = 1500;
const BACK_MS = 6000;
const RETURN_MS = 4000;
const TIMEOUTS = { vm: 60, jail: 30 };
const PHASES = { vm: 'drain_vms', jail: 'drain_jails' };

const PROTECTED: Record<string, Record<string, number>> = {
	leto: { 'vm:100': 41, 'jail:203': 43 },
	paul: { 'vm:110': 42 }
};

const runs: DemoRun[] = [];
const maintenance: Record<string, NodeMaintenance> = {};
const away: DemoAway[] = [];
const policies = new Map<number, DemoPolicy>();
let nextOperation = 7000;
let nextGuest = 1;
let nextTask = 90000;
let nextRun = 1;

const iso = (at = Date.now()) => new Date(at).toISOString();
const key = (guest: { guestType: string; guestId: number }) =>
	`${guest.guestType}:${guest.guestId}`;

function peerId(peers: DemoPowerPeer[], hostname: string): string {
	return peers.find((peer) => peer.hostname === hostname)?.id ?? `node-${hostname}`;
}

function ensurePolicies(peers: DemoPowerPeer[], guests: Record<string, DemoPowerGuest[]>) {
	for (const [node, entries] of Object.entries(PROTECTED)) {
		for (const [guestKey, id] of Object.entries(entries)) {
			if (policies.has(id)) continue;
			const guest = guests[node]?.find((entry) => key(entry) === guestKey);
			if (!guest) continue;
			const home = peerId(peers, node);
			policies.set(id, {
				id,
				name: `${guest.name} protection`,
				guestType: guest.guestType,
				guestId: guest.guestId,
				home,
				activeNodeId: home,
				sourceNodeId: home,
				transitionState: 'completed',
				transitionRunId: `demo-run-${nextRun++}`,
				pendingTarget: '',
				doneAt: 0
			});
		}
	}
}

function settlePolicies() {
	for (const policy of policies.values()) {
		if (!policy.pendingTarget || Date.now() < policy.doneAt) continue;
		policy.activeNodeId = policy.pendingTarget;
		policy.sourceNodeId = policy.pendingTarget;
		policy.pendingTarget = '';
		policy.transitionState = 'completed';
	}
	for (const entry of away) {
		if (entry.returnsAt !== null && Date.now() >= entry.returnsAt) entry.returnsAt = -1;
	}
}

function protectedHere(node: string, guest: { guestType: string; guestId: number }, home: string) {
	const id = PROTECTED[node]?.[key(guest)];
	if (id === undefined) return null;
	const policy = policies.get(id);
	return policy && policy.activeNodeId === home ? id : null;
}

function awayFrom(node: string, guest: { guestType: string; guestId: number }) {
	return away.some(
		(entry) => entry.node === node && key(entry.guest) === key(guest) && entry.returnsAt !== -1
	);
}

function plannedGuest(guest: DemoPowerGuest, step: number): PowerPlannedGuest {
	return {
		guestType: guest.guestType,
		guestId: guest.guestId,
		name: guest.name,
		startOrder: guest.startOrder,
		startAtBoot: guest.startAtBoot,
		step,
		timeoutSeconds: TIMEOUTS[guest.guestType],
		plan: 'stop',
		running: guest.running,
		policyId: null,
		targetNodeId: '',
		handoffTargets: [],
		note: ''
	};
}

function stops(guests: DemoPowerGuest[], first = 1): PowerPlannedGuest[] {
	const planned: PowerPlannedGuest[] = [];
	let step = first - 1;
	for (const type of ['vm', 'jail'] as const) {
		let order: number | null = null;
		const tier = guests
			.filter((guest) => guest.running && guest.guestType === type)
			.sort((a, b) => b.startOrder - a.startOrder || a.guestId - b.guestId);
		for (const guest of tier) {
			if (guest.startOrder !== order) {
				step++;
				order = guest.startOrder;
			}
			planned.push(plannedGuest(guest, step));
		}
	}
	return planned;
}

function plan(
	node: string,
	guests: DemoPowerGuest[],
	peers: DemoPowerPeer[],
	withMaintenance: boolean
): PowerPlannedGuest[] {
	const home = peerId(peers, node);
	const present = guests.filter((guest) => !awayFrom(node, guest));
	if (!withMaintenance) return stops(present);
	const targets = peers.filter((peer) => peer.hostname !== node && !maintenance[peer.hostname]);
	const handoffs: PowerPlannedGuest[] = [];
	const rest: DemoPowerGuest[] = [];
	for (const guest of present) {
		const policyId = protectedHere(node, guest, home);
		if (policyId === null) {
			rest.push(guest);
			continue;
		}
		if (!targets.length) {
			if (guest.running) rest.push(guest);
			continue;
		}
		handoffs.push({
			...plannedGuest(guest, handoffs.length + 1),
			plan: 'handoff',
			policyId,
			targetNodeId: targets[0].id,
			handoffTargets: targets.map((target) => target.id)
		});
	}
	const stopped = stops(rest, handoffs.length + 1).map((guest) => {
		const policyId = protectedHere(node, guest, home);
		return policyId === null ? guest : { ...guest, policyId, note: 'no_handoff_target' };
	});
	return [...handoffs, ...stopped];
}

function estimate(planned: PowerPlannedGuest[]): number {
	const steps = new Map<number, number>();
	for (const guest of planned) {
		if (guest.plan !== 'stop' || !guest.running) continue;
		steps.set(guest.step, Math.max(steps.get(guest.step) ?? 0, guest.timeoutSeconds));
	}
	return [...steps.values()].reduce((total, seconds) => total + seconds, 0);
}

function summary(op: PowerOperation): string {
	const done = op.guests.filter((guest) => guest.status === 'done');
	const handed = done.filter((guest) => guest.result === 'handed_off').length;
	const migrated = done.filter((guest) => guest.result === 'migrated').length;
	const stopped = done.length - handed - migrated;
	if (!done.length) return 'No guests were running.';
	const parts: string[] = [];
	const add = (verb: string, count: number) =>
		parts.push(
			parts.length
				? `${verb.toLowerCase()} ${count}`
				: `${verb} ${count} ${count === 1 ? 'guest' : 'guests'}`
		);
	if (handed) add('Handed off', handed);
	if (migrated) add('Migrated', migrated);
	if (stopped || !parts.length) add('Stopped', stopped);
	return `${parts.join(', ')}.`;
}

function finishMoves(run: DemoRun) {
	for (const guest of run.op.guests) {
		if (guest.status !== 'done' || guest.plan === 'stop') continue;
		if (away.some((entry) => entry.operationId === run.op.id && key(entry.guest) === key(guest)))
			continue;
		if (guest.plan === 'handoff' && guest.policyId != null) {
			const policy = policies.get(guest.policyId);
			if (policy) {
				policy.activeNodeId = guest.targetNodeId;
				policy.transitionRunId = `demo-run-${nextRun++}`;
			}
		}
		away.push({
			node: run.node,
			operationId: run.op.id,
			returnsAt: null,
			taskId: null,
			guest: {
				guestType: guest.guestType,
				guestId: guest.guestId,
				name: guest.name,
				kind: guest.plan === 'handoff' ? 'failover' : 'migrate',
				policyId: guest.policyId ?? null,
				currentNodeId: guest.targetNodeId,
				targetPools: {},
				automatic: false
			}
		});
	}
}

function settle(run: DemoRun) {
	const { op } = run;
	if (op.status !== 'running') return;
	const elapsed = Date.now() - run.began;
	for (const guest of op.guests) {
		if (guest.status === 'done') continue;
		const start = run.starts.get(guest.id) ?? 0;
		if (elapsed < start) continue;
		guest.taskId ??= guest.plan === 'stop' ? nextTask++ : null;
		guest.startedAt ??= iso(run.began + start);
		if (elapsed >= start + STEP_MS) {
			guest.status = 'done';
			guest.result =
				guest.plan === 'handoff' ? 'handed_off' : guest.plan === 'migrate' ? 'migrated' : 'stopped';
			guest.finishedAt = iso(run.began + start + STEP_MS);
		} else {
			guest.status = 'running';
		}
	}
	op.updatedAt = iso();
	if (elapsed >= run.movesEnd) finishMoves(run);
	if (elapsed >= run.drainEnd && op.maintenance && maintenance[run.node]?.state === 'entering') {
		maintenance[run.node] = { ...maintenance[run.node], state: 'active', updatedAt: iso() };
	}
	if (op.action === 'maintenance' && elapsed >= run.drainEnd) {
		op.status = 'success';
		op.phase = 'maintenance_active';
		op.finishedAt = iso();
		op.message = summary(op);
		return;
	}
	if (elapsed >= run.drainEnd + COMMAND_MS + BACK_MS) {
		op.status = 'success';
		op.phase = 'completed';
		op.finishedAt = iso();
		op.message =
			op.action === 'reboot'
				? `The host rebooted. ${summary(op)}`
				: `The host was powered off and has started again. ${summary(op)}`;
		if (op.maintenance && op.exitAfterBoot) delete maintenance[run.node];
		return;
	}
	if (elapsed >= run.drainEnd) {
		op.phase = elapsed >= run.drainEnd + COMMAND_MS ? 'waiting_for_host' : 'host_command';
		op.message = summary(op);
		return;
	}
	if (elapsed < PLANNING_MS) {
		op.phase = 'planning';
		return;
	}
	if (op.maintenance && elapsed < PLANNING_MS + ENTER_MS) {
		op.phase = 'entering_maintenance';
		return;
	}
	const current = op.guests.find((guest) => guest.status === 'running');
	if (!current) return;
	op.phase =
		current.plan === 'handoff'
			? 'handoff'
			: current.plan === 'migrate'
				? 'migrate'
				: PHASES[current.guestType as 'vm' | 'jail'];
}

function moveBack(run: DemoRun): PowerMoveBack[] {
	return away
		.filter((entry) => entry.operationId === run.op.id && entry.returnsAt !== -1)
		.map((entry) => entry.guest);
}

function view(run: DemoRun): PowerOperation {
	const active = ['running', 'needs_attention'].includes(run.op.status);
	return { ...run.op, moveBack: run.op.maintenance && !active ? moveBack(run) : [] };
}

function withoutGuests(op: PowerOperation) {
	const { guests: _guests, moveBack: _moveBack, ...rest } = op;
	return rest;
}

function operationGuest(id: number, guest: PowerPlannedGuest): PowerOperationGuest {
	return {
		id: nextGuest++,
		operationId: id,
		guestType: guest.guestType,
		guestId: guest.guestId,
		name: guest.name,
		step: guest.step,
		startOrder: guest.startOrder,
		plan: guest.plan,
		policyId: guest.policyId ?? null,
		targetNodeId: guest.targetNodeId,
		wasRunning: guest.running,
		startAtBoot: guest.startAtBoot,
		timeoutSeconds: guest.timeoutSeconds,
		status: 'pending',
		result: '',
		taskId: null,
		error: '',
		startedAt: null,
		finishedAt: null
	};
}

function applyPlacements(
	planned: PowerPlannedGuest[],
	placements: PowerGuestPlacement[]
): PowerPlannedGuest[] {
	const chosen = new Map(placements.map((placement) => [key(placement), placement]));
	const moves: PowerPlannedGuest[] = [];
	const rest: PowerPlannedGuest[] = [];
	for (const guest of planned) {
		const placement = chosen.get(key(guest));
		const next = placement
			? {
					...guest,
					plan: placement.plan,
					targetNodeId: placement.plan === 'stop' ? '' : (placement.targetNodeId ?? '')
				}
			: guest;
		if (next.plan === 'stop' && !next.running) continue;
		(next.plan === 'stop' ? rest : moves).push(next);
	}
	moves.sort((a, b) => (a.plan === b.plan ? 0 : a.plan === 'handoff' ? -1 : 1));
	moves.forEach((guest, index) => (guest.step = index + 1));
	const offset = moves.length;
	const steps = [...new Set(rest.map((guest) => guest.step))].sort((a, b) => a - b);
	for (const guest of rest) guest.step = offset + steps.indexOf(guest.step) + 1;
	return [...moves, ...rest];
}

export function demoNodeMaintenance(hostname: string): NodeMaintenance | null {
	return maintenance[hostname] ?? null;
}

export function demoPowerRoutes(
	path: string,
	method: string,
	body: Record<string, unknown>,
	hostname: string,
	peers: DemoPowerPeer[],
	guests: Record<string, DemoPowerGuest[]>
) {
	ensurePolicies(peers, guests);
	settlePolicies();
	const ok = (data: unknown, message = 'ok') => ({
		status: 200,
		ok: true,
		headers: {},
		data: { status: 'success', message, data }
	});
	if (path === '/cluster/replication/policies' && method === 'GET') {
		return ok(
			[...policies.values()].map((policy) => ({
				id: policy.id,
				name: policy.name,
				guestType: policy.guestType,
				guestId: policy.guestId,
				sourceNodeId: policy.sourceNodeId,
				activeNodeId: policy.activeNodeId,
				transitionState: policy.transitionState,
				transitionRunId: policy.transitionRunId,
				enabled: true,
				targets: peers.map((peer, index) => ({
					id: policy.id * 10 + index,
					policyId: policy.id,
					nodeId: peer.id,
					weight: 100 - index * 10
				}))
			})),
			'replication_policies_listed'
		);
	}
	if (path === '/cluster/replication/events' && method === 'GET') {
		return ok([], 'replication_events_listed');
	}
	if (path === '/cluster/replication/ha' && method === 'GET') {
		return ok(
			{ state: 'armed', supported: true, shutdownPolicy: 'conditional', freezes: [] },
			'replication_ha_status'
		);
	}
	if (path === '/cluster/replication/quarantine' && method === 'GET') {
		return ok({ entries: [], unreachable: [] }, 'replication_quarantine_listed');
	}
	let match = path.match(/^\/cluster\/replication\/policies\/(\d+)\/failover$/);
	if (match && method === 'POST') {
		const policy = policies.get(Number(match[1]));
		const target = typeof body.targetNodeId === 'string' ? body.targetNodeId : '';
		if (!policy || !target) return null;
		policy.transitionRunId = `demo-run-${nextRun++}`;
		policy.transitionState = 'catchup';
		policy.pendingTarget = target;
		policy.doneAt = Date.now() + RETURN_MS;
		for (const entry of away) {
			if (entry.guest.policyId === policy.id && entry.returnsAt === null) {
				entry.returnsAt = policy.doneAt;
			}
		}
		return ok(null, 'replication_policy_failover_queued');
	}
	match = path.match(/^\/(vm|jail)\/(\d+)\/migrations$/);
	if (match && method === 'POST') {
		const entry = away.find(
			(candidate) =>
				candidate.returnsAt === null &&
				candidate.guest.kind === 'migrate' &&
				candidate.guest.guestType === match![1] &&
				candidate.guest.guestId === Number(match![2]) &&
				candidate.guest.currentNodeId === peerId(peers, hostname)
		);
		if (!entry) return null;
		entry.taskId = nextTask++;
		entry.returnsAt = Date.now() + RETURN_MS;
		return ok(
			{ taskId: entry.taskId, guestId: entry.guest.guestId, outcome: 'queued' },
			`${match[1]}_migration_queued`
		);
	}
	match = path.match(/^\/tasks\/lifecycle\/(\d+)$/);
	if (match && method === 'GET') {
		const entry = away.find((candidate) => candidate.taskId === Number(match![1]));
		if (!entry) return null;
		const done = entry.returnsAt === -1;
		return ok(
			{
				id: entry.taskId,
				guestType: entry.guest.guestType,
				guestId: entry.guest.guestId,
				action: 'migrate',
				source: 'user',
				status: done ? 'success' : 'running',
				createdAt: iso(),
				updatedAt: iso()
			},
			'lifecycle_task'
		);
	}
	return null;
}

export function demoPower(
	node: string,
	path: string,
	method: string,
	body: Record<string, unknown>,
	query: URLSearchParams,
	guests: DemoPowerGuest[],
	peers: DemoPowerPeer[]
) {
	const ok = (data: unknown, status = 200) => ({
		status,
		ok: true,
		headers: {},
		data: { status: 'success', message: 'host_power', data }
	});
	const fail = (message: string, status = 409) => ({
		status,
		ok: false,
		headers: {},
		data: { status: 'error', message, error: message }
	});
	settlePolicies();
	const mine = runs.filter((run) => run.node === node);
	mine.forEach((run) => settle(run));
	const active = mine.find((run) => ['running', 'needs_attention'].includes(run.op.status));
	const clustered = peers.length > 1;

	if (!path && method === 'GET') {
		return ok({
			supported: true,
			clustered,
			reason: '',
			activeOperation: active ? view(active) : null,
			console: { script: node === 'alia' ? 'modified' : 'current' },
			maintenance: maintenance[node] ?? null
		});
	}

	const action = body.action;
	const validAction = action === 'reboot' || action === 'poweroff' || action === 'maintenance';
	const withMaintenance = action === 'maintenance' || body.maintenance === true;

	if (path === 'preflight' && method === 'POST') {
		if (!validAction) return fail('invalid_power_action', 400);
		const planned = plan(node, guests, peers, withMaintenance);
		const home = peerId(peers, node);
		const owned = guests.filter((guest) => protectedHere(node, guest, home) !== null);
		const blockers = active
			? [{ kind: 'power_operation_active', message: 'A reboot or shutdown is already running' }]
			: [];
		if (action === 'maintenance' && maintenance[node]?.state === 'active') {
			blockers.push({
				kind: 'node_already_in_maintenance',
				message: 'This node is already in maintenance'
			});
		}
		const warnings = [];
		if (clustered && node === 'leto') {
			warnings.push({
				kind: 'node_is_leader',
				message: 'This node leads the cluster; leadership moves to another node first'
			});
		}
		if (clustered && !withMaintenance && owned.length) {
			warnings.push({
				kind: 'protected_guests_no_maintenance',
				message: `${owned.length} protected ${owned.length === 1 ? 'guest' : 'guests'} owned here stay down until the node is back; maintenance would hand them to another node first`
			});
		}
		for (const guest of planned.filter((entry) => entry.note === 'no_handoff_target')) {
			warnings.push({
				kind: 'no_handoff_target',
				message: `No other node can take ${guest.guestType === 'vm' ? 'VM' : 'jail'} ${guest.name} right now, so it stays here`
			});
		}
		return ok({
			action,
			maintenance: withMaintenance,
			clustered,
			supported: true,
			reason: '',
			guests: planned,
			targetNodes: withMaintenance
				? peers
						.filter((peer) => peer.hostname !== node && !maintenance[peer.hostname])
						.map((peer) => ({ id: peer.id, hostname: peer.hostname }))
				: [],
			estimatedSeconds: estimate(planned),
			blockers,
			warnings
		});
	}

	if (path === 'maintenance/exit' && method === 'POST') {
		const nodeId = typeof body.nodeId === 'string' ? body.nodeId : '';
		const target = nodeId ? (peers.find((peer) => peer.id === nodeId)?.hostname ?? '') : node;
		if (!target || !maintenance[target]) return fail('node_not_in_maintenance');
		if (active?.op.maintenance && target === node) return fail('power_operation_in_progress');
		delete maintenance[target];
		return ok(null);
	}

	if (path === 'operations' && method === 'GET') {
		const size = Math.min(Math.max(Number(query.get('size')) || 100, 1), 500);
		const page = Math.max(Number(query.get('page')) || 1, 1);
		const field = query.get('sort[0][field]') || 'id';
		const direction = query.get('sort[0][dir]') === 'asc' ? 1 : -1;
		const value = (op: PowerOperation) => String(op[field as keyof PowerOperation] ?? '');
		const sorted = [...mine]
			.map((run) => run.op)
			.sort((a, b) =>
				field === 'id'
					? (a.id - b.id) * direction
					: value(a).localeCompare(value(b)) * direction || (a.id - b.id) * direction
			);
		return ok({
			last_page: Math.max(1, Math.ceil(sorted.length / size)),
			data: sorted.slice((page - 1) * size, page * size).map(withoutGuests)
		});
	}

	if (path === 'operations' && method === 'POST') {
		if (!validAction) return fail('invalid_power_action', 400);
		if (active) return fail('power_operation_in_progress');
		if (withMaintenance && !clustered) return fail('maintenance_requires_cluster');
		const id = nextOperation++;
		const now = iso();
		const placements = Array.isArray(body.guests) ? (body.guests as PowerGuestPlacement[]) : [];
		const planned = withMaintenance
			? applyPlacements(plan(node, guests, peers, true), placements)
			: plan(node, guests, peers, false);
		const op: PowerOperation = {
			id,
			uuid: `demo-power-${id}`,
			action: action as string,
			source: 'user',
			requestedBy: 'admin',
			status: 'running',
			phase: 'planning',
			message: '',
			error: '',
			deadline: null,
			startedAt: now,
			finishedAt: null,
			createdAt: now,
			updatedAt: now,
			maintenance: withMaintenance,
			exitAfterBoot: withMaintenance && body.exitAfterBoot === true,
			reason: typeof body.reason === 'string' ? body.reason : '',
			guests: planned.map((guest) => operationGuest(id, guest)),
			moveBack: []
		};
		const starts = new Map<number, number>();
		let at = PLANNING_MS + (withMaintenance ? ENTER_MS : 0);
		for (const guest of op.guests.filter((entry) => entry.plan !== 'stop')) {
			starts.set(guest.id, at);
			at += STEP_MS;
		}
		const movesEnd = at;
		const steps = [
			...new Set(op.guests.filter((entry) => entry.plan === 'stop').map((entry) => entry.step))
		].sort((a, b) => a - b);
		for (const guest of op.guests.filter((entry) => entry.plan === 'stop')) {
			starts.set(guest.id, movesEnd + steps.indexOf(guest.step) * STEP_MS);
		}
		if (withMaintenance && !maintenance[node]) {
			maintenance[node] = {
				nodeId: peerId(peers, node),
				state: 'entering',
				reason: op.reason,
				requestedBy: 'admin',
				operationUuid: op.uuid,
				exitAfterBoot: op.exitAfterBoot,
				bootId: 'demo-boot',
				requestedAt: now,
				updatedAt: now
			};
		}
		runs.push({
			node,
			op,
			began: Date.now(),
			starts,
			movesEnd,
			drainEnd: movesEnd + steps.length * STEP_MS
		});
		return ok(op, 202);
	}

	const match = path.match(/^operations\/(\d+)(?:\/([a-z-]+))?$/);
	const run = match ? mine.find((entry) => entry.op.id === Number(match[1])) : undefined;
	if (!match || !run) return fail('power_operation_not_found', 404);
	const { op } = run;
	const command = match[2] ?? '';
	const running = op.status === 'running';
	const draining = running && op.phase.startsWith('drain_');

	if (!command && method === 'GET') return ok(view(run));
	if (method !== 'POST') return fail('power_operation_not_found', 404);

	switch (command) {
		case 'force-stop': {
			if (!draining) return fail('power_operation_not_active');
			for (const guest of op.guests) {
				if (guest.status === 'done' || guest.plan !== 'stop') continue;
				guest.status = 'done';
				guest.result = 'forced';
				guest.taskId ??= nextTask++;
				guest.startedAt ??= iso();
				guest.finishedAt = iso();
			}
			run.began = Date.now() - run.drainEnd;
			settle(run);
			return ok(view(run), 202);
		}
		case 'cancel': {
			if (!running || ['host_command', 'waiting_for_host'].includes(op.phase)) {
				return fail('power_operation_not_cancellable');
			}
			for (const guest of op.guests) {
				if (guest.status === 'pending') guest.status = 'skipped';
				if (guest.status === 'running') {
					guest.status = 'done';
					guest.result =
						guest.plan === 'handoff'
							? 'handed_off'
							: guest.plan === 'migrate'
								? 'migrated'
								: 'stopped';
					guest.finishedAt = iso();
				}
			}
			finishMoves(run);
			op.status = 'cancelled';
			op.message = op.maintenance
				? 'Cancelled. Guests already moved or stopped stay that way, and the node stays in maintenance.'
				: 'Cancelled. Guests that were already stopped stay stopped.';
			op.finishedAt = iso();
			op.updatedAt = iso();
			return ok(view(run), 202);
		}
		case 'resume':
			return fail('power_operation_no_decision_pending');
		case 'start-guests': {
			if (running) return fail('power_operation_still_running');
			const order = [...op.guests]
				.filter((guest) => guest.wasRunning && guest.plan === 'stop')
				.sort(
					(a, b) =>
						(a.guestType === 'jail' ? 0 : 1) - (b.guestType === 'jail' ? 0 : 1) ||
						a.startOrder - b.startOrder
				);
			return ok(
				order.map((guest) => ({
					guestType: guest.guestType,
					guestId: guest.guestId,
					name: guest.name,
					taskId: nextTask++
				})),
				202
			);
		}
		default:
			return fail('power_operation_not_found', 404);
	}
}
