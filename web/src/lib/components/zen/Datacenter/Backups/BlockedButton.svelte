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
		icon,
		reason,
		variant = 'default',
		class: className = '',
		onclick
	}: {
		label: string;
		icon: string;
		reason: string;
		variant?: 'default' | 'outline';
		class?: string;
		onclick: () => void;
	} = $props();
</script>

{#if reason}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<Button
					{...props}
					{variant}
					class="h-9 cursor-help gap-2 opacity-50 {className}"
					aria-disabled="true"
					onclick={(event: MouseEvent) => event.preventDefault()}
				>
					<span class="{icon} size-4" aria-hidden="true"></span>{label}
					<span class="sr-only">: {reason}</span>
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="bottom" sideOffset={6} class="max-w-72 text-left">
			{reason}
		</Tooltip.Content>
	</Tooltip.Root>
{:else}
	<Button {variant} class="h-9 gap-2 {className}" {onclick}>
		<span class="{icon} size-4" aria-hidden="true"></span>{label}
	</Button>
{/if}
