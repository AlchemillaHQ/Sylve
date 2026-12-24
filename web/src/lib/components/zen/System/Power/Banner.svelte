<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import {
		canManagePower,
		openPowerOperation,
		powerMaintenanceDetail,
		powerOperationLabel,
		powerProgressLabel,
		type PowerStatusWatch
	} from '$lib/stores/power.svelte';

	let {
		node,
		watch,
		class: className = ''
	}: { node: string; watch: PowerStatusWatch; class?: string } = $props();

	const active = $derived(watch.status?.activeOperation ?? null);
	const maintenance = $derived(watch.status?.maintenance ?? null);
	const attention = $derived(active?.status === 'needs_attention');
</script>

{#if active}
	<div
		class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border px-4 py-2.5 text-sm {className} {attention
			? 'border-amber-500/40 bg-amber-500/10'
			: 'bg-card'}"
		role="status"
	>
		<span
			class="size-5 shrink-0 {attention
				? 'icon-[lucide--circle-alert] text-amber-600 dark:text-amber-400'
				: 'icon-[lucide--loader-circle] text-zen-highlight-foreground animate-spin'}"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">
			<span class="font-medium">{powerOperationLabel(active)}</span>
			<span class="text-muted-foreground">· {powerProgressLabel(active)}</span>
		</p>
		<Button
			variant="outline"
			size="sm"
			class="h-8"
			onclick={() => openPowerOperation(node, active.id)}
		>
			{attention ? 'Decide' : 'Show Progress'}
		</Button>
	</div>
{:else if maintenance}
	<div
		class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2.5 text-sm {className}"
		role="status"
	>
		<span
			class="icon-[lucide--wrench] size-5 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">
			<span class="font-medium">In Maintenance</span>
			<span class="text-muted-foreground break-words">· {powerMaintenanceDetail(maintenance)}</span>
			{#if maintenance.exitAfterBoot}
				<span class="text-muted-foreground block text-xs">
					Ends by itself once the node is back from the reboot.
				</span>
			{/if}
		</p>
		{#if canManagePower(node)}
			<Button
				variant="outline"
				size="sm"
				class="h-8"
				disabled={watch.exiting}
				onclick={() => void watch.exitMaintenance()}
			>
				{watch.exiting ? 'Exiting…' : 'Exit Maintenance'}
			</Button>
		{/if}
	</div>
{/if}
