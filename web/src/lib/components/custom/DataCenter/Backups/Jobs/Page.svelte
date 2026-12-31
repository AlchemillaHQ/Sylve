<script lang="ts">
	import { storage } from '$lib';
	import {
		deleteBackupJob,
		listBackupJobsResult,
		listBackupTargetsResult,
		runBackupJob
	} from '$lib/api/cluster/backups';
	import { jobError } from '$lib/components/zen/Datacenter/Backups/Jobs/jobs.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { getQuorumStatus } from '$lib/utils/cluster';
	import Form from '$lib/components/custom/DataCenter/Backups/Jobs/Form.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import OOBRestore from '$lib/components/custom/DataCenter/Backups/Jobs/OOBRestore.svelte';
	import Restore from '$lib/components/custom/DataCenter/Backups/Jobs/Restore.svelte';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import ValueViewer from '$lib/components/custom/Dialog/ValueViewer.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { BackupGuestScope } from '$lib/types/cluster/backups';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import {
		backupJobsUnavailableSources,
		parseGuestFromDatasetPath,
		type BackupJobsPageData
	} from '$lib/utils/backup-jobs-page-state';
	import { backupJobsCacheKey } from '$lib/utils/backup-jobs-page';
	import { handleAPIError, isAPIResponse, updateCache } from '$lib/utils/http';
	import { escapeHTML } from '$lib/utils/string';
	import { renderWithIcon } from '$lib/utils/table';
	import { convertDbTime, cronToHuman } from '$lib/utils/time';
	import { resource, useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	let {
		data,
		guestScope = null
	}: {
		data: BackupJobsPageData;
		guestScope?: BackupGuestScope | null;
	} = $props();

	// svelte-ignore state_referenced_locally
	let targetsAvailable = $state(data.availability.targets);
	// svelte-ignore state_referenced_locally
	let jobsAvailable = $state(data.availability.jobs);

	// svelte-ignore state_referenced_locally
	let targets = resource(
		() => 'backup-targets',
		async () => {
			const res = await listBackupTargetsResult();
			if (isAPIResponse(res)) {
				targetsAvailable = false;
				return [];
			}
			targetsAvailable = true;
			updateCache('backup-targets', res);
			return res;
		},
		{ initialValue: data.targets }
	);

	// svelte-ignore state_referenced_locally
	let jobs = resource(
		() => backupJobsCacheKey(guestScope ?? undefined),
		async (key: string) => {
			const res = await listBackupJobsResult(undefined, guestScope ?? undefined);
			if (isAPIResponse(res)) {
				jobsAvailable = false;
				return [];
			}
			jobsAvailable = true;
			updateCache(key, res);
			return res;
		},
		{ initialValue: data.jobs }
	);

	// svelte-ignore state_referenced_locally
	let nodes = $state(data.nodes);
	let reload = $state(false);
	let standaloneMode = $derived(data.clusterMode === 'standalone');
	let unavailableSources = $derived(
		backupJobsUnavailableSources(data.clusterMode, {
			...data.availability,
			targets: targetsAvailable,
			jobs: jobsAvailable
		})
	);
	let mutationsAvailable = $derived(unavailableSources.length === 0);

	watch(
		() => reload,
		(value) => {
			if (!value) return;

			void Promise.all([jobs.refetch(), targets.refetch()]).then(() => {
				reload = false;
			});
		}
	);

	let query = $state('');
	let activeRows: Row[] = $state([]);

	let selectedJobId = $derived(
		activeRows.length === 1 && typeof activeRows[0].id === 'number' ? Number(activeRows[0].id) : 0
	);

	let selectedJob = $derived.by(() => {
		if (!selectedJobId) return null;
		return jobs.current.find((job) => job.id === selectedJobId) || null;
	});

	let jobModal = $state({ open: false, edit: false });
	let restoreModalOpen = $state(false);
	let restoreTargetModalOpen = $state(false);
	let deleteModalOpen = $state(false);
	let errorModal = $state({ open: false, title: '', value: '' });
	let canViewError = $derived(Boolean(selectedJob?.lastError.trim()));

	let running = $derived(jobs.current.some((job) => job.lastStatus === 'running'));
	const poll = useInterval(() => (running ? 5_000 : 30_000), {
		callback: () => {
			if (storage.visible && !reload) reload = true;
		}
	});
	onDestroy(() => poll.pause());

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let quorumLost = $derived(
		data.clusterMode === 'clustered' &&
			!!data.details &&
			getQuorumStatus(data.details, nodes) === 'error'
	);
	let modifyBlocked = $derived(
		!canModify
			? 'Needs Sys.Modify on /'
			: quorumLost
				? 'The cluster has no quorum, so changes are off until enough voters are back'
				: ''
	);
	let selectedJobTarget = $derived(
		selectedJob ? targets.current.find((target) => target.id === selectedJob.targetId) : undefined
	);
	let runBlocked = $derived.by(() => {
		if (modifyBlocked || !selectedJob) return modifyBlocked;
		switch (selectedJob.lastStatus) {
			case 'running':
				return 'It’s already running';
			case 'runner_rebind_pending':
				return 'Its guest is moving to another node';
			case 'repair_required':
				return 'It needs repair because its guest moved';
		}
		return selectedJobTarget && !selectedJobTarget.enabled
			? `The target ${selectedJobTarget.name} is disabled`
			: '';
	});
	let restoreBlocked = $derived(
		runBlocked ||
			(selectedJob && !selectedJob.lastRunAt && !selectedJob.lastStatus
				? 'It hasn’t backed anything up yet'
				: '')
	);
	let deleteBlocked = $derived(
		modifyBlocked ||
			(selectedJob?.lastStatus === 'running' ? 'Wait for the running backup to finish' : '')
	);
	let oobRestoreBlocked = $derived(
		modifyBlocked ||
			(targets.current.some((target) => target.enabled)
				? ''
				: 'Add or enable a backup target first')
	);

	let nodeNameById = $derived.by(() => {
		const out: Record<string, string> = {};
		for (const node of nodes) {
			out[node.nodeUUID] = node.hostname;
		}
		return out;
	});

	let targetNameById = $derived.by(() => {
		const out: Record<number, string> = {};
		for (const target of targets.current) {
			out[target.id] = target.name;
		}
		return out;
	});

	const jobColumns: Column[] = [
		{ field: 'id', title: 'ID', visible: false },
		{
			field: 'status',
			title: 'Status',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as { enabled: boolean; lastStatus: string };
				const enabled = row.enabled;
				const lastStatus = row.lastStatus;
				const icons = [];

				if (!enabled) {
					icons.push(renderWithIcon('mdi:close-circle', 'Disabled', 'text-red-500'));
				} else {
					icons.push(renderWithIcon('mdi:check-circle', 'Enabled', 'text-green-500'));
				}

				if (lastStatus === 'success') {
					icons.push(renderWithIcon('mdi:check-circle', 'Success', 'text-green-500'));
				} else if (lastStatus === 'failed') {
					icons.push(renderWithIcon('mdi:close-circle', 'Failed', 'text-red-500'));
				} else if (lastStatus === 'running') {
					icons.push(renderWithIcon('mdi:progress-clock', 'Running', 'text-yellow-500'));
				} else if (lastStatus === 'runner_rebind_pending') {
					icons.push(
						renderWithIcon('mdi:server-network', 'Runner rebind pending', 'text-amber-500')
					);
				} else if (lastStatus === 'repair_required') {
					icons.push(renderWithIcon('mdi:wrench-clock', 'Repair required', 'text-red-500'));
				} else if (lastStatus === 'blocked') {
					icons.push(renderWithIcon('mdi:cancel', 'Blocked', 'text-amber-500'));
				} else if (lastStatus) {
					icons.push(renderWithIcon('mdi:help-circle-outline', escapeHTML(lastStatus), ''));
				}

				return `<div class="flex flex-col gap-1">${icons.join(' ')}</div>`;
			}
		},
		{ field: 'name', title: 'Name' },
		{
			field: 'sourceDataset',
			title: 'Source',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as {
					mode?: 'dataset' | 'jail' | 'vm' | 'container';
					sourceGuestId?: number;
					encrypted?: boolean;
				};
				const value = escapeHTML(String(cell.getValue() || ''));
				const lockIcon = row.encrypted
					? renderWithIcon('mdi:lock', '', 'text-green-500', 'Encrypted')
					: '';
				const guestLabel = (idPrefix: 'CT' | 'RID') => {
					const guestId = row.sourceGuestId || 0;
					if (guestId <= 0) return value || '-';
					return value && value !== String(guestId)
						? `${value} (${idPrefix} ${guestId})`
						: `${idPrefix} ${guestId}`;
				};

				if (row.mode === 'jail') {
					return `${lockIcon} ${renderWithIcon('hugeicons:prison', guestLabel('CT'))}`;
				}

				if (row.mode === 'vm') {
					return `${lockIcon} ${renderWithIcon('material-symbols:monitor-outline', guestLabel('RID'))}`;
				}

				if (row.mode === 'container') {
					const name =
						value && value !== String(row.sourceGuestId || 0)
							? value
							: `OCID ${row.sourceGuestId || '-'}`;
					return `${lockIcon} ${renderWithIcon('lucide:container', name)}`;
				}

				if (row.mode === 'dataset') {
					return `${lockIcon} ${renderWithIcon('material-symbols:files', value || '-')}`;
				}

				return `${lockIcon} ${value || '-'}`;
			}
		},
		{
			field: 'target',
			title: 'Target',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as { runnerNodeId?: string; targetId?: number };
				const nodeId = row.runnerNodeId || '';
				const targetId = row.targetId || 0;
				const nodeName = nodeNameById[nodeId] || nodeId || '-';
				const targetName = targetNameById[targetId] || String(targetId);
				return `${escapeHTML(nodeName)} → ${escapeHTML(targetName)}`;
			}
		},
		{
			field: 'destSuffix',
			title: 'Dest Suffix',
			formatter: (cell: CellComponent) => escapeHTML(String(cell.getValue() || '')) || '-',
			visible: false
		},
		{
			field: 'pruneKeepLast',
			title: 'Prune',
			formatter: (cell: CellComponent) => {
				const row = cell.getRow().getData() as {
					pruneTarget?: boolean;
					pruneKeepGenerations?: number;
				};
				const value = Number(cell.getValue() || 0);
				const generations = Number(row.pruneKeepGenerations || 0);
				const snapshots = value > 0 ? `Keep ${value}` : 'Off';
				return row.pruneTarget && generations > 0
					? `${snapshots} · ${generations} archived`
					: snapshots;
			}
		},
		{
			field: 'cronExpr',
			title: 'Schedule',
			formatter: (cell: CellComponent) => cronToHuman(String(cell.getValue() || ''))
		},
		{
			field: 'lastRunAt',
			title: 'Last Run',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				return value ? convertDbTime(value) : '-';
			}
		}
	];

	let tableData = $derived({
		rows: jobs.current.map((job) => {
			const primaryDataset =
				job.mode === 'jail'
					? job.jailRootDataset || job.sourceDataset || ''
					: job.sourceDataset || job.jailRootDataset || '';
			const parsedSource = parseGuestFromDatasetPath(primaryDataset);
			const sourceLabel =
				job.friendlySrc ||
				(parsedSource.id > 0 ? String(parsedSource.id) : primaryDataset || job.sourceDataset || '');

			return {
				sourceGuestId: parsedSource.id,
				id: job.id,
				status: job.id,
				target: job.id,
				name: job.name,
				targetId: job.targetId,
				runnerNodeId: job.runnerNodeId || '',
				mode: job.mode,
				sourceDataset: sourceLabel,
				destSuffix: job.destSuffix || '',
				pruneKeepLast: job.pruneKeepLast || 0,
				pruneTarget: job.pruneTarget || false,
				pruneKeepGenerations: job.pruneKeepGenerations || 0,
				cronExpr: job.cronExpr,
				enabled: job.enabled,
				encrypted: job.encrypted || false,
				lastRunAt: job.lastRunAt,
				lastStatus: job.lastStatus || '',
				lastError: job.lastError || ''
			};
		}),
		columns: jobColumns
	});

	function openCreateJob() {
		if (!mutationsAvailable || modifyBlocked) return;
		jobModal.edit = false;
		jobModal.open = true;
		activeRows = [];
	}

	function openEditJob() {
		if (!mutationsAvailable || modifyBlocked || !selectedJobId) return;
		jobModal.edit = true;
		jobModal.open = true;
	}

	function openRestoreModal() {
		if (!mutationsAvailable || restoreBlocked || !selectedJobId) return;
		restoreModalOpen = true;
	}

	function openErrorModal() {
		if (!selectedJob) return;
		const error = selectedJob.lastError.trim();
		if (!error) return;

		errorModal.title = `${selectedJob.name} Error`;
		errorModal.value = error;
		errorModal.open = true;
	}

	async function removeJob() {
		if (!mutationsAvailable || deleteBlocked || !selectedJobId) return;
		const response = await deleteBackupJob(selectedJobId);
		if (response.status === 'success') {
			toast.success('Backup job deleted', { position: 'bottom-center' });
			reload = true;
			deleteModalOpen = false;
			activeRows = [];
			return;
		}

		handleAPIError(response);
		toast.error(jobError(response, 'Failed to delete job'), { position: 'bottom-center' });
	}

	async function triggerJob() {
		if (!mutationsAvailable || runBlocked || !selectedJobId) return;
		const response = await runBackupJob(selectedJobId);
		if (response.status === 'success') {
			toast.success('Backup job started', { position: 'bottom-center' });
			reload = true;
			return;
		}

		handleAPIError(response);
		toast.error(jobError(response, 'Failed to run job'), { position: 'bottom-center' });
	}
