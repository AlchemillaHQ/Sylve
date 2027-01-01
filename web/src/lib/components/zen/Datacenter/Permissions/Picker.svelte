<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Command from '$lib/components/ui/command/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';
	import type { Option } from './access.svelte';

	let {
		id,
		value,
		options,
		placeholder,
		search,
		empty,
		custom,
		exact = false,
		disabled = false,
		invalid = false,
		describedBy,
		onChange
	}: {
		id: string;
		value: string;
		options: Option[];
		placeholder: string;
		search: string;
		empty: string;
		custom?: (typed: string) => string;
		exact?: boolean;
		disabled?: boolean;
		invalid?: boolean;
		describedBy?: string;
		onChange: (value: string) => void;
	} = $props();

	let open = $state(false);
	let query = $state('');
	let current = $derived(options.find((option) => option.value === value));
	let typed = $derived(custom ? custom(query.trim()) : '');
	let matched = $derived.by(() => {
		if (exact) return options.some((option) => option.value === typed);
		const needle = query.trim().toLocaleLowerCase();
		return options.some((option) =>
			`${option.label} ${option.detail ?? ''} ${option.value}`.toLocaleLowerCase().includes(needle)
		);
	});
	let extra = $derived(typed && !matched && typed !== value ? typed : '');

	function choose(next: string) {
		onChange(next);
		query = '';
		open = false;
	}
</script>

<Popover.Root
	bind:open
	onOpenChange={(next) => {
		if (!next) query = '';
	}}
>
	<Popover.Trigger {disabled}>
		{#snippet child({ props })}
			<Button
				{...props}
				{id}
				variant="outline"
				role="combobox"
				aria-expanded={open}
				aria-invalid={invalid || undefined}
				aria-describedby={describedBy}
				class="bg-background aria-invalid:border-destructive dark:aria-invalid:border-destructive h-9 w-full justify-between gap-2 px-3 font-normal dark:hover:bg-input/30"
			>
				<span class="flex min-w-0 items-center gap-2">
					{#if current?.icon}
						<span class="{current.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
						></span>
					{/if}
					<span class="truncate {value ? '' : 'text-muted-foreground'}">
						{current?.label ?? (value || placeholder)}
					</span>
					{#if current?.detail}
						<span class="text-muted-foreground truncate font-mono text-xs">{current.detail}</span>
					{/if}
				</span>
				<span class="icon-[lucide--chevrons-up-down] size-4 shrink-0 opacity-50" aria-hidden="true"
				></span>
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content
		class="z-60 w-(--bits-popover-anchor-width) min-w-64 p-0"
		align="start"
		sideOffset={4}
	>
		<Command.Root>
			<Command.Input bind:value={query} placeholder={search} />
			<Command.List class="max-h-64">
				<Command.Empty>{empty}</Command.Empty>
				{#if extra}
					<Command.Item value="custom {extra}" onSelect={() => choose(extra)}>
						<span
							class="icon-[lucide--plus] text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1 truncate">Use <span class="font-mono">{extra}</span></span>
					</Command.Item>
				{/if}
				{#each options as option (option.value)}
					<Command.Item
						value="{option.label} {option.detail ?? ''} {option.value}"
						disabled={Boolean(option.reason)}
						onSelect={() => choose(option.value)}
					>
						{#if option.icon}
							<span class="{option.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
							></span>
						{/if}
						<span class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
							<span class="truncate">{option.label}</span>
							{#if option.reason}
								<span class="text-muted-foreground truncate text-xs">{option.reason}</span>
							{/if}
						</span>
						{#if option.detail}
							<span class="text-muted-foreground max-w-[45%] shrink-0 truncate font-mono text-xs">
								{option.detail}
							</span>
						{/if}
						{#if option.value === value}
							<span class="icon-[lucide--check] size-4 shrink-0" aria-hidden="true"></span>
							<span class="sr-only">(selected)</span>
						{/if}
					</Command.Item>
				{/each}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
