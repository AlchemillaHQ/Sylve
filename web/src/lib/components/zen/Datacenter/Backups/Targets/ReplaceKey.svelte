<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateBackupTarget } from '$lib/api/cluster/backups';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { BackupTarget } from '$lib/types/cluster/backups';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import { endpoint, keyIssue, requestError, updateInput } from './targets';
	import { technicalDetail } from '../shared';

	let {
		target,
		onClose,
		onDone
	}: { target: BackupTarget; onClose: () => void; onDone: () => void } = $props();

	const id = $props.id();
	const fallback = 'The key couldn’t be replaced.';
	const original = untrack(() => target);

	let key = $state('');
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(keyIssue(key));
	let problem = $derived(
		typing(`${id}-key`) ? '' : attempted || (touched && issue !== 'Required') ? issue : ''
	);

	async function submit() {
		attempted = true;
		if (saving || issue) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await updateBackupTarget(
				original.id,
				updateInput(original, { sshKey: key.trim(), enabled: false })
			);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = requestError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`${original.name}: SSH key replaced`, { position: 'bottom-center' });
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
	title="Replace SSH Key"
	icon="icon-[lucide--key-round]"
	description="Replace the private key Sylve uses for {original.name}."
	action="Replace Key"
	busy="Checking…"
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-key"
		label="New SSH Private Key"
		help={`Sylve signs in to ${endpoint(original)} with the new key before saving it, so its public key must already be in authorized_keys there. Keys with a passphrase don’t work. ${original.name} stays disabled until you enable it.`}
		error={problem}
	>
		<Textarea
			id="{id}-key"
			value={key}
			rows={6}
			placeholder="Paste the whole private key"
			class="max-h-56 font-mono text-xs"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (key = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem ? true : undefined}
			aria-describedby={problem ? `${id}-key-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
