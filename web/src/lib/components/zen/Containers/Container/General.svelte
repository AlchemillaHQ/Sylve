<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		getSimpleContainers,
		updateContainer,
		updateContainerOptions
	} from '$lib/api/container/container';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { containerSpecOf, type ContainerDetail } from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { createError } from '../Create/create';

	const NAME = /^[A-Za-z0-9][A-Za-z0-9-]{0,62}$/;

	let {
		hostname,
		container,
		running,
		onClose,
		onSaved
	}: {
		hostname: string;
		container: ContainerDetail;
		running: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => container);
	const host = untrack(() => hostname);
	const live = untrack(() => running);

	let title = $state(target.title);
	let name = $state(target.name);
	let description = $state(target.description);
	let taken = $state.raw<Set<string>>(new Set());
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let rejected = $state<{ value: string; message: string } | null>(null);
	let closed = false;

	let renamed = $derived(name.trim() !== target.name);
	let changed = $derived(
		renamed || title.trim() !== target.title || description.trim() !== target.description.trim()
	);
	let titleIssue = $derived([...title.trim()].length > 63 ? 'At most 63 characters' : '');
	let nameIssue = $derived(
		!name.trim()
			? 'Required'
			: !NAME.test(name.trim())
				? 'Letters, digits and hyphens, starting with a letter or digit'
				: renamed && taken.has(name.trim().toLowerCase())
					? 'Another container has this name'
					: ''
	);

	void getSimpleContainers(host)
		.then((list) => {
			if (!closed) {
				taken = new Set(
					list
						.filter((other) => other.ocId !== target.ocId)
						.map((other) => other.name.toLowerCase())
				);
			}
		})
		.catch(() => undefined);

	onDestroy(() => (closed = true));

	function nameProblem(): string {
		if (rejected?.value === name) return rejected.message;
		if (typing(`${id}-name`)) return '';
		if (attempted) return nameIssue;
		return nameIssue === 'Required' ? '' : nameIssue;
	}

	async function save() {
		attempted = true;
		if (saving || !changed || titleIssue || nameIssue) return;
		saving = true;
		error = '';
		detail = '';
		try {
			if (title.trim() !== target.title || description.trim() !== target.description.trim()) {
				const result = await updateContainerOptions(
					target.ocId,
					{ title: title.trim(), description: description.trim() },
					hostname
				);
				if (closed) return;
				if (isAPIResponse(result) && result.status !== 'success') {
					const problem = createError(result);
					error = problem.message;
					detail = problem.detail;
					return;
				}
			}
			if (renamed) {
				const result = await updateContainer(
					target.ocId,
					{ ...containerSpecOf(target), name: name.trim() },
					hostname
				);
				if (closed) return;
				if (isAPIResponse(result)) {
					const problem = createError(result);
					if (problem.field === 'name') rejected = { value: name, message: problem.message };
					else {
						error = problem.message;
						detail = problem.detail;
					}
					onSaved();
					return;
				}
				toast.success(`Renaming ${target.name} to ${name.trim()}…`, { position: 'bottom-center' });
			} else {
				toast.success('Saved', { position: 'bottom-center' });
			}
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
	title="Edit General"
	icon="icon-[lucide--pencil]"
	description="Change the container’s names and description."
	{saving}
	{changed}
	{error}
	{detail}
	action={renamed ? 'Save and Recreate' : 'Save Changes'}
	busy="Saving…"
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock
		id="{id}-title"
		label="Display Name"
		help="The name Sylve shows for it. Leave it empty to show its name."
		error={titleIssue}
	>
		<Input
			id="{id}-title"
			bind:value={title}
			placeholder={target.name}
			autocomplete="off"
			disabled={saving}
			aria-invalid={titleIssue ? true : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-name"
		label="Name"
		help={target.stack
			? 'The other containers in its stack reach it by this name, so it can’t change.'
			: 'Letters, digits and hyphens. It’s also its hostname and its name on its network. Changing it recreates the container.'}
		error={nameProblem()}
	>
		<Input
			id="{id}-name"
			bind:value={name}
			placeholder="FreeBSD"
			autocomplete="off"
			spellcheck={false}
			class="font-mono"
			disabled={saving || Boolean(target.stack)}
			aria-invalid={nameProblem() ? true : undefined}
		/>
	</FieldBlock>
	<FieldBlock id="{id}-description" label="Description">
		<Textarea
			id="{id}-description"
			bind:value={description}
			placeholder="Optional"
			rows={4}
			disabled={saving}
		/>
	</FieldBlock>
	{#if renamed}
		<p class="text-muted-foreground text-xs leading-5">
			Saving recreates the container{live ? ' and restarts it' : ''}. Its volumes keep their data.
		</p>
	{/if}
</EditDialog>
