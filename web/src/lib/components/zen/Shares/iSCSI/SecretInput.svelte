<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { generateCHAPSecret } from '$lib/utils/string';

	let {
		id,
		value,
		placeholder,
		disabled = false,
		invalid = false,
		describedBy,
		onChange,
		onBlur
	}: {
		id: string;
		value: string;
		placeholder: string;
		disabled?: boolean;
		invalid?: boolean;
		describedBy?: string;
		onChange: (value: string) => void;
		onBlur?: () => void;
	} = $props();

	let visible = $state(false);
</script>

{#snippet action(label: string, icon: string, onclick: () => void)}
	<Tooltip.Root delayDuration={500}>
		<Tooltip.Trigger
			type="button"
			{disabled}
			aria-label={label}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none disabled:cursor-not-allowed"
			{onclick}
		>
			<span class="{icon} size-4" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60">{label}</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

<div class="relative">
	<Input
		{id}
		type={visible ? 'text' : 'password'}
		{value}
		{placeholder}
		{disabled}
		autocomplete="new-password"
		autocapitalize="off"
		spellcheck={false}
		maxlength={16}
		class="pr-17 font-mono"
		aria-invalid={invalid || undefined}
		aria-describedby={describedBy}
		oninput={(event) => onChange(event.currentTarget.value)}
		onblur={() => onBlur?.()}
	/>
	<div class="absolute inset-y-0 right-1 flex items-center gap-0.5">
		{@render action(
			visible ? 'Hide Secret' : 'Show Secret',
			visible ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]',
			() => (visible = !visible)
		)}
		{@render action('Generate Secret', 'icon-[lucide--dices]', () => {
			onChange(generateCHAPSecret());
			visible = true;
		})}
	</div>
</div>
