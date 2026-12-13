<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { Tone } from './shared';

	let { tone, busy = false }: { tone: Tone; busy?: boolean } = $props();
</script>

{#if busy}
	<span
		class="icon-[lucide--loader-circle] text-muted-foreground size-3.5 shrink-0 animate-spin"
		aria-hidden="true"
	></span>
{:else}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'warning'
				? 'bg-amber-500'
				: tone === 'danger'
					? 'bg-red-500'
					: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/if}
