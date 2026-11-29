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
	import { portalAddressProblem, type AddressOption } from './iscsi';

	let {
		id,
		value,
		options,
		loading = false,
		disabled = false,
		invalid = false,
		label,
		onChange
	}: {
		id: string;
		value: string;
		options: AddressOption[];
		loading?: boolean;
		disabled?: boolean;
		invalid?: boolean;
		label: string;
		onChange: (value: string) => void;
	} = $props();

	const WILDCARDS: AddressOption[] = [
		{ value: '0.0.0.0', label: 'All IPv4 Addresses' },
		{ value: '::', label: 'All IPv6 Addresses' }
	];

	let open = $state(false);
	let query = $state('');
	let typed = $derived(query.trim());
	let choices = $derived([...WILDCARDS, ...options]);
	let current = $derived(choices.find((option) => option.value === value));
	let custom = $derived(
		typed && !choices.some((option) => option.value === typed) && !portalAddressProblem(typed)
			? typed
			: ''
	);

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
				aria-label={label}
				class="bg-background aria-invalid:border-destructive dark:aria-invalid:border-destructive w-full min-w-0 justify-between px-3 font-normal dark:hover:bg-input/30"
			>
				<span class="min-w-0 truncate text-left {value ? '' : 'text-muted-foreground'}">
					{#if current && WILDCARDS.includes(current)}
						{current.label}
					{:else}
						<span class="font-mono text-sm">{value || 'Choose an address'}</span>
					{/if}
				</span>
				<span class="icon-[lucide--chevrons-up-down] size-4 shrink-0 opacity-50" aria-hidden="true"
				></span>
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content
		class="z-60 w-(--bits-popover-anchor-width) min-w-72 p-0"
		align="start"
		sideOffset={4}
	>
		<Command.Root>
			<Command.Input bind:value={query} placeholder="Search or type an address…" />
			<Command.List class="max-h-72">
				<Command.Empty>
					{loading ? 'Loading addresses…' : 'Type an IP address to use it.'}
				</Command.Empty>
				{#if custom}
					<Command.Item value="custom {custom}" onSelect={() => choose(custom)}>
						<span
							class="icon-[lucide--plus] text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1 truncate font-mono">Use {custom}</span>
					</Command.Item>
				{/if}
				{#each choices as option (option.value)}
					<Command.Item value="{option.value} {option.label}" onSelect={() => choose(option.value)}>
						<span
							class="{WILDCARDS.includes(option)
								? 'icon-[lucide--globe]'
								: 'icon-[mdi--ethernet]'} text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1">
							{#if WILDCARDS.includes(option)}
								<span class="block truncate">{option.label}</span>
								<span class="text-muted-foreground block truncate font-mono text-xs"
									>{option.value}</span
								>
							{:else}
								<span class="block truncate font-mono">{option.value}</span>
								<span class="text-muted-foreground block truncate text-xs">{option.label}</span>
							{/if}
						</span>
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
