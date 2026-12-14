<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	let {
		label,
		options,
		value,
		disabled = false,
		onChange
	}: {
		label: string;
		options: { value: string; label: string }[];
		value: string;
		disabled?: boolean;
		onChange: (value: string) => void;
	} = $props();
</script>

<div
	class="bg-muted flex h-9 w-full items-center overflow-x-auto rounded-md p-0.5"
	role="radiogroup"
	aria-label={label}
>
	{#each options as option (option.value)}
		<button
			type="button"
			role="radio"
			aria-checked={value === option.value}
			class="h-8 flex-1 rounded px-3 text-sm transition-colors {value === option.value
				? 'bg-background font-medium shadow-sm'
				: 'text-muted-foreground hover:text-foreground'}"
			{disabled}
			onclick={() => onChange(option.value)}
		>
			{option.label}
		</button>
	{/each}
</div>
