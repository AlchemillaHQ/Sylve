<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../typing.svelte';
	import FieldBlock from '../VMs/Create/Field.svelte';
	import EditDialog from '../VMs/VM/EditDialog.svelte';
	import type { Field, SnapshotGuest } from './snapshots';

	let {
		guest,
		onClose,
		onSaved
	}: { guest: SnapshotGuest; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const owner = untrack(() => guest);
	const name = owner.name ?? '';
	const encoder = new TextEncoder();

	let draft = $state({ name: '', description: '' });
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const name = draft.name.trim();
		if (!name) found.name = 'Required';
		else if (encoder.encode(name).length > 128) found.name = 'Max 128 characters';
		if (encoder.encode(draft.description.trim()).length > 4096) {
			found.description = 'Max 4096 bytes';
		}
		return found;
	});

	function problem(field: Field): string {
		if (rejected?.field === field && rejected.value === draft[field]) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0) return;
		saving = true;
		saveError = '';
		const label = draft.name.trim();
		try {
			const result = await owner.take(label, draft.description.trim());
			if (closed) return;
			if (!isAPIResponse(result)) {
				toast.success(`${label} taken`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const issue = owner.problem(result, 'The snapshot couldn’t be taken.');
			if (issue.field) {
				rejected = { field: issue.field, message: issue.message, value: draft[issue.field] };
			} else {
				saveError = issue.message;
			}
		} catch {
			if (!closed) saveError = 'The snapshot couldn’t be taken.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Take Snapshot — {name}"
	icon="icon-[lucide--camera]"
	description="Take a snapshot of {name}’s {owner.contents}."
	action="Take Snapshot"
	busy="Taking…"
	{saving}
	changed
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="How the snapshot is shown in Sylve. {owner.takeNote}"
		error={problem('name')}
	>
		<Input
			id="{id}-name"
			value={draft.name}
			placeholder="Name"
			disabled={saving}
			autocomplete="off"
			spellcheck={false}
			oninput={(event) => (draft.name = event.currentTarget.value)}
			onblur={() => touched.add('name')}
			aria-invalid={problem('name') ? true : undefined}
			aria-describedby={described('name')}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Optional notes about why you took it. Up to 4096 bytes."
		error={problem('description')}
	>
		<Textarea
			id="{id}-description"
			value={draft.description}
			rows={3}
			placeholder="Optional Notes"
			class="min-h-20"
			disabled={saving}
			oninput={(event) => (draft.description = event.currentTarget.value)}
			onblur={() => touched.add('description')}
			aria-invalid={problem('description') ? true : undefined}
			aria-describedby={described('description')}
		/>
	</FieldBlock>
</EditDialog>
