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
	import type { Choice } from './jobs.svelte';

	let {
		id,
		choices,
		value,
		placeholder,
		search,
		empty,
		failed = false,
		disabled = false,
		error = '',
		onRetry,
		onPick
	}: {
		id: string;
		choices: Choice[] | null;
		value: string;
		placeholder: string;
		search: string;
		empty: string;
		failed?: boolean;
		disabled?: boolean;
		error?: string;
		onRetry: () => void;
		onPick: (value: string) => void;
	} = $props();

	let open = $state(false);
	let picked = $derived(choices?.find((choice) => choice.value === value));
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
				aria-describedby={error ? `${id}-error` : undefined}
				class="bg-background w-full justify-between gap-2 px-3 font-normal dark:hover:bg-input/30"
			>
				{#if picked}
					<span class="flex min-w-0 items-center gap-2">
						<span class="{picked.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
						></span>
						<span class="truncate">{picked.label}</span>
						{#if picked.detail}
							<span class="text-muted-foreground shrink-0 font-mono text-xs">{picked.detail}</span>
						{/if}
					</span>
				{:else}
					<span class="text-muted-foreground truncate">{placeholder}</span>
				{/if}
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
			<Command.Input placeholder={search} />
			<Command.List class="max-h-64">
				{#if choices === null}
					<div class="text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm">
						{#if failed}
							Couldn’t load the list.
							<Button variant="link" class="h-auto p-0" onclick={onRetry}>Try Again</Button>
						{:else}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							Loading…
						{/if}
					</div>
				{:else}
					<Command.Empty>{empty}</Command.Empty>
					{#each choices as choice (choice.value)}
						<Command.Item
							value="{choice.label} {choice.detail ?? ''}"
							disabled={Boolean(choice.blocked)}
							onSelect={() => {
								onPick(choice.value);
								open = false;
							}}
						>
							<span class="{choice.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
							></span>
							<span class="min-w-0 truncate">{choice.label}</span>
							{#if choice.detail}
								<span class="text-muted-foreground shrink-0 font-mono text-xs">{choice.detail}</span
								>
							{/if}
							{#if choice.blocked}
								<span class="text-muted-foreground ml-auto shrink-0 text-xs">{choice.blocked}</span>
							{:else if choice.value === value}
								<span class="icon-[lucide--check] ml-auto size-4 shrink-0" aria-hidden="true"
								></span>
							{/if}
						</Command.Item>
					{/each}
				{/if}
			</Command.List>
		</Command.Root>
	</Popover.Content>
</Popover.Root>
