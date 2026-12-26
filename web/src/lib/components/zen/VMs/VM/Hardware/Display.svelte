<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyVNC } from '$lib/api/vm/hardware';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { VM } from '$lib/types/vm/vm';
	import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
	import { generatePassword } from '$lib/utils/string';
	import { resolutions } from '$lib/utils/vm/vnc';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { freeVNCPort } from '$lib/utils/vm/vnc';
	import { whole } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import Toggle from '../../Create/Toggle.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { displayProblem, saved } from './hardware';
	import { typing } from '../../../typing.svelte';

	type Field = 'vncPort' | 'vncBind' | 'vncPassword' | 'vncResolution';

	let {
		hostname,
		vm,
		others,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		others: VM[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => vm);
	const busy = untrack(() => others.filter((entry) => entry.vncEnabled));

	let draft = $state({
		vnc: target.vncEnabled,
		wait: target.vncEnabled && target.vncWait,
		vncPort: String(target.vncEnabled && target.vncPort ? target.vncPort : freeVNCPort(busy)),
		vncBind: target.vncBind || '127.0.0.1',
		vncPassword: target.vncPassword,
		vncResolution: target.vncResolution || '1024x768'
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let port = $derived(whole(draft.vncPort, 1, 65535));
	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		if (!draft.vnc) return found;
		if (!draft.vncPort.trim()) found.vncPort = 'Required';
		else if (port === null) found.vncPort = 'Use 1–65535';
		else if (busy.some((entry) => entry.vncPort === port)) {
			found.vncPort = 'Another VM uses this port';
		}
		const bind = draft.vncBind.trim();
		if (!bind) found.vncBind = 'Required';
		else if (!isValidIPv4(bind) && !isValidIPv6(bind)) {
			found.vncBind = 'Use an IPv4 or IPv6 address';
		}
		if (draft.vncPassword.includes(',')) found.vncPassword = 'Leave out commas';
		if (!draft.vncResolution) found.vncResolution = 'Required';
		return found;
	});
	let changed = $derived(
		draft.vnc !== target.vncEnabled ||
			(draft.vnc &&
				(port !== target.vncPort ||
					draft.vncBind.trim() !== (target.vncBind || '127.0.0.1') ||
					draft.vncPassword !== target.vncPassword ||
					draft.vncResolution !== target.vncResolution ||
					draft.wait !== target.vncWait))
	);

	function problem(field: Field): string {
		if (rejected?.field === field && rejected.value === draft[field]) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !changed || Object.keys(issues).length > 0) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyVNC(
				target.rid,
				draft.vnc,
				draft.vnc ? (port ?? 0) : 0,
				draft.vnc ? draft.vncBind.trim() : target.vncBind || '127.0.0.1',
				draft.vnc ? draft.vncResolution : target.vncResolution || '1024x768',
				draft.vnc ? draft.vncPassword : target.vncPassword,
				draft.vnc && draft.wait,
				{ hostname }
			);
			if (closed) return;
			if (saved(response)) {
				toast.success(`${target.name}’s display settings saved`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const issue = displayProblem(response);
			if (issue.field && draft.vnc) {
				rejected = { field: issue.field, message: issue.message, value: draft[issue.field] };
			} else {
				saveError = issue.message;
			}
		} catch {
			if (!closed) saveError = 'The display settings couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, placeholder: string, mono = false)}
	<Input
		id="{id}-{field}"
		value={draft[field]}
		{placeholder}
		autocomplete="off"
		spellcheck={false}
		class={mono ? 'font-mono' : ''}
		disabled={saving}
		oninput={(event) => (draft[field] = event.currentTarget.value)}
		onblur={() => touched.add(field)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
	/>
{/snippet}

<EditDialog
	title="Display — {target.name}"
	icon="icon-[material-symbols--monitor-outline]"
	description="The VM’s VNC console settings."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-vnc"
			label="VNC Console"
			help="A graphical console you can open from Sylve or a VNC client."
			checked={draft.vnc}
			disabled={saving}
			onChange={(value) => (draft.vnc = value)}
		/>
		<Toggle
			id="{id}-wait"
			label="Wait for VNC"
			help="The guest doesn’t boot until a VNC client connects, so you can watch early boot messages."
			checked={draft.vnc && draft.wait}
			disabled={saving}
			blocked={draft.vnc ? '' : 'Turn on the VNC console first'}
			onChange={(value) => (draft.wait = value)}
		/>
	</div>
	{#if draft.vnc}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-vncPort"
				label="Port"
				help="The TCP port VNC listens on. Sylve suggests the next free one from 5900."
				error={problem('vncPort')}
			>
				{@render text('vncPort', '1–65535', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncBind"
				label="Listen Address"
				help="The address VNC listens on. 127.0.0.1 keeps it reachable only through Sylve."
				error={problem('vncBind')}
			>
				{@render text('vncBind', 'IPv4 or IPv6 Address', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncPassword"
				label="Password"
				help="Needed by VNC clients that connect directly. No commas."
				error={problem('vncPassword')}
			>
				{#snippet extra()}
					<Button
						type="button"
						variant="secondary"
						size="sm"
						class="h-6 gap-1.5 px-2 text-xs"
						disabled={saving}
						onclick={() => (draft.vncPassword = generatePassword())}
					>
						<span class="icon-[lucide--refresh-cw] size-3.5" aria-hidden="true"></span>
						New
					</Button>
				{/snippet}
				{@render text('vncPassword', 'Optional', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncResolution"
				label="Resolution"
				help="The screen size the guest sees."
				error={problem('vncResolution')}
			>
				<Select.Root
					type="single"
					value={draft.vncResolution}
					onValueChange={(value) => (draft.vncResolution = value)}
					disabled={saving}
				>
					<Select.Trigger
						id="{id}-vncResolution"
						class="bg-background dark:hover:bg-input/30 w-full"
					>
						{resolutions.find((option) => option.value === draft.vncResolution)?.label ??
							'Choose One'}
					</Select.Trigger>
					<Select.Content class="max-h-72">
						{#each resolutions as option (option.value)}
							<Select.Item value={option.value} label={option.label} />
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		</div>
	{/if}
</EditDialog>
