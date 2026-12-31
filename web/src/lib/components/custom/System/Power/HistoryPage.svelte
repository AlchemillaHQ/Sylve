<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { page } from '$app/state';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTableRemote.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import {
		openPowerOperation,
		powerOperationLabel,
		powerOperationMessage,
		powerDialogs,
		powerSourceLabel,
		powerStatusLabel,
		usePowerStatus
	} from '$lib/stores/power.svelte';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type { PowerOperationSummary } from '$lib/types/system/power';
	import { escapeHTML } from '$lib/utils/string';
	import { renderWithIcon } from '$lib/utils/table';
	import { convertDbTime } from '$lib/utils/time';
	import { watch } from 'runed';
	import { untrack } from 'svelte';
	import type { CellComponent } from 'tabulator-tables';
	import Menu from './Menu.svelte';

	let { node }: { node: string } = $props();

	const power = usePowerStatus(untrack(() => node));
	let activeRows = $state<Row[] | null>(null);
	let reload = $state(false);
	const selectedId = $derived(activeRows?.length === 1 ? Number(activeRows[0].id) : 0);

	watch(
		() => powerDialogs.operation,
		(open, previous) => {
			if (previous && !open) reload = true;
		}
	);

	const STATUS_ICONS: Record<string, [string, string]> = {
		running: ['mdi:loading', 'animate-spin'],
		needs_attention: ['mdi:alert-outline', 'text-amber-500'],
		success: ['mdi:check-circle-outline', 'text-green-600 dark:text-green-400'],
		cancelled: ['mdi:cancel', 'text-muted-foreground'],
		interrupted: ['mdi:alert-circle-outline', 'text-destructive'],
		failed: ['mdi:alert-circle-outline', 'text-destructive']
	};

	function time(cell: CellComponent): string {
		const value = cell.getValue();
		return value ? convertDbTime(String(value)) : '—';
	}

	const table = {
		columns: [
			{ field: 'id', title: 'ID', formatter: 'plaintext', width: 80 },
			{
				field: 'action',
				title: 'Action',
				formatter: (cell: CellComponent) => {
					const op = cell.getRow().getData() as PowerOperationSummary;
					return renderWithIcon(
						op.action === 'reboot'
							? 'mdi:restart'
							: op.action === 'maintenance'
								? 'mdi:wrench-outline'
								: 'mdi:power',
						escapeHTML(powerOperationLabel(op))
					);
				}
			},
			{
				field: 'status',
				title: 'Status',
				formatter: (cell: CellComponent) => {
					const status = String(cell.getValue());
					const [icon, tone] = STATUS_ICONS[status] ?? STATUS_ICONS.failed;
					return renderWithIcon(icon, escapeHTML(powerStatusLabel(status)), tone);
				}
			},
			{
				field: 'requestedBy',
				title: 'Requested by',
				minWidth: 130,
				formatter: (cell: CellComponent) =>
					escapeHTML(powerSourceLabel(cell.getRow().getData() as PowerOperationSummary))
			},
			{ field: 'createdAt', title: 'Started', formatter: time, minWidth: 170 },
			{ field: 'finishedAt', title: 'Finished', formatter: time, minWidth: 170 },
			{
				field: 'message',
				title: 'Result',
				formatter: (cell: CellComponent) =>
					escapeHTML(powerOperationMessage(cell.getRow().getData() as PowerOperationSummary)),
				headerSort: false,
				widthGrow: 2
			}
		] as Column[],
		rows: []
	};
</script>

<svelte:head><title>Power · {page.params.node}</title></svelte:head>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Menu {node} watch={power} />
		{#if selectedId}
			<Button
				onclick={() => openPowerOperation(node, selectedId)}
				size="sm"
				variant="outline"
				class="h-6.5"
				title="View the selected operation and its guests"
			>
				<SpanWithIcon icon="icon-[mdi--eye]" size="h-4 w-4" gap="gap-2" title="Details" />
			</Button>
		{/if}
	</div>
	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={table}
			name="tt-host-power-history"
			ajaxURL="/api/system/power/operations"
			bind:parentActiveRow={activeRows}
			bind:reload
			multipleSelect={false}
			initialSort={[{ column: 'id', dir: 'desc' }]}
			customPlaceholder="This node hasn’t been rebooted or shut down from Sylve yet"
			dataTree={false}
		/>
	</div>
</div>
