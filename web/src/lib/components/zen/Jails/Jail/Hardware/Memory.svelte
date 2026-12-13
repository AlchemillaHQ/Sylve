<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyRAM } from '$lib/api/jail/hardware';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { formatBytesBinary, parseSizeInputToBytes } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { vmCode } from '../../../VMs/vms';
	import { exactSize, jailError } from '../../jails';

	const MIB = 1024 * 1024;
	const RESERVE = 1024 * MIB;

	let {
		hostname,
		jail,
		hostTotal,
		running,
		onClose,
		onSaved
	}: {
		hostname: string;
		jail: Jail;
		hostTotal: number | null;
		running: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => jail);
	const total = untrack(() => hostTotal);
	const live = untrack(() => running);
	const ceiling = total && total > RESERVE ? total - RESERVE : null;

	let memory = $state(target.memory > 0 ? exactSize(target.memory) : '');
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let bytes = $derived(parseSizeInputToBytes(memory));
	let rounded = $derived(bytes === null ? null : Math.ceil(bytes / MIB) * MIB);
	let changed = $derived(rounded !== target.memory);
	let issue = $derived(
		!memory.trim()
			? 'Required'
			: bytes === null
				? 'Use a size like 2 GiB'
				: bytes < MIB
					? 'Use at least 1 MiB'
					: ceiling && bytes > ceiling
						? `Use at most ${formatBytesBinary(ceiling)}`
						: ''
	);

	function problem(): string {
		if (rejected?.value === memory) return rejected.message;
		if (typing(`${id}-memory`)) return '';
		if (attempted) return issue;
		return touched && issue !== 'Required' ? issue : '';
	}

	function blur() {
		touched = true;
		if (bytes !== null) memory = exactSize(bytes);
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed || rounded === null) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyRAM(target.ctId, rounded, { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`${target.name} can now use ${formatBytesBinary(rounded)} of memory`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const code = vmCode(response);
			if (code === 'memory_limit_too_low') {
				rejected = { value: memory, message: 'Use at least 1 MiB' };
			} else if (code === 'memory_limit_exceeds_host_capacity') {
				rejected = {
					value: memory,
					message: ceiling
						? `Use at most ${formatBytesBinary(ceiling)}`
						: 'It’s more than this node can spare'
				};
			} else if (code === 'invalid_memory') {
				rejected = { value: memory, message: 'Use a size like 2 GiB' };
			} else {
				saveError = jailError(response, 'The memory limit couldn’t be changed.');
			}
		} catch {
			if (!closed) saveError = 'The memory limit couldn’t be changed.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Memory — {target.name}"
	icon="icon-[lucide--memory-stick]"
	description="The most memory the jail can use."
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
		help="The most memory the jail can use, like 2 GiB or 512 MiB.{ceiling
			? ` Up to ${formatBytesBinary(ceiling)}, since 1 GiB stays free for the host.`
			: ' 1 GiB of the host’s memory always stays free.'}{live
			? ' It’s running, so this applies right away.'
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
			onblur={blur}
			aria-invalid={problem() ? true : undefined}
			aria-describedby={problem() ? `${id}-memory-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
