<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';

	let {
		label,
		busyLabel,
		busy = false,
		disabled = false,
		blocked = '',
		variant = 'default',
		onclick
	}: {
		label: string;
		busyLabel: string;
		busy?: boolean;
		disabled?: boolean;
		blocked?: string;
		variant?: 'default' | 'outline' | 'destructive';
		onclick: () => void;
	} = $props();
</script>

{#if blocked}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<Button {...props} {variant} class="cursor-help opacity-50" aria-disabled="true">
					{label}
					<span class="sr-only">: {blocked}</span>
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
			{blocked}
		</Tooltip.Content>
	</Tooltip.Root>
{:else}
	<Button {variant} class="gap-2" disabled={busy || disabled} {onclick}>
		{#if busy}
			<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
			{busyLabel}
		{:else}
			{label}
		{/if}
	</Button>
{/if}
