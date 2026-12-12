<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		icon: string;
		class?: string;
		aside?: Snippet;
		divided?: boolean;
		children: Snippet;
	}

	let { title, icon, class: className = '', aside, divided = false, children }: Props = $props();
</script>

<section class="bg-card flex min-w-0 flex-col rounded-lg border p-4 {className}">
	<header
		class="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm {divided
			? '-mx-4 box-content min-h-7 border-b px-4 pb-3'
			: ''}"
	>
		<span class="{icon} text-muted-foreground size-4 shrink-0"></span>
		<h2 class="font-semibold">{title}</h2>
		{#if aside}
			<div class="text-muted-foreground ml-auto flex items-center text-xs">{@render aside()}</div>
		{/if}
	</header>
	<div class="{divided ? 'mt-4' : 'mt-3'} flex min-h-0 min-w-0 flex-1 flex-col">
		{@render children()}
	</div>
</section>
