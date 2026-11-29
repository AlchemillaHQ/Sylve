<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { tick } from 'svelte';

	let {
		id,
		value,
		label,
		placeholder,
		commas = true,
		stacked = false,
		problem,
		disabled = false,
		invalid = false,
		describedBy,
		onChange,
		onBlur
	}: {
		id: string;
		value: string[];
		label: string;
		placeholder: string;
		commas?: boolean;
		stacked?: boolean;
		problem: (entry: string) => string;
		disabled?: boolean;
		invalid?: boolean;
		describedBy?: string;
		onChange: (next: string[]) => void;
		onBlur?: () => void;
	} = $props();

	let text = $state('');
	let field = $state<HTMLInputElement>();
	let separator = $derived(commas ? /[\s,]+/ : /\s+/);

	function commit() {
		const added = text
			.split(separator)
			.map((entry) => entry.trim())
			.filter((entry) => entry && !value.includes(entry));
		text = '';
		if (!added.length) return;
		onChange([...value, ...new Set(added)]);
		void tick().then(() => field?.scrollIntoView({ block: 'nearest' }));
	}

	function remove(entry: string) {
		onChange(value.filter((item) => item !== entry));
		field?.focus();
	}

	function keydown(event: KeyboardEvent) {
		if (event.key === 'Enter' || event.key === ' ' || (commas && event.key === ',')) {
			event.preventDefault();
			if (text.trim()) commit();
		} else if (event.key === 'Backspace' && !text && value.length) {
			onChange(value.slice(0, -1));
		}
	}

	function paste(event: ClipboardEvent & { currentTarget: HTMLInputElement }) {
		const pasted = event.clipboardData?.getData('text') ?? '';
		if (!separator.test(pasted.trim())) return;
		event.preventDefault();
		const input = event.currentTarget;
		const start = input.selectionStart ?? text.length;
		const end = input.selectionEnd ?? text.length;
		text = text.slice(0, start) + pasted + text.slice(end);
		commit();
	}
</script>

<div
	class="border-input dark:bg-input/30 focus-within:border-ring focus-within:ring-ring/50 w-full cursor-text overflow-hidden rounded-md border bg-transparent shadow-xs focus-within:ring-[3px] {invalid
		? 'border-destructive dark:border-destructive'
		: ''} {disabled ? 'cursor-not-allowed opacity-50' : ''}"
	role="presentation"
	onclick={() => field?.focus()}
>
	<ScrollArea fade scrollbarYClasses="hidden" viewportProps={{ class: 'max-h-48' }}>
		<div class="flex min-h-9 flex-wrap items-center gap-1.5 px-2 py-1.5">
			{#if value.length}
				<ul
					class="flex min-w-0 gap-1.5 {stacked ? 'w-full flex-col' : 'max-w-full flex-wrap'}"
					aria-label={label}
				>
					{#each value as entry (entry)}
						{@const issue = problem(entry)}
						<li
							class="flex max-w-full min-w-0 items-center gap-1 rounded border {stacked
								? 'w-full'
								: ''} py-0.5 pr-0.5 pl-1.5 font-mono text-xs {issue
								? 'border-destructive text-destructive'
								: 'bg-muted'}"
						>
							{#if issue}
								<Tooltip.Root delayDuration={500}>
									<Tooltip.Trigger
										type="button"
										class="focus-visible:ring-ring min-w-0 flex-1 cursor-help truncate rounded-sm text-left focus-visible:ring-2 focus-visible:outline-none"
									>
										{entry}<span class="sr-only">: {issue}</span>
									</Tooltip.Trigger>
									<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
										{issue}
									</Tooltip.Content>
								</Tooltip.Root>
							{:else}
								<span class="min-w-0 flex-1 truncate" title={entry}>{entry}</span>
							{/if}
							<button
								type="button"
								class="hover:bg-background focus-visible:ring-ring flex size-5 shrink-0 cursor-pointer items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none disabled:cursor-not-allowed"
								aria-label="Remove {entry}"
								{disabled}
								onclick={(event) => {
									event.stopPropagation();
									remove(entry);
								}}
							>
								<span class="icon-[lucide--x] size-3.5" aria-hidden="true"></span>
							</button>
						</li>
					{/each}
				</ul>
			{/if}
			<input
				bind:this={field}
				{id}
				bind:value={text}
				class="placeholder:text-muted-foreground min-w-40 flex-1 bg-transparent px-1 font-mono text-sm outline-none disabled:cursor-not-allowed"
				placeholder={value.length ? 'Add Another' : placeholder}
				autocomplete="off"
				autocapitalize="off"
				spellcheck={false}
				{disabled}
				aria-invalid={invalid || undefined}
				aria-describedby={describedBy}
				onkeydown={keydown}
				onpaste={paste}
				onblur={() => {
					commit();
					onBlur?.();
				}}
			/>
		</div>
	</ScrollArea>
</div>
