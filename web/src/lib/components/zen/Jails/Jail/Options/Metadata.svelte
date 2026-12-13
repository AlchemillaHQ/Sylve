<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyMetadata } from '$lib/api/jail/options';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { validateMetadata } from '$lib/utils/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { SvelteSet } from 'svelte/reactivity';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { optionProblem } from './options';

	type Text = 'meta' | 'env';

	let {
		hostname,
		jail,
		onClose,
		onSaved
	}: { hostname: string; jail: Jail; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const owner = untrack(() => jail);

	let draft = $state({ meta: owner.metadataMeta, env: owner.metadataEnv });
	const touched = new SvelteSet<Text>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let issues = $derived.by(() => {
		const found: Partial<Record<Text, string>> = {};
		for (const field of ['meta', 'env'] as const) {
			if (draft[field].length > 2048) found[field] = 'Use at most 2048 characters';
			else if (!validateMetadata(draft[field])) found[field] = 'Use one KEY=VALUE per line';
		}
		return found;
	});
	let changed = $derived(draft.meta !== owner.metadataMeta || draft.env !== owner.metadataEnv);

	function problem(field: Text): string {
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		return attempted || touched.has(field) ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !changed || Object.keys(issues).length > 0) return;
		saving = true;
		saveError = '';
		const fallback = 'The metadata couldn’t be saved.';
		try {
			const response = await modifyMetadata(owner.ctId, draft.meta, draft.env, { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`Metadata saved for ${owner.name}`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			saveError = optionProblem(response, fallback).message;
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Metadata — {owner.name}"
	icon="icon-[lucide--tags]"
	description="Values stored with the jail and visible inside it."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	{#each [['meta', 'Metadata', 'KEY=VALUE lines stored with the jail (meta) and readable from inside it.'], ['env', 'Environment', 'KEY=VALUE lines the jail can read as its environment (env).']] as [field, label, help] (field)}
		{@const key = field as Text}
		<FieldBlock id="{id}-{key}" {label} {help} error={problem(key)}>
			<Textarea
				id="{id}-{key}"
				value={draft[key]}
				placeholder={label}
				rows={5}
				class="font-mono text-xs"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (draft[key] = event.currentTarget.value)}
				onblur={() => touched.add(key)}
				aria-invalid={problem(key) ? true : undefined}
				aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
			/>
		</FieldBlock>
	{/each}
</EditDialog>
