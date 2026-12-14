<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateContainerOptions } from '$lib/api/container/container';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { ContainerDetail } from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { createError, whole } from '../Create/create';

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

	let boot = $state(target.startAtBoot);
	let order = $state(String(target.startOrder));
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let closed = false;

	let parsed = $derived(whole(order || '0', 0, 1_000_000));
	let issue = $derived(parsed === null ? 'A whole number' : '');
	let changed = $derived(boot !== target.startAtBoot || parsed !== target.startOrder);

	onDestroy(() => (closed = true));

	function problem(): string {
		if (typing(`${id}-order`)) return '';
		return attempted || order.trim() ? issue : '';
	}

	async function save() {
		attempted = true;
		if (saving || issue || !changed || parsed === null) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await updateContainerOptions(
				target.ocId,
				{ startAtBoot: boot, startOrder: parsed },
				hostname
			);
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
	title="Edit Startup"
	icon="icon-[lucide--power]"
	description="Change whether the container starts with the node."
	{saving}
	{changed}
	{error}
	{detail}
	onSubmit={() => void save()}
	{onClose}
>
	<Toggle
		id="{id}-boot"
		label="Start at Boot"
		help="Start the container when the node starts."
		checked={boot}
		disabled={saving}
		onChange={(value) => (boot = value)}
	/>
	{#if boot}
		<FieldBlock
			id="{id}-order"
			label="Start Order"
			help="Lower numbers start first at boot."
			error={problem()}
		>
			<Input
				id="{id}-order"
				bind:value={order}
				placeholder="Order"
				inputmode="numeric"
				autocomplete="off"
				disabled={saving}
				aria-invalid={problem() ? true : undefined}
			/>
		</FieldBlock>
	{/if}
</EditDialog>
