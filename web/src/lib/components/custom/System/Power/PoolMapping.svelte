<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Select from '$lib/components/ui/select/index.js';
	import type { PowerPoolCheck, PowerPreflightCheck } from '$lib/stores/power.svelte';
	import type { PowerPlannedGuest } from '$lib/types/system/power';
	import { needsPoolMapping, targetPoolFor } from '$lib/utils/migration-pools';

	let {
		check,
		guest,
		zen = false
	}: { check: PowerPreflightCheck; guest: PowerPlannedGuest; zen?: boolean } = $props();

	const pools = $derived(check.poolCheck(guest));
	const node = $derived(
		check.preflight?.targetNodes.find((entry) => entry.id === pools?.targetNodeId)?.hostname ?? ''
	);
	const icon = $derived(zen ? 'icon-[lucide--database]' : 'icon-[mdi--database-outline]');
</script>

{#snippet target(pools: PowerPoolCheck, source: string)}
	{@const chosen = targetPoolFor(source, pools.targetPools, pools.targetNodePools)}
	{#if pools.targetNodePools.length > 1}
		<Select.Root
			type="single"
			value={chosen}
			onValueChange={(value) => check.choosePool(guest, source, value)}
			disabled={check.starting || pools.checking}
		>
			<Select.Trigger
				size="sm"
				class="text-foreground hover:bg-muted dark:hover:bg-muted -mx-1 gap-0.5 rounded border-0 bg-transparent px-1 py-0 text-xs font-medium shadow-none data-[size=sm]:h-5 dark:bg-transparent [&_svg]:size-3.5"
				aria-label="Pool on {node} for {source}"
			>
				{chosen}
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each pools.targetNodePools as option (option)}
					<Select.Item value={option} label={option} />
				{/each}
			</Select.Content>
		</Select.Root>
	{:else}
		<span class="text-foreground font-medium">{chosen}</span>
	{/if}
{/snippet}

{#if pools}
	<div class="mt-1 space-y-0.5 text-xs">
		{#if needsPoolMapping(pools.guestPools, pools.targetNodePools, pools.targetPools)}
			{#if pools.guestPools.length === 1}
				<p
					class="text-muted-foreground flex min-h-5 items-center gap-1"
					title="There’s no {pools.guestPools[0]} pool on {node}"
				>
					<span class="{icon} size-3.5 shrink-0" aria-hidden="true"></span>
					<span>Pool on {node}:</span>
					{@render target(pools, pools.guestPools[0])}
				</p>
			{:else}
				<p class="text-muted-foreground flex min-h-5 items-center gap-1">
					<span class="{icon} size-3.5 shrink-0" aria-hidden="true"></span>
					<span>Pools on {node}:</span>
				</p>
				{#each pools.guestPools as source (source)}
					<p class="text-muted-foreground flex min-h-5 items-center gap-1 pl-4.5">
						<span>{source} →</span>
						{@render target(pools, source)}
					</p>
				{/each}
			{/if}
		{/if}
		{#if pools.checking}
			<p class="text-muted-foreground flex min-h-5 items-center gap-1" role="status">
				<span
					class="{zen
						? 'icon-[lucide--loader-circle]'
						: 'icon-[mdi--loading]'} size-3.5 shrink-0 animate-spin"
					aria-hidden="true"
				></span>
				Checking the migration…
			</p>
		{:else if pools.error}
			<p class="text-destructive" role="alert">{pools.error}</p>
		{:else if pools.reasons.length}
			<ul class="text-destructive space-y-0.5" role="alert">
				{#each pools.reasons as reason (reason)}<li>{reason}</li>{/each}
			</ul>
		{/if}
		{#if !pools.checking && !pools.error && pools.warnings.length}
			<ul class="space-y-0.5 text-amber-700 dark:text-amber-400" role="status">
				{#each pools.warnings as warning (warning)}<li>{warning}</li>{/each}
			</ul>
		{/if}
	</div>
{/if}
