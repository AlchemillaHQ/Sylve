<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import {
		canManagePower,
		openPowerConfirm,
		openPowerOperation,
		powerDialogs,
		powerReason,
		type PowerStatusWatch
	} from '$lib/stores/power.svelte';
	import ShellNotice from './ShellNotice.svelte';

	let { node, watch }: { node: string; watch: PowerStatusWatch } = $props();

	const canManage = $derived(canManagePower(node));
	const status = $derived(watch.status);
	const active = $derived(status?.activeOperation ?? null);
	const blocked = $derived(
		!canManage
			? 'You don’t have permission to power this node off.'
			: status && !status.supported
				? powerReason(status.reason)
				: ''
	);
</script>

<DropdownMenu.Root>
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button {...props} size="sm" class="h-6" title="Reboot or shut down this node">
				<SpanWithIcon icon="icon-[mdi--power]" size="h-4 w-4" gap="gap-2" title="Power" />
				<span class="icon-[mdi--chevron-down] h-4 w-4" aria-hidden="true"></span>
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>
	<DropdownMenu.Content
		align="start"
		class="w-56"
		onCloseAutoFocus={(event) => {
			if (powerDialogs.confirm || powerDialogs.operation) event.preventDefault();
		}}
	>
		{#if active}
			<DropdownMenu.Item
				class="cursor-pointer"
				onSelect={() => openPowerOperation(node, active.id)}
			>
				<span class="icon-[mdi--progress-clock] h-4 w-4" aria-hidden="true"></span>Show progress
			</DropdownMenu.Item>
		{:else}
			<DropdownMenu.Item
				class="cursor-pointer"
				disabled={!!blocked}
				title={blocked || undefined}
				onSelect={() => openPowerConfirm(node, 'reboot')}
			>
				<span class="icon-[mdi--restart] h-4 w-4" aria-hidden="true"></span>Reboot…
			</DropdownMenu.Item>
			<DropdownMenu.Item
				class="cursor-pointer"
				disabled={!!blocked}
				title={blocked || undefined}
				onSelect={() => openPowerConfirm(node, 'poweroff')}
			>
				<span class="icon-[mdi--power] h-4 w-4" aria-hidden="true"></span>Shut down…
			</DropdownMenu.Item>
			{#if status?.clustered}
				<DropdownMenu.Separator />
				{#if status.maintenance}
					<DropdownMenu.Item
						class="cursor-pointer"
						disabled={!canManage}
						onSelect={() => void watch.exitMaintenance()}
					>
						<span class="icon-[mdi--wrench-outline] h-4 w-4" aria-hidden="true"></span>Exit
						maintenance
					</DropdownMenu.Item>
				{:else}
					<DropdownMenu.Item
						class="cursor-pointer"
						disabled={!!blocked}
						title={blocked || undefined}
						onSelect={() => openPowerConfirm(node, 'maintenance')}
					>
						<span class="icon-[mdi--wrench-outline] h-4 w-4" aria-hidden="true"></span>Enter
						maintenance…
					</DropdownMenu.Item>
				{/if}
			{/if}
		{/if}
		{#if status}
			<ShellNotice script={status.console.script} />
		{/if}
	</DropdownMenu.Content>
</DropdownMenu.Root>
