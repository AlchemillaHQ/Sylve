<script lang="ts">
	import { page } from '$app/state';
	import {
		deleteNetworkObject,
		getNetworkObjects,
		bulkDeleteNetworkObjects
	} from '$lib/api/network/object';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import CreateOrEdit from '$lib/components/custom/Network/Objects/CreateOrEdit.svelte';
	import Usages from '$lib/components/custom/Network/Objects/Usages.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Column } from '$lib/types/components/tree-table';
	import type { NetworkObject, NetworkObjectRow } from '$lib/types/network/object';
	import { handleAPIError, isAPIResponse, updateCache } from '$lib/utils/http';
	import {
		formatNetworkObjectUsage,
		getNetworkObjectUsageLabels
	} from '$lib/utils/network/object-usage';
	import { resource } from 'runed';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		objects: NetworkObject[] | APIResponse;
	}

	let { data }: { data: Data } = $props();

	// svelte-ignore state_referenced_locally
	let lastGoodObjects = Array.isArray(data.objects) ? data.objects : ([] as NetworkObject[]);

	let objects = resource(
		() => 'network-objects',
		async (key) => {
			const result = await getNetworkObjects();
			if (isAPIResponse(result)) {
				handleAPIError(result);
				return lastGoodObjects;
			}

			lastGoodObjects = result;
			updateCache(key, result);
			return result;
		},
		{
			initialValue: lastGoodObjects
		}
	);

	let modals = $state({
		create: {
			open: false
		},
		edit: {
			open: false,
			id: 0
		},
		delete: {
			open: false,
			id: 0
		},
		bulkDelete: {
			open: false,
			count: 0
		},
		usages: {
			open: false,
			id: 0
		}
	});
	const usageObject = $derived(objects.current.find((object) => object.id === modals.usages.id));

	let columns: Column[] = $derived([
		{
			field: 'id',
			title: 'ID',
			visible: false
		},
		{
			field: 'name',
			title: 'Name',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return value || '-';
			}
		},
		{
			field: 'type',
			title: 'Type',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				switch (value) {
					case 'Host':
						return 'Host(s)';
					case 'Network':
						return 'Network(s)';
					case 'Port':
						return 'Port(s)';
					case 'Mac':
						return 'MAC(s)';
					case 'DUID':
						return 'DUID(s)';
					case 'FQDN':
						return 'FQDN(s)';
					case 'List':
						return 'List(s)';
					default:
						return value || '-';
				}
			}
		},
		{
			field: 'entries',
			title: 'Data',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				if (Array.isArray(value)) {
					if (typeof value === 'object') {
						if (value && value.length > 0) {
							return value.map((entry) => entry.value).join(', ');
						}
					}
				}

				return value;
			},
			copyValue: (cell: CellComponent) => {
				const value = cell.getValue();
				if (Array.isArray(value)) {
					if (typeof value === 'object') {
						if (value && value.length > 0) {
							return value.map((entry) => entry.value).join(', ');
						}
					}
				}

				return value;
			},
			copyOnClick: true
		},
		{
			field: 'usedBy',
			title: 'Used by',
			width: 300,
			minWidth: 180,
			sorter: 'string',
			formatter: formatNetworkObjectUsage
		},
		{
			field: 'updatedAt',
			title: 'Updated At',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return value ? new Date(value).toLocaleString() : '-';
			}
		},
		{
			field: 'refreshStatus',
			title: 'Refresh',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue() as { type: string; at: string | null; err: string };
				if (!value || (value.type !== 'FQDN' && value.type !== 'List')) {
					return '-';
				}

				if (value.err) {
					return `Error: ${value.err}`;
				}

				if (value.at) {
					return `OK @ ${new Date(value.at).toLocaleString()}`;
				}

				return 'Pending';
			}
		}
	]);

	const tableData: { rows: NetworkObjectRow[]; columns: Column[] } = $derived({
		columns,
		rows: objects.current.map((object) => {
			const usageLabels = getNetworkObjectUsageLabels(object);
			return {
				id: object.id,
				name: object.name,
				type: object.type,
				entries: object.entries,
				usedBy: usageLabels.join(', ') || '-',
				usageLabels,
				usages: object.usedBy ?? [],
				updatedAt: object.updatedAt,
				refreshStatus: {
					type: object.type,
					at: object.lastRefreshAt ?? null,
					err: object.lastRefreshError ?? ''
				}
			};
		})
	});

	let activeRows: NetworkObjectRow[] | null = $state(null);
	let activeRow: NetworkObjectRow | null = $derived(
		activeRows ? (activeRows[0] as NetworkObjectRow) : ({} as NetworkObjectRow)
	);

	let query: string = $state('');
</script>

<svelte:head><title>Network Objects · {page.params.node}</title></svelte:head>

