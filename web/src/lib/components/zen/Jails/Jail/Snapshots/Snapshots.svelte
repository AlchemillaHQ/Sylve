<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		createJailSnapshot,
		deleteJailSnapshot,
		listJailSnapshots,
		rollbackJailSnapshot
	} from '$lib/api/jail/snapshots';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { isAPIResponse } from '$lib/utils/http';
	import Shared from '../../../Snapshots/Snapshots.svelte';
	import type { SnapshotGuest } from '../../../Snapshots/snapshots';
	import { editBlock, isRunning } from '../../jails';
	import { getJailPage } from '../context';
	import { fromJail, rootsOf, snapshotProblem, warningText } from './snapshots';

	const page = getJailPage();
	const { hostname, ctId } = page;
	const path = `/jail/${ctId}`;
	const canTake = allowed('Guest.Snapshot', path);
	const canRollback = allowed('Guest.Snapshot.Rollback', path);

	let jail = $derived(page.jail);
	let live = $derived(page.live ?? undefined);
	let roots = $derived(jail ? rootsOf(jail) : []);
	let busy = $derived(live?.pending ? editBlock(live, true) : '');

	const guest: SnapshotGuest = {
		hostname,
		subject: 'jail',
		get name() {
			return jail?.name ?? null;
		},
		get running() {
			return isRunning(live);
		},
		get roots() {
			return roots;
		},
		contents: 'files and settings',
		storage: 'files',
		takeNote:
			'It captures the jail’s files and settings as they are right now. A running jail isn’t paused, so files it’s writing at that moment may be incomplete.',
		get blocks() {
			if (!jail) return { take: 'Loading', rollback: 'Loading', remove: 'Loading' };
			return {
				take: canTake ? busy : 'You can’t take snapshots of this jail',
				rollback: canRollback ? busy : 'You can’t roll this jail back',
				remove: canTake ? busy : 'You can’t delete snapshots of this jail'
			};
		},
		list: async (signal) => {
			const result = await listJailSnapshots(ctId, { hostname, signal });
			return isAPIResponse(result) ? result : result.map(fromJail);
		},
		take: (name, description) => createJailSnapshot(ctId, name, description, { hostname }),
		rollback: (id) => rollbackJailSnapshot(ctId, id, { hostname }),
		remove: (id) => deleteJailSnapshot(ctId, id, { hostname }),
		problem: snapshotProblem,
		warnings: warningText,
		setToolbar: page.setToolbar,
		onRefresh: page.onRefresh,
		refresh: () => void page.refresh()
	};
</script>

<Shared {guest} />
