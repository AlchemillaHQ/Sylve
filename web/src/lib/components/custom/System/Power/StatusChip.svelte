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
		canManagePower,
		openPowerOperation,
		powerMaintenanceDetail,
		powerOperationLabel,
		powerProgressLabel,
		usePowerStatus
	} from '$lib/stores/power.svelte';
	import { untrack } from 'svelte';

	let { node }: { node: string } = $props();

	const watch = usePowerStatus(untrack(() => node));
	const active = $derived(watch.status?.activeOperation ?? null);
	const maintenance = $derived(watch.status?.maintenance ?? null);
</script>

{#if active}
	<button
		type="button"
		class="flex h-6 items-center gap-1.5 rounded-md border px-2 text-xs {active.status ===
		'needs_attention'
			? 'border-amber-500/50 bg-amber-500/15 text-amber-700 dark:text-amber-400'
			: 'border-blue-500/50 bg-blue-500/15 text-blue-700 dark:text-blue-400'}"
		title="Show progress"
		onclick={() => openPowerOperation(node, active.id)}
	>
		<span
			class="h-3.5 w-3.5 shrink-0 {active.status === 'needs_attention'
				? 'icon-[mdi--alert-circle-outline]'
				: 'icon-[mdi--loading] animate-spin'}"
			aria-hidden="true"
		></span>
		<span class="whitespace-nowrap">
			{powerOperationLabel(active)}: {powerProgressLabel(active)}
		</span>
	</button>
{:else if maintenance}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<button
					{...props}
					type="button"
					class="flex h-6 items-center gap-1.5 rounded-md border border-amber-500/50 bg-amber-500/15 px-2 text-xs text-amber-700 dark:text-amber-400"
					title={powerMaintenanceDetail(maintenance)}
				>
					<span class="icon-[mdi--wrench-outline] h-3.5 w-3.5 shrink-0" aria-hidden="true"></span>
					<span class="whitespace-nowrap">In maintenance</span>
					<span class="icon-[mdi--chevron-down] h-3.5 w-3.5 shrink-0" aria-hidden="true"></span>
				</button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="start" class="w-72">
			<p class="text-muted-foreground px-2 py-1.5 text-xs break-words">
				{powerMaintenanceDetail(maintenance)}
				{#if maintenance.exitAfterBoot}
					<span class="block">Ends by itself once the node is back from the reboot.</span>
				{/if}
			</p>
			<DropdownMenu.Separator />
			<DropdownMenu.Item
				class="cursor-pointer"
				disabled={!canManagePower(node)}
				onSelect={() => void watch.exitMaintenance()}
			>
				<span class="icon-[mdi--wrench-check-outline] h-4 w-4" aria-hidden="true"></span>Exit
				maintenance
			</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/if}
