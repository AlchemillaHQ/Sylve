<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyLifecycleHooks } from '$lib/api/jail/options';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import {
		ExecPhaseDefs,
		type ExecPhaseKey,
		type ExecPhaseState,
		type Jail
	} from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { optionProblem } from './options';

	let {
		hostname,
		jail,
		onClose,
		onSaved
	}: { hostname: string; jail: Jail; onClose: () => void; onSaved: () => void } = $props();

	const id = $props.id();
	const owner = untrack(() => jail);

	function initial(): Record<ExecPhaseKey, ExecPhaseState> {
		const hooks = {} as Record<ExecPhaseKey, ExecPhaseState>;
		for (const phase of ExecPhaseDefs) {
			const found = (owner.jailHooks ?? []).find((hook) => hook.phase === phase.key);
			hooks[phase.key] = { enabled: Boolean(found?.enabled), script: found?.script ?? '' };
		}
		return hooks;
	}

	const original = JSON.stringify(initial());

	let hooks = $state(initial());
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let missing = $derived(
		ExecPhaseDefs.filter((phase) => hooks[phase.key].enabled && !hooks[phase.key].script.trim())
	);
	let changed = $derived(JSON.stringify(hooks) !== original);

	async function submit() {
		attempted = true;
		if (saving || !changed || missing.length > 0) return;
		saving = true;
		saveError = '';
		const fallback = 'The hooks couldn’t be saved.';
		try {
			const response = await modifyLifecycleHooks(owner.ctId, $state.snapshot(hooks), {
				hostname
			});
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`Hooks saved for ${owner.name}`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			saveError = optionProblem(response, fallback).message;
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Lifecycle Hooks — {owner.name}"
	icon="icon-[lucide--workflow]"
	description="Scripts that run as the jail starts and stops."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<ul class="space-y-2">
		{#each ExecPhaseDefs as phase (phase.key)}
			{@const hook = hooks[phase.key]}
			{@const empty = attempted && hook.enabled && !hook.script.trim()}
			<li class="space-y-2">
				<Toggle
					id="{id}-{phase.key}"
					label={phase.label.replace(/\s*\(.*\)$/, '')}
					help="{phase.description} ({phase.label.match(/\((.*)\)/)?.[1] ?? phase.key})."
					checked={hook.enabled}
					disabled={saving}
					onChange={(value) => (hooks[phase.key].enabled = value)}
				/>
				{#if hook.enabled}
					{#if empty}
						<p id="{id}-{phase.key}-error" class="text-destructive text-sm" role="alert">
							Script (Required)
						</p>
					{/if}
					<Textarea
						value={hook.script}
						placeholder="Script"
						rows={3}
						class="font-mono text-xs"
						spellcheck={false}
						disabled={saving}
						aria-label="{phase.label} script"
						aria-invalid={empty ? true : undefined}
						aria-describedby={empty ? `${id}-${phase.key}-error` : undefined}
						oninput={(event) => (hooks[phase.key].script = event.currentTarget.value)}
					/>
				{/if}
			</li>
		{/each}
	</ul>
</EditDialog>
