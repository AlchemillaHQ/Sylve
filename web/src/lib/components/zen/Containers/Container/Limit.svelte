<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateContainerOptions } from '$lib/api/container/container';
	import { Input } from '$lib/components/ui/input/index.js';
	import { containerTitle, type ContainerDetail } from '$lib/types/container/container';
	import { formatBytesBinary, parseSizeInputToBytes } from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { exactSize } from '../../Jails/jails';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { createError, whole } from '../Create/create';

	const MIB = 1024 * 1024;
	const GIB = 1024 * MIB;

	let {
		hostname,
		container,
		kind,
		logicalCores,
		hostMemory,
		onClose,
		onSaved
	}: {
		hostname: string;
		container: ContainerDetail;
		kind: 'cpu' | 'memory';
		logicalCores: number;
		hostMemory: number | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => container);
	const cpu = untrack(() => kind) === 'cpu';
	const cores = untrack(() => logicalCores);
	const total = untrack(() => hostMemory);
	const before = cpu ? target.cores : target.memory;

	let limited = $state(before > 0);
	let value = $state(
		cpu ? String(target.cores || 1) : exactSize(target.memory > 0 ? target.memory : GIB)
	);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let rejected = $state<{ value: string; message: string } | null>(null);
	let closed = false;

	let parsed = $derived(
		!limited ? 0 : cpu ? whole(value, 1, cores || 1024) : parseSizeInputToBytes(value)
	);
	let issue = $derived.by(() => {
		if (!limited) return '';
		if (!value.trim()) return 'Required';
		if (cpu)
			return parsed === null ? (cores ? `A number from 1 to ${cores}` : 'A whole number') : '';
		if (parsed === null) return 'A size like 512 MiB or 2 GiB';
		if (parsed < 16 * MIB) return 'At least 16 MiB';
		if (total && parsed > total) return `At most ${formatBytesBinary(total)}`;
		return '';
	});
	let changed = $derived(parsed !== null && parsed !== before);

	onDestroy(() => (closed = true));

	function problem(): string {
		if (rejected?.value === value) return rejected.message;
		if (typing(`${id}-value`)) return '';
		if (attempted) return issue;
		return issue === 'Required' ? '' : issue;
	}

	async function save() {
		attempted = true;
		if (saving || issue || !changed || parsed === null) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await updateContainerOptions(
				target.ocId,
				cpu ? { cores: parsed } : { memory: parsed },
				hostname
			);
			if (closed) return;
			if (isAPIResponse(result) && result.status !== 'success') {
				const problem = createError(result);
				if (problem.field === 'cores' || problem.field === 'memory') {
					rejected = { value, message: problem.message };
				} else {
					error = problem.message;
					detail = problem.detail;
				}
				return;
			}
			const name = containerTitle(target);
			toast.success(
				parsed === 0
					? `${name} has no ${cpu ? 'CPU' : 'memory'} limit now`
					: cpu
						? `${name} can now use ${parsed} ${parsed === 1 ? 'core' : 'cores'}`
						: `${name} can now use ${formatBytesBinary(parsed)} of memory`,
				{ position: 'bottom-center' }
			);
			onSaved();
			onClose();
		} catch {
			if (!closed) error = 'The limit couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={cpu ? 'Edit Processor' : 'Edit Memory'}
	icon={cpu ? 'icon-[lucide--cpu]' : 'icon-[lucide--memory-stick]'}
	description={cpu
		? 'Change how many cores the container can use.'
		: 'Change how much memory the container can use.'}
	{saving}
	{changed}
	{error}
	{detail}
	onSubmit={() => void save()}
	{onClose}
>
	<Toggle
		id="{id}-limited"
		label={cpu ? 'Limit CPU' : 'Limit Memory'}
		help={cpu
			? 'Without a limit, the container can use every core on this node.'
			: 'Without a limit, the container can use all of this node’s memory.'}
		checked={limited}
		disabled={saving}
		onChange={(next) => (limited = next)}
	/>
	{#if limited}
		<FieldBlock
			id="{id}-value"
			label={cpu ? 'Cores' : 'Memory'}
			help={cpu
				? cores
					? `This node has ${cores} logical cores.`
					: 'How many cores it may use.'
				: total
					? `A size like 512 MiB or 2 GiB. This node has ${formatBytesBinary(total)}.`
					: 'A size like 512 MiB or 2 GiB.'}
			error={problem()}
		>
			<Input
				id="{id}-value"
				bind:value
				placeholder={cpu ? 'Cores' : 'Memory'}
				inputmode={cpu ? 'numeric' : undefined}
				autocomplete="off"
				disabled={saving}
				onblur={() => {
					if (!cpu) {
						const bytes = parseSizeInputToBytes(value);
						if (bytes) value = exactSize(bytes);
					}
				}}
				aria-invalid={problem() ? true : undefined}
			/>
		</FieldBlock>
	{/if}
	<p class="text-muted-foreground text-xs leading-5">
		The change applies right away, even while the container runs.
	</p>
</EditDialog>
