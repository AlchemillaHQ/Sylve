<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Select from '$lib/components/ui/select/index.js';
	import type { PowerPreflightCheck } from '$lib/stores/power.svelte';
	import type { PowerPlannedGuest } from '$lib/types/system/power';
	import { needsPoolMapping, targetPoolFor } from '$lib/utils/migration-pools';

	let {
		check,
		guest,
		zen = false
	}: { check: PowerPreflightCheck; guest: PowerPlannedGuest; zen?: boolean } = $props();

	const pools = $derived(check.poolCheck(guest));
</script>

{#if pools}
	{#if needsPoolMapping(pools.guestPools, pools.targetNodePools, pools.targetPools)}
		<div class="mt-1.5 grid grid-cols-[auto_auto_1fr] items-center gap-x-1.5 gap-y-1">
			{#each pools.guestPools as pool (pool)}
				{@const target = targetPoolFor(pool, pools.targetPools, pools.targetNodePools)}
				<span class="max-w-28 truncate" title={pool}>{pool}</span>
				<span
					class="{zen
						? 'icon-[lucide--arrow-right]'
						: 'icon-[mdi--arrow-right]'} text-muted-foreground size-3.5"
					aria-hidden="true"
				></span>
				<Select.Root
					type="single"
					value={target}
					onValueChange={(value) => check.choosePool(guest, pool, value)}
					disabled={check.starting || pools.checking}
				>
					<Select.Trigger
						class="{zen ? 'bg-background dark:hover:bg-input/30 h-8' : 'h-7'} w-full text-xs"
						aria-label="Pool on the target node for {pool}"
					>
						<span class="truncate">{target || 'Choose a pool'}</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each pools.targetNodePools as option (option)}
							<Select.Item value={option} label={option} />
						{/each}
					</Select.Content>
				</Select.Root>
			{/each}
		</div>
	{/if}
	{#if pools.checking}
		<p class="text-muted-foreground mt-1 flex items-center gap-1 text-xs" role="status">
			<span
				class="{zen ? 'icon-[lucide--loader-circle]' : 'icon-[mdi--loading]'} size-3.5 animate-spin"
				aria-hidden="true"
			></span>
			Checking the migration…
		</p>
	{:else if pools.error}
		<p class="text-destructive mt-1 text-xs" role="alert">{pools.error}</p>
	{:else if pools.reasons.length}
		<ul class="text-destructive mt-1 space-y-0.5 text-xs" role="alert">
			{#each pools.reasons as reason (reason)}<li>{reason}</li>{/each}
		</ul>
	{/if}
{/if}
