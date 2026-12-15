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
		blocked = '',
		busy = '',
		onclick
	}: {
		label: string;
		icon: string;
		blocked?: string;
		busy?: string;
		onclick: () => void;
	} = $props();
</script>

{#if blocked}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<Button
					{...props}
					variant="outline"
					size="sm"
					class="text-foreground h-7 cursor-help gap-1.5 px-2 opacity-50 @[17rem]:px-3"
					aria-disabled="true"
				>
					<span class="{icon} size-3.5" aria-hidden="true"></span>
					<span class="sr-only @[17rem]:not-sr-only">{label}</span>
					<span class="sr-only">: {blocked}</span>
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="top" class="max-w-64 text-left text-pretty">{blocked}</Tooltip.Content>
	</Tooltip.Root>
{:else}
	<Button
		variant="outline"
		size="sm"
		class="text-foreground h-7 gap-1.5 px-2 @[17rem]:px-3"
		disabled={Boolean(busy)}
		{onclick}
	>
		<span
			class="{busy ? 'icon-[lucide--loader-circle] animate-spin' : icon} size-3.5"
			aria-hidden="true"
		></span>
		<span class="sr-only @[17rem]:not-sr-only">{busy || label}</span>
	</Button>
{/if}
