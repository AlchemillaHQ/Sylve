<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';

	let {
		checked,
		label,
		busy = false,
		blocked = '',
		onToggle
	}: {
		checked: boolean;
		label: string;
		busy?: boolean;
		blocked?: string;
		onToggle: () => void;
	} = $props();
</script>

{#snippet control(props: Record<string, unknown> = {})}
	<button
		{...props}
		type="button"
		role="switch"
		aria-checked={checked}
		aria-label={label}
		aria-disabled={blocked || busy ? 'true' : undefined}
		aria-busy={busy || undefined}
		class="focus-visible:ring-ring inline-flex h-9 w-12 shrink-0 items-center justify-center rounded-md focus-visible:ring-2 focus-visible:outline-none {blocked
			? 'cursor-help opacity-50'
			: busy
				? 'cursor-progress'
				: 'cursor-pointer'}"
		onclick={(event) => {
			event.preventDefault();
			if (!blocked && !busy) onToggle();
		}}
	>
		<span
			class="inline-flex h-5 w-9 shrink-0 items-center rounded-full border p-0.5 transition-colors {checked
				? 'border-zen-accent bg-zen-accent'
				: 'border-muted-foreground/40 bg-muted'}"
			aria-hidden="true"
		>
			<span
				class="flex size-3.5 shrink-0 items-center justify-center rounded-full bg-white shadow-sm transition-transform motion-reduce:transition-none {checked
					? 'translate-x-4'
					: 'translate-x-0'}"
			>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-2.5 animate-spin text-neutral-500"></span>
				{/if}
			</span>
		</span>
		{#if blocked}
			<span class="sr-only">: {blocked}</span>
		{/if}
	</button>
{/snippet}

{#if blocked}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				{@render control(props)}
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="left" sideOffset={6} class="max-w-64 text-left">
			{blocked}
		</Tooltip.Content>
	</Tooltip.Root>
{:else}
	{@render control()}
{/if}
