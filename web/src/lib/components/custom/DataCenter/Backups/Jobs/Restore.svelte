<script lang="ts">
	import { getDetails } from '$lib/api/cluster/cluster';
	import {
		getTargetRunningJobIds,
		listBackupJobSnapshots,
		restoreBackupJob
	} from '$lib/api/cluster/backups';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import { restoreError } from '$lib/components/zen/Datacenter/Backups/restore';
	import type { ClusterDetails, ClusterNode } from '$lib/types/cluster/cluster';
	import type { BackupJob, SnapshotInfo } from '$lib/types/cluster/backups';
	import { parseGuestFromDatasetPath } from '$lib/utils/backup-jobs-page-state';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { handleAPIError, isAPIResponse } from '$lib/utils/http';
	import {
		buildGenerationAliasMap,
		buildGenerationOptions,
		filterSnapshotsByGeneration,
		formatRestoreSnapshotDate,
		generationLabelFromKey,
		snapshotGenerationKey,
		snapshotGenerationTag,
		snapshotLineageLabel,
		snapshotLineageMarker
	} from '$lib/utils/zfs';
	import { watch } from 'runed';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		selectedJob: BackupJob | null;
		nodes: ClusterNode[];
		reload: boolean;
	}

	let { open = $bindable(), selectedJob, nodes, reload = $bindable() }: Props = $props();

	let loading = $state(false);
	let restoring = $state(false);
	let jobRunning = $state(false);
	let runningUnknown = $state(false);
	let snapshots = $state<SnapshotInfo[]>([]);
	let selectedGeneration = $state('');
	let selectedSnapshot = $state('');
	let encryptionKey = $state('');
	let rememberEncryptionKey = $state(false);
	let error = $state('');
	let olderSnapshotsError = $state('');
	let nextSnapshotCursor = $state('');
	let hasMoreSnapshots = $state(false);
	let loadingOlderSnapshots = $state(false);
	let snapshotLoadRevision = 0;
	let clusterDetails = $state<ClusterDetails | null>(null);

	let nodeNameById = $derived.by(() => {
		const out: Record<string, string> = {};
		for (const node of nodes) {
			out[node.nodeUUID] = node.hostname;
		}
		return out;
	});

	function snapshotLineageIcon(snapshot: SnapshotInfo): {
		icon: string;
		className: string;
		title: string;
	} {
		const marker = snapshotLineageMarker(snapshot);
		if (marker === 'CURR') {
			return {
				icon: 'icon-[mdi--check-circle-outline]',
				className: 'text-green-600',
				title: 'Current lineage'
			};
		}
		if (marker === 'INT') {
			return {
				icon: 'icon-[mdi--archive-outline]',
				className: 'text-orange-600',
				title: 'System-preserved lineage'
			};
		}
		return {
			icon: 'icon-[mdi--source-branch]',
			className: 'text-blue-600',
			title: 'Out-of-band lineage'
		};
	}

	function nodeLabelByID(nodeId: string): string {
		return nodeNameById[nodeId] || nodeId;
	}

	async function loadClusterDetails(): Promise<ClusterDetails | null> {
		try {
			const details = await getDetails();
			if (isAPIResponse(details)) {
				return null;
			}

			clusterDetails = details;
			return details;
		} catch (e: unknown) {
			toast.warning(
				(e as { message?: string })?.message ||
					'Could not load advisory placement data; the server will verify before restoring.',
				{ position: 'bottom-center' }
			);
			return null;
		}
	}

	function warnGuestIDPlacementForRestore(
		guestID: number,
		restoreNodeID: string,
		kind: 'jail' | 'vm' | 'container',
		details: ClusterDetails | null
	): void {
		if (guestID <= 0) return;
		if (!details) return;

		const registeredOn = details.nodes.filter((node) => (node.guestIDs || []).includes(guestID));
		if (registeredOn.length === 0) return;

		const conflicts = registeredOn.filter((node) => node.id !== restoreNodeID);
		if (conflicts.length === 0 && registeredOn.length === 1) {
			return;
		}

		const conflictLabels =
			conflicts.length > 0
				? conflicts.map((node) => nodeLabelByID(node.id)).join(', ')
				: registeredOn.map((node) => nodeLabelByID(node.id)).join(', ');

		const guestLabel = kind === 'vm' ? 'VM' : kind === 'container' ? 'Container' : 'Jail';
		toast.warning(
			`Health data also reports ${guestLabel} ${guestID} on ${conflictLabels}. The server will verify live placement before restoring.`,
			{ position: 'bottom-center' }
		);
	}

	function prependUniqueSnapshots(older: SnapshotInfo[], current: SnapshotInfo[]): SnapshotInfo[] {
		const seen = new Set(current.map((item) => item.name));
		return [...older.filter((item) => !seen.has(item.name)), ...current];
	}

	async function loadSnapshots() {
		if (!selectedJob) return;
		const job = selectedJob;
		const revision = ++snapshotLoadRevision;

		loading = true;
		jobRunning = false;
		runningUnknown = false;
		snapshots = [];
		selectedGeneration = '';
		selectedSnapshot = '';
		encryptionKey = '';
		rememberEncryptionKey = false;
		error = '';
		olderSnapshotsError = '';
		nextSnapshotCursor = '';
		hasMoreSnapshots = false;
		loadingOlderSnapshots = false;
		restoring = false;
		clusterDetails = null;

		try {
			const [snapshotResult, runningJobIds] = await Promise.all([
				listBackupJobSnapshots(job.id),
				getTargetRunningJobIds(job.targetId).catch(() => null)
			]);
			if (revision !== snapshotLoadRevision) return;
			runningUnknown = runningJobIds === null;
			if (snapshotResult.error) {
				error = snapshotResult.error;
				return;
			}

			const page = snapshotResult.page;
			const items = page.items;
			jobRunning = !!runningJobIds?.includes(job.id);
			if (!jobRunning) {
				nextSnapshotCursor = page.nextCursor;
				hasMoreSnapshots = page.hasMore && page.nextCursor !== '';
				snapshots = items;
				if (items.length > 0) {
					const latest = items[items.length - 1];
					selectedGeneration = snapshotGenerationKey(latest);
					selectedSnapshot = latest.name;
				}
			}
		} catch (e: unknown) {
			if (revision === snapshotLoadRevision) {
				error = (e as { message?: string })?.message || 'Failed to load snapshots';
			}
		} finally {
			if (revision === snapshotLoadRevision) loading = false;
		}
	}

	async function loadOlderSnapshots() {
		if (!selectedJob || !hasMoreSnapshots || !nextSnapshotCursor || loadingOlderSnapshots) return;
		const jobId = selectedJob.id;
		const cursor = nextSnapshotCursor;
		const revision = snapshotLoadRevision;
		loadingOlderSnapshots = true;
		olderSnapshotsError = '';

		try {
			const result = await listBackupJobSnapshots(jobId, cursor);
			if (revision !== snapshotLoadRevision) return;
			if (result.error) {
				olderSnapshotsError = result.error;
				return;
			}
			const hadSnapshots = snapshots.length > 0;
			snapshots = prependUniqueSnapshots(result.page.items, snapshots);
			if (!hadSnapshots && result.page.items.length > 0) {
				const latest = result.page.items[result.page.items.length - 1];
				selectedGeneration = snapshotGenerationKey(latest);
				selectedSnapshot = latest.name;
			}
			nextSnapshotCursor = result.page.nextCursor;
			hasMoreSnapshots = result.page.hasMore && result.page.nextCursor !== '';
		} catch (e: unknown) {
			if (revision === snapshotLoadRevision) {
				olderSnapshotsError =
					(e as { message?: string })?.message || 'Failed to load older snapshots';
			}
		} finally {
			if (revision === snapshotLoadRevision) loadingOlderSnapshots = false;
		}
	}

	function onGenerationChange() {
		const visible = filterSnapshotsByGeneration(snapshots, selectedGeneration);
		if (visible.length === 0) {
			selectedSnapshot = '';
			return;
		}

		const selectedStillVisible = visible.some((snapshot) => snapshot.name === selectedSnapshot);
		if (selectedStillVisible) return;

		const latest = visible[visible.length - 1];
		selectedSnapshot = latest.name;
	}

	async function triggerRestore() {
		if (!selectedJob || !selectedSnapshot) return;
		restoring = true;

		try {
			if (selectedJob.mode !== 'dataset') {
				const primaryDataset =
					selectedJob.mode === 'jail'
						? selectedJob.jailRootDataset || selectedJob.sourceDataset || ''
						: selectedJob.sourceDataset || selectedJob.jailRootDataset || '';
				const parsedGuest = parseGuestFromDatasetPath(primaryDataset);
				const guestID = parsedGuest.id;

				if (guestID > 0) {
					const details = clusterDetails || (await loadClusterDetails());
					const restoreNodeID =
						(selectedJob.runnerNodeId || '').trim() ||
						(details?.leaderId || '').trim() ||
						(details?.nodeId || '').trim();

					if (parsedGuest.kind !== 'dataset') {
						warnGuestIDPlacementForRestore(guestID, restoreNodeID, parsedGuest.kind, details);
					}
				}
			}

			const response = await restoreBackupJob(
				selectedJob.id,
				selectedSnapshot,
				encryptionKey,
				rememberEncryptionKey
			);
			if (response.status === 'success') {
				toast.success('Restore job started - check events for progress', {
					position: 'bottom-center'
				});
				open = false;
				reload = true;
				return;
			}
			handleAPIError(response);
			toast.error(restoreError(response, 'Failed to start restore'), {
				position: 'bottom-center'
			});
		} catch (e: unknown) {
			toast.error((e as { message?: string })?.message || 'Failed to start restore', {
				position: 'bottom-center'
			});
		} finally {
			restoring = false;
		}
	}

	let generationAliasByTag = $derived.by(() => buildGenerationAliasMap(snapshots));
	let generationOptions = $derived.by(() =>
		buildGenerationOptions(snapshots, generationAliasByTag, hasMoreSnapshots)
	);
	let visibleSnapshots = $derived.by(() =>
		filterSnapshotsByGeneration(snapshots, selectedGeneration)
	);

	let selectedSnapshotDate = $derived.by(() => {
		if (!selectedSnapshot) return '';
		const selected = snapshots.find((snapshot) => snapshot.name === selectedSnapshot);
		if (!selected) return '';
		return formatRestoreSnapshotDate(selected);
	});

	let selectedSnapshotInfo = $derived.by(
		() => snapshots.find((snapshot) => snapshot.name === selectedSnapshot) || null
	);
	let legacyVMRestoreBlocked = $derived(
		(selectedJob?.mode === 'vm' || selectedJob?.mode === 'container') &&
			!!selectedSnapshotInfo?.legacy
	);

	let hasOutOfBandSnapshots = $derived.by(() =>
		snapshots.some(
			(snapshot) => !!snapshot.outOfBand || (snapshot.lineage || 'active') !== 'active'
		)
	);

	watch([() => open, () => selectedJob?.id || 0], ([isOpen]) => {
		if (!isOpen) {
			snapshotLoadRevision++;
			return;
		}
		void loadSnapshots();
	});
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="w-full max-w-xl! overflow-hidden p-6" showCloseButton={true}>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[mdi--backup-restore]"
					size="h-5 w-5"
					gap="gap-2"
					title="Restore from Backup"
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="grid gap-4 py-0">
			{#if jobRunning}
				<div
					class="rounded-md border border-yellow-500/30 bg-yellow-500/10 p-4 text-center text-sm text-yellow-700 dark:text-yellow-400"
				>
					A backup is currently in progress. Restore is unavailable until it completes.
				</div>
			{:else if loading}
				<div class="flex items-center justify-center py-8">
					<span class="icon-[mdi--loading] h-6 w-6 animate-spin text-muted-foreground"></span>
					<span class="ml-2 text-muted-foreground">Loading snapshots from remote target...</span>
				</div>
			{:else if error}
				<div class="rounded-md border border-red-500/30 bg-red-500/10 p-4 text-sm text-red-500">
					<SpanWithIcon
						icon="icon-[mdi--alert-circle-outline]"
						size="h-4 w-4"
						gap="gap-1"
						title="Failed to load snapshots"
					/>
					<p class="mt-1">{error}</p>
				</div>
			{:else if snapshots.length === 0 && !hasMoreSnapshots}
				<div class="rounded-md bg-muted p-4 text-center text-sm text-muted-foreground">
					No snapshots found on the backup target. Run a backup first.
				</div>
			{:else}
				{#if runningUnknown}
					<div
						class="flex items-center gap-3 rounded-md border border-yellow-500/30 bg-yellow-500/10 px-3 py-2 text-sm text-yellow-700 dark:text-yellow-400"
					>
						<span class="icon-[mdi--alert] h-4 w-4 shrink-0"></span>
						<span class="min-w-0 flex-1">
							Sylve couldn’t check whether a backup is running. Restore is off until it can.
						</span>
						<Button
							size="sm"
							variant="outline"
							class="h-7 shrink-0"
							onclick={() => void loadSnapshots()}
						>
							Retry
						</Button>
					</div>
				{/if}

				<SimpleSelect
					label="Generation"
					placeholder="Select generation"
					options={generationOptions}
					bind:value={selectedGeneration}
					onChange={onGenerationChange}
					disabled={generationOptions.length === 0}
				/>

				{#if hasOutOfBandSnapshots}
					<div
						class="rounded-md border border-blue-500/30 bg-blue-500/10 p-3 text-sm text-blue-700"
					>
						Some backups are from out-of-band lineages. Regular prune count applies to the current
						lineage only.
					</div>
				{/if}

				<div class="flex max-h-72 flex-col overflow-hidden rounded-md border">
					{#if visibleSnapshots.length === 0}
						<div class="bg-muted p-4 text-center text-sm text-muted-foreground">
							No snapshots found in the selected generation.
						</div>
					{:else}
						<div class="min-h-0 overflow-auto">
							<table class="w-full text-sm">
								<thead class="sticky top-0 z-10 bg-muted">
									<tr>
										<th class="w-8 p-2"></th>
										<th class="p-2 text-left font-medium">Backup Date</th>
										<th class="p-2 text-right font-medium">Used</th>
										<th class="p-2 text-right font-medium">Refer</th>
									</tr>
								</thead>
								<tbody>
									{#each [...visibleSnapshots].reverse() as snapshot (snapshot.name)}
										{@const generation = snapshotGenerationTag(snapshot)}
										{@const generationAlias = generationLabelFromKey(
											generation,
											generationAliasByTag
										)}
										<tr
											class="cursor-pointer border-t transition-colors hover:bg-accent {selectedSnapshot ===
											snapshot.name
												? 'bg-accent'
												: ''}"
											onclick={() => (selectedSnapshot = snapshot.name)}
											title={snapshot.name}
										>
											<td class="p-2 text-center">
												{#if selectedSnapshot === snapshot.name}
													<span class="icon-[mdi--radiobox-marked] h-4 w-4 text-primary"></span>
												{:else}
													<span class="icon-[mdi--radiobox-blank] h-4 w-4 text-muted-foreground"
													></span>
												{/if}
											</td>
											<td class="p-2 text-xs text-muted-foreground"
												><span class="inline-flex items-center gap-1">
													{#if snapshotLineageMarker(snapshot) !== 'CURR'}
														{@const lineageIcon = snapshotLineageIcon(snapshot)}
														<span
															class={`${lineageIcon.icon} h-3.5 w-3.5 ${lineageIcon.className}`}
															title={`${snapshotLineageLabel(snapshot)} (${snapshotLineageMarker(snapshot)})`}
														></span>
													{/if}
													<span>{formatRestoreSnapshotDate(snapshot)}</span>
													{#if snapshotLineageMarker(snapshot) !== 'CURR' && generation && generation !== 'active'}
														<code class="rounded bg-background px-1 text-[10px] text-foreground"
															>{generationAlias}</code
														>
													{/if}
												</span></td
											>
											<td class="p-2 text-right text-xs text-muted-foreground"
												>{formatBytesBinary(snapshot.used)}</td
											>
											<td class="p-2 text-right text-xs text-muted-foreground"
												>{formatBytesBinary(snapshot.refer)}</td
											>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}

					{#if hasMoreSnapshots || loadingOlderSnapshots || olderSnapshotsError}
						<div
							class="flex min-h-8 shrink-0 items-center justify-between gap-3 border-t bg-muted/40 pl-2 text-xs"
						>
							<div class="min-w-0 flex-1 text-muted-foreground" aria-live="polite">
								{#if olderSnapshotsError}
									<span class="block truncate text-red-500" title={olderSnapshotsError}
										>{olderSnapshotsError}</span
									>
								{:else}
									<span
										>{snapshots.length} {snapshots.length === 1 ? 'backup' : 'backups'} loaded</span
									>
								{/if}
							</div>
							{#if hasMoreSnapshots}
								<Button
									type="button"
									variant="ghost"
									size="sm"
									class="h-8 shrink-0 rounded-none rounded-r-md border-l border-border px-3 text-xs text-foreground"
									onclick={() => void loadOlderSnapshots()}
									disabled={loadingOlderSnapshots}
								>
									{#if loadingOlderSnapshots}
										<span class="icon-[mdi--loading] h-3.5 w-3.5 animate-spin"></span>
										<span>Loading</span>
									{:else if olderSnapshotsError}
										<span class="icon-[mdi--refresh] h-3.5 w-3.5"></span>
										<span>Retry</span>
									{:else}
										<span class="icon-[mdi--chevron-down] h-3.5 w-3.5"></span>
										<span>Load older</span>
									{/if}
								</Button>
							{/if}
						</div>
					{/if}
				</div>

				{#if selectedSnapshotInfo?.encrypted || selectedJob?.encrypted}
					<div class="space-y-1">
						<CustomValueInput
							label="Encryption Passphrase (Optional)"
							placeholder="Not needed if a key on this node already unlocks it"
							type="password"
							autocomplete="new-password"
							bind:value={encryptionKey}
							classes="space-y-1"
						/>
						<CustomCheckbox
							label="Remember Passphrase"
							title="A remembered passphrase is kept in the cluster key store so later restores unlock on their own. Otherwise it's used for this restore only."
							bind:checked={rememberEncryptionKey}
							disabled={!encryptionKey}
							classes="flex items-center gap-2 pt-2"
						/>
					</div>
				{/if}

				<div class="rounded-md border border-yellow-500/30 bg-yellow-500/10 p-3 text-sm">
					<div class="flex items-center gap-1 font-medium text-yellow-600 dark:text-yellow-400">
						<span class="icon-[mdi--alert] h-4 w-4 text-yellow-600 dark:text-yellow-400"></span>
						<span>Restore Warning</span>
					</div>
					<ul class="mt-2 list-inside list-disc space-y-1 text-muted-foreground">
						{#if selectedJob?.mode === 'container'}
							<li>
								The container, or its whole stack, is stopped; its volumes and settings are replaced
								with the selected restore point; the containers that were running are started again
							</li>
							<li>Snapshots taken after the restore point are permanently removed</li>
							<li>
								Folders on the host and datasets the backup left out are not changed and must still
								exist
							</li>
						{:else}
							<li>The current dataset is replaced in place with the selected restore point</li>
							{#if selectedJob?.mode === 'jail' || selectedJob?.mode === 'vm'}
								<li>
									A running {selectedJob.mode === 'vm' ? 'VM' : 'jail'} is stopped for the restore and
									started again afterwards
								</li>
							{/if}
							<li>All local snapshots of the replaced dataset are permanently removed</li>
						{/if}
						<li>
							Data from <code class="rounded bg-background px-1"
								>{selectedSnapshotDate || selectedSnapshot}</code
							> will be restored
						</li>
						{#if selectedSnapshotInfo && (selectedSnapshotInfo.outOfBand || selectedSnapshotInfo.lineage !== 'active')}
							<li>
								This snapshot is from <code class="rounded bg-background px-1"
									>{snapshotLineageLabel(selectedSnapshotInfo)}</code
								> and may not be counted by active-lineage prune.
							</li>
						{/if}
						{#if selectedSnapshotInfo?.legacy}
							<li>
								This is a legacy restore point created before manifest commits. Its complete dataset
								set cannot be cryptographically verified; legacy VM restore points are blocked.
							</li>
							{#if selectedJob?.mode !== 'vm' && selectedJob?.mode !== 'container'}
								<li>
									Legacy restore points do not record whether the backup was recursive. Before
									restoring, set "Recursive backup" to the value used when this restore point was
									created.
								</li>
							{/if}
						{/if}
						{#if selectedSnapshotInfo?.childCount && selectedJob?.mode !== 'container'}
							<li>
								{#if selectedJob?.recursive}
									{selectedSnapshotInfo.childCount} child dataset(s) on target will be restored recursively.
								{:else}
									{selectedSnapshotInfo.childCount} child dataset(s) on target. Only the selected dataset
									will be restored. Enable "Recursive backup" in the job config or use OOB Restore to
									recover children separately.
								{/if}
							</li>
						{/if}
						<li>No deletion on target, all snapshots remain available</li>
					</ul>
				</div>
			{/if}
		</div>

		<Dialog.Footer>
			<Button
				onclick={triggerRestore}
				disabled={!selectedSnapshot ||
					restoring ||
					loading ||
					jobRunning ||
					runningUnknown ||
					legacyVMRestoreBlocked}
				title={legacyVMRestoreBlocked
					? 'Legacy VM restore points cannot prove that every disk root is complete'
					: runningUnknown
						? 'Sylve couldn’t check whether a backup is running'
						: ''}
				variant="destructive"
			>
				{#if restoring}
					<div class="flex items-center gap-1">
						<span class="icon-[mdi--loading] h-4 w-4 animate-spin"></span>
						<span>Restoring</span>
					</div>
				{:else}
					<div class="flex items-center gap-1">
						<span class="icon-[mdi--backup-restore] h-4 w-4"></span>
						<span>Restore</span>
					</div>
				{/if}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
