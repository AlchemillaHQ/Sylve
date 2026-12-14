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

	type Option = { id: number; name: string };

	let {
		id,
		options,
		value,
		disabled = false,
		error = '',
		onToggle
	}: {
		id: string;
		options: Option[];
		value: number[];
		disabled?: boolean;
		error?: string;
		onToggle: (id: number) => void;
	} = $props();

	let open = $state(false);
	let names = $derived(
		value
			.map((group) => options.find((option) => option.id === group)?.name ?? `Group ${group}`)
			.sort((a, b) => a.localeCompare(b))
	);
</script>

<Popover.Root bind:open>
	<Popover.Trigger {disabled}>
		{#snippet child({ props })}
			<Button
				{...props}
				{id}
				variant="outline"
				role="combobox"
				aria-expanded={open}
				aria-invalid={error ? true : undefined}
				class="bg-background aria-invalid:border-destructive dark:aria-invalid:border-destructive w-full justify-between px-3 font-normal dark:hover:bg-input/30"
			>
				<span
					class="truncate {names.length ? '' : 'text-muted-foreground'}"
					title={names.join(', ')}
				>
					{names.length ? names.join(', ') : 'None'}
				</span>
				<span class="icon-[lucide--chevrons-up-down] size-4 shrink-0 opacity-50" aria-hidden="true"
				></span>
			</Button>
		{/snippet}
	</Popover.Trigger>
	<Popover.Content
		class="z-60 w-(--bits-popover-anchor-width) min-w-56 p-0"
		align="start"
		sideOffset={4}
	>
		<Command.Root>
			<Command.Input placeholder="Search groups…" />
			<Command.List class="max-h-64">
				<Command.Empty>No matching groups.</Command.Empty>
				{#each options as option (option.id)}
					{@const chosen = value.includes(option.id)}
					<Command.Item value={option.name} onSelect={() => onToggle(option.id)}>
						<span
							class="icon-[lucide--users] text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1 truncate">{option.name}</span>
						{#if chosen}
							<span class="icon-[lucide--check] size-4 shrink-0" aria-hidden="true"></span>
							<span class="sr-only">(selected)</span>
						{/if}
					</Command.Item>
				{/each}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
