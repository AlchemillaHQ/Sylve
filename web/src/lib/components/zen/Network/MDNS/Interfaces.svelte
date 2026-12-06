<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Select from '$lib/components/ui/select/index.js';
	import type { InterfaceChoice } from './mdns';

	let {
		id,
		choices,
		selected,
		placeholder,
		disabled = false,
		invalid = false,
		describedBy,
		onChange
	}: {
		id: string;
		choices: InterfaceChoice[];
		selected: string[];
		placeholder: string;
		disabled?: boolean;
		invalid?: boolean;
		describedBy?: string;
		onChange: (next: string[]) => void;
	} = $props();

	let labels = $derived(new Map(choices.map((choice) => [choice.value, choice.label])));
</script>

<Select.Root type="multiple" value={selected} onValueChange={onChange} {disabled}>
	<Select.Trigger
		{id}
		class="bg-background dark:hover:bg-input/30 w-full"
		aria-invalid={invalid ? true : undefined}
		aria-describedby={describedBy}
	>
		{#if selected.length}
			<span class="truncate">
				{selected.map((name) => labels.get(name) ?? name).join(', ')}
			</span>
		{:else}
			<span class="text-muted-foreground truncate">{placeholder}</span>
		{/if}
	</Select.Trigger>
	<Select.Content class="z-60 max-h-72">
		{#each choices as choice (choice.value)}
			<Select.Item
				value={choice.value}
				label={choice.label}
				disabled={Boolean(choice.blocked) && !selected.includes(choice.value)}
			>
				<div class="grid min-w-0">
					<span class="truncate">{choice.label}</span>
					<span
						class="text-muted-foreground truncate text-xs {!choice.blocked &&
						choice.detail === choice.value
							? 'font-mono'
							: ''}">{choice.blocked || choice.detail}</span
					>
				</div>
			</Select.Item>
		{:else}
			<p class="text-muted-foreground px-2 py-1.5 text-sm">There are no interfaces on this node.</p>
		{/each}
	</Select.Content>
</Select.Root>
