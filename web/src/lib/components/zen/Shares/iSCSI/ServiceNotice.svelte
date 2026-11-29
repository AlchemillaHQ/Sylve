<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	let { message }: { message: string } = $props();
</script>

<div class="bg-card mb-4 flex items-center gap-3 rounded-lg border px-4 py-3 text-sm" role="status">
	<span class="icon-[lucide--circle-pause] text-muted-foreground size-4 shrink-0" aria-hidden="true"
	></span>
	<p class="min-w-0 flex-1">{message} Turn it on in Services.</p>
</div>
