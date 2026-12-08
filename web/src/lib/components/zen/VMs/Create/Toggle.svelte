<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';

	let {
		id,
		label,
		help,
		checked,
		disabled = false,
		blocked = '',
		onChange
	}: {
		id: string;
		label: string;
		help: string;
		checked: boolean;
		disabled?: boolean;
		blocked?: string;
		onChange: (value: boolean) => void;
	} = $props();
</script>

{#snippet control(props: Record<string, unknown> = {})}
	<div {...props} class="flex min-w-0 items-center gap-2.5 {blocked ? 'cursor-help' : ''}">
		<Checkbox
			{id}
			{checked}
			disabled={disabled || Boolean(blocked)}
			onCheckedChange={(value) => onChange(value === true)}
		/>
		<Label for={id} class="leading-snug {blocked ? 'text-muted-foreground' : ''}">{label}</Label>
		{#if blocked}
			<span class="sr-only">: {blocked}</span>
		{/if}
	</div>
{/snippet}

<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
	{#if blocked}
		<Tooltip.Root delayDuration={300}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					{@render control(props)}
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content
				side="top"
				align="start"
				sideOffset={6}
				class="z-60 max-w-64 text-left text-pretty"
			>
				{blocked}
			</Tooltip.Content>
		</Tooltip.Root>
	{:else}
		{@render control()}
	{/if}
	<span id="{id}-help" class="sr-only">{help}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {label}"
			aria-describedby="{id}-help"
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content
			side="top"
			align="end"
			sideOffset={6}
			class="z-60 max-w-72 text-left leading-5"
		>
			{help}
		</Tooltip.Content>
	</Tooltip.Root>
</div>