{#snippet button(type: string)}
	{#if activeRows && activeRows.length == 1}
		{#if type === 'delete'}
			<Button
				onclick={() => {
					modals.delete.open = !modals.delete.open;
					modals.delete.id = Number(activeRow?.id);
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<div class="flex items-center">
					<span class="icon-[mdi--delete] mr-1 h-4 w-4"></span>

					<span>Delete</span>
				</div>
			</Button>
		{:else if type === 'edit'}
			<Button
				onclick={() => {
					modals.edit.open = !modals.edit.open;
					modals.edit.id = Number(activeRow?.id);
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<div class="flex items-center">
					<span class="icon-[mdi--pencil] mr-1 h-4 w-4"></span>
					<span>Edit</span>
				</div>
			</Button>
		{:else if type === 'usages' && activeRow?.usageLabels.length}
			<Button
				onclick={() => {
					modals.usages.id = Number(activeRow?.id);
					modals.usages.open = true;
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<div class="flex items-center">
					<span class="icon-[mdi--format-list-bulleted] mr-1 h-4 w-4"></span>
					<span>View usages</span>
				</div>
			</Button>
		{/if}
	{/if}

	{#if activeRows && activeRows.length > 1}
		{#if type === 'bulk-delete'}
			<Button
				onclick={() => {
					const currentObjects = objects.current;
					const inUse = activeRows!
						.map((row) => currentObjects.find((o) => o.id === Number(row.id)))
						.filter((o) => o?.isUsed);

					if (inUse.length > 0) {
						for (const o of inUse) {
							toast.error(`Object '${o!.name}' is in use and cannot be deleted`, {
								position: 'bottom-center'
							});
						}
						return;
					}

					modals.bulkDelete.open = true;
					modals.bulkDelete.count = activeRows!.length;
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<div class="flex items-center">
					<span class="icon-[material-symbols--delete-sweep] mr-1 h-4 w-4"></span>
					<span>Bulk Delete</span>
				</div>
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />
		<Button size="sm" class="h-6" onclick={() => (modals.create.open = !modals.create.open)}>
			<div class="flex items-center">
				<span class="icon-[gg--add] mr-1 h-4 w-4"></span>
				<span>New</span>
			</div>
		</Button>

		{@render button('edit')}
		{@render button('delete')}
		{@render button('usages')}
		{@render button('bulk-delete')}
	</div>

	<TreeTable
		data={tableData}
		name="tt-network-objects"
		bind:parentActiveRow={activeRows}
		bind:query
		dataTree={false}
	/>
</div>

{#if modals.create.open}
	<CreateOrEdit
		bind:open={modals.create.open}
		networkObjects={objects.current}
		edit={false}
		afterChange={() => {
			objects.refetch();
		}}
	/>
{/if}

{#if modals.edit.open}
	<CreateOrEdit
		bind:open={modals.edit.open}
		networkObjects={objects.current}
		edit={true}
		id={Number(modals.edit.id)}
		afterChange={() => {
			objects.refetch();
		}}
	/>
{/if}

{#if modals.usages.open && usageObject}
	<Usages bind:open={modals.usages.open} object={usageObject} />
{/if}

<AlertDialog
	open={modals.delete.open}
	names={{ parent: 'network object', element: activeRow?.name || 'unknown' }}
	actions={{
		onConfirm: async () => {
			let active = $state.snapshot(activeRow);
			const result = await deleteNetworkObject(modals.delete.id);
			if (isAPIResponse(result) && result.status === 'success') {
				await objects.refetch();
				toast.success(`Object ${active?.name} deleted`, {
					position: 'bottom-center'
				});
			} else {
				handleAPIError(result);
				if (result.error === 'network_object_in_use') {
					toast.error(`Object ${active?.name} is in use`, {
						position: 'bottom-center'
					});
				} else {
					toast.error(`Error deleting object ${active?.name}`, {
						position: 'bottom-center'
					});
				}
			}

			activeRows = null;
			modals.delete.open = false;
		},
		onCancel: () => {
			activeRows = null;
			modals.delete.open = false;
		}
	}}
></AlertDialog>

<AlertDialog
	open={modals.bulkDelete.open}
	customTitle={`This will permanently delete ${modals.bulkDelete.count} network objects`}
	actions={{
		onConfirm: async () => {
			const ids = activeRows
				? activeRows.map((row) =>
						typeof row.id === 'number' ? row.id : parseInt(row.id as string)
					)
				: [];
			const result = await bulkDeleteNetworkObjects(ids);
			if (isAPIResponse(result) && result.status === 'success') {
				await objects.refetch();
				toast.success(`${ids.length} objects deleted`, { position: 'bottom-center' });
				activeRows = null;
				modals.bulkDelete.open = false;
			} else {
				handleAPIError(result);
				toast.error(
					typeof result.error === 'string'
						? result.error
						: (result.error?.join(', ') ?? 'Failed to delete objects'),
					{ position: 'bottom-center' }
				);
				modals.bulkDelete.open = false;
			}
		},
		onCancel: () => {
			modals.bulkDelete.open = false;
		}
	}}
></AlertDialog>
