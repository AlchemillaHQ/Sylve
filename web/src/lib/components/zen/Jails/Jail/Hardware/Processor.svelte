<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyCPU } from '$lib/api/jail/hardware';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { vmCode } from '../../../VMs/vms';
	import { jailError } from '../../jails';

	let {
		hostname,
		jail,
		logicalCores,
		running,
		onClose,
		onSaved
	}: {
		hostname: string;
		jail: Jail;
		logicalCores: number;
		running: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => jail);
	const max = untrack(() => logicalCores);
	const live = untrack(() => running);

	let cores = $state(String(target.cores || 1));
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let value = $derived(/^\d+$/.test(cores.trim()) ? Number(cores.trim()) : null);
	let changed = $derived(value !== target.cores);
	let issue = $derived(
		!cores.trim()
			? 'Required'
			: value === null || value < 1
				? 'Use a whole number of at least 1'
				: max && value > max
					? `This node has ${max} ${max === 1 ? 'core' : 'cores'}`
					: ''
	);

	function problem(): string {
		if (rejected?.value === cores) return rejected.message;
		if (typing(`${id}-cores`)) return '';
		if (attempted) return issue;
		return touched && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed || value === null) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyCPU(target.ctId, value, { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`${target.name} can now use ${value} ${value === 1 ? 'core' : 'cores'}`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (vmCode(response) === 'invalid_cores') {
				rejected = {
					value: cores,
					message: max ? `Use 1 to ${max}` : 'This node doesn’t have that many cores'
				};
			} else {
				saveError = jailError(response, 'The cores couldn’t be changed.');
			}
		} catch {
			if (!closed) saveError = 'The cores couldn’t be changed.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Processor — {target.name}"
	icon="icon-[lucide--cpu]"
	description="How many cores the jail can use."
	size="sm:max-w-md"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-cores"
		label="Cores"
		help="How many of this node’s cores the jail can use{max
			? `, from 1 to ${max}`
			: ''}. Sylve picks the least busy ones.{live
			? ' It’s running, so this applies right away.'
			: ''}"
		error={problem()}
	>
		<Input
			id="{id}-cores"
			value={cores}
			inputmode="numeric"
			placeholder="Cores"
			autocomplete="off"
			class="font-mono"
			disabled={saving}
			oninput={(event) => (cores = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem() ? true : undefined}
			aria-describedby={problem() ? `${id}-cores-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
