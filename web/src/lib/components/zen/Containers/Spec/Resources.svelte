<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ContainerRestart } from '$lib/types/container/container';
	import { parseSizeInputToBytes } from '$lib/utils/bytes';
	import { exactSize } from '../../Jails/jails';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import { RESTARTS, type Draft, type Field } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		member = false,
		logicalCores,
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		member?: boolean;
		logicalCores: number;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();
</script>

{#snippet number(
	field: Field,
	key: 'cores' | 'startOrder' | 'restartRetries' | 'stopTimeout',
	label: string,
	help: string,
	placeholder: string
)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			value={draft[key]}
			{placeholder}
			inputmode="numeric"
			autocomplete="off"
			{disabled}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => touch(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<Toggle
	id="{id}-limits"
	label="Limit CPU and Memory"
	help="Caps the cores and memory the container can use. Without limits it can use the whole node. Limits need resource accounting turned on for the node."
	checked={draft.limits}
	{disabled}
	onChange={(value) => (draft.limits = value)}
/>
{#if draft.limits}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render number(
			'cores',
			'cores',
			'CPU Cores',
			logicalCores
				? `This node has ${logicalCores} logical cores. Leave it empty for no CPU limit.`
				: 'Leave it empty for no CPU limit.',
			'No Limit'
		)}
		<FieldBlock
			id="{id}-memory"
			label="Memory"
			help="A size like 512 MiB or 2 GiB. Leave it empty for no memory limit."
			error={problem('memory')}
		>
			<Input
				id="{id}-memory"
				value={draft.memory}
				placeholder="No Limit"
				autocomplete="off"
				{disabled}
				oninput={(event) => (draft.memory = event.currentTarget.value)}
				onblur={() => {
					touch('memory');
					const bytes = parseSizeInputToBytes(draft.memory);
					if (bytes) draft.memory = exactSize(bytes);
				}}
				aria-invalid={problem('memory') ? true : undefined}
			/>
		</FieldBlock>
	</div>
{/if}
<div class="grid gap-4 {member ? '' : 'sm:grid-cols-2'}">
	{#if !member}
		<Toggle
			id="{id}-boot"
			label="Start at Boot"
			help="Start the container when the node starts."
			checked={draft.startAtBoot}
			{disabled}
			onChange={(value) => (draft.startAtBoot = value)}
		/>
	{/if}
	<Toggle
		id="{id}-after"
		label="Start After Creation"
		help="Start the container as soon as it’s created."
		checked={draft.startAfterCreate}
		{disabled}
		onChange={(value) => (draft.startAfterCreate = value)}
	/>
</div>
<div class="grid gap-4 sm:grid-cols-2">
	{#if !member && draft.startAtBoot}
		{@render number(
			'startOrder',
			'startOrder',
			'Start Order',
			'Lower numbers start first at boot.',
			'Order'
		)}
	{/if}
	<FieldBlock
		id="{id}-restart"
		label="Restart Policy"
		help="When the container is started again after its main process exits. Unless Stopped works like Always, except after you stop it yourself."
	>
		<Select.Root
			type="single"
			value={draft.restart}
			onValueChange={(value) => (draft.restart = value as ContainerRestart)}
			{disabled}
		>
			<Select.Trigger id="{id}-restart" class="bg-background h-9 w-full dark:hover:bg-input/30">
				{RESTARTS.find((option) => option.value === draft.restart)?.label}
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each RESTARTS as option (option.value)}
					<Select.Item value={option.value} label={option.label}>{option.label}</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	{#if draft.restart === 'on-failure'}
		{@render number(
			'restartRetries',
			'restartRetries',
			'Restart Retries',
			'How many times it’s restarted after failing. 0 means no limit.',
			'Retries'
		)}
	{/if}
	{@render number(
		'stopTimeout',
		'stopTimeout',
		'Stop Timeout',
		'Seconds to wait after asking the container to stop before killing it.',
		'Seconds'
	)}
</div>
