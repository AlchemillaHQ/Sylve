<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyCPU } from '$lib/api/vm/hardware';
	import CPUSelector from '$lib/components/custom/VM/Extra/CPUSelector.svelte';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { CPUPin, VM } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { whole } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { cpuProblem, pinKey, pinsOf, saved } from './hardware';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		others,
		maxVCPUs,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		others: VM[];
		maxVCPUs: number;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => vm);
	const FIELDS = [
		['sockets', 'Sockets'],
		['cores', 'Cores'],
		['threads', 'Threads']
	] as const;

	let draft = $state({
		sockets: String(target.cpuSockets),
		cores: String(target.cpuCores),
		threads: String(target.cpuThreads)
	});
	let pinning = $state<CPUPin[]>(pinsOf(target));
	let pinningOpen = $state(false);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: 'cpu' | 'pinning'; message: string; key: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let counts = $derived(FIELDS.map(([key]) => whole(draft[key], 1, 1_000_000)));
	let vcpus = $derived(
		counts.every((count) => count !== null)
			? counts.reduce<number>((total, count) => total * (count ?? 1), 1)
			: 0
	);
	let pinned = $derived(pinning.reduce((total, pin) => total + pin.cores.length, 0));
	let key = $derived(`${draft.sockets}|${draft.cores}|${draft.threads}|${pinKey(pinning)}`);
	let changed = $derived(
		counts[0] !== target.cpuSockets ||
			counts[1] !== target.cpuCores ||
			counts[2] !== target.cpuThreads ||
			pinKey(pinning) !== pinKey(pinsOf(target))
	);

	let cpuIssue = $derived(
		counts.some((count) => count === null)
			? 'Use whole numbers of 1 or more'
			: maxVCPUs > 0 && vcpus > maxVCPUs
				? `This node allows at most ${maxVCPUs} vCPUs`
				: target.bootRom === 'uefi_csmwrap' && vcpus < 2
					? 'UEFI + CSM needs at least 2 vCPUs'
					: ''
	);
	let pinningIssue = $derived(
		vcpus > 0 && pinned > vcpus ? `Pin at most ${vcpus} ${vcpus === 1 ? 'core' : 'cores'}` : ''
	);

	function problem(field: 'cpu' | 'pinning'): string {
		if (rejected?.field === field && rejected.key === key) return rejected.message;
		if (field === 'pinning') return pinningIssue;
		return !typing(`${id}-cpu`) && (attempted || touched) ? cpuIssue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || cpuIssue || pinningIssue || !changed) return;
		saving = true;
		saveError = '';
		try {
			const [sockets, cores, threads] = counts as number[];
			const response = await modifyCPU(
				target.rid,
				sockets,
				cores,
				threads,
				pinning.filter((pin) => pin.cores.length > 0),
				{ hostname }
			);
			if (closed) return;
			if (saved(response)) {
				toast.success(`${target.name}’s CPU settings saved`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const issue = cpuProblem(response);
			if (issue.field) rejected = { field: issue.field, message: issue.message, key };
			else saveError = issue.message;
		} catch {
			if (!closed) saveError = 'The CPU settings couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Processor — {target.name}"
	icon="icon-[lucide--cpu]"
	description="The VM’s CPU topology and pinning."
	{saving}
	{changed}
	error={saveError}
	locked={pinningOpen}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-cpu"
		label="CPU"
		help="Sockets × cores × threads gives the number of vCPUs the guest sees."
		error={problem('cpu')}
		labelFor={false}
	>
		{#snippet extra()}
			<span class="text-muted-foreground text-xs tabular-nums">
				{vcpus ? `${vcpus} ${vcpus === 1 ? 'vCPU' : 'vCPUs'}` : ''}
			</span>
		{/snippet}
		<div class="grid grid-cols-3 gap-2" role="group" aria-labelledby="{id}-cpu-heading">
			{#each FIELDS as [field, label] (field)}
				<div class="grid gap-1">
					<span class="text-muted-foreground text-xs">{label}</span>
					<Input
						id="{id}-cpu-{field}"
						value={draft[field]}
						inputmode="numeric"
						aria-label={label}
						class="font-mono"
						disabled={saving}
						oninput={(event) => (draft[field] = event.currentTarget.value)}
						onblur={() => (touched = true)}
						aria-invalid={problem('cpu') ? true : undefined}
						aria-describedby={problem('cpu') ? `${id}-cpu-error` : undefined}
					/>
				</div>
			{/each}
		</div>
	</FieldBlock>
	<div class="min-w-0 space-y-1">
		<CPUSelector
			bind:open={pinningOpen}
			bind:pinnedCPUs={pinning}
			node={hostname}
			vm={target}
			vms={others}
			coreSelectionLimit={vcpus}
		/>
		{#if problem('pinning')}
			<p class="text-destructive text-xs" role="alert">{problem('pinning')}</p>
		{/if}
	</div>
</EditDialog>
