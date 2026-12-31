<script lang="ts">
	import { page } from '$app/state';
	import {
		deleteNotificationTransport,
		getNotificationTransports,
		testNotificationTransport
	} from '$lib/api/notifications';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import CreateOrEdit from '$lib/components/custom/Notifications/CreateOrEdit.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import type { User } from '$lib/types/auth';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type { NotificationConfig } from '$lib/types/notifications';
	import { handleAPIError, isAPIResponse, updateCache } from '$lib/utils/http';
	import { renderWithIcon } from '$lib/utils/table';
	import { resource } from 'runed';
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		config: NotificationConfig;
		users: User[];
		loadErrors: APIResponse[];
	}

	let { data }: { data: Data } = $props();

	onMount(() => {
		for (const loadError of data.loadErrors) handleAPIError(loadError);
	});

	// svelte-ignore state_referenced_locally
	let configResource = resource(
		() => 'notification-config',
		async (key) => {
			const loaded = await getNotificationTransports();
			if (!isAPIResponse(loaded)) {
				updateCache(key, loaded);
			}
			return isAPIResponse(loaded) ? data.config : loaded;
		},
		{ initialValue: data.config }
	);

	let modals = $state({
		create: { open: false },
		edit: { open: false, id: 0 },
		delete: { open: false, id: 0 }
	});

	let columns: Column[] = $derived([
		{ field: 'id', title: 'ID', visible: false },
		{
			field: 'enabled',
			title: 'Status',
			formatter: (cell: CellComponent) =>
				cell.getValue()
					? renderWithIcon('mdi:check-circle', 'Enabled', 'text-green-500')
					: renderWithIcon('mdi:close-circle', 'Disabled', 'text-muted-foreground')
		},
		{
			field: 'type',
			title: 'Type',
			formatter: (cell: CellComponent) => {
				const v = cell.getValue();
				return v === 'ntfy'
					? 'ntfy'
					: v === 'pushover'
						? 'Pushover'
						: v === 'smtp'
							? 'SMTP'
							: v === 'discord'
								? 'Discord'
								: v || '-';
			}
		},
		{
			field: 'name',
			title: 'Name',
			formatter: (cell: CellComponent) => cell.getValue() || '-'
		},
		{
			field: 'details',
			title: 'Destination',
			formatter: (cell: CellComponent) => {
				const v = cell.getValue();
				return v || '-';
			}
		}
	]);

	const tableData: { rows: Row[]; columns: Column[] } = $derived({
		columns,
		rows: ((configResource.current as NotificationConfig).transports || []).map((t) => {
			let details = '-';
			if (t.type === 'smtp' && t.email?.recipients?.length) {
				const r = t.email.recipients;
				details = r.length <= 2 ? r.join(', ') : `${r[0]} ...+${r.length - 1} more`;
			} else if (t.type === 'ntfy' && t.ntfy?.topic) {
				details = t.ntfy.topic;
			} else if (t.type === 'pushover') {
				details = t.pushover?.hasUserKey ? 'User / group key configured' : '-';
			} else if (t.type === 'discord') {
				details = t.discord?.webhookUrl ? new URL(t.discord.webhookUrl).hostname : '-';
			}
			return {
				id: t.id,
				name: t.name,
				type: t.type,
				enabled: t.enabled,
				details
			};
		})
	});

	let activeRows: Row[] | null = $state(null);
	let activeRow: Row | null = $derived(activeRows ? (activeRows[0] as Row) : ({} as Row));

	let query: string = $state('');
	let testingTransport = $state(false);

	async function testSelectedTransport() {
		if (!activeRow?.id) {
			return;
		}

		testingTransport = true;
		const result = await testNotificationTransport(Number(activeRow.id));
		testingTransport = false;

		if (isAPIResponse(result) && result.status === 'success') {
			toast.success('Test notification sent', { position: 'bottom-center' });
		} else {
			handleAPIError(result);
			toast.error('Failed to send test notification', { position: 'bottom-center' });
		}
	}
</script>

<svelte:head><title>Transports · {page.params.node}</title></svelte:head>

{#snippet button(type: string)}
	{#if activeRows && activeRows.length === 1}
		{#if type === 'edit'}
			<Button
				onclick={() => {
					modals.edit.open = true;
					modals.edit.id = Number(activeRow?.id);
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<SpanWithIcon icon="icon-[mdi--pencil]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{:else if type === 'delete'}
			<Button
				onclick={() => {
					modals.delete.open = true;
					modals.delete.id = Number(activeRow?.id);
				}}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-2" title="Delete" />
			</Button>
		{:else if type === 'test'}
			<Button
				onclick={testSelectedTransport}
				size="sm"
				variant="outline"
				class="h-6.5"
				disabled={testingTransport}
			>
				<SpanWithIcon
					icon={testingTransport ? 'icon-[mdi--loading] animate-spin' : 'icon-[mdi--flask-outline]'}
					size="h-4 w-4"
					gap="gap-2"
					title="Test"
				/>
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />
		<Button size="sm" class="h-6" onclick={() => (modals.create.open = true)}>
			<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-2" title="New" />
		</Button>
		{@render button('test')}
		{@render button('edit')}
		{@render button('delete')}
	</div>

	<TreeTable
		data={tableData}
		name="tt-notification-transports"
		bind:parentActiveRow={activeRows}
		bind:query
		dataTree={false}
	/>
</div>

{#if modals.create.open}
	<CreateOrEdit
		bind:open={modals.create.open}
		edit={false}
		users={data.users}
		transports={(configResource.current as NotificationConfig).transports || []}
		afterChange={() => configResource.refetch()}
	/>
{/if}

{#if modals.edit.open}
	<CreateOrEdit
		bind:open={modals.edit.open}
		edit={true}
		id={modals.edit.id}
		users={data.users}
		transports={(configResource.current as NotificationConfig).transports || []}
		afterChange={() => configResource.refetch()}
	/>
{/if}

<AlertDialog
	open={modals.delete.open}
	names={{ parent: 'transport', element: String(activeRow?.name ?? '') }}
	actions={{
		onConfirm: async () => {
			const result = await deleteNotificationTransport(modals.delete.id);
			configResource.refetch();
			if (isAPIResponse(result) && result.status === 'success') {
				toast.success(`Transport deleted`, { position: 'bottom-center' });
			} else {
				handleAPIError(result);
				toast.error(`Failed to delete transport`, { position: 'bottom-center' });
			}
			activeRows = null;
			modals.delete.open = false;
		},
		onCancel: () => {
			activeRows = null;
			modals.delete.open = false;
		}
	}}
/>
