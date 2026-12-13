<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateDescription, updateName } from '$lib/api/jail/jail';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { vmCode } from '../../VMs/vms';
	import { jailError } from '../jails';

	let {
		hostname,
		jail,
		onClose,
		onSaved
	}: { hostname: string; jail: Jail; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const target = untrack(() => jail);
	const original = target.description ?? '';
	const encoder = new TextEncoder();

	let name = $state(target.name);
	let description = $state(original);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: 'name' | 'description'; message: string; value: string } | null>(
		null
	);
	let closed = false;

	onDestroy(() => (closed = true));

	let nameIssue = $derived(
		!name.trim()
			? 'Required'
			: !/^[A-Za-z0-9_-]+$/.test(name.trim())
				? 'Use letters, digits, hyphens and underscores'
				: ''
	);
	let descriptionIssue = $derived(
		encoder.encode(description).length > 1024 ? 'Use at most 1024 bytes' : ''
	);
	let changed = $derived(name.trim() !== target.name || description !== original);

	function problem(field: 'name' | 'description'): string {
		const value = field === 'name' ? name : description;
		if (rejected && rejected.field === field && rejected.value === value) return rejected.message;
		const issue = field === 'name' ? nameIssue : descriptionIssue;
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return field === 'name' && !touched ? '' : issue === 'Required' ? '' : issue;
	}

	async function submit() {
		attempted = true;
		if (saving || nameIssue || descriptionIssue || !changed) return;
		saving = true;
		saveError = '';
		try {
			const steps: ['name' | 'description', () => ReturnType<typeof updateName>][] = [];
			if (name.trim() !== target.name) {
				steps.push(['name', () => updateName(target.ctId, name.trim(), hostname)]);
			}
			if (description !== original) {
				steps.push(['description', () => updateDescription(target.ctId, description, hostname)]);
			}
			for (const [field, step] of steps) {
				const response = await step();
				if (closed) return;
				if (response.status === 'success') continue;
				const code = vmCode(response);
				if (code === 'invalid_vm_name') {
					rejected = {
						field,
						value: name,
						message: 'Use letters, digits, hyphens and underscores'
					};
				} else if (code === 'jail_name_already_in_use') {
					rejected = { field, value: name, message: 'Another jail has this name' };
				} else if (code === 'invalid_description') {
					rejected = { field, value: description, message: 'Use at most 1024 bytes' };
				} else {
					saveError = jailError(response, 'The changes couldn’t be saved.');
				}
				onSaved();
				return;
			}
			toast.success(`${name.trim()} saved`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = 'The changes couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Edit Jail — {target.name}"
	icon="icon-[lucide--pencil]"
	description="The jail’s name and description."
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="How the jail is shown in Sylve. Letters, digits, hyphens and underscores. Renaming doesn’t need the jail to stop."
		error={problem('name')}
	>
		<Input
			id="{id}-name"
			value={name}
			placeholder="Name for the jail"
			disabled={saving}
			autocomplete="off"
			spellcheck={false}
			oninput={(event) => (name = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem('name') ? true : undefined}
			aria-describedby={problem('name') ? `${id}-name-error` : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Notes for you and other admins. Up to 1024 bytes."
		error={problem('description')}
	>
		<Textarea
			id="{id}-description"
			value={description}
			rows={4}
			placeholder="Optional Notes"
			class="min-h-24"
			disabled={saving}
			oninput={(event) => (description = event.currentTarget.value)}
			aria-invalid={problem('description') ? true : undefined}
			aria-describedby={problem('description') ? `${id}-description-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
