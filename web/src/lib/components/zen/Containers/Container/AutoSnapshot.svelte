<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateContainerOptions } from '$lib/api/container/container';
	import type { ContainerDetail } from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { createError } from '../Create/create';

	let {
		hostname,
		container,
		onClose,
		onSaved
	}: {
		hostname: string;
		container: ContainerDetail;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => container);

	let enabled = $state(target.autoSnapshot);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function save() {
		if (saving || enabled === target.autoSnapshot) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await updateContainerOptions(target.ocId, { autoSnapshot: enabled }, hostname);
			if (closed) return;
			if (isAPIResponse(result) && result.status !== 'success') {
				const problem = createError(result);
				error = problem.message;
				detail = problem.detail;
				return;
			}
			toast.success('Saved', { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) error = 'The changes couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Edit Snapshots"
	icon="icon-[lucide--camera]"
	description="Change whether a snapshot is taken before the image is updated."
	{saving}
	changed={enabled !== target.autoSnapshot}
	{error}
	{detail}
	onSubmit={() => void save()}
	{onClose}
>
	<Toggle
		id="{id}-auto"
		label="Snapshot Before Image Updates"
		help={target.stack
			? 'Take a snapshot of the whole stack before Update Image runs. The last 3 are kept.'
			: 'Take a snapshot before Update Image runs. The last 3 are kept.'}
		checked={enabled}
		disabled={saving}
		onChange={(value) => (enabled = value)}
	/>
</EditDialog>
