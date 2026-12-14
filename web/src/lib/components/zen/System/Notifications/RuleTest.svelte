<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { testNotificationRule } from '$lib/api/notifications';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { NotificationRulesConfig } from '$lib/types/notifications';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { CONDITIONS, problemOf } from './notifications';

	let {
		config,
		templateKey: initialTemplate,
		targetKey: initialTarget,
		onClose
	}: {
		config: NotificationRulesConfig;
		templateKey: string;
		targetKey: string;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const templates = untrack(() => config.templates.filter((template) => template.targets.length));
	const start = untrack(
		() => templates.find((template) => template.key === initialTemplate) ?? templates[0]
	);

	let templateKey = $state(start?.key ?? '');
	let targetKey = $state(
		untrack(() =>
			start?.targets.some((target) => target.key === initialTarget)
				? initialTarget
				: (start?.targets[0]?.key ?? '')
		)
	);
	let condition = $state(CONDITIONS[start?.key ?? '']?.[0]?.key ?? '');
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let template = $derived(templates.find((entry) => entry.key === templateKey));
	let conditions = $derived(CONDITIONS[templateKey] ?? []);

	async function submit() {
		if (saving || !template || !targetKey) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await testNotificationRule({
				templateKey,
				targetKey,
				condition: condition || undefined
			});
			if (closed) return;
			if (response.status !== 'success') {
				const found = problemOf(response, 'The test couldn’t be sent.');
				saveError = found.message;
				saveDetail = found.detail;
				return;
			}
			toast.success(`Sent a test ${template.label} notification`, { position: 'bottom-center' });
			onClose();
		} catch {
			if (!closed) saveError = 'The test couldn’t be sent.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Send a Test"
	icon="icon-[lucide--flask-conical]"
	description="Sylve sends a sample notification through the rule’s channels. Nothing on the node changes."
	action="Send Test"
	busy="Sending…"
	{saving}
	changed={Boolean(template && targetKey)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock id="{id}-event" label="Event" help={template?.description ?? ''}>
		<Select.Root
			type="single"
			value={templateKey}
			disabled={saving}
			onValueChange={(value) => {
				templateKey = value;
				targetKey = templates.find((entry) => entry.key === value)?.targets[0]?.key ?? '';
				condition = CONDITIONS[value]?.[0]?.key ?? '';
			}}
		>
			<Select.Trigger id="{id}-event" class="bg-background h-9 w-full dark:hover:bg-input/30">
				<span class="truncate">{template?.label ?? 'Choose an Event'}</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each templates as entry (entry.key)}
					<Select.Item value={entry.key} label={entry.label}>{entry.label}</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock id="{id}-target" label="Target" help="Which one the sample is about.">
			<Select.Root
				type="single"
				value={targetKey}
				disabled={saving || !template}
				onValueChange={(value) => (targetKey = value)}
			>
				<Select.Trigger id="{id}-target" class="bg-background h-9 w-full dark:hover:bg-input/30">
					<span class="truncate">
						{template?.targets.find((entry) => entry.key === targetKey)?.label ?? 'Choose a Target'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each template?.targets ?? [] as target (target.key)}
						<Select.Item value={target.key} label={target.label}>{target.label}</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{#if conditions.length > 1}
			<FieldBlock id="{id}-condition" label="Condition" help="What the sample says happened.">
				<Select.Root
					type="single"
					value={condition}
					disabled={saving}
					onValueChange={(value) => (condition = value)}
				>
					<Select.Trigger
						id="{id}-condition"
						class="bg-background h-9 w-full dark:hover:bg-input/30"
					>
						<span class="truncate">
							{conditions.find((entry) => entry.key === condition)?.label ?? 'Choose One'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each conditions as entry (entry.key)}
							<Select.Item value={entry.key} label={entry.label}>{entry.label}</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{/if}
	</div>
</EditDialog>
