<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		createVMSnapshot,
		deleteVMSnapshot,
		listVMSnapshots,
		rollbackVMSnapshot
	} from '$lib/api/vm/snapshots';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { DomainState } from '$lib/types/vm/vm';
	import { isAPIResponse } from '$lib/utils/http';
	import Shared from '../../../Snapshots/Snapshots.svelte';
	import type { SnapshotGuest } from '../../../Snapshots/snapshots';
	import { actionBlock } from '../../vms';
	import { getVMPage } from '../context';
	import { fromVM, rootsOf, snapshotProblem, warningText } from './snapshots';

	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const canTake = allowed('Guest.Snapshot', path);
	const canRollback = allowed('Guest.Snapshot.Rollback', path);

	let vm = $derived(page.vm);
	let roots = $derived(vm ? rootsOf(vm) : []);

	const guest: SnapshotGuest = {
		hostname,
		subject: 'VM',
		get name() {
			return vm?.name ?? null;
		},
		get running() {
			return vm?.state === DomainState.DomainRunning;
		},
		get roots() {
			return roots;
		},
		contents: 'disks and settings',
		storage: 'disks',
		takeNote:
			'It captures the disks and settings as they are right now. A running guest isn’t paused, so it’s like pulling the power at that moment.',
		get blocks() {
			if (!vm) return { take: 'Loading', rollback: 'Loading', remove: 'Loading' };
			return {
				take:
					actionBlock(vm, canTake, 'You can’t take snapshots of this VM') ||
					(roots.length ? '' : 'It has no ZFS disks to snapshot'),
				rollback: actionBlock(vm, canRollback, 'You can’t roll this VM back'),
				remove: actionBlock(vm, canTake, 'You can’t delete snapshots of this VM')
			};
		},
		list: async (signal) => {
			const result = await listVMSnapshots(rid, { hostname, signal });
			return isAPIResponse(result) ? result : result.map(fromVM);
		},
		take: (name, description) => createVMSnapshot(rid, name, description, { hostname }),
		rollback: (id) => rollbackVMSnapshot(rid, id, { hostname }),
		remove: (id) => deleteVMSnapshot(rid, id, { hostname }),
		problem: snapshotProblem,
		warnings: warningText,
		setToolbar: page.setToolbar,
		onRefresh: page.onRefresh,
		refresh: () => void page.refresh()
	};
</script>

<Shared {guest} />
