<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setTunable } from '$lib/api/system/tunables';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { Tunable } from '$lib/types/system/tunables';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorCode, isNumeric, tunableReason, valueProblem } from './tunables';

	let {
		hostname,
		tunable,
		onClose,
		onSaved
	}: {
		hostname: string;
		tunable: Tunable;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => tunable);

	let value = $state(original.value);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(valueProblem(original.type, value));
	let changed = $derived(value !== original.value);
	let fieldError = $derived.by(() => {
		if (rejected?.value === value) return rejected.message;
		if (typing(`${id}-value`)) return '';
		if (attempted) return issue;
		return touched && issue !== 'Required' ? issue : '';
	});

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		saveError = '';
		const next = isNumeric(original.type) ? value.trim() : value;
		try {
			const response = await setTunable(original.name, next, { hostname });
			if (closed) return;
			if (response.status !== 'success') {
				if (errorCode(response) === 'invalid_tunable_value') {
					rejected = { message: 'FreeBSD rejected this value', value };
				} else {
					saveError = tunableReason(response, 'The tunable couldn’t be changed.');
				}
				return;
			}
			toast.success(`Set ${original.name}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = 'The tunable couldn’t be changed.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={original.name}
	icon="icon-[mdi--tune-variant]"
	description="Change the value of {original.name}."
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-value"
		label="Value"
		note={original.type}
		help="Sylve applies it now and again at every boot."
		error={fieldError}
	>
		<Input
			id="{id}-value"
			{value}
			placeholder="Value"
			class="font-mono"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (value = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={fieldError ? true : undefined}
			aria-describedby={fieldError ? `${id}-value-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
