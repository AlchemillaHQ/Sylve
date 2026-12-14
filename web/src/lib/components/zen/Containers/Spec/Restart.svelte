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
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import { RESTARTS, type Draft, type Field } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();
</script>

{#snippet number(
	field: Field,
	key: 'restartRetries' | 'stopTimeout',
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
