<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyExtraBhyveOptions } from '$lib/api/vm/vm';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../Create/Field.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { extraIssue, extraLines, optionProblem } from './options';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		onClose,
		onSaved
	}: { hostname: string; vm: VM; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const current = owner.extraBhyveOptions ?? [];
	const fallback = 'The options couldn’t be saved.';

	let text = $state(current.join('\n'));
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let lines = $derived(extraLines(text));
	let issue = $derived(extraIssue(lines));
	let changed = $derived(
		lines.length !== current.length || lines.some((line, index) => line !== current[index])
	);

	function problem(): string {
		if (rejected?.value === text) return rejected.message;
		return !typing(`${id}-extra`) && (attempted || touched) ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyExtraBhyveOptions(owner.rid, lines, { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`Extra bhyve options saved for ${owner.name}`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const found = optionProblem(response, fallback);
			if (found.field === 'extra') rejected = { message: found.message, value: text };
			else saveError = found.message;
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Extra bhyve Options — {owner.name}"
	icon="icon-[lucide--terminal]"
	description="Extra bhyve arguments for {owner.name}."
	size="sm:max-w-xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-extra"
		label="Options"
		help="Advanced: extra bhyve arguments, one per line. They’re added to the VM’s configuration as they are, so a wrong one can stop it from starting."
		error={problem()}
	>
		<Textarea
			id="{id}-extra"
			value={text}
			rows={6}
			placeholder="One Option per Line"
			class="min-h-32 font-mono text-sm"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (text = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem() ? true : undefined}
			aria-describedby={problem() ? `${id}-extra-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
