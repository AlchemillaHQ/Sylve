<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { UsedBy } from './containers';

	let { users, empty = 'Unused' }: { users: UsedBy[]; empty?: string } = $props();

	let shown = $derived(users.slice(0, 2));
	let hidden = $derived(users.slice(2));
</script>

{#if !users.length}
	<span class="text-muted-foreground">{empty}</span>
{:else}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#each shown as user (user.key)}
			{#if user.href}
				<a
					href={user.href}
					class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full truncate rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
					title={user.label}
				>
					{user.label}
				</a>
			{:else}
				<span class="max-w-full truncate" title={user.label}>
					{user.label}
					<span class="text-muted-foreground text-xs">
						· {user.count}
						{user.count === 1 ? 'container' : 'containers'}
					</span>
				</span>
			{/if}
		{/each}
		{#if hidden.length}
			<span
				class="text-muted-foreground max-w-full truncate text-xs"
				title={hidden.map((user) => user.label).join('\n')}
			>
				and {hidden.length} more
			</span>
		{/if}
	</div>
{/if}
