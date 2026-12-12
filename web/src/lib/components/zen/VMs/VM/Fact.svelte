<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		label,
		value = '',
		mono = false,
		muted = false,
		class: className = '',
		children
	}: {
		label: string;
		value?: string;
		mono?: boolean;
		muted?: boolean;
		class?: string;
		children?: Snippet;
	} = $props();
</script>

<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-0.5 {className}">
	<dt class="text-muted-foreground text-xs">{label}</dt>
	<dd
		class="min-w-0 break-words {mono ? 'font-mono text-xs leading-5' : 'text-sm'} {muted
			? 'text-muted-foreground'
			: ''}"
	>
		{#if children}{@render children()}{:else}{value}{/if}
	</dd>
</div>
