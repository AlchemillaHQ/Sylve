<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { adHref, nfsHref, type Use } from './kerberos';

	let { use, hostname }: { use: Use | null; hostname: string } = $props();
</script>

{#if use}
	<span class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<a
			href={use.nfs ? nfsHref(hostname) : adHref(hostname)}
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full truncate rounded-sm underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
		>
			{use.label}
		</a>
		{#if use.note}
			<span class="text-muted-foreground max-w-full truncate text-xs">{use.note}</span>
		{/if}
	</span>
{:else}
	<span class="text-muted-foreground">Unused</span>
{/if}
