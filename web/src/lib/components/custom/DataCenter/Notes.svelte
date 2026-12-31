<script lang="ts">
	import { createNote, deleteNote, deleteNotes, editNote, getNotes } from '$lib/api/cluster/notes';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import ScrollArea from '$lib/components/ui/scroll-area/scroll-area.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type { Note } from '$lib/types/info/notes';
	import { handleAPIError, isAPIResponse, updateCache } from '$lib/utils/http';
	import { generateTableData } from '$lib/utils/info/notes';
	import { escapeHTML, shortenString } from '$lib/utils/string';
	import { convertDbTime } from '$lib/utils/time';
	import { resource } from 'runed';
	import { untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		notes: Note[] | APIResponse;
	}

	let { data }: { data: Data } = $props();

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let modifyBlocked = $derived(canModify ? '' : 'Needs Sys.Modify on /');
	let loadFailed = $state(untrack(() => isAPIResponse(data.notes)));
	let saving = $state(false);

	// svelte-ignore state_referenced_locally
	let notes = resource(
		() => 'cluster-notes',
		async (_key, _previousKey, { data: previous }): Promise<Note[]> => {
			const result = await getNotes({ preserveErrors: true });

			if (isAPIResponse(result)) {
				loadFailed = true;
				return previous ?? ([] as Note[]);
			}

			loadFailed = false;
			updateCache('cluster-notes', result);
			return result;
		},
		{
			initialValue: isAPIResponse(data.notes) ? ([] as Note[]) : data.notes
		}
	);

	let modalState = $state({
		title: '',
		content: '',
		contentHtml: '',
		isOpen: false,
		isEditMode: false,
		isDeleteOpen: false,
		isBulkDeleteOpen: false
	});

	let selectedId: number | null = $state(null);

	function handleNote(
		note?: Note,
		editMode: boolean = true,
		reset: boolean = false,
		clearActiveRow: boolean = true
	) {
		if (reset) {
			modalState.isOpen = false;
			modalState.isDeleteOpen = false;
			modalState.isBulkDeleteOpen = false;
			// Defer clearing state until after the close animation
			setTimeout(() => {
				selectedId = null;
				modalState.isEditMode = false;
				modalState.title = '';
				modalState.content = '';
				modalState.contentHtml = '';
				if (clearActiveRow) activeRow = null;
			}, 200);
		} else {
			modalState.title = note?.title || '';
			modalState.content = note?.content || '';
			modalState.contentHtml = note?.contentHtml || '';
			selectedId = note?.id || null;
			modalState.isEditMode = editMode;
			modalState.isOpen = true;
		}
	}

	function noteProblem(): string {
		const titleLength = [...modalState.title.trim()].length;
		if (titleLength < 3 || titleLength > 128) return 'Name must be 3 to 128 characters';
		if ([...modalState.content.trim()].length < 3) return 'Content must be at least 3 characters';
		return '';
	}

	async function saveNote() {
		if (saving || !canModify) return;
		const problem = noteProblem();
		if (problem) {
			toast.error(problem, { position: 'bottom-center' });
			return;
		}

		const title = modalState.title.trim();
		const editing = modalState.isEditMode && selectedId !== null;
		saving = true;
		try {
			const response = editing
				? await editNote(selectedId as number, title, modalState.content)
				: await createNote(title, modalState.content);
			notes.refetch();
			if (response.status === 'success') {
				toast.success(editing ? 'Note updated' : 'Note created', { position: 'bottom-center' });
				handleNote(undefined, false, true, false);
				return;
			}

			handleAPIError(response);
			toast.error(editing ? 'Failed to update note' : 'Failed to create note', {
				position: 'bottom-center'
			});
		} finally {
			saving = false;
		}
	}

	function viewNote(id: number | string | undefined) {
		const note = notes.current.find((note) => note.id === id);
		if (note) {
			handleNote(note, false);
		}
	}

	function handleDelete(id: number | string | undefined) {
		const note = notes.current.find((note) => note.id === id);
		if (note) {
			modalState.title = note.title;
			modalState.content = note.content;
			modalState.isEditMode = false;
			modalState.isDeleteOpen = true;
		}
	}

	function handleBulkDelete(ids: number[]) {
		const notesToDelete = notes.current.filter((note) => ids.includes(note.id));
		if (notesToDelete.length > 0) {
			modalState.title = `${notesToDelete.length} notes`;
			modalState.isBulkDeleteOpen = true;
		}
	}

	let tableName = 'tt-cluster-notes';
	let columns: Column[] = $derived([
		{
			field: 'id',
			title: 'ID',
			visible: false
		},
		{
			field: 'name',
			title: 'Name'
		},
		{
			field: 'content',
			title: 'Content',
			formatter: (cell: CellComponent) => escapeHTML(shortenString(cell.getValue(), 64))
		},
		{
			field: 'createdAt',
			title: 'Created',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return convertDbTime(value);
			}
		},
		{
			field: 'updatedAt',
			title: 'Updated',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return convertDbTime(value);
			}
		}
	]);

	let tableData = $derived(generateTableData(columns, notes.current));
	let activeRow: Row[] | null = $state(null);
	let query: string = $state('');