</script>

<svelte:head>
	{#if !guestScope}<title>Jobs · Data Center</title>{/if}
</svelte:head>

{#snippet button(type: string)}
	{#if activeRows.length === 1}
		{#if type === 'edit'}
			<Button
				onclick={openEditJob}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!mutationsAvailable || !!modifyBlocked}
				title={modifyBlocked}
			>
				<SpanWithIcon icon="icon-[mdi--note-edit]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{/if}

		{#if type === 'delete'}
			<Button
				onclick={() => (deleteModalOpen = true)}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!mutationsAvailable || !!deleteBlocked}
				title={deleteBlocked}
			>
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-2" title="Delete" />
			</Button>
		{/if}

		{#if type === 'run'}
			<Button
				onclick={triggerJob}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!mutationsAvailable || !!runBlocked}
				title={runBlocked}
			>
				<SpanWithIcon icon="icon-[mdi--play]" size="h-4 w-4" gap="gap-2" title="Run Now" />
			</Button>
		{/if}

		{#if type === 'restore'}
			<Button
				onclick={openRestoreModal}
				size="sm"
				variant="outline"
				class="h-6.5 disabled:pointer-events-auto!"
				disabled={!mutationsAvailable || !!restoreBlocked}
				title={restoreBlocked}
			>
				<SpanWithIcon
					icon="icon-[mdi--backup-restore]"
					size="h-4 w-4"
					gap="gap-2"
					title="Restore"
				/>
			</Button>
		{/if}

		{#if type === 'error' && canViewError}
			<Button onclick={openErrorModal} size="sm" variant="outline" class="h-6.5">
				<SpanWithIcon
					icon="icon-[mdi--alert-circle-outline]"
					size="h-4 w-4"
					gap="gap-2"
					title="View Error"
				/>
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full w-full flex-col">
	{#if unavailableSources.length > 0}
		<div class="border-b border-destructive/40 bg-destructive/10 px-3 py-2 text-sm">
			<p class="font-medium text-destructive">Backup job data is unavailable</p>
			<p class="text-muted-foreground">
				Could not load {unavailableSources.join(', ')}. Changes are disabled until the page is
				refreshed successfully.
			</p>
		</div>
	{/if}

	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button
			onclick={openCreateJob}
			size="sm"
			class="h-6 disabled:pointer-events-auto!"
			disabled={!mutationsAvailable ||
				!!modifyBlocked ||
				targets.current.length === 0 ||
				nodes.length === 0}
			title={modifyBlocked}
		>
			<div class="flex items-center">
				<span class="icon-[gg--add] mr-1 h-4 w-4"></span>
				<span>New</span>
			</div>
		</Button>

		{@render button('edit')}
		{@render button('delete')}
		{@render button('run')}
		{@render button('restore')}
		{@render button('error')}

		{#if !guestScope}
			<Button
				onclick={() => (restoreTargetModalOpen = true)}
				size="sm"
				variant="outline"
				class="ml-auto h-6 disabled:pointer-events-auto!"
				disabled={!mutationsAvailable || !!oobRestoreBlocked}
				title={oobRestoreBlocked}
			>
				<div class="flex items-center">
					<span class="icon-[mdi--database-sync-outline] mr-1 h-4 w-4"></span>
					<span>OOB Restore</span>
				</div>
			</Button>
		{/if}
	</div>

	<div class="flex h-full flex-col overflow-hidden">
		<TreeTable
			data={tableData}
			name="backup-jobs-tt"
			bind:query
			bind:parentActiveRow={activeRows}
			multipleSelect={false}
			dataTree={false}
		/>
	</div>
</div>

<Form
	bind:open={jobModal.open}
	edit={jobModal.edit}
	bind:reload
	{selectedJob}
	targets={targets.current}
	{nodes}
	details={data.details}
	localNodeId={data.localNodeId}
	{standaloneMode}
	{guestScope}
/>

<Restore bind:open={restoreModalOpen} bind:reload {selectedJob} {nodes} />
<OOBRestore
	bind:open={restoreTargetModalOpen}
	bind:reload
	targets={targets.current}
	jobs={jobs.current}
	{nodes}
/>

<AlertDialog
	open={deleteModalOpen}
	names={{ parent: 'job', element: selectedJob?.name || '' }}
	customTitle="This removes only the job configuration and schedule. Existing backup snapshots on the source and backup target are preserved and will no longer be managed by this job."
	actions={{
		onConfirm: removeJob,
		onCancel: () => {
			deleteModalOpen = false;
		}
	}}
/>

<ValueViewer bind:open={errorModal.open} title={errorModal.title} value={errorModal.value} />
