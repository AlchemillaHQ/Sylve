<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createBackupTarget } from '$lib/api/cluster/backups';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { BackupTarget } from '$lib/types/cluster/backups';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import { keyIssue, nameIssue, portIssue, requestError, rootIssue, sshHostIssue } from './targets';
	import { technicalDetail } from '../shared';

	let {
		targets,
		onClose,
		onDone
	}: { targets: BackupTarget[]; onClose: () => void; onDone: () => void } = $props();

	type Field = 'name' | 'sshHost' | 'sshPort' | 'backupRoot' | 'sshKey';

	const id = $props.id();
	const fallback = 'The target couldn’t be added.';

	let draft = $state({
		name: '',
		sshHost: '',
		sshPort: '22',
		backupRoot: '',
		sshKey: '',
		description: '',
		createBackupRoot: false,
		enabled: true
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let issues = $derived<Record<Field, string>>({
		name: nameIssue(draft.name, targets),
		sshHost: sshHostIssue(draft.sshHost),
		sshPort: portIssue(draft.sshPort),
		backupRoot: rootIssue(draft.backupRoot),
		sshKey: keyIssue(draft.sshKey)
	});

	function problem(field: Field): string {
		if (typing(`${id}-${field}`)) return '';
		const issue = issues[field];
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || Object.values(issues).some(Boolean)) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		const name = draft.name.trim();
		try {
			const response = await createBackupTarget({
				name,
				sshHost: draft.sshHost.trim(),
				sshPort: Number(draft.sshPort.trim()),
				sshKey: draft.sshKey.trim(),
				backupRoot: draft.backupRoot.trim(),
				createBackupRoot: draft.createBackupRoot,
				description: draft.description.trim(),
				enabled: draft.enabled
			});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = requestError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`${name} added`, { position: 'bottom-center' });
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, label: string, help: string, placeholder: string, mono = true)}
	{@const error = problem(field)}
	<FieldBlock id="{id}-{field}" {label} {help} {error}>
		<Input
			id="{id}-{field}"
			value={draft[field]}
			{placeholder}
			class={mono ? 'font-mono' : ''}
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			inputmode={field === 'sshPort' ? 'numeric' : undefined}
			oninput={(event) => (draft[field] = event.currentTarget.value)}
			onblur={() => touched.add(field)}
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${field}-error` : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title="New Backup Target"
	icon="icon-[mdi--server-network]"
	description="Add a backup server that backup jobs can send snapshots to over SSH."
	action="Add Target"
	busy="Connecting…"
	size="sm:max-w-xl"
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{@render text(
		'name',
		'Name',
		'Shown in backup jobs and restores. Each target needs its own name.',
		'Like Offsite NAS',
		false
	)}
	<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem]">
		{@render text(
			'sshHost',
			'SSH Host',
			'The backup server, as user@host. The host can be a name, an IPv4 address or an IPv6 address.',
			'Like root@backup.example.com'
		)}
		{@render text('sshPort', 'Port', 'The SSH port on the backup server. Usually 22.', 'Like 22')}
	</div>
	{@render text(
		'backupRoot',
		'Backup Root',
		'The ZFS dataset on the backup server that holds every backup sent to this target.',
		'Like tank/backups'
	)}
	{@const keyError = problem('sshKey')}
	<FieldBlock
		id="{id}-sshKey"
		label="SSH Private Key"
		help="The key Sylve signs in with. Its public key must already be in the user’s authorized_keys on the backup server. Keys with a passphrase don’t work."
		error={keyError}
	>
		<Textarea
			id="{id}-sshKey"
			value={draft.sshKey}
			rows={5}
			placeholder="Paste the whole private key"
			class="max-h-48 font-mono text-xs"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft.sshKey = event.currentTarget.value)}
			onblur={() => touched.add('sshKey')}
			aria-invalid={keyError ? true : undefined}
			aria-describedby={keyError ? `${id}-sshKey-error` : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Optional notes about this target, shown under its name."
	>
		<Input
			id="{id}-description"
			value={draft.description}
			placeholder="Optional"
			autocomplete="off"
			disabled={saving}
			oninput={(event) => (draft.description = event.currentTarget.value)}
		/>
	</FieldBlock>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-createBackupRoot"
			label="Create Backup Root"
			help="Create the backup root on the backup server if it doesn’t exist yet. Its pool must already exist. This can’t be changed later."
			checked={draft.createBackupRoot}
			disabled={saving}
			onChange={(value) => (draft.createBackupRoot = value)}
		/>
		<Toggle
			id="{id}-enabled"
			label="Enabled"
			help="Backup jobs only run against enabled targets. A disabled target keeps its settings."
			checked={draft.enabled}
			disabled={saving}
			onChange={(value) => (draft.enabled = value)}
		/>
	</div>
</EditDialog>
