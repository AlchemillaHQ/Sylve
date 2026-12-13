<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { modifyAllowedOptions } from '$lib/api/jail/options';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Jail } from '$lib/types/jail/jail';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { ALLOWED_OPTIONS } from '../../Create/create';
	import { optionProblem } from './options';

	let {
		hostname,
		jail,
		devfsOff,
		onClose,
		onSaved
	}: {
		hostname: string;
		jail: Jail;
		devfsOff: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => jail);
	const original = [...owner.allowedOptions].sort();
	const known = new Set(ALLOWED_OPTIONS.map((option) => option.value));
	const choices = [
		...ALLOWED_OPTIONS,
		...original
			.filter((value) => !known.has(value))
			.map((value) => ({ value, label: 'Set Outside Sylve' }))
	];

	let selected = $state([...original]);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let key = $derived([...selected].sort().join('\n'));
	let changed = $derived(key !== original.join('\n'));

	function blocked(value: string): string {
		if (value === 'allow.mount.devfs' && untrack(() => devfsOff) && !original.includes(value)) {
			return 'Devfs management is off on this node';
		}
		return '';
	}

	async function submit() {
		if (saving || !changed) return;
		saving = true;
		saveError = '';
		const fallback = 'The allowed actions couldn’t be saved.';
		try {
			const response = await modifyAllowedOptions(owner.ctId, [...selected], { hostname });
			if (closed) return;
			if (response.status === 'success') {
				toast.success(`Allowed actions saved for ${owner.name}`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const found = optionProblem(response, fallback);
			if (found.field === 'allowed') rejected = { message: found.message, value: key };
			else saveError = found.message;
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet option(value: string, label: string)}
	{@const reason = blocked(value)}
	<div class="flex min-w-0 items-start gap-2 {reason ? 'cursor-help' : ''}">
		<Checkbox
			id="{id}-{value}"
			class="mt-0.5"
			checked={selected.includes(value)}
			disabled={saving || Boolean(reason)}
			onCheckedChange={(checked) =>
				(selected =
					checked === true ? [...selected, value] : selected.filter((entry) => entry !== value))}
		/>
		<Label
			for="{id}-{value}"
			class="grid min-w-0 gap-0 font-normal {reason ? 'text-muted-foreground' : ''}"
		>
			<span class="truncate text-sm">{label}</span>
			<span class="text-muted-foreground truncate font-mono text-xs">{value}</span>
			{#if reason}<span class="sr-only">: {reason}</span>{/if}
		</Label>
	</div>
{/snippet}

<EditDialog
	title="Allowed Actions — {owner.name}"
	icon="icon-[lucide--shield-check]"
	description="What the jail’s root user may do beyond the jail defaults."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-allowed"
		label="Allowed Actions"
		help="Things the jail’s root user may do that jails can’t by default. Changes apply the next time the jail starts."
		error={rejected?.value === key ? rejected.message : ''}
		labelFor={false}
	>
		<div class="grid gap-x-4 gap-y-2 rounded-md border p-3 sm:grid-cols-2">
			{#each choices as choice (choice.value)}
				{@const reason = blocked(choice.value)}
				{#if reason}
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger>
							{#snippet child({ props })}
								<div {...props}>{@render option(choice.value, choice.label)}</div>
							{/snippet}
						</Tooltip.Trigger>
						<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
							{reason}
						</Tooltip.Content>
					</Tooltip.Root>
				{:else}
					{@render option(choice.value, choice.label)}
				{/if}
			{/each}
		</div>
	</FieldBlock>
</EditDialog>
