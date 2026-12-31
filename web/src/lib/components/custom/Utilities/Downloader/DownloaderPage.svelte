<script lang="ts">
	import { page } from '$app/state';
	import {
		bulkDeleteDownloads,
		deleteDownload,
		detectDownloadFilename,
		getDownloadsResult,
		getSignedURL,
		startDownload,
		updateDownload
	} from '$lib/api/utilities/downloader';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import DownloaderUploadModal from '$lib/components/custom/Utilities/Downloader/UploadModal.svelte';
	import StorageSelect from '$lib/components/custom/Utilities/Downloader/StorageSelect.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { type APIResponse } from '$lib/types/common';
	import type { Row } from '$lib/types/components/tree-table';
	import {
		DownloadDeleteResultSchema,
		type Download,
		type DownloadDeleteResult,
		type DownloadStorageChoices
	} from '$lib/types/utilities/downloader';
	import {
		handleAPIError,
		isAPIResponse,
		isRequestCancellation,
		updateCache
	} from '$lib/utils/http';
	import { getDownloaderProcessingOptionsError } from '$lib/utils/downloader-processing';
	import {
		addTrackersToMagnet,
		isDownloadURL,
		isValidAbsPath,
		isValidFileName
	} from '$lib/utils/string';
	import { generateTableData } from '$lib/utils/utilities/downloader';
	import { toast } from 'svelte-sonner';
	import isMagnet from 'validator/lib/isMagnetURI';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import { storage } from '$lib';
	import { IsDocumentVisible, resource, useInterval } from 'runed';
	import { watch } from 'runed';
	import { onMount, untrack } from 'svelte';

	interface Data {
		node: string;
		downloads: Download[];
		storageChoices: DownloadStorageChoices;
		loadErrors: APIResponse[];
	}

	type DownloadType = 'base-rootfs' | 'cloud-init' | 'uncategorized';

	let { data }: { data: Data } = $props();
	const initialData = untrack(() => data);

	const visible = new IsDocumentVisible();
	const lastDownloadsByNode: Record<string, Download[]> = Object.create(null);
	lastDownloadsByNode[initialData.node] = initialData.downloads;

	const downloads = resource(
		() => data.node,
		async (node, _previousNode, { signal }) => {
			try {
				const result = await getDownloadsResult({ hostname: node, signal });
				if (isAPIResponse(result)) {
					handleAPIError(result);
					return lastDownloadsByNode[node] ?? [];
				}
				lastDownloadsByNode[node] = result;
				await updateCache('download-list', result, node);
				return result;
			} catch (error) {
				if (isRequestCancellation(error)) return lastDownloadsByNode[node] ?? [];
				throw error;
			}
		},
		{
			initialValue: initialData.downloads
		}
	);
	let downloadRefreshInFlight = false;

	async function refreshDownloads() {
		if (downloadRefreshInFlight) return;
		downloadRefreshInFlight = true;
		try {
			await downloads.refetch();
		} finally {
			downloadRefreshInFlight = false;
		}
	}

	async function handleDeletionResult(result: DownloadDeleteResult | APIResponse) {
		if (isAPIResponse(result)) {
			const partial = DownloadDeleteResultSchema.safeParse(result.data);
			handleAPIError(result);
			if (partial.success && partial.data.deleted.length > 0) {
				await refreshDownloads();
				activeRows = null;
			}
			return;
		}

		await refreshDownloads();
		modalState = options;
		activeRows = null;
	}

	watch(
		() => visible.current,
		(current) => {
			if (current) {
				void refreshDownloads();
			}
		}
	);

	useInterval(1000, {
		callback: () => {
			if (!storage.visible) return;
			const incomplete = downloads.current.some(
				(d) => d.status !== 'done' && d.status !== 'failed'
			);

			if (incomplete) {
				void refreshDownloads();
			}
		}
	});

	onMount(() => {
		for (const loadError of data.loadErrors) handleAPIError(loadError);
	});

	let options = {
		isOpen: false,
		isDelete: false,
		isBulkDelete: false,
		title: '',
		url: '',
		name: '',
		storagePool: '',
		ignoreTLS: false,
		automaticExtraction: false,
		automaticRawConversion: false,
		loading: false,
		downloadType: 'uncategorized' as DownloadType
	};

	let modalState = $state(options);
	let uploadModalState = $state({ isOpen: false });
	let storageBlocked = $state(false);
	let editState = $state({
		isOpen: false,
		loading: false,
		id: 0,
		type: '',
		isUpload: false,
		name: '',
		url: '',
		storagePool: '',
		uType: 'uncategorized' as DownloadType,
		automaticExtraction: false,
		automaticRawConversion: false,
		extractedPath: ''
	});
	let isAlreadyExtracted = $derived(editState.extractedPath !== '');
	let isAlreadyRawConverted = $derived(editState.extractedPath.endsWith('.raw'));
	let newDownloadProcessingError = $derived(
		getDownloaderProcessingOptionsError(
			modalState.name || modalState.url,
			modalState.automaticExtraction,
			modalState.automaticRawConversion
		)
	);
	let editProcessingError = $derived(
		getDownloaderProcessingOptionsError(
			editState.name,
			editState.automaticExtraction,
			editState.automaticRawConversion
		)
	);
	let tableData = $derived(generateTableData(downloads.current));
	let query: string = $state('');
	let activeRows: Row[] | null = $state(null);
	let signedURLLoading = $state(false);
	let detectingName = $state(false);
	let detectedName = $state('');
	let onlyParentsSelected: boolean = $derived.by(() => {
		if (activeRows) {
			for (const row of activeRows) {
				if (row.type === '-') {
					return false;
				}
			}
		}

		return true;
	});

	let onlyChildSelected: boolean = $derived.by(() => {
		let hasParent = false;
		if (activeRows) {
			for (const row of activeRows) {
				if (row.type !== '-') {
					hasParent = true;
					break;
				}
			}
		}
		return !hasParent;
	});

	let deleteTitle = $derived.by(() => {
		if (activeRows && Array.isArray(activeRows) && activeRows.length > 1) {
			return 'Bulk Delete';
		}
		return 'Delete';
	});

	let httpDownloadSelected: boolean = $derived.by(() => {
		if (activeRows && activeRows.length === 1) {
			const row = activeRows[0];
			return typeof row.type === 'string' && row.type === 'http';
		}
		return false;
	});

	let pathDownloadSelected: boolean = $derived.by(() => {
		if (activeRows && activeRows.length === 1) {
			const row = activeRows[0];
			return typeof row.type === 'string' && row.type === 'path';
		}
		return false;
	});

	let isDownloadCompleted: boolean = $derived.by(() => {
		if (activeRows && activeRows.length === 1) {
			const row = activeRows[0];
			if (row.progress === '-') {
				const parent = downloads.current.find((d) => d.uuid === row.parentUUID);
				return parent ? parent.status === 'done' && parent.progress === 100 : false;
			} else if (row.progress === 100 && row.status === 'done') {
				return true;
			}
		}
		return false;
	});

	async function detectFilename() {
		if (detectingName || !isDownloadURL(modalState.url)) return '';
		if (modalState.name.trim()) {
			toast.error('Clear the file name to detect one from the server', {
				position: 'bottom-center'
			});
			return '';
		}

		const source = modalState.url;
		detectingName = true;
		try {
			const result = await detectDownloadFilename(source, modalState.ignoreTLS, data.node);
			if (isAPIResponse(result)) {
				handleAPIError(result);
				return '';
			}
			if (source !== modalState.url) return '';

			if (!result.filename) {
				toast.error(
					modalState.ignoreTLS
						? 'Server did not report a filename'
						: 'Server did not report a filename, try Ignore TLS Errors',
					{ position: 'bottom-center' }
				);
				return '';
			}

			detectedName = result.filename;
			return result.filename;
		} catch {
			toast.error('Failed to detect a filename', { position: 'bottom-center' });
			return '';
		} finally {
			detectingName = false;
		}
	}

	async function newDownload() {
		if (modalState.loading || storageBlocked) return;
		if (!modalState.url) {
			toast.error('Please enter a valid URL', { position: 'bottom-center' });
			return;
		}

		if (
			!isMagnet(modalState.url) &&
			!isDownloadURL(modalState.url) &&
			!isValidAbsPath(modalState.url)
		) {
			toast.error('Please enter a valid Magnet, HTTP URL or Path', { position: 'bottom-center' });
			return;
		}

		if (isMagnet(modalState.url)) {
			modalState.url = addTrackersToMagnet(modalState.url);
		}

		if (modalState.name && !isValidFileName(modalState.name)) {
			toast.error('Invalid file name', { position: 'bottom-center' });
			return;
		}

		if (!modalState.downloadType) {
			modalState.downloadType = 'uncategorized';
		}
		if (newDownloadProcessingError) {
			toast.error(newDownloadProcessingError, { position: 'bottom-center' });
			return;
		}

		modalState.loading = true;
		try {
			const result = await startDownload(
				modalState.url,
				modalState.downloadType,
				modalState.name || undefined,
				modalState.ignoreTLS,
				modalState.automaticExtraction,
				modalState.automaticRawConversion,
				data.node,
				modalState.storagePool
			);

			if (isAPIResponse(result)) {
				handleAPIError(result);
				return;
			}

			modalState = options;
			detectedName = '';
			await refreshDownloads();
			toast.success(`Download ${result.id} accepted`, { position: 'bottom-center' });
		} finally {
			modalState.loading = false;
		}
	}

	function handleDelete() {
		if (!activeRows?.length) return;

		if (activeRows.length === 1) {
			modalState.isDelete = true;
			if (typeof activeRows[0].name === 'string') {
				modalState.title = activeRows[0].name;
			}
			return;
		}

		modalState.isBulkDelete = true;
		modalState.title = `${activeRows.length} downloads`;
	}

	async function handleDownload() {
		const row = activeRows ? activeRows[0] : null;
		if (!row || signedURLLoading) return;

		signedURLLoading = true;
		try {
			let uuid = '';

			if (row.parentUUID) {
				uuid = row.parentUUID as string;
			} else if (row.uuid) {
				uuid = row.uuid as string;
			} else {
				toast.error('Invalid download selection', { position: 'bottom-center' });
				return;
			}

			const result = await getSignedURL(row.name as string, uuid, data.node);
			if (isAPIResponse(result)) {
				handleAPIError(result);
				return;
			}

			const link = document.createElement('a');
			link.href = result.url;
			link.download = row.name as string;
			document.body.appendChild(link);
			try {
				link.click();
			} finally {
				link.remove();
			}
		} finally {
			signedURLLoading = false;
		}
	}

	async function handleCopyURL() {
		const row = activeRows ? activeRows[0] : null;
		if (!row || signedURLLoading) return;

		signedURLLoading = true;
		try {
			let uuid = '';
			if (row.parentUUID) {
				uuid = row.parentUUID as string;
			} else if (row.uuid) {
				uuid = row.uuid as string;
			} else {
				toast.error('Invalid download selection', { position: 'bottom-center' });
				return;
			}

			const result = await getSignedURL(row.name as string, uuid, data.node);

			if (isAPIResponse(result)) {
				handleAPIError(result);
				return;
			}

			const fullURL = new URL(result.url, window.location.origin).toString();
			try {
				await navigator.clipboard.writeText(fullURL);
				toast.success('Download URL copied to clipboard', { position: 'bottom-center' });
			} catch {
				toast.error('Failed to copy download URL', { position: 'bottom-center' });
			}
		} finally {
			signedURLLoading = false;
		}
	}

	function handleUploadedFile() {
		void refreshDownloads();
	}

	function handleView() {
		if (!activeRows || activeRows.length !== 1) return;
		const row = activeRows[0];
		const download = downloads.current.find((d) => d.uuid === row.uuid);
		if (!download) return;

		editState = {
			isOpen: true,
			loading: false,
			id: download.id,
			type: download.type,
			isUpload: download.isUpload,
			name: download.name,
			url: download.url,
			storagePool: download.storagePool,
			uType: (download.uType as DownloadType) || 'uncategorized',
			automaticExtraction: download.automaticExtraction,
			automaticRawConversion: download.automaticRawConversion,
			extractedPath: download.extractedPath || ''
		};
	}

	function handleEdit() {
		if (!activeRows || activeRows.length !== 1) return;
		const row = activeRows[0];
		const download = downloads.current.find((d) => d.uuid === row.uuid);
		if (!download) return;

		const alreadyExtracted = !!download.extractedPath;
		const alreadyRaw = download.extractedPath?.endsWith('.raw') ?? false;

		editState = {
			isOpen: true,
			loading: false,
			id: download.id,
			type: download.type,
			isUpload: download.isUpload,
			name: download.name,
			url: download.url,
			storagePool: download.storagePool,
			uType: (download.uType as DownloadType) || 'uncategorized',
			automaticExtraction: alreadyExtracted || download.automaticExtraction,
			automaticRawConversion: alreadyRaw || download.automaticRawConversion,
			extractedPath: download.extractedPath || ''
		};
	}

	async function handleSaveEdit() {
		if (editState.loading) return;
		if (editProcessingError) {
			toast.error(editProcessingError, { position: 'bottom-center' });
			return;
		}
		editState.loading = true;
		try {
			const result = await updateDownload(
				editState.id,
				{
					name: editState.name,
					uType: editState.uType,
					automaticExtraction: editState.automaticExtraction,
					automaticRawConversion: editState.automaticRawConversion
				},
				data.node
			);

			if (isAPIResponse(result)) {
				handleAPIError(result);
				return;
			}

			editState.isOpen = false;
			await refreshDownloads();
			toast.success('Download updated', { position: 'bottom-center' });
		} finally {
			editState.loading = false;
		}
	}

	watch(
		() => data.node,
		() => {
			modalState = { ...options };
			editState.isOpen = false;
			activeRows = null;
			detectedName = '';
		}
	);

	watch(
		() => modalState.downloadType,
		() => {
			if (modalState.downloadType === 'base-rootfs') {
				if (modalState.automaticExtraction === false) {
					modalState.automaticExtraction = true;
				}
			}
		}
	);

	watch(
		() => editState.uType,
		() => {
			if (editState.uType === 'base-rootfs' && editState.automaticExtraction === false) {
				editState.automaticExtraction = true;
			}
		}
	);
