<script lang="ts">
	import { page } from '$app/state';
	import { getDHCPConfig } from '$lib/api/network/dhcp';
	import { getSwitches } from '$lib/api/network/switch';
	import Config from '$lib/components/custom/Network/DHCP/Config.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import { emptyDHCPConfig, isDHCPConfig, type DHCPConfig } from '$lib/types/network/dhcp';
	import {
		emptySwitchList,
		isSwitchList,
		type ManualSwitch,
		type StandardSwitch,
		type SwitchList
	} from '$lib/types/network/switch';
	import { handleAPIError, updateCache } from '$lib/utils/http';
	import { escapeHTML, generateNanoId } from '$lib/utils/string';
	import { resource, watch } from 'runed';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		switches: SwitchList | APIResponse;
		dhcpConfig: DHCPConfig | APIResponse;
	}

	let { data }: { data: Data } = $props();
	// svelte-ignore state_referenced_locally
	let lastGoodSwitches = isSwitchList(data.switches) ? data.switches : emptySwitchList();
	// svelte-ignore state_referenced_locally
	let lastGoodDHCPConfig = isDHCPConfig(data.dhcpConfig) ? data.dhcpConfig : emptyDHCPConfig();

	let networkSwitches = resource(
		() => 'network-switches',
		async (key) => {
			const res = await getSwitches();
			if (!isSwitchList(res)) {
				handleAPIError(res);
				return lastGoodSwitches;
			}

			lastGoodSwitches = res;
			updateCache(key, res);
			return res;
		},
		{ initialValue: lastGoodSwitches }
	);

	let dhcpConfig = resource(
		() => 'dhcp-config',
		async (key) => {
			const res = await getDHCPConfig();
			if (!isDHCPConfig(res)) {
				handleAPIError(res);
				return lastGoodDHCPConfig;
			}

			lastGoodDHCPConfig = res;
			updateCache(key, res);
			return res;
		},
		{ initialValue: lastGoodDHCPConfig }
	);

	let reload = $state(false);

	watch(
		() => reload,
		(current) => {
			if (current) {
				networkSwitches.refetch();
				dhcpConfig.refetch();
				reload = false;
			}
		}
	);

	let query = $state('');
	let tableData = $derived.by(() => {
		const columns: Column[] = [
			{
				field: 'property',
				title: 'Property'
			},
			{
				field: 'value',
				title: 'Value',
				formatter: (cell: CellComponent) => {
					const property = cell.getRow().getData().property;
					if (property === 'DNS Servers') {
						const values = cell.getValue() as string[];
						if (values.length > 3) {
							return `<div class="whitespace-pre-wrap">${values.slice(0, 3).map(escapeHTML).join('<br>')}<br>...</div>`;
						} else {
							return `<div class="whitespace-pre-wrap">${values.map(escapeHTML).join('<br>')}</div>`;
						}
					}

					if (property === 'Switches') {
						const switches = cell.getValue() as {
							standard: StandardSwitch[];
							manual: ManualSwitch[];
						};

						if (switches.standard.length === 0 && switches.manual.length === 0) {
							return '-';
						}

						const standard = switches.standard.map((s) => escapeHTML(s.name));
						const manual = switches.manual.map((s) => escapeHTML(s.name));

						return `<div class="whitespace-pre-wrap">${[...standard, ...manual].join('<br>')}</div>`;
					}

					return escapeHTML(String(cell.getValue() ?? ''));
				}
			}
		];

		const rows: Row[] = [
			{
				id: generateNanoId('id'),
				property: 'Domain',
				value: dhcpConfig.current.domain
			},
			{
				id: generateNanoId('expandHosts'),
				property: 'Expand Hosts',
				value: dhcpConfig.current.expandHosts ? 'Yes' : 'No'
			},
			{
				id: generateNanoId('dnsServers'),
				property: 'DNS Servers',
				value: dhcpConfig.current.dnsServers
			},
			{
				id: generateNanoId('switches'),
				property: 'Switches',
				value: {
					standard: dhcpConfig.current.standardSwitches,
					manual: dhcpConfig.current.manualSwitches
				}
			}
		];

		return {
			rows,
			columns
		};
	});

	let activeRows: Row[] | null = $state(null);
	let modalOpen = $state(false);
</script>

<svelte:head><title>DHCP Settings · {page.params.node}</title></svelte:head>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button size="sm" variant="default" class="h-6" onclick={() => (modalOpen = true)}>
			<SpanWithIcon
				icon="icon-[hugeicons--system-update-01]"
				size="h-4 w-4"
				gap="gap-2"
				title="Update"
			/>
		</Button>
	</div>

	<TreeTable
		name="tt-dhcp-config"
		data={tableData}
		bind:parentActiveRow={activeRows}
		multipleSelect={false}
		dataTree={false}
	/>
</div>

<Config
	bind:open={modalOpen}
	bind:reload
	networkSwitches={networkSwitches.current}
	dhcpConfig={dhcpConfig.current}
/>
