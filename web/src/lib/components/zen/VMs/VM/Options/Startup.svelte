<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyBootOrder, modifyShutdownWaitTime, modifyWoL } from '$lib/api/vm/vm';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { whole } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import Toggle from '../../Create/Toggle.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { optionProblem, partlySaved, type Field, type Step } from './options';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		onClose,
		onSaved
	}: { hostname: string; vm: VM; onClose: () => void; onSaved: () => void } = $props();

	type Text = 'startOrder' | 'waitTime';

	const id = $props.id();
	const owner = untrack(() => vm);
	const fallback = 'The changes couldn’t be saved.';

	let draft = $state({
		startAtBoot: owner.startAtBoot,
		wol: owner.wol,
		startOrder: String(owner.startOrder),
		waitTime: String(owner.shutdownWaitTime)
	});
	const touched = new SvelteSet<Text>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let order = $derived(whole(draft.startOrder, 0, 1_000_000));
	let wait = $derived(whole(draft.waitTime, 1, 3600));
	let issues = $derived.by(() => {
		const found: Partial<Record<Text, string>> = {};
		if (!draft.startOrder.trim()) found.startOrder = 'Required';
		else if (order === null) found.startOrder = 'Use 0 or more';
		if (!draft.waitTime.trim()) found.waitTime = 'Required';
		else if (wait === null) found.waitTime = 'Use 1–3600';
		return found;
	});
	let changed = $derived(
		draft.startAtBoot !== owner.startAtBoot ||
			draft.wol !== owner.wol ||
			(order !== null && order !== owner.startOrder) ||
			(wait !== null && wait !== owner.shutdownWaitTime)
	);

	function problem(field: Text): string {
		if (rejected?.field === field && rejected.value === draft[field]) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Text): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0 || !changed || order === null || wait === null) {
			return;
		}
		saving = true;
		saveError = '';
		const options = { hostname };
		const steps: Step[] = [];
		if (draft.startAtBoot !== owner.startAtBoot || order !== owner.startOrder) {
			const next = order;
			steps.push({
				label: 'the start settings',
				run: () => modifyBootOrder(owner.rid, draft.startAtBoot, next, options)
			});
		}
		if (draft.wol !== owner.wol) {
			steps.push({ label: 'Wake on LAN', run: () => modifyWoL(owner.rid, draft.wol, options) });
		}
		if (wait !== owner.shutdownWaitTime) {
			const next = wait;
			steps.push({
				label: 'the shutdown wait',
				run: () => modifyShutdownWaitTime(owner.rid, next, options)
			});
		}
		let index = 0;
		try {
			for (; index < steps.length; index += 1) {
				const response = await steps[index].run();
				if (closed) return;
				if (response.status === 'success') continue;
				const issue = optionProblem(response, fallback);
				const partial = partlySaved(steps, index);
				if (issue.field === 'startOrder' || issue.field === 'waitTime') {
					rejected = {
						field: issue.field,
						message: issue.message,
						value: draft[issue.field]
					};
					saveError = partial;
				} else {
					saveError = `${issue.message} ${partial}`.trim();
				}
				onSaved();
				return;
			}
			toast.success(`Startup settings saved for ${owner.name}`, { position: 'bottom-center' });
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

<EditDialog
	title="Startup and Shutdown — {owner.name}"
	icon="icon-[lucide--power]"
	description="When {owner.name} starts and how long it gets to shut down."
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-startAtBoot"
			label="Start at Boot"
			help="Sylve starts the VM after the node boots, in start order."
			checked={draft.startAtBoot}
			disabled={saving}
			onChange={(value) => (draft.startAtBoot = value)}
		/>
		<Toggle
			id="{id}-wol"
			label="Wake on LAN"
			help="Starts the VM when a Wake-on-LAN packet for one of its MAC addresses reaches this node. The node’s Wake-on-LAN service must be on in System › Services."
			checked={draft.wol}
			disabled={saving}
			onChange={(value) => (draft.wol = value)}
		/>
	</div>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-startOrder"
			label="Start Order"
			help="Lower numbers start first when the node boots."
			error={problem('startOrder')}
		>
			<Input
				id="{id}-startOrder"
				value={draft.startOrder}
				placeholder="Start Order"
				inputmode="numeric"
				autocomplete="off"
				disabled={saving || !draft.startAtBoot}
				title={draft.startAtBoot ? undefined : 'Turn on Start at Boot first'}
				oninput={(event) => (draft.startOrder = event.currentTarget.value)}
				onblur={() => touched.add('startOrder')}
				aria-invalid={problem('startOrder') ? true : undefined}
				aria-describedby={described('startOrder')}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-waitTime"
			label="Shutdown Wait Time"
			help="How long Sylve waits for the guest to shut down on its own before forcing it off. 1–3600 seconds."
			error={problem('waitTime')}
		>
			<div class="relative">
				<Input
					id="{id}-waitTime"
					value={draft.waitTime}
					placeholder="Wait Time"
					inputmode="numeric"
					autocomplete="off"
					class="pr-18"
					disabled={saving}
					oninput={(event) => (draft.waitTime = event.currentTarget.value)}
					onblur={() => touched.add('waitTime')}
					aria-invalid={problem('waitTime') ? true : undefined}
					aria-describedby={described('waitTime')}
				/>
				<span
					class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm"
					aria-hidden="true">seconds</span
				>
			</div>
		</FieldBlock>
	</div>
</EditDialog>
