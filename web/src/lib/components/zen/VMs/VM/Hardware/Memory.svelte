<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyRAM } from '$lib/api/vm/hardware';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { formatBytesBinary, parseSizeInputToBytes } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { MIN_BYTES } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { HOST_RESERVE, HOST_RESERVE_PROBLEM, memoryProblem, saved } from './hardware';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		hostTotal,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		hostTotal: number | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => vm);

	let memory = $state(formatBytesBinary(target.ram));
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let bytes = $derived(parseSizeInputToBytes(memory));
	let changed = $derived(bytes !== target.ram);
	let usable = $derived(hostTotal ? hostTotal - HOST_RESERVE : null);
	let issue = $derived(
		!memory.trim()
			? 'Required'
			: bytes === null
				? 'Use a size like 2 GiB'
				: bytes < MIN_BYTES
					? 'Use at least 128 MiB'
					: usable !== null && bytes > usable
						? HOST_RESERVE_PROBLEM
						: ''
	);

	function problem(): string {
		if (rejected?.value === memory) return rejected.message;
		if (typing(`${id}-memory`)) return '';
		if (attempted) return issue;
		return touched && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed || bytes === null) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyRAM(target.rid, bytes, { hostname });
			if (closed) return;
			if (saved(response)) {
				toast.success(`${target.name} now has ${formatBytesBinary(bytes)} of memory`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const problem = memoryProblem(response);
			if (problem.field) rejected = { message: problem.message, value: memory };
			else saveError = problem.message;
		} catch {
			if (!closed) saveError = 'The memory couldn’t be changed.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Memory — {target.name}"
	icon="icon-[lucide--memory-stick]"
	description="How much memory the VM has."
	size="sm:max-w-md"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-memory"
		label="Memory"
		help="RAM for the guest, like 2 GiB or 512 MiB. At least 128 MiB.{hostTotal
			? ` This node has ${formatBytesBinary(hostTotal)}, and 1 GiB of it stays with the host.`
			: ''}"
		error={problem()}
	>
		<Input
			id="{id}-memory"
			value={memory}
			placeholder="Memory"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (memory = event.currentTarget.value)}
			onblur={() => (touched = true)}
			aria-invalid={problem() ? true : undefined}
			aria-describedby={problem() ? `${id}-memory-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
