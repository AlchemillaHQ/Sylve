<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { renameContainerStack } from '$lib/api/container/container';
	import { Input } from '$lib/components/ui/input/index.js';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../VMs/Create/Field.svelte';
	import EditDialog from '../VMs/VM/EditDialog.svelte';

	let {
		hostname,
		stack,
		title,
		onClose,
		onDone
	}: {
		hostname: string;
		stack: string;
		title: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const name = untrack(() => stack);
	const before = untrack(() => (title === stack ? '' : title));

	let value = $state(before);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let closed = false;

	let issue = $derived([...value.trim()].length > 63 ? 'At most 63 characters' : '');

	onDestroy(() => (closed = true));

	async function save() {
		if (saving || issue) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await renameContainerStack(name, value.trim(), hostname);
			if (closed) return;
			if (isAPIResponse(result) && result.status !== 'success') {
				const problem = describeContainerError(result);
				error = problem.title;
				detail = problem.detail;
				return;
			}
			toast.success(value.trim() ? `Stack renamed to ${value.trim()}` : 'Stack name reset', {
				position: 'bottom-center'
			});
			onDone();
			onClose();
		} catch {
			if (!closed) error = 'The stack couldn’t be renamed.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Rename Stack"
	icon="icon-[lucide--layers]"
	description="Change the name the {name} stack is shown under."
	{saving}
	changed={value.trim() !== before && !issue}
	{error}
	{detail}
	action="Rename"
	busy="Renaming…"
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock
		id="{id}-title"
		label="Name"
		note={name}
		help="The name the stack is shown under. Leave it empty to show {name} again. Its containers, network and folders keep their names."
		error={issue}
	>
		<Input
			id="{id}-title"
			bind:value
			placeholder="Stack Name"
			autocomplete="off"
			disabled={saving}
			aria-invalid={issue ? true : undefined}
		/>
	</FieldBlock>
</EditDialog>
