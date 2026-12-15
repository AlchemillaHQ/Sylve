<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setSylveReleaseChannel } from '$lib/api/system/updates';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import type { HostUpdates } from '$lib/types/system/updates';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { CHANNELS, reasonOf } from './updates';

	type ReleaseChannel = HostUpdates['releaseChannel'];

	let {
		hostname,
		channel,
		onClose,
		onSaved
	}: {
		hostname: string;
		channel: ReleaseChannel;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => channel);

	let value = $state<ReleaseChannel>(original);
	let saving = $state(false);
	let saveError = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	async function submit() {
		if (saving || value === original) return;
		saving = true;
		saveError = '';
		try {
			const result = await setSylveReleaseChannel(value, { hostname });
			if (closed) return;
			if (isAPIResponse(result)) {
				saveError = reasonOf(result.message, 'The channel couldn’t be saved.');
				return;
			}
			toast.success(`Switched to ${value} releases`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = 'The channel couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Release Channel"
	icon="icon-[lucide--git-branch]"
	description="Which Sylve builds this node updates to. Scheduled checks use it too."
	{saving}
	changed={value !== original}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<RadioGroup.Root
		{value}
		onValueChange={(next) => (value = next as ReleaseChannel)}
		disabled={saving}
		class="grid gap-2"
		aria-label="Release channel"
	>
		{#each CHANNELS as option (option.value)}
			<label
				for="{id}-{option.value}"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-3 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm leading-tight font-medium">{option.label}</span>
					<RadioGroup.Item value={option.value} id="{id}-{option.value}" />
				</span>
				<span class="text-muted-foreground text-xs leading-snug">{option.description}</span>
			</label>
		{/each}
	</RadioGroup.Root>
</EditDialog>
