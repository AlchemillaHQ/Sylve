<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import {
		canManagePower,
		canReadPower,
		openPowerConfirm,
		openPowerOperation,
		powerDialogs,
		powerReason,
		type PowerStatusWatch
	} from '$lib/stores/power.svelte';
	import ShellNotice from '$lib/components/custom/System/Power/ShellNotice.svelte';
	import MenuAction from '../../Storage/Disks/MenuAction.svelte';

	let { node, watch }: { node: string; watch: PowerStatusWatch } = $props();

	const canRead = $derived(canReadPower(node));
	const canManage = $derived(canManagePower(node));
	const status = $derived(watch.status);
	const active = $derived(status?.activeOperation ?? null);
	const blocked = $derived(
		!canManage
			? 'You don’t have permission to power this node off'
			: status && !status.supported
				? powerReason(status.reason)
				: ''
	);
</script>

{#if canRead || canManage}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button variant="outline" size="sm" class="h-8 gap-2 font-normal" {...props}>
					<span class="icon-[lucide--power] text-muted-foreground size-4" aria-hidden="true"></span>
					Power
					<span class="icon-[lucide--chevron-down] text-muted-foreground size-4" aria-hidden="true"
					></span>
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content
			align="end"
			class="w-56"
			onCloseAutoFocus={(event) => {
				if (powerDialogs.confirm || powerDialogs.operation) event.preventDefault();
			}}
		>
			{#if active}
				<MenuAction
					label="Show Progress"
					icon="icon-[lucide--activity]"
					onSelect={() => openPowerOperation(node, active.id)}
				/>
			{:else}
				<MenuAction
					label="Reboot…"
					icon="icon-[lucide--rotate-ccw]"
					{blocked}
					onSelect={() => openPowerConfirm(node, 'reboot')}
				/>
				<MenuAction
					label="Shut Down…"
					icon="icon-[lucide--power]"
					destructive
					{blocked}
					onSelect={() => openPowerConfirm(node, 'poweroff')}
				/>
				{#if status?.clustered}
					<DropdownMenu.Separator />
					{#if status.maintenance}
						<MenuAction
							label="Exit Maintenance"
							icon="icon-[lucide--wrench]"
							blocked={canManage ? '' : 'You don’t have permission to manage this node’s power'}
							onSelect={() => void watch.exitMaintenance()}
						/>
					{:else}
						<MenuAction
							label="Enter Maintenance…"
							icon="icon-[lucide--wrench]"
							{blocked}
							onSelect={() => openPowerConfirm(node, 'maintenance')}
						/>
					{/if}
				{/if}
			{/if}
			{#if status}
				<ShellNotice script={status.console.script} />
			{/if}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/if}
