<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Select from '$lib/components/ui/select/index.js';
	import type { DownloadStorageChoices } from '$lib/types/utilities/downloader';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import { STORAGE_HELP, storageChoices } from './downloader';

	const DEFAULT = '__default__';

	let {
		id,
		choices,
		value,
		error = '',
		disabled = false,
		onChange
	}: {
		id: string;
		choices: DownloadStorageChoices;
		value: string;
		error?: string;
		disabled?: boolean;
		onChange: (value: string) => void;
	} = $props();

	let options = $derived(storageChoices(choices));
	let current = $derived(options.find((option) => option.value === value));
</script>

<FieldBlock id="{id}-storage" label="Storage" help={STORAGE_HELP} {error}>
	<Select.Root
		type="single"
		value={value || DEFAULT}
		{disabled}
		onValueChange={(selected) => onChange(selected === DEFAULT ? '' : selected)}
	>
		<Select.Trigger
			id="{id}-storage"
			class="bg-background h-9 w-full dark:hover:bg-input/30"
			aria-invalid={error ? true : undefined}
		>
			<span class="truncate">{current?.label ?? 'Default'}</span>
		</Select.Trigger>
		<Select.Content class="z-60">
			{#each options as option (option.value)}
				<Select.Item
					value={option.value || DEFAULT}
					label={option.label}
					disabled={Boolean(option.blocked)}
				>
					{option.label}
					{#if option.blocked}
						<span class="text-muted-foreground ml-auto text-xs">{option.blocked}</span>
					{/if}
				</Select.Item>
			{/each}
		</Select.Content>
	</Select.Root>
	{#if choices.error}
		<p class="text-muted-foreground text-xs">
			Pools couldn’t be checked, so only Default is offered.
		</p>
	{/if}
</FieldBlock>