</script>

<svelte:head><title>Downloader · {page.params.node}</title></svelte:head>

{#snippet button(type: string)}
	{#if type === 'download' && onlyChildSelected && isDownloadCompleted}
		{#if activeRows && activeRows.length == 1}
			<Button
				onclick={handleDownload}
				size="sm"
				variant="outline"
				class="h-6.5"
				disabled={signedURLLoading}
			>
				{#if signedURLLoading}
					<span class="icon-[mdi--loading] h-4 w-4 animate-spin" aria-hidden="true"></span>
					<span class="sr-only">Creating download link</span>
				{:else}
					<SpanWithIcon icon="icon-[mdi--download]" size="h-4 w-4" gap="gap-2" title="Download" />
				{/if}
			</Button>
		{/if}
	{/if}

	{#if type === 'download' && (httpDownloadSelected || pathDownloadSelected) && isDownloadCompleted}
		{#if activeRows && activeRows.length == 1}
			<Button
				onclick={handleDownload}
				size="sm"
				variant="outline"
				class="h-6.5"
				disabled={signedURLLoading}
			>
				{#if signedURLLoading}
					<span class="icon-[mdi--loading] h-4 w-4 animate-spin" aria-hidden="true"></span>
					<span class="sr-only">Creating download link</span>
				{:else}
					<SpanWithIcon icon="icon-[mdi--download]" size="h-4 w-4" gap="gap-2" title="Download" />
				{/if}
			</Button>
		{/if}
	{/if}

	{#if type === 'copy' && (((httpDownloadSelected || pathDownloadSelected) && isDownloadCompleted) || (onlyChildSelected && isDownloadCompleted))}
		{#if activeRows && activeRows.length == 1}
			<Button
				onclick={handleCopyURL}
				size="sm"
				variant="outline"
				class="h-6.5"
				disabled={signedURLLoading}
			>
				{#if signedURLLoading}
					<span class="icon-[mdi--loading] h-4 w-4 animate-spin" aria-hidden="true"></span>
					<span class="sr-only">Creating download link</span>
				{:else}
					<SpanWithIcon
						icon="icon-[mdi--content-copy]"
						size="h-4 w-4"
						gap="gap-2"
						title="Copy URL"
					/>
				{/if}
			</Button>
		{/if}
	{/if}

	{#if type === 'view' && onlyParentsSelected}
		{#if activeRows && activeRows.length == 1 && activeRows[0].type === 'torrent'}
			<Button onclick={handleView} size="sm" variant="outline" class="h-6.5">
				<SpanWithIcon icon="icon-[mdi--eye]" size="h-4 w-4" gap="gap-2" title="View" />
			</Button>
		{/if}
	{/if}

	{#if type === 'edit' && onlyParentsSelected}
		{#if activeRows && activeRows.length == 1 && activeRows[0].type !== 'torrent'}
			<Button onclick={handleEdit} size="sm" variant="outline" class="h-6.5">
				<SpanWithIcon icon="icon-[mdi--pencil]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{/if}
	{/if}

	{#if type === 'delete' && onlyParentsSelected}
		{#if activeRows && activeRows.length >= 1}
			<Button onclick={handleDelete} size="sm" variant="outline" class="h-6.5">
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-2" title={deleteTitle} />
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center justify-between gap-2 border-b p-2">
		<div class="flex items-center gap-2">
			<Search bind:query />

			<Button onclick={() => (modalState.isOpen = true)} size="sm" class="h-6.5">
				<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-2" title="New" />
			</Button>

			<div class="flex items-center gap-2">
				{@render button('download')}
				{@render button('copy')}
				{@render button('view')}
				{@render button('edit')}
				{@render button('delete')}
			</div>
		</div>

		<Button
			onclick={() => (uploadModalState.isOpen = true)}
			size="sm"
			variant="outline"
			class="h-6.5"
		>
			<SpanWithIcon icon="icon-[lucide--upload]" size="h-4 w-4" gap="gap-2" title="Upload" />
		</Button>
	</div>

	<Dialog.Root bind:open={modalState.isOpen}>
		<Dialog.Content
			class="gap-0 pt-6 px-6 pb-3 sm:max-w-2xl"
			showCloseButton={true}
			showResetButton={true}
			onClose={() => {
				modalState = { ...options };
				detectedName = '';
			}}
			onReset={() => {
				modalState = { ...options, isOpen: true };
				detectedName = '';
			}}
		>
			<Dialog.Header class="pr-14">
				<Dialog.Title>
					<SpanWithIcon
						icon="icon-[mdi--download] text-primary"
						size="h-5 w-5"
						gap="gap-2"
						title="Download"
					/>
				</Dialog.Title>
			</Dialog.Header>

			<CustomValueInput
				label="Magnet / HTTP URL / Path"
				placeholder="magnet:?xt=urn:btih:7d5210a711291d7181d6e074ce5ebd56f3fedd60"
				bind:value={modalState.url}
				onChange={() => {
					if (modalState.name && modalState.name === detectedName) modalState.name = '';
					detectedName = '';
				}}
				classes="flex-1 space-y-1 mt-4"
				type="textarea"
				textAreaClasses="h-24 w-full break-all"
			/>

			<div class="mt-3">
				<StorageSelect
					storageChoices={data.storageChoices}
					bind:value={modalState.storagePool}
					bind:blocked={storageBlocked}
					disabled={modalState.loading}
				/>
			</div>

			{#if (modalState.url && isDownloadURL(modalState.url)) || isValidAbsPath(modalState.url)}
				<div class="flex flex-col gap-4">
					<div class="flex flex-row items-end gap-4">
						<CustomValueInput
							label="Optional File Name"
							placeholder="freebsd-15.1-base-amd64.txz"
							bind:value={modalState.name}
							topRightButton={isDownloadURL(modalState.url)
								? {
										icon: 'icon-[mdi--magnify]',
										tooltip: 'Detect filename from server',
										function: detectFilename,
										disabled: detectingName
									}
								: undefined}
							classes="flex-1 space-y-1 mt-2"
						/>

						<SimpleSelect
							label="Download Type"
							placeholder="Select Download Type"
							options={[
								{ value: 'uncategorized', label: 'Uncategorized (ISOs, IMGs, etc.)' },
								{ value: 'base-rootfs', label: 'Base / RootFS' },
								{ value: 'cloud-init', label: 'Cloud-Init' }
							]}
							classes={{
								parent: 'mt-2 flex-1 space-y-1 w-full',
								label: 'whitespace-nowrap text-sm',
								trigger: 'w-full'
							}}
							bind:value={modalState.downloadType}
							onChange={(value) => (modalState.downloadType = value as DownloadType)}
						/>
					</div>

					<div class="mt-2 flex flex-row gap-2">
						{#if isDownloadURL(modalState.url)}
							<CustomCheckbox
								label="Ignore TLS Errors"
								bind:checked={modalState.ignoreTLS}
								classes="flex items-center gap-2"
							/>
						{/if}
						<CustomCheckbox
							label="Extract Automatically"
							bind:checked={modalState.automaticExtraction}
							classes="flex items-center gap-2"
						/>

						<CustomCheckbox
							label="Auto-convert to RAW"
							bind:checked={modalState.automaticRawConversion}
							classes="flex items-center gap-2"
						/>
					</div>
					{#if newDownloadProcessingError}
						<p class="text-destructive mt-2 text-xs" role="alert">
							{newDownloadProcessingError}
						</p>
					{/if}
				</div>
			{/if}

			<Dialog.Footer class="flex justify-end">
				<div class="flex w-full items-center justify-end gap-2 py-2">
					<Button
						onclick={newDownload}
						type="submit"
						size="sm"
						disabled={modalState.loading || storageBlocked || Boolean(newDownloadProcessingError)}
					>
						{#if modalState.loading}
							<span class="icon-[mdi--loading] h-4 w-4 animate-spin"></span>
						{:else}
							<span>Download</span>
						{/if}
					</Button>
				</div>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>

	<Dialog.Root bind:open={editState.isOpen}>
		<Dialog.Content
			class="gap-0 pt-6 px-6 pb-3 sm:max-w-xl"
			showCloseButton={true}
			onClose={() => {
				editState.isOpen = false;
			}}
		>
			<Dialog.Header class="pr-14">
				<Dialog.Title>
					<SpanWithIcon
						icon={editState.type === 'torrent'
							? 'icon-[mdi--eye] text-primary'
							: 'icon-[mdi--pencil] text-primary'}
						size="h-5 w-5"
						gap="gap-2"
						title={editState.type === 'torrent'
							? 'View'
							: editState.isUpload
								? 'Edit - Upload'
								: 'Edit - Download'}
					/>
				</Dialog.Title>
			</Dialog.Header>

			<div class="flex flex-col gap-4 mt-2">
				<div class="grid gap-4 sm:grid-cols-[12rem_minmax(0,1fr)]">
					<SimpleSelect
						label="Storage"
						options={[
							{
								value: editState.storagePool || '__default__',
								label: editState.storagePool || 'Default'
							}
						]}
						value={editState.storagePool || '__default__'}
						onChange={() => {}}
						disabled={true}
						classes={{ parent: 'space-y-1 w-full', label: 'h-7 text-sm', trigger: 'w-full' }}
					/>
					<CustomValueInput
						label="Name"
						placeholder="download-name.iso"
						bind:value={editState.name}
						classes="flex-1 space-y-1"
						disabled={editState.type === 'torrent'}
					/>
				</div>

				<CustomValueInput
					label={editState.type === 'torrent' ? 'Magnet' : 'URL'}
					placeholder="https://example.com/file.iso"
					bind:value={editState.url}
					classes="flex-1 space-y-1"
					type="textarea"
					textAreaClasses="h-20 w-full break-all"
					disabled={true}
				/>

				{#if editState.type !== 'torrent'}
					<SimpleSelect
						label="Download Type"
						placeholder="Select Download Type"
						options={[
							{ value: 'uncategorized', label: 'Uncategorized (ISOs, IMGs, etc.)' },
							{ value: 'base-rootfs', label: 'Base / RootFS' },
							{ value: 'cloud-init', label: 'Cloud-Init' }
						]}
						classes={{
							parent: 'flex-1 space-y-1 w-full',
							label: 'whitespace-nowrap text-sm',
							trigger: 'w-full'
						}}
						bind:value={editState.uType}
						onChange={(value) => (editState.uType = value as DownloadType)}
					/>

					<div class="flex flex-row gap-2">
						<CustomCheckbox
							label="Extract Automatically"
							bind:checked={editState.automaticExtraction}
							disabled={isAlreadyExtracted}
							classes="flex items-center gap-2"
						/>

						<CustomCheckbox
							label="Auto-convert to RAW"
							bind:checked={editState.automaticRawConversion}
							disabled={isAlreadyRawConverted}
							classes="flex items-center gap-2"
						/>
					</div>
					{#if editProcessingError}
						<p class="text-destructive text-xs" role="alert">
							{editProcessingError}
						</p>
					{/if}

					{#if editState.extractedPath}
						<p class="text-xs text-muted-foreground">
							Already extracted to: {editState.extractedPath}
						</p>
					{/if}
				{/if}
			</div>

			{#if editState.type !== 'torrent'}
				<Dialog.Footer class="flex justify-end">
					<div class="flex w-full items-center justify-end gap-2 py-2">
						<Button
							onclick={handleSaveEdit}
							type="submit"
							size="sm"
							disabled={editState.loading || Boolean(editProcessingError)}
						>
							{#if editState.loading}
								<span class="icon-[mdi--loading] h-4 w-4 animate-spin"></span>
							{:else}
								<span>Save</span>
							{/if}
						</Button>
					</div>
				</Dialog.Footer>
			{/if}
		</Dialog.Content>
	</Dialog.Root>

	<DownloaderUploadModal
		bind:open={uploadModalState.isOpen}
		hostname={data.node}
		storageChoices={data.storageChoices}
		onClose={() => {
			uploadModalState.isOpen = false;
		}}
		onCompleted={handleUploadedFile}
	/>

	<TreeTable
		data={tableData}
		name="tt-downloader"
		multipleSelect={true}
		bind:parentActiveRow={activeRows}
		bind:query
	/>

	<AlertDialog
		open={modalState.isDelete}
		names={{ parent: 'download', element: modalState?.title || '' }}
		actions={{
			onConfirm: async () => {
				const id = activeRows ? activeRows[0]?.id : null;
				const result = await deleteDownload(id as number, data.node);
				await handleDeletionResult(result);
			},
			onCancel: () => {
				modalState = options;
				modalState.title = '';
			}
		}}
	></AlertDialog>

	<AlertDialog
		open={modalState.isBulkDelete}
		names={{ parent: 'download', element: modalState?.title || '' }}
		actions={{
			onConfirm: async () => {
				const ids = activeRows ? activeRows.map((row) => row.id) : [];
				const result = await bulkDeleteDownloads(ids as number[], data.node);
				await handleDeletionResult(result);
			},
			onCancel: () => {
				modalState = options;
				modalState.title = '';
			}
		}}
	></AlertDialog>
</div>
