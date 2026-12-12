<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyPPT } from '$lib/api/vm/hardware';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { getPCIDeviceId, type PassablePCIDevice } from '$lib/utils/system/pci';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import EditDialog from '../EditDialog.svelte';
	import { passthroughProblem, saved } from './hardware';

	let {
		hostname,
		vm,
		passable,
		others,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		passable: PassablePCIDevice[];
		others: VM[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => vm);
	const initial = [...(target.pciDevices ?? [])].sort((a, b) => a - b);

	let selected = $state<number[]>([...initial]);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let entries = $derived([
		...passable.map((item) => ({ pptId: item.pptId, device: item.device })),
		...initial
			.filter((pptId) => !passable.some((item) => item.pptId === pptId))
			.map((pptId) => ({ pptId, device: null }))
	]);
	let changed = $derived(
		JSON.stringify([...selected].sort((a, b) => a - b)) !== JSON.stringify(initial)
	);

	function usedBy(pptId: number): string {
		return others
			.filter((entry) => entry.pciDevices?.includes(pptId))
			.map((entry) => entry.name)
			.join(', ');
	}

	function toggle(pptId: number, on: boolean) {
		selected = on ? [...selected, pptId] : selected.filter((entry) => entry !== pptId);
	}

	async function submit() {
		if (saving || !changed) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyPPT(target.rid, selected, { hostname });
			if (closed) return;
			if (saved(response)) {
				toast.success(`${target.name}’s passthrough devices saved`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			saveError = passthroughProblem(response).message;
		} catch {
			if (!closed) saveError = 'The passthrough devices couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="PCI Passthrough — {target.name}"
	icon="icon-[lucide--circuit-board]"
	description="Host devices passed through to the VM."
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if entries.length === 0}
		<p class="text-muted-foreground rounded-md border px-3 py-2 text-sm">
			No devices are set up for passthrough on this node. Mark them in System › PCI Passthrough
			first.
		</p>
	{:else}
		<div class="grid gap-2" role="group" aria-label="Devices">
			{#each entries as entry (entry.pptId)}
				{@const shared = usedBy(entry.pptId)}
				<div class="flex items-start gap-2.5 rounded-md border px-3 py-2">
					<Checkbox
						id="{id}-ppt-{entry.pptId}"
						class="mt-0.5"
						checked={selected.includes(entry.pptId)}
						disabled={saving}
						onCheckedChange={(value) => toggle(entry.pptId, value === true)}
					/>
					<Label for="{id}-ppt-{entry.pptId}" class="grid min-w-0 flex-1 gap-0.5 font-normal">
						{#if entry.device}
							<span class="truncate">{entry.device.names.device || 'Unknown Device'}</span>
							<span class="text-muted-foreground truncate text-xs">
								{entry.device.names.vendor} ·
								<span class="font-mono">{getPCIDeviceId(entry.device)}</span>
							</span>
						{:else}
							<span class="truncate">Device No Longer Set Up</span>
							<span class="text-muted-foreground text-xs">
								Passthrough ID {entry.pptId}. Untick it to remove it from this VM.
							</span>
						{/if}
						{#if shared}
							<span class="text-muted-foreground truncate text-xs">Also given to {shared}</span>
						{/if}
					</Label>
				</div>
			{/each}
		</div>
	{/if}
</EditDialog>
