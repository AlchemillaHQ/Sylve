<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateBackupTarget } from '$lib/api/cluster/backups';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { BackupTarget } from '$lib/types/cluster/backups';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { typing } from '../../../typing.svelte';
	import { endpoint, nameIssue, requestError, updateInput } from './targets';
	import { technicalDetail } from '../shared';

	let {
		target,
		targets,
		onClose,
		onDone
	}: {
		target: BackupTarget;
		targets: BackupTarget[];
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const fallback = 'The changes couldn’t be saved.';
	const original = untrack(() => target);

	let name = $state(original.name);
	let description = $state(original.description);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(nameIssue(name, targets, original.id));
	let problem = $derived(
		typing(`${id}-name`) ? '' : attempted || (touched && issue !== 'Required') ? issue : ''
	);
	let changed = $derived(
		name.trim() !== original.name.trim() || description.trim() !== original.description.trim()
	);

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await updateBackupTarget(
				original.id,
				updateInput(original, { name: name.trim(), description: description.trim() })
			);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = requestError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`${name.trim()} saved`, { position: 'bottom-center' });
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Edit {original.name}"
	icon="icon-[lucide--pencil]"
	description="Change the name or description of this backup target."
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="Shown in backup jobs and restores. Each target needs its own name."
		error={problem}
	>
		<Input
			id="{id}-name"
			value={name}
			placeholder="Like Offsite NAS"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (name = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem ? true : undefined}
			aria-describedby={problem ? `${id}-name-error` : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Optional notes about this target, shown under its name."
	>
		<Input
			id="{id}-description"
			value={description}
			placeholder="Optional"
			autocomplete="off"
			disabled={saving}
			oninput={(event) => (description = event.currentTarget.value)}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-connection"
		label="Connection"
		help="The SSH endpoint and backup root can’t change. To back up somewhere else, add a new target."
		labelFor={false}
	>
		<dl
			class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2"
			aria-labelledby="{id}-connection-heading"
		>
			<Fact label="SSH Endpoint" value={endpoint(original)} mono />
			<Fact
				label={original.createBackupRoot ? 'Backup Root · Created If Missing' : 'Backup Root'}
				value={original.backupRoot}
				mono
			/>
		</dl>
	</FieldBlock>
</EditDialog>
