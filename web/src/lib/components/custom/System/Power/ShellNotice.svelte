<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import {
		POWER_HOOK_COMMAND,
		powerScriptNeedsHook,
		powerScriptNotice
	} from '$lib/stores/power.svelte';
	import type { PowerRCScriptState } from '$lib/types/system/power';

	let { script }: { script: PowerRCScriptState } = $props();

	const notice = $derived(powerScriptNotice(script));
</script>

{#if notice}
	<DropdownMenu.Separator />
	<div class="text-muted-foreground space-y-1.5 px-2 py-1.5 text-xs leading-relaxed">
		<p>{notice}</p>
		{#if powerScriptNeedsHook(script)}
			<code class="bg-muted text-foreground block rounded px-1.5 py-1 font-mono select-all"
				>{POWER_HOOK_COMMAND}</code
			>
		{/if}
	</div>
{/if}
