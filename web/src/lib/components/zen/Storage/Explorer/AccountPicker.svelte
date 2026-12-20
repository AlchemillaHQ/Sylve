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
	import type { FileAccount } from '$lib/types/system/file-explorer';

	let {
		id,
		kind,
		value,
		options,
		loading = false,
		disabled = false,
		describedBy,
		onChange
	}: {
		id: string;
		kind: 'user' | 'group';
		value: string;
		options: FileAccount[];
		loading?: boolean;
		disabled?: boolean;
		describedBy?: string;
		onChange: (value: string) => void;
	} = $props();

	let open = $state(false);
	let query = $state('');
	let typed = $derived(query.trim());
	let known = $derived(new Set(options.flatMap((option) => [option.name, String(option.id)])));
	let custom = $derived(
		typed && !known.has(typed) && typed !== value && !typed.includes(':') ? typed : ''
	);
	let choices = $derived<FileAccount[]>(
		value && !known.has(value) ? [{ name: value, id: -1 }, ...options] : options
	);
	let selected = $derived(options.find((option) => option.name === value));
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
				aria-describedby={describedBy}
				class="bg-background dark:hover:bg-input/30 w-full justify-between px-3 font-normal"
			>
				<span class="min-w-0 truncate">
					{value}
					{#if selected && selected.name !== String(selected.id)}
						<span class="text-muted-foreground tabular-nums">· {selected.id}</span>
					{/if}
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
			<Command.Input
				bind:value={query}
				placeholder={kind === 'user'
					? 'Search, or type a user or ID…'
					: 'Search, or type a group or ID…'}
			/>
			<Command.List class="max-h-64">
				<Command.Empty>
					{loading ? 'Loading…' : `Type a ${kind} name or numeric ID to use it.`}
				</Command.Empty>
				{#if custom}
					<Command.Item
						value="custom {custom}"
						onSelect={() => {
							onChange(custom);
							open = false;
						}}
					>
						<span
							class="icon-[lucide--plus] text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1 truncate">Use “{custom}”</span>
					</Command.Item>
				{/if}
				{#each choices as option (option.name)}
					<Command.Item
						value="{option.name} {option.id}"
						onSelect={() => {
							onChange(option.name);
							open = false;
						}}
					>
						<span
							class="{kind === 'user'
								? 'icon-[lucide--user]'
								: 'icon-[lucide--users]'} text-muted-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 flex-1 truncate">{option.name}</span>
						{#if option.id >= 0 && option.name !== String(option.id)}
							<span class="text-muted-foreground shrink-0 text-xs tabular-nums">{option.id}</span>
						{/if}
						{#if option.name === value}
							<span class="icon-[lucide--check] size-4 shrink-0" aria-hidden="true"></span>
							<span class="sr-only">(selected)</span>
						{/if}
					</Command.Item>
				{/each}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
