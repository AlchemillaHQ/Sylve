<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyBootRom, modifyClockOffset, modifyIgnoreUMSR } from '$lib/api/vm/vm';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Architecture } from '$lib/types/info/cpu';
	import type { VM, VMBootRom } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { BOOT_ROMS, bootRomChoices } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import { vcpus } from '../../vms';
	import EditDialog from '../EditDialog.svelte';
	import { CLOCKS, clockLabel, optionProblem, partlySaved, type Field, type Step } from './options';

	let {
		hostname,
		vm,
		architecture,
		firmwareBlock,
		clockBlock,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		architecture: Architecture | undefined;
		firmwareBlock: string;
		clockBlock: string;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const fallback = 'The changes couldn’t be saved.';
	const lockedFirmware = untrack(() => firmwareBlock);
	const lockedClock = untrack(() => clockBlock);
	const choices = untrack(() => {
		const list = bootRomChoices(architecture);
		const current = BOOT_ROMS[owner.bootRom];
		return current && !list.some((choice) => choice.value === current.value)
			? [...list, current]
			: list;
	});

	let draft = $state({
		bootRom: owner.bootRom as VMBootRom,
		clock: owner.timeOffset === 'utc' ? 'utc' : 'localtime'
	});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(
		draft.bootRom === 'uefi_csmwrap' && owner.bootRom !== 'uefi_csmwrap' && vcpus(owner) < 2
			? 'UEFI + CSM needs at least 2 vCPUs'
			: ''
	);
	let changed = $derived(
		draft.bootRom !== owner.bootRom ||
			draft.clock !== (owner.timeOffset === 'utc' ? 'utc' : 'localtime')
	);

	function problem(field: 'bootRom' | 'clock'): string {
		const value = field === 'bootRom' ? draft.bootRom : draft.clock;
		if (rejected?.field === field && rejected.value === value) return rejected.message;
		return field === 'bootRom' && (attempted || draft.bootRom !== owner.bootRom) ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		saveError = '';
		const options = { hostname };
		const steps: Step[] = [];
		if (draft.bootRom !== owner.bootRom) {
			const next = draft.bootRom;
			steps.push({ label: 'the boot ROM', run: () => modifyBootRom(owner.rid, next, options) });
			if (next === 'uefi_csmwrap' && !owner.ignoreUMSR) {
				steps.push({
					label: 'Ignore MSRs',
					run: () => modifyIgnoreUMSR(owner.rid, true, options)
				});
			}
		}
		if (draft.clock !== (owner.timeOffset === 'utc' ? 'utc' : 'localtime')) {
			const next = draft.clock as 'utc' | 'localtime';
			steps.push({ label: 'the clock', run: () => modifyClockOffset(owner.rid, next, options) });
		}
		let index = 0;
		try {
			for (; index < steps.length; index += 1) {
				const response = await steps[index].run();
				if (closed) return;
				if (response.status === 'success') continue;
				const found = optionProblem(response, fallback);
				const partial = partlySaved(steps, index);
				if (found.field === 'bootRom' || found.field === 'clock') {
					rejected = {
						field: found.field,
						message: found.message,
						value: found.field === 'bootRom' ? draft.bootRom : draft.clock
					};
					saveError = partial;
				} else {
					saveError = `${found.message} ${partial}`.trim();
				}
				onSaved();
				return;
			}
			toast.success(`Firmware and clock saved for ${owner.name}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) {
				saveError = `${fallback} ${partlySaved(steps, index)}`.trim();
				if (index > 0) onSaved();
			}
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet firmware()}
	<RadioGroup.Root
		value={draft.bootRom}
		onValueChange={(next) => (draft.bootRom = next as VMBootRom)}
		disabled={saving || Boolean(lockedFirmware)}
		class="grid gap-2 {choices.length === 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}"
		aria-labelledby="{id}-bootRom-heading"
		aria-invalid={problem('bootRom') ? true : undefined}
		aria-describedby={problem('bootRom') ? `${id}-bootRom-error` : undefined}
	>
		{#each choices as choice (choice.value)}
			<label
				for="{id}-bootRom-{choice.value}"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm leading-tight font-medium">{choice.label}</span>
					<RadioGroup.Item value={choice.value} id="{id}-bootRom-{choice.value}" />
				</span>
				<span class="text-muted-foreground truncate text-xs leading-snug" title={choice.description}
					>{choice.description}</span
				>
			</label>
		{/each}
	</RadioGroup.Root>
{/snippet}

<EditDialog
	title="Firmware and Clock — {owner.name}"
	icon="icon-[lucide--cpu]"
	description="The firmware {owner.name} boots with and how its clock is kept."
	size="sm:max-w-xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-bootRom"
		label="Boot Firmware"
		help="UEFI boots most modern guests. UEFI + CSM adds a legacy BIOS for older ones and turns on Ignore MSRs. None loads no firmware and is only for debugging."
		error={problem('bootRom')}
		labelFor={false}
	>
		{#if lockedFirmware}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<div {...props} class="cursor-help">{@render firmware()}</div>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
					{lockedFirmware}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			{@render firmware()}
		{/if}
	</FieldBlock>
	<FieldBlock
		id="{id}-clock"
		label="Clock"
		help="Windows guests usually expect local time; most others expect UTC."
		error={problem('clock')}
	>
		<Select.Root
			type="single"
			value={draft.clock}
			onValueChange={(next) => (draft.clock = next)}
			disabled={saving || Boolean(lockedClock)}
		>
			<Select.Trigger
				id="{id}-clock"
				class="bg-background dark:hover:bg-input/30 w-full"
				title={lockedClock || undefined}
			>
				{clockLabel(draft.clock)}
			</Select.Trigger>
			<Select.Content>
				{#each CLOCKS as choice (choice.value)}
					<Select.Item value={choice.value} label={choice.label} />
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
</EditDialog>
