<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createNotificationRule } from '$lib/api/notifications';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { NotificationRulesConfig } from '$lib/types/notifications';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		channelBlock,
		CHANNELS,
		problemOf,
		type ChannelKey,
		type Transport
	} from './notifications';

	let {
		config,
		transports,
		onClose,
		onSaved
	}: {
		config: NotificationRulesConfig;
		transports: Transport[] | null;
		onClose: () => void;
		onSaved: (config: NotificationRulesConfig) => void;
	} = $props();

	const id = $props.id();
	const choices = untrack(() =>
		config.templates
			.map((template) => ({
				template,
				targets: template.targets.filter(
					(target) =>
						!config.rules.some(
							(rule) => rule.templateKey === template.key && rule.targetKey === target.key
						)
				)
			}))
			.filter((choice) => choice.targets.length)
	);

	let templateKey = $state(choices[0]?.template.key ?? '');
	let targetKey = $state(choices[0]?.targets[0]?.key ?? '');
	let channels = $state<Record<ChannelKey, boolean>>(
		Object.fromEntries(
			CHANNELS.map((channel) => [
				channel.key,
				!channelBlock(
					channel,
					untrack(() => transports)
				)
			])
		) as Record<ChannelKey, boolean>
	);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let choice = $derived(choices.find((entry) => entry.template.key === templateKey));

	async function submit() {
		if (saving || !choice || !targetKey) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await createNotificationRule({ templateKey, targetKey, ...channels });
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, 'The rule couldn’t be added.');
				saveError = found.message;
				saveDetail = found.detail;
				return;
			}
			const target = choice.targets.find((entry) => entry.key === targetKey);
			toast.success(`Watching ${choice.template.label} for ${target?.label ?? targetKey}`, {
				position: 'bottom-center'
			});
			onSaved(response);
			onClose();
		} catch {
			if (!closed) saveError = 'The rule couldn’t be added.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Add Rule"
	icon="icon-[lucide--bell-plus]"
	description="Watch an event that isn’t watched yet."
	action="Add Rule"
	busy="Adding…"
	{saving}
	changed={Boolean(choice && targetKey)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock id="{id}-event" label="Event" help={choice?.template.description ?? ''}>
		<Select.Root
			type="single"
			value={templateKey}
			disabled={saving}
			onValueChange={(value) => {
				templateKey = value;
				targetKey = choices.find((entry) => entry.template.key === value)?.targets[0]?.key ?? '';
			}}
		>
			<Select.Trigger id="{id}-event" class="bg-background h-9 w-full dark:hover:bg-input/30">
				<span class="truncate">{choice?.template.label ?? 'Choose an Event'}</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each choices as entry (entry.template.key)}
					<Select.Item value={entry.template.key} label={entry.template.label}>
						{entry.template.label}
					</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	<FieldBlock id="{id}-target" label="Target" help="What to watch.">
		<Select.Root
			type="single"
			value={targetKey}
			disabled={saving || !choice}
			onValueChange={(value) => (targetKey = value)}
		>
			<Select.Trigger id="{id}-target" class="bg-background h-9 w-full dark:hover:bg-input/30">
				<span class="truncate">
					{choice?.targets.find((entry) => entry.key === targetKey)?.label ?? 'Choose a Target'}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each choice?.targets ?? [] as target (target.key)}
					<Select.Item value={target.key} label={target.label}>{target.label}</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	<div class="grid gap-3 sm:grid-cols-2">
		{#each CHANNELS as channel (channel.key)}
			{@const reason = channelBlock(channel, transports)}
			<Toggle
				id="{id}-{channel.key}"
				label={channel.label}
				help={channel.type
					? `Send through every ${channel.label} transport that’s on.`
					: 'Show it in Sylve’s notification list.'}
				checked={channels[channel.key]}
				disabled={saving}
				blocked={reason}
				onChange={(value) => (channels[channel.key] = value)}
			/>
		{/each}
	</div>
</EditDialog>
