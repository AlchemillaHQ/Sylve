<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		NOT_STARTED_AFTER_ROLLBACK,
		createContainerSnapshot,
		deleteContainerSnapshot,
		finishedTask,
		listContainerSnapshots,
		rollbackContainerSnapshot,
		snapshotErrorCode
	} from '$lib/api/container/snapshots';
	import { getSimpleContainers } from '$lib/api/container/container';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { reload } from '$lib/stores/api.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import {
		containerTitle,
		type ContainerContext,
		type ContainerSnapshot,
		type ContainerTask
	} from '$lib/types/container/container';
	import { toastContainerError } from '$lib/utils/container/errors';
	import { isAPIResponse } from '$lib/utils/http';
	import { escapeHTML } from '$lib/utils/string';
	import { renderWithIcon } from '$lib/utils/table';
	import { dateToAgo } from '$lib/utils/time';
	import { getContext, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	let { data }: { data: { node: string; ocId: number } } = $props();

	const container = getContext<ContainerContext>('container');
	let path = $derived(`/container/${data.ocId}`);
	let canSnapshot = $derived(allowed('Guest.Snapshot', path));
	let canRollback = $derived(allowed('Guest.Snapshot.Rollback', path));

	let snapshots = $state<ContainerSnapshot[]>([]);
	let query = $state('');
	let activeRows: Row[] | null = $state(null);
	let working = $state(false);
	let confirming = $state<'' | 'rollback' | 'delete'>('');
	let creating = $state({ open: false, name: '', description: '' });

	let selected = $derived.by(() => {
		if (!activeRows || activeRows.length !== 1) return null;
		const id = Number(activeRows[0].id);
		return snapshots.find((snapshot) => snapshot.id === id) ?? null;
	});
	let blocked = $derived(working || container.busy);
	let members = $state.raw<{ ocId: number; title: string }[]>([]);
	let stack = $derived(container.current.stackTitle || container.current.stack);
	let all = $derived(
		members.length === 2
			? 'both containers'
			: members.length
				? `all ${members.length} containers`
				: 'all its containers'
	);

	async function load() {
		const [result, list] = await Promise.all([
			listContainerSnapshots(data.ocId, { hostname: data.node }),
			container.current.stack ? getSimpleContainers(data.node).catch(() => null) : null
		]);
		if (list) {
			members = list
				.filter((entry) => entry.stack === container.current.stack)
				.sort((a, b) => a.ocId - b.ocId)
				.map((entry) => ({ ocId: entry.ocId, title: containerTitle(entry) }));
		}
		if (isAPIResponse(result)) {
			toastContainerError(result);
			return;
		}
		snapshots = result;
	}

	onMount(() => void load());

	let tableData = $derived({
		columns: [
			{
				field: 'name',
				title: 'Name',
				formatter: (cell: CellComponent) =>
					renderWithIcon(
						'carbon:ibm-cloud-vpc-block-storage-snapshots',
						escapeHTML(String(cell.getValue()))
					)
			},
			{ field: 'description', title: 'Description' },
			{ field: 'origin', title: 'Taken From', visible: Boolean(stack) },
			{ field: 'snapshotName', title: 'ZFS Snapshot Name', copyOnClick: true, visible: false },
			{
				field: 'createdLabel',
				title: 'Created',
				formatter: (cell: CellComponent) => {
					const row = cell.getRow().getData();
					return `<span title="${new Date(row.createdAt).toLocaleString()}">${cell.getValue()}</span>`;
				}
			}
		] as Column[],
		rows: [...snapshots]
			.sort(
				(a, b) => new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime() || b.id - a.id
			)
			.map((snapshot) => ({
				id: snapshot.id,
				name: snapshot.name,
				description: snapshot.description || '-',
				origin: members.find((member) => member.ocId === snapshot.ocId)?.title ?? '-',
				snapshotName: snapshot.snapshotName,
				createdAt: snapshot.createdAt,
				createdLabel: dateToAgo(snapshot.createdAt)
			}))
	});

	async function run(
		request: Promise<ContainerTask | APIResponse>,
		success: string
	): Promise<APIResponse | null> {
		working = true;
		try {
			const failure = await finishedTask(request, data.node);
			if (!failure) toast.success(success, { position: 'bottom-center' });
			return failure;
		} catch {
			return { status: 'error', message: 'request_failed', error: 'request_failed' };
		} finally {
			working = false;
			reload.leftPanel = true;
			await Promise.all([load(), container.refetch()]);
		}
	}

	async function take() {
		const name = creating.name.trim();
		if (!name) {
			toast.error('Snapshot name is required', { position: 'bottom-center' });
			return;
		}
		const failure = await run(
			createContainerSnapshot(data.ocId, name, creating.description.trim(), {
				hostname: data.node
			}),
			'Snapshot taken'
		);
		if (failure) {
			toastContainerError(failure);
			return;
		}
		creating = { open: false, name: '', description: '' };
	}

	async function rollback() {
		if (!selected) return;
		const failure = await run(
			rollbackContainerSnapshot(data.ocId, selected.id, { hostname: data.node }),
			'Rolled back'
		);
		confirming = '';
		activeRows = null;
		if (failure && snapshotErrorCode(failure) === NOT_STARTED_AFTER_ROLLBACK) {
			toast.warning('Rolled back, but it couldn’t be started again', { position: 'bottom-center' });
		} else if (failure) {
			toastContainerError(failure);
		}
	}

	async function remove() {
		if (!selected) return;
		const failure = await run(
			deleteContainerSnapshot(data.ocId, selected.id, { hostname: data.node }),
			'Snapshot deleted'
		);
		confirming = '';
		activeRows = null;
		if (failure) toastContainerError(failure);
	}
</script>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button
			onclick={() => (creating.open = true)}
			disabled={blocked || !canSnapshot}
			size="sm"
			class="h-6"
		>
			<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-1" title="New" />
		</Button>

		{#if selected}
			<Button
				onclick={() => (confirming = 'rollback')}
				size="sm"
				variant="outline"
				disabled={blocked || !canRollback}
				class="h-6.5"
			>
				<SpanWithIcon
					icon="icon-[mdi--backup-restore]"
					size="h-4 w-4"
					gap="gap-1"
					title="Rollback"
				/>
			</Button>

			<Button
				onclick={() => (confirming = 'delete')}
				size="sm"
				variant="outline"
				disabled={blocked || !canSnapshot}
				class="h-6.5"
			>
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-1" title="Delete" />
			</Button>
		{/if}
	</div>

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={tableData}
			name="container-snapshots-tt"
			bind:parentActiveRow={activeRows}
			multipleSelect={false}
			bind:query
		/>
	</div>
</div>

<Dialog.Root bind:open={creating.open}>
	<Dialog.Content class="min-w-1/3" showCloseButton={true} onClose={() => (creating.open = false)}>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[carbon--ibm-cloud-vpc-block-storage-snapshots]"
					size="h-5 w-5"
					gap="gap-2"
					title={stack ? `New Stack Snapshot — ${stack}` : 'New Container Snapshot'}
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="grid gap-4 py-2">
			<div class="space-y-1.5">
				<Label for="container-snapshot-name">Name</Label>
				<Input
					id="container-snapshot-name"
					placeholder="Before upgrade"
					bind:value={creating.name}
					maxlength={128}
					disabled={working}
				/>
			</div>
			<div class="space-y-1.5">
				<Label for="container-snapshot-description">Description</Label>
				<Textarea
					id="container-snapshot-description"
					placeholder="Optional note about why this snapshot was taken"
					bind:value={creating.description}
					maxlength={4096}
					rows={5}
					disabled={working}
				/>
			</div>
			<p class="text-muted-foreground text-xs">
				{stack
					? `It captures the volumes and settings of ${all} in ${stack},`
					: "It captures the container's volumes and settings,"} not host directories or datasets other
				guests use. Running containers aren't paused.
			</p>
		</div>

		<Dialog.Footer>
			<Button disabled={working} onclick={take}>
				{working ? 'Taking…' : 'Take Snapshot'}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<AlertDialog
	open={confirming === 'rollback'}
	loading={working}
	loadingLabel="Rolling Back"
	confirmLabel="Rollback"
	customTitle={selected
		? `Roll back ${stack ? `${escapeHTML(stack)} ` : ''}to <b>${escapeHTML(selected.name)}</b>? ${
				stack
					? `${all.charAt(0).toUpperCase()}${all.slice(1)} go back together: running ones are stopped, their volumes and settings go back to the snapshot, and they're started again.`
					: "If it's running, it's stopped, its volumes and settings go back to the snapshot, and it's started again."
			} Every newer snapshot of these datasets is destroyed, including ones not listed here.`
		: ''}
	actions={{ onConfirm: rollback, onCancel: () => (confirming = '') }}
/>

<AlertDialog
	open={confirming === 'delete'}
	loading={working}
	loadingLabel="Deleting"
	confirmLabel="Delete"
	customTitle={selected
		? `Delete snapshot <b>${escapeHTML(selected.name)}</b>? ${stack ? `It's removed for ${all} in ${escapeHTML(stack)} and` : 'This'} can't be undone.`
		: ''}
	actions={{ onConfirm: remove, onCancel: () => (confirming = '') }}
/>