</script>

<svelte:head><title>Notes · Data Center</title></svelte:head>

{#snippet button(type: string)}
	{#if activeRow !== null && activeRow.length === 1}
		{#if type === 'view-note'}
			<Button
				onclick={() => activeRow && viewNote(activeRow[0]?.id)}
				size="sm"
				variant="outline"
				class="h-6.5"
			>
				<SpanWithIcon icon="icon-[mdi--eye]" size="h-4 w-4" gap="gap-2" title="View" />
			</Button>
		{/if}

		{#if type === 'delete-note'}
			<Button
				onclick={() => activeRow && handleDelete(activeRow[0]?.id)}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!canModify}
				title={modifyBlocked || undefined}
			>
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-2" title="Delete" />
			</Button>
		{/if}

		{#if type === 'edit-note'}
			<Button
				onclick={() => {
					const note = notes.current.find((note) => activeRow && note.id === activeRow[0]?.id);
					handleNote(note, true);
				}}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!canModify}
				title={modifyBlocked || undefined}
			>
				<SpanWithIcon icon="icon-[mdi--note-edit]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{/if}
	{/if}

	{#if activeRow !== null && activeRow.length > 1}
		{#if type === 'bulk-delete-note'}
			<Button
				onclick={() => {
					const ids = activeRow?.map((row) => row.id) || [];
					handleBulkDelete(ids as number[]);
				}}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!canModify}
				title={modifyBlocked || undefined}
			>
				<SpanWithIcon
					icon="icon-[material-symbols--delete-sweep]"
					size="h-4 w-4"
					gap="gap-2"
					title="Bulk Delete"
				/>
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button
			onclick={() => handleNote()}
			size="sm"
			class="h-6 disabled:pointer-events-auto!"
			disabled={!canModify}
			title={modifyBlocked || undefined}
		>
			<div class="flex items-center">
				<span class="icon-[gg--add] mr-1 h-4 w-4"></span>
				<span>New</span>
			</div>
		</Button>

		{@render button('view-note')}
		{@render button('edit-note')}
		{@render button('delete-note')}
		{@render button('bulk-delete-note')}
	</div>

	{#if loadFailed}
		<div
			class="flex items-center justify-between gap-3 border-b border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm"
			role="alert"
		>
			<span class="text-amber-700 dark:text-amber-400">
				Could not load notes{notes.current.length > 0 ? '; showing the last loaded list' : ''}.
			</span>
			<Button
				size="sm"
				variant="outline"
				class="h-6"
				disabled={notes.loading}
				onclick={() => notes.refetch()}
			>
				Retry
			</Button>
		</div>
	{/if}

	<Dialog.Root bind:open={modalState.isOpen}>
		<Dialog.Content
			showCloseButton={true}
			showResetButton={modalState.isEditMode && selectedId !== null}
			onReset={() => {
				if (
					modalState.isEditMode &&
					selectedId !== null &&
					notes.current &&
					Array.isArray(notes.current)
				) {
					const originalNote = notes.current.find((note) => note.id === selectedId);
					if (originalNote) {
						modalState.title = originalNote.title;
						modalState.content = originalNote.content;
					}
				}
			}}
		>
			<Dialog.Header>
				<Dialog.Title>
					<SpanWithIcon
						icon={modalState.isEditMode
							? selectedId
								? 'icon-[mdi--note-edit]'
								: 'icon-[mdi--note-add]'
							: 'icon-[mdi--note]'}
						size="h-5 w-5"
						gap="gap-2"
						title={`${modalState.isEditMode ? (selectedId ? 'Edit' : 'New') : 'View'} Note`}
					/>
				</Dialog.Title>
			</Dialog.Header>

			<CustomValueInput
				label="Name"
				placeholder="Post Upgrade Summary"
				bind:value={modalState.title}
				classes="flex-1 space-y-1"
				disabled={!modalState.isEditMode}
			/>

			<ScrollArea orientation="vertical" class="h-full">
				{#if modalState.isEditMode}
					<div>
						<CustomValueInput
							label="Content"
							placeholder="This is a note"
							bind:value={modalState.content}
							classes="flex-1 space-y-1"
							type="textarea"
						/>
					</div>
				{:else}
					<div class="mt-1">
						<p
							class="mb-2 text-sm font-medium leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70"
						>
							Content
						</p>
						<article class="prose dark:prose-invert lg:prose-xl rounded-md border p-3">
							{#if modalState.contentHtml}
								<!-- eslint-disable-next-line svelte/no-at-html-tags -->
								{@html modalState.contentHtml}
							{:else}
								{modalState.content}
							{/if}
						</article>
					</div>
				{/if}
			</ScrollArea>

			<Dialog.Footer class="flex justify-end">
				<div class="flex w-full items-center justify-end gap-2">
					{#if modalState.isEditMode}
						<Button onclick={saveNote} type="submit" size="sm" disabled={saving}>
							{#if saving}
								<span class="icon-[mdi--loading] mr-2 h-4 w-4 animate-spin"></span>
							{/if}
							{#if selectedId !== null}Save{:else}Create{/if}
						</Button>
					{/if}
				</div>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			dataTree={false}
			data={tableData}
			name={tableName}
			bind:parentActiveRow={activeRow}
			bind:query
		/>
	</div>

	<AlertDialog
		open={modalState.isDeleteOpen}
		names={{ parent: 'note', element: modalState?.title || '' }}
		actions={{
			onConfirm: async () => {
				const id = activeRow ? activeRow[0]?.id : null;
				const result = await deleteNote(id as number);
				notes.refetch();
				if (isAPIResponse(result) && result.status === 'success') {
					toast.success('Note deleted', { position: 'bottom-center' });
					handleNote(undefined, false, true);
				} else {
					handleAPIError(result as APIResponse);
					toast.error('Failed to delete note', {
						position: 'bottom-center'
					});
				}
			},
			onCancel: () => {
				modalState.isDeleteOpen = false;
			}
		}}
	></AlertDialog>

	<AlertDialog
		open={modalState.isBulkDeleteOpen}
		customTitle={`This will permanently delete <b>${activeRow?.length || 0}</b> of the selected notes.`}
		actions={{
			onConfirm: async () => {
				const ids = activeRow
					? activeRow.map((row) => (typeof row.id === 'number' ? row.id : parseInt(row.id)))
					: [];
				const result = await deleteNotes(ids);
				notes.refetch();
				if (isAPIResponse(result) && result.status === 'success') {
					toast.success('Notes deleted', { position: 'bottom-center' });
					handleNote(undefined, false, true);
				} else {
					handleAPIError(result as APIResponse);
					toast.error('Failed to delete notes', {
						position: 'bottom-center'
					});
				}
			},
			onCancel: () => {
				modalState.isBulkDeleteOpen = false;
			}
		}}
	></AlertDialog>
</div>
