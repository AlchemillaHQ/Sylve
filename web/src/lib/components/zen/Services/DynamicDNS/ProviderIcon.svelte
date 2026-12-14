<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { providerOf } from './ddns';

	let { provider, class: className = 'size-4' }: { provider: string; class?: string } = $props();

	const COLORS: Record<string, string> = {
		cloudflare: 'text-orange-400',
		cloudns: 'text-sky-400',
		namecheap: 'text-orange-500'
	};

	let icon = $derived(providerOf(provider)?.icon ?? 'icon-[mdi--dns]');
	let color = $derived(COLORS[provider] ?? 'text-muted-foreground');
</script>

{#if provider === 'sylve'}
	<span
		class="bg-foreground inline-block shrink-0 {className}"
		style="mask: url('/logo/black.svg') center / contain no-repeat; -webkit-mask: url('/logo/black.svg') center / contain no-repeat"
		aria-hidden="true"
	></span>
{:else}
	<span class="{icon} {color} shrink-0 {className}" aria-hidden="true"></span>
{/if}
