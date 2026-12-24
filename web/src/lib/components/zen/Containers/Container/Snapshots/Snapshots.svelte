<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getSimpleContainers } from '$lib/api/container/container';
	import {
		NOT_STARTED_AFTER_ROLLBACK,
		createContainerSnapshot,
		deleteContainerSnapshot,
		finishedTask,
		listContainerSnapshots,
		rollbackContainerSnapshot,
		snapshotErrorCode
	} from '$lib/api/container/snapshots';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { containerTitle } from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import Shared from '../../../Snapshots/Snapshots.svelte';
	import type { SnapshotGuest } from '../../../Snapshots/snapshots';
	import { editBlock, isRunning } from '../../containers';
	import { getContainerPage } from '../context';
	import { fromContainer, snapshotProblem, warningText } from './snapshots';

	const page = getContainerPage();
	const { hostname, ocId } = page;
	const path = `/container/${ocId}`;
	const canTake = allowed('Guest.Snapshot', path);
	const canRollback = allowed('Guest.Snapshot.Rollback', path);

	let item = $derived(page.item);
	let live = $derived(page.live ?? undefined);
	let group = $state('');
	let stack = $derived(item ? item.stackTitle || item.stack : group);
	let members = $state.raw<{ ocId: number; title: string }[]>([]);
	let roots = $derived(item ? [`${item.pool}/sylve/containers/${ocId}`] : []);
	let all = $derived(
		members.length === 2
			? 'both containers'
			: members.length
				? `all ${members.length} containers`
				: 'all its containers'
	);

	async function loadMembers(signal: AbortSignal) {
		const list = await getSimpleContainers(hostname, signal).catch(() => null);
		if (!list) return;
		const own = list.find((entry) => entry.ocId === ocId);
		group = own ? own.stackTitle || own.stack : '';
		members = own?.stack
			? list
					.filter((entry) => entry.stack === own.stack)
					.sort((a, b) => a.ocId - b.ocId)
					.map((entry) => ({ ocId: entry.ocId, title: containerTitle(entry) }))
			: [];
	}

	function origin(taken: number): string | undefined {
		if (!stack) return undefined;
		const member = members.find((entry) => entry.ocId === taken);
		return member ? `Taken from ${member.title}` : undefined;
	}

	function block(can: boolean, refused: string): string {
		if (!item) return 'Loading';
		return can ? editBlock(item, live, true) : refused;
	}

	const guest: SnapshotGuest = {
		hostname,
		subject: 'container',
		get name() {
			if (!item) return null;
			return stack || containerTitle(item);
		},
		get running() {
			return item ? isRunning(item) : false;
		},
		get roots() {
			return roots;
		},
		contents: 'volumes and settings',
		storage: 'volumes',
		get takeNote() {
			const covered = stack
				? `It captures the volumes and settings of ${all} as they are right now.`
				: 'It captures the volumes and settings as they are right now.';
			return `${covered} Host directories and datasets other guests use aren’t included. Running containers aren’t paused, so files being written at that moment may be incomplete.`;
		},
		get notice() {
			return stack ? `Snapshots cover ${all} in ${stack}.` : undefined;
		},
		get takeLabel() {
			return stack ? 'Take Stack Snapshot' : undefined;
		},
		get rollbackNote() {
			return stack
				? `${all.charAt(0).toUpperCase()}${all.slice(1)} go back together. Running ones are stopped first and started again afterwards.`
				: undefined;
		},
		get deleteNote() {
			return stack ? `It’s removed for ${all} in the stack.` : undefined;
		},
		get blocks() {
			return {
				take: block(canTake, 'You can’t take snapshots of this container'),
				rollback: block(canRollback, 'You can’t roll this container back'),
				remove: block(canTake, 'You can’t delete snapshots of this container')
			};
		},
		list: async (signal) => {
			const [result] = await Promise.all([
				listContainerSnapshots(ocId, { hostname, signal }),
				loadMembers(signal)
			]);
			if (isAPIResponse(result)) return result;
			return result.map((snapshot) => ({
				...fromContainer(snapshot),
				origin: origin(snapshot.ocId)
			}));
		},
		take: async (label, description) => {
			const failure = await finishedTask(
				createContainerSnapshot(ocId, label, description, { hostname }),
				hostname
			);
			void page.refresh();
			return failure ?? { done: true };
		},
		rollback: async (id) => {
			const failure = await finishedTask(
				rollbackContainerSnapshot(ocId, id, { hostname }),
				hostname
			);
			if (!failure) return { warnings: [] };
			if (snapshotErrorCode(failure) === NOT_STARTED_AFTER_ROLLBACK)
				return { warnings: [NOT_STARTED_AFTER_ROLLBACK] };
			return failure;
		},
		remove: async (id) => {
			const failure = await finishedTask(deleteContainerSnapshot(ocId, id, { hostname }), hostname);
			void page.refresh();
			return failure ?? { status: 'success', message: 'container_snapshot_deleted' };
		},
		problem: snapshotProblem,
		warnings: warningText,
		setToolbar: page.setToolbar,
		onRefresh: page.onRefresh,
		refresh: () => void page.refresh()
	};
</script>

<Shared {guest} />
