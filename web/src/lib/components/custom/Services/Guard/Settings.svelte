<script lang="ts">
	import { page } from '$app/state';
	import { getGuardProtections, getGuardSettings } from '$lib/api/services/guard';
	import NeverBanForm from '$lib/components/custom/Services/Guard/NeverBanForm.svelte';
	import ProtectionForm from '$lib/components/custom/Services/Guard/ProtectionForm.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import {
		broadProxiesText,
		durationText,
		problemText,
		protectionIcon,
		protectionLabel
	} from '$lib/components/zen/Services/Guard/guard';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type { GuardProtection, GuardSettings } from '$lib/types/services/guard';
	import { iconCell } from '$lib/components/custom/Services/Guard/cells';
	import { asResult, handleAPIError } from '$lib/utils/http';
	import { convertDbTime } from '$lib/utils/time';
	import { resource } from 'runed';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		settings: GuardSettings | APIResponse;
		protections: GuardProtection[] | APIResponse;
	}

	let { data }: { data: Data } = $props();

	// svelte-ignore state_referenced_locally
	let lastSettings = isSettings(data.settings) ? data.settings : null;
	// svelte-ignore state_referenced_locally
	let lastProtections = Array.isArray(data.protections) ? data.protections : [];

	function isSettings(value: GuardSettings | APIResponse): value is GuardSettings {
		return 'neverBan' in value;
	}

	const settingsResource = resource(
		() => 'guard-settings',
		async () => {
			const result = await asResult(getGuardSettings());
			if (!isSettings(result)) {
				handleAPIError(result);
				return lastSettings;
			}
			lastSettings = result;
			return result;
		},
		{ initialValue: lastSettings }
	);

	const protectionsResource = resource(
		() => 'guard-protections',
		async () => {
			const result = await asResult(getGuardProtections());
			if (!Array.isArray(result)) {
				handleAPIError(result);
				return lastProtections;
			}
			lastProtections = result;
			return result;
		},
		{ initialValue: lastProtections }
	);

	const settings = $derived(settingsResource.current);
	const protections = $derived(protectionsResource.current ?? []);

	let activeRow = $state<Row[] | null>(null);
	let query = $state('');
	let editOpen = $state(false);
	let neverBanOpen = $state(false);

	const selected = $derived.by(() => {
		const rows = activeRow;
		if (!rows || rows.length !== 1) return null;
		return protections.find((protection) => protection.name === rows[0]?.id) ?? null;
	});

	const notices = $derived.by(() => {
		if (!settings) return [];
		return [settings.error, broadProxiesText(settings.broadTrustedProxies)].filter(Boolean);
	});

	function refresh() {
		void settingsResource.refetch();
		void protectionsResource.refetch();
	}

	const PROBLEM_LABELS: Record<string, string> = {
		auth_log_missing: 'auth.log is missing',
		auth_log_unreadable: 'auth.log is unreadable'
	};

	function formatStatus(cell: CellComponent): string {
		const row = cell.getRow().getData() as { enabled: boolean; problem: string };
		const parts = [
			row.enabled
				? iconCell('icon-[mdi--check-circle]', 'Enabled', 'text-green-500')
				: iconCell('icon-[mdi--close-circle]', 'Disabled', 'text-red-400')
		];
		if (row.problem) {
			parts.push(
				iconCell(
					'icon-[mdi--alert-circle-outline]',
					PROBLEM_LABELS[row.problem] ?? row.problem,
					'text-amber-400',
					problemText(row.problem)
				)
			);
		}
		return `<div class="flex flex-col gap-1">${parts.join('')}</div>`;
	}

	function formatProtection(cell: CellComponent): string {
		const name = String(cell.getRow().getData().id);
		return iconCell(protectionIcon(name), String(cell.getValue()), 'text-blue-400');
	}

	const columns: Column[] = [
		{ field: 'id', title: 'ID', visible: false },
		{ field: 'label', title: 'Protection', formatter: formatProtection },
		{ field: 'status', title: 'Status', formatter: formatStatus },
		{ field: 'limit', title: 'Bans After' },
		{ field: 'banTime', title: 'Ban Time' },
		{ field: 'repeat', title: 'Repeat Bans' },
		{ field: 'blocks', title: 'Blocks' },
		{ field: 'activeBans', title: 'Active Bans' },
		{
			field: 'lastFailureAt',
			title: 'Last Failure',
			formatter: (cell: CellComponent) => (cell.getValue() ? convertDbTime(cell.getValue()) : '-')
		}
	];

	const tableData = $derived({
		columns,
		rows: protections.map((protection) => ({
			id: protection.name,
			label: protectionLabel(protection.name),
			status: protection.enabled,
			enabled: protection.enabled,
			problem: protection.problem,
			limit: `${protection.maxFailures} failure${protection.maxFailures === 1 ? '' : 's'} in ${durationText(protection.findTime)}`,
			banTime: durationText(protection.banTime),
			repeat: protection.escalate
				? `Double, up to ${durationText(protection.maxBanTime)}`
				: 'Same length',
			blocks:
				protection.scope === 'all'
					? 'All traffic'
					: protection.ports.length
						? `Port${protection.ports.length === 1 ? '' : 's'} ${protection.ports.join(', ')}`
						: 'The protected ports',
			activeBans: protection.activeBans,
			lastFailureAt: protection.lastFailureAt ?? null
		}))
	});
</script>

<svelte:head><title>Guard Settings · {page.params.node}</title></svelte:head>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />
		{#if selected}
			<Button size="sm" variant="outline" class="h-6.5" onclick={() => (editOpen = true)}>
				<SpanWithIcon icon="icon-[mdi--pencil]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{/if}
		<Button
			size="sm"
			variant="outline"
			class="h-6.5"
			disabled={!settings}
			onclick={() => (neverBanOpen = true)}
		>
			<SpanWithIcon
				icon="icon-[mdi--shield-check-outline]"
				size="h-4 w-4"
				gap="gap-2"
				title="Never Ban"
			/>
		</Button>
		<Button size="sm" variant="outline" class="ml-auto h-6" title="Refresh" onclick={refresh}>
			<span class="icon-[mdi--refresh] h-4 w-4"></span>
		</Button>
	</div>

	{#each notices as notice (notice)}
		<div class="flex items-center gap-2 border-b px-3 py-1.5 text-xs text-amber-500">
			<span class="icon-[mdi--alert-circle-outline] h-4 w-4 shrink-0"></span>
			<span>{notice}</span>
		</div>
	{/each}

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={tableData}
			name="tt-guard-protections"
			bind:parentActiveRow={activeRow}
			bind:query
			multipleSelect={false}
			dataTree={false}
		/>
	</div>
</div>

{#if editOpen && selected}
	<ProtectionForm bind:open={editOpen} protection={selected} afterChange={refresh} />
{/if}

{#if neverBanOpen && settings}
	<NeverBanForm bind:open={neverBanOpen} {settings} afterChange={refresh} />
{/if}
