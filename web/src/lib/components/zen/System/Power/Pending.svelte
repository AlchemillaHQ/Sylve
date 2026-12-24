<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	let { label }: { label: string } = $props();
</script>

<div class="flex min-h-48 items-center justify-center" role="status" aria-live="polite">
	<span
		class="icon-[lucide--loader-circle] text-muted-foreground size-6 animate-spin"
		aria-hidden="true"
	></span>
	<span class="sr-only">{label}</span>
</div>
