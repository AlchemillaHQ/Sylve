<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Command from '$lib/components/ui/command/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';

	import type { Choice } from './storage';

	let {
		id,
		value,
		choices,
		placeholder,
		search,
		empty,
		icon,
		disabled = false,
		invalid = false,
		describedby,
		onChange
	}: {
		id: string;
		value: string;
		choices: Choice[];
		placeholder: string;
		search: string;
		empty: string;
		icon: string;
		disabled?: boolean;
		invalid?: boolean;
		describedby?: string;
		onChange: (value: string) => void;
	} = $props();

	let open = $state(false);
	let chosen = $derived(choices.find((choice) => choice.value === value));
</script>

<Popover.Root bind:open>
	<Popover.Trigger {disabled}>
		{#snippet child({ props })}
			<button
				{...props}
				{id}
				type="button"
				role="combobox"
				class="border-input bg-background dark:bg-input/30 dark:hover:bg-input/50 focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 flex h-9 w-full min-w-0 items-center gap-2 rounded-md border px-3 text-left text-sm shadow-xs transition-[color,box-shadow] outline-none focus-visible:ring-[3px] disabled:cursor-not-allowed disabled:opacity-50"
				aria-invalid={invalid ? true : undefined}
				aria-describedby={describedby}
			>
				<span class="{icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"></span>
				<span class="min-w-0 flex-1 truncate {chosen ? '' : 'text-muted-foreground'}">
					{chosen?.label ?? placeholder}
				</span>
				<span
					class="icon-[lucide--chevrons-up-down] text-muted-foreground size-4 shrink-0"
					aria-hidden="true"
				></span>
			</button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content
		class="z-60 w-(--bits-popover-anchor-width) min-w-72 p-0"
		align="start"
		sideOffset={4}
	>
		<Command.Root>
			<Command.Input placeholder={search} />
			<Command.List class="max-h-72">
				<Command.Empty>{empty}</Command.Empty>
				{#each choices as choice (choice.value)}
					<Command.Item
						value="{choice.label} {choice.detail ?? ''}"
						disabled={Boolean(choice.reason)}
						onSelect={() => {
							onChange(choice.value);
							open = false;
						}}
					>
						<span
							class="size-4 shrink-0 {choice.value === value ? 'icon-[lucide--check]' : ''}"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1">
							<span class="block truncate">{choice.label}</span>
							{#if choice.reason || choice.detail}
								<span class="text-muted-foreground block truncate text-xs">
									{choice.reason || choice.detail}
								</span>
							{/if}
						</span>
					</Command.Item>
				{/each}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
