<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyBootOrder, modifyExecutionTimeout, modifyWoL } from '$lib/api/jail/options';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { APIResponse } from '$lib/types/common';
	import type { Jail } from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { SvelteSet } from 'svelte/reactivity';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { whole } from '../../Create/create';
	import { optionProblem } from './options';

	type Text = 'startOrder' | 'timeout';

	let {
		hostname,
		jail,
		onClose,
		onSaved
	}: { hostname: string; jail: Jail; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const owner = untrack(() => jail);
	const fallback = 'The changes couldn’t be saved.';
	const MAX = 2_147_483_647;

	let draft = $state({
		startAtBoot: owner.startAtBoot,
		wol: owner.wol,
		startOrder: String(owner.startOrder),
		timeout: String(owner.execTimeout)
	});
	const touched = new SvelteSet<Text>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Text; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let order = $derived(whole(draft.startOrder, 0, 1_000_000));
	let timeout = $derived(whole(draft.timeout, 1, MAX));
	let issues = $derived.by(() => {
		const found: Partial<Record<Text, string>> = {};
		if (!draft.startOrder.trim()) found.startOrder = 'Required';
		else if (order === null) found.startOrder = 'Use 0 or more';
		if (!draft.timeout.trim()) found.timeout = 'Required';
		else if (timeout === null) found.timeout = 'Use 1 second or more';
		return found;
	});
	let changed = $derived(
		draft.startAtBoot !== owner.startAtBoot ||
			draft.wol !== owner.wol ||
			(order !== null && order !== owner.startOrder) ||
			(timeout !== null && timeout !== owner.execTimeout)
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
		if (
			saving ||
			Object.keys(issues).length > 0 ||
			!changed ||
			order === null ||
			timeout === null
		) {
			return;
		}
		saving = true;
		saveError = '';
		const options = { hostname };
		const steps: (() => Promise<APIResponse>)[] = [];
		if (draft.startAtBoot !== owner.startAtBoot || order !== owner.startOrder) {
			const next = order;
			steps.push(() => modifyBootOrder(owner.ctId, draft.startAtBoot, next, options));
		}
		if (draft.wol !== owner.wol) steps.push(() => modifyWoL(owner.ctId, draft.wol, options));
		if (timeout !== owner.execTimeout) {
			const next = timeout;
			steps.push(() => modifyExecutionTimeout(owner.ctId, next, options));
		}
		try {
			for (const step of steps) {
				const response = await step();
				if (closed) return;
				if (response.status === 'success') continue;
				const issue = optionProblem(response, fallback);
				if (issue.field === 'startOrder' || issue.field === 'timeout') {
					rejected = { field: issue.field, message: issue.message, value: draft[issue.field] };
				} else {
					saveError = issue.message;
				}
				onSaved();
				return;
			}
			toast.success(`Startup settings saved for ${owner.name}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Startup and Shutdown — {owner.name}"
	icon="icon-[lucide--power]"
	description="When {owner.name} starts and how long its commands may run."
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
			help="Sylve starts the jail after the node boots, in start order."
			checked={draft.startAtBoot}
			disabled={saving}
			onChange={(value) => (draft.startAtBoot = value)}
		/>
		<Toggle
			id="{id}-wol"
			label="Wake on LAN"
			help="Starts the jail when a Wake-on-LAN packet for one of its MAC addresses reaches this node. The node’s Wake-on-LAN service must be on in System › Services."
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
			id="{id}-timeout"
			label="Command Timeout"
			help="How long each command that starts or stops the jail may run before it’s given up on (exec.timeout)."
			error={problem('timeout')}
		>
			<div class="relative">
				<Input
					id="{id}-timeout"
					value={draft.timeout}
					placeholder="Timeout"
					inputmode="numeric"
					autocomplete="off"
					class="pr-18"
					disabled={saving}
					oninput={(event) => (draft.timeout = event.currentTarget.value)}
					onblur={() => touched.add('timeout')}
					aria-invalid={problem('timeout') ? true : undefined}
					aria-describedby={described('timeout')}
				/>
				<span
					class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm"
					aria-hidden="true">seconds</span
				>
			</div>
		</FieldBlock>
	</div>
</EditDialog>
