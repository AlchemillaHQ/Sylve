<script lang="ts">
	import { page } from '$app/state';
	import { deleteGuardBan, getGuardBans, getGuardProtections } from '$lib/api/services/guard';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import BanForm from '$lib/components/custom/Services/Guard/BanForm.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import {
		ordinal,
		protectionIcon,
		protectionLabel,
		reasonText,
		requestError
	} from '$lib/components/zen/Services/Guard/guard';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type { GuardBan, GuardProtection } from '$lib/types/services/guard';
	import { iconCell } from '$lib/components/custom/Services/Guard/cells';
	import { asResult, handleAPIError } from '$lib/utils/http';
	import { convertDbTime } from '$lib/utils/time';
	import { resource } from 'runed';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		bans: GuardBan[] | APIResponse;
		protections: GuardProtection[] | APIResponse;
	}

	let { data }: { data: Data } = $props();

	// svelte-ignore state_referenced_locally
	let lastBans = Array.isArray(data.bans) ? data.bans : [];
	// svelte-ignore state_referenced_locally
	let lastProtections = Array.isArray(data.protections) ? data.protections : [];

	const bansResource = resource(
		() => 'guard-bans',
		async () => {
			const result = await asResult(getGuardBans());
			if (!Array.isArray(result)) {
				handleAPIError(result);
				return lastBans;
			}
			lastBans = result;
			return result;
		},
		{ initialValue: lastBans }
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

	const bans = $derived(bansResource.current ?? []);
	const enabledProtections = $derived(
		(protectionsResource.current ?? []).filter((protection) => protection.enabled)
	);

	let activeRow = $state<Row[] | null>(null);
	let query = $state('');
	let banOpen = $state(false);
	let unbanOpen = $state(false);

	const selected = $derived.by(() => {
		const ids = new Set((activeRow ?? []).map((row) => Number(row.id)));
		return bans.filter((ban) => ids.has(ban.id));
	});

	function refresh() {
		void bansResource.refetch();
		void protectionsResource.refetch();
	}

	async function unban() {
		const targets = selected;
		let lifted = 0;
		for (const ban of targets) {
			const response = await deleteGuardBan(ban.id);
			if (response.status === 'success') {
				lifted++;
				continue;
			}
			handleAPIError(response);
			toast.error(requestError(response, `Failed to unban ${ban.address}`), {
				position: 'bottom-center'
			});
		}
		if (lifted > 0) {
			toast.success(lifted === 1 ? 'Ban lifted' : `${lifted} bans lifted`, {
				position: 'bottom-center'
			});
		}
		unbanOpen = false;
		activeRow = null;
		await bansResource.refetch();
	}

	function formatProtection(cell: CellComponent): string {
		const name = String(cell.getValue());
		return iconCell(protectionIcon(name), protectionLabel(name), 'text-blue-400');
	}

	const columns: Column[] = [
		{ field: 'id', title: 'ID', visible: false },
		{
			field: 'address',
			title: 'Address',
			copyOnClick: true,
			formatter: (cell: CellComponent) =>
				iconCell('icon-[mdi--ip-network]', String(cell.getValue()), 'text-red-400')
		},
		{ field: 'protection', title: 'Protection', formatter: formatProtection },
		{ field: 'reason', title: 'Reason' },
		{ field: 'failures', title: 'Failures' },
		{
			field: 'bannedAt',
			title: 'Banned',
			formatter: (cell: CellComponent) => convertDbTime(cell.getValue())
		},
		{
			field: 'expiresAt',
			title: 'Expires',
			formatter: (cell: CellComponent) =>
				cell.getValue() ? convertDbTime(cell.getValue()) : 'Until removed'
		},
		{ field: 'offence', title: 'Ban' }
	];

	const tableData = $derived({
		columns,
		rows: bans.map((ban) => ({
			id: ban.id,
			address: ban.address,
			protection: ban.protection,
			reason: reasonText(ban.reason),
			failures: ban.manual ? '-' : ban.failures,
			bannedAt: ban.bannedAt,
			expiresAt: ban.expiresAt,
			offence: ordinal(ban.offences)
		}))
	});
</script>

<svelte:head><title>Guard Bans · {page.params.node}</title></svelte:head>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />
		<Button
			size="sm"
			class="h-6"
			disabled={enabledProtections.length === 0}
			title={enabledProtections.length === 0 ? 'Turn on a protection in Guard Settings first' : ''}
			onclick={() => (banOpen = true)}
		>
			<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-2" title="Ban" />
		</Button>
		{#if selected.length > 0}
			<Button size="sm" variant="outline" class="h-6.5" onclick={() => (unbanOpen = true)}>
				<SpanWithIcon
					icon="icon-[mdi--lock-open-variant-outline]"
					size="h-4 w-4"
					gap="gap-2"
					title="Unban"
				/>
			</Button>
		{/if}
		<Button size="sm" variant="outline" class="ml-auto h-6" title="Refresh" onclick={refresh}>
			<span class="icon-[mdi--refresh] h-4 w-4"></span>
		</Button>
	</div>

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={tableData}
			name="tt-guard-bans"
			bind:parentActiveRow={activeRow}
			bind:query
			dataTree={false}
		/>
	</div>
</div>

{#if banOpen}
	<BanForm bind:open={banOpen} protections={enabledProtections} afterChange={refresh} />
{/if}

<AlertDialog
	open={unbanOpen}
	title="Lift the ban?"
	description={selected.length === 1
		? `${selected[0].address} can connect again straight away.`
		: `${selected.length} addresses can connect again straight away.`}
	confirmLabel="Unban"
	loadingLabel="Unbanning..."
	actions={{
		onConfirm: unban,
		onCancel: () => {
			unbanOpen = false;
		}
	}}
/>
