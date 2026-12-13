<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { optionProblem } from './options';

	let {
		title,
		icon,
		description,
		label,
		help,
		placeholder,
		value,
		done,
		save,
		tools,
		onClose,
		onSaved
	}: {
		title: string;
		icon: string;
		description: string;
		label: string;
		help: string;
		placeholder: string;
		value: string;
		done: string;
		save: (value: string) => Promise<APIResponse>;
		tools?: Snippet<[(next: string) => void]>;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => value);

	let text = $state(original);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let changed = $derived(text !== original);

	async function submit() {
		if (saving || !changed) return;
		saving = true;
		saveError = '';
		const fallback = 'The changes couldn’t be saved.';
		try {
			const response = await save(text);
			if (closed) return;
			if (response.status === 'success') {
				toast.success(
					untrack(() => done),
					{ position: 'bottom-center' }
				);
				onSaved();
				onClose();
				return;
			}
			const found = optionProblem(response, fallback);
			if (found.field === 'text') rejected = { message: found.message, value: text };
			else saveError = found.message;
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	{title}
	{icon}
	{description}
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-text"
		{label}
		{help}
		error={rejected?.value === text ? rejected.message : ''}
	>
		{#snippet extra()}
			{@render tools?.((next) => (text = next))}
		{/snippet}
		<Textarea
			id="{id}-text"
			value={text}
			{placeholder}
			rows={10}
			class="min-h-48 font-mono text-xs"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (text = event.currentTarget.value)}
			aria-invalid={rejected?.value === text ? true : undefined}
			aria-describedby={rejected?.value === text ? `${id}-text-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
