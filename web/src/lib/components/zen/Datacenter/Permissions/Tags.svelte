<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	let {
		id,
		values,
		suggestions = [],
		placeholder,
		disabled = false,
		invalid = false,
		describedBy,
		onChange,
		onCommit
	}: {
		id: string;
		values: string[];
		suggestions?: string[];
		placeholder: string;
		disabled?: boolean;
		invalid?: boolean;
		describedBy?: string;
		onChange: (values: string[]) => void;
		onCommit?: () => void;
	} = $props();

	let draft = $state('');
	let offered = $derived(suggestions.filter((entry) => !values.includes(entry)).slice(0, 16));

	function add(raw: string) {
		const fresh = raw
			.split(/[\s,]+/)
			.map((entry) => entry.trim())
			.filter((entry) => entry && !values.includes(entry));
		if (fresh.length) onChange([...values, ...new Set(fresh)]);
		draft = '';
	}

	function remove(value: string) {
		onChange(values.filter((entry) => entry !== value));
	}
</script>

<div class="space-y-2">
	<div
		class="border-input bg-background focus-within:border-ring focus-within:ring-ring/50 flex min-h-9 flex-wrap items-center gap-1.5 rounded-md border px-2 py-1 shadow-xs focus-within:ring-[3px] dark:bg-input/30 {invalid
			? 'border-destructive'
			: ''} {disabled ? 'opacity-50' : ''}"
	>
		{#each values as value (value)}
			<span class="bg-muted inline-flex h-6 items-center gap-1 rounded px-1.5 font-mono text-xs">
				{value}
				<button
					type="button"
					class="text-muted-foreground hover:text-foreground focus-visible:ring-ring -mr-0.5 inline-flex size-4 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
					aria-label="Remove {value}"
					{disabled}
					onclick={() => remove(value)}
				>
					<span class="icon-[lucide--x] size-3" aria-hidden="true"></span>
				</button>
			</span>
		{/each}
		<input
			{id}
			value={draft}
			placeholder={values.length ? '' : placeholder}
			autocomplete="off"
			autocapitalize="none"
			spellcheck={false}
			{disabled}
			aria-invalid={invalid || undefined}
			aria-describedby={describedBy}
			class="placeholder:text-muted-foreground h-6 min-w-24 flex-1 bg-transparent text-sm outline-none"
			oninput={(event) => {
				const value = event.currentTarget.value;
				if (/[\s,]$/.test(value)) add(value);
				else draft = value;
			}}
			onkeydown={(event) => {
				if (event.key === 'Enter') {
					event.preventDefault();
					add(draft);
				} else if (event.key === 'Backspace' && !draft && values.length) {
					remove(values[values.length - 1]);
				}
			}}
			onblur={() => {
				add(draft);
				onCommit?.();
			}}
		/>
	</div>
	{#if offered.length && !disabled}
		<div class="flex flex-wrap items-center gap-1.5" aria-label="Suggestions">
			{#each offered as suggestion (suggestion)}
				<button
					type="button"
					class="text-muted-foreground hover:text-foreground hover:bg-muted focus-visible:ring-ring inline-flex h-6 items-center gap-1 rounded border border-dashed px-1.5 font-mono text-xs focus-visible:ring-2 focus-visible:outline-none"
					onclick={() => onChange([...values, suggestion])}
				>
					<span class="icon-[lucide--plus] size-3" aria-hidden="true"></span>{suggestion}
				</button>
			{/each}
		</div>
	{/if}
</div>
