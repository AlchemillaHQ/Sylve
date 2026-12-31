<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		getTargetRunningJobIds,
		listBackupJobSnapshots,
		restoreBackupJob
	} from '$lib/api/cluster/backups';
	import { getContainerBackupSources } from '$lib/api/container/snapshots';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { BackupJob, SnapshotInfo } from '$lib/types/cluster/backups';
	import { isAPIResponse } from '$lib/utils/http';
	import { snapshotGenerationKey } from '$lib/utils/zfs';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import Points from '../Points.svelte';
	import { pointDate, technicalDetail } from '../shared';
	import { guestId, jobError, sourceText } from './jobs.svelte';

	let {
		job,
		runner,
		host = '',
		target,
		onClose,
		onDone
	}: {
		job: BackupJob;
		runner: string;
		host?: string;
		target: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => job);
	const source = sourceText(original);
	let members = $state(0);
	let what = $derived(
		original.mode === 'dataset'
			? source.id
			: original.mode === 'container' && members > 1
				? `Stack ${source.name || source.id}`
				: `${source.kind} ${source.name || source.id}`
	);

	if (original.mode === 'container') {
		void getContainerBackupSources(guestId(original), {
			hostname: untrack(() => host) || undefined
		})
			.then((result) => {
				if (!closed && !isAPIResponse(result)) members = result.members.length;
			})
			.catch(() => {});
	}

	let points = $state.raw<SnapshotInfo[]>([]);
	let loading = $state(true);
	let loadError = $state('');
	let running = $state(false);
	let runningUnknown = $state(false);
	let cursor = $state('');
	let more = $state(false);
	let loadingMore = $state(false);
	let moreError = $state('');
	let picked = $state('');
	let passphrase = $state('');
	let remember = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let point = $derived(points.find((entry) => entry.name === picked));
	let encrypted = $derived(Boolean(point?.encrypted || original.encrypted));
	let blockedPoint = $derived(
		point?.legacy && original.mode === 'vm'
			? 'This backup point is too old to restore a VM safely: it can’t prove every disk is complete.'
			: point?.legacy && original.mode === 'container'
				? 'This backup point can’t be restored: it has no record of what it holds.'
				: ''
	);

	function pickLatest(list: SnapshotInfo[]) {
		picked = list[list.length - 1]?.name ?? '';
	}

	async function load() {
		loading = true;
		loadError = '';
		running = false;
		runningUnknown = false;
		try {
			const [result, active] = await Promise.all([
				listBackupJobSnapshots(original.id),
				getTargetRunningJobIds(original.targetId).catch(() => null)
			]);
			if (closed) return;
			runningUnknown = active === null;
			running = !!active?.includes(original.id);
			if (result.error) {
				loadError = result.error;
				return;
			}
			points = result.page.items;
			cursor = result.page.nextCursor;
			more = result.page.hasMore && cursor !== '';
			pickLatest(points);
		} catch {
			if (!closed) loadError = 'The backup points couldn’t be loaded';
		} finally {
			if (!closed) loading = false;
		}
	}

	async function loadOlder() {
		if (!more || loadingMore) return;
		loadingMore = true;
		moreError = '';
		try {
			const result = await listBackupJobSnapshots(original.id, cursor);
			if (closed) return;
			if (result.error) {
				moreError = result.error;
				return;
			}
			const known = new Set(points.map((entry) => entry.name));
			const empty = points.length === 0;
			points = [...result.page.items.filter((entry) => !known.has(entry.name)), ...points];
			cursor = result.page.nextCursor;
			more = result.page.hasMore && cursor !== '';
			if (empty) pickLatest(points);
		} catch {
			if (!closed) moreError = 'Older points couldn’t be loaded';
		} finally {
			if (!closed) loadingMore = false;
		}
	}

	void load();

	async function submit() {
		if (saving || !point || blockedPoint || running || runningUnknown) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		const fallback = 'The restore couldn’t be started.';
		try {
			const response = await restoreBackupJob(
				original.id,
				point.name,
				encrypted ? passphrase : '',
				encrypted && Boolean(passphrase) && remember
			);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = jobError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`${original.name}: restore started. Its progress shows in Backups › Events.`, {
				position: 'bottom-center'
			});
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet note(tone: 'amber' | 'muted', icon: string, body: string)}
	<p
		class="flex items-start gap-2 rounded-md border px-3 py-2 text-sm {tone === 'amber'
			? 'border-amber-500/40 bg-amber-500/10'
			: 'bg-muted/40'}"
		role="note"
	>
		<span
			class="{icon} mt-0.5 size-4 shrink-0 {tone === 'amber'
				? 'text-amber-600 dark:text-amber-400'
				: 'text-muted-foreground'}"
			aria-hidden="true"
		></span>
		<span>{body}</span>
	</p>
{/snippet}

<EditDialog
	title="Restore {original.name}"
	icon="icon-[mdi--backup-restore]"
	description="Replace the source of this job with one of its backups."
	action="Restore"
	busy="Starting…"
	size="sm:max-w-xl"
	{saving}
	changed={Boolean(point) && !blockedPoint && !running && !runningUnknown && !loading}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if loading}
		<div class="space-y-2" role="status">
			<span class="sr-only">Loading the backup points</span>
			{#each [0, 1, 2, 3] as row (row)}
				<span class="bg-muted block h-11 animate-pulse rounded-md" aria-hidden="true"></span>
			{/each}
		</div>
	{:else if loadError}
		<div
			class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2.5 text-sm"
			role="alert"
		>
			<span class="text-destructive min-w-0 flex-1 break-words">{loadError}</span>
			<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
		</div>
	{:else if running}
		<div
			class="flex flex-wrap items-center gap-3 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2.5 text-sm"
			role="status"
		>
			<span class="min-w-0 flex-1">
				A backup of {original.name} is running. You can restore once it finishes.
			</span>
			<Button variant="outline" size="sm" onclick={() => void load()}>Check Again</Button>
		</div>
	{:else if points.length === 0 && !more}
		{@render note(
			'muted',
			'icon-[lucide--info]',
			`There are no backups of ${original.name} on ${target} yet. Run the job first.`
		)}
	{:else}
		{#if runningUnknown}
			<div
				class="flex flex-wrap items-center gap-3 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2.5 text-sm"
				role="status"
			>
				<span class="min-w-0 flex-1">
					Sylve couldn’t check for running backups, so restoring is off until it can.
				</span>
				<Button variant="outline" size="sm" onclick={() => void load()}>Check Again</Button>
			</div>
		{/if}
		<Points
			{id}
			{points}
			value={picked}
			{more}
			{loadingMore}
			{moreError}
			disabled={saving}
			onPick={(name) => (picked = name)}
			onLoadOlder={() => void loadOlder()}
		/>

		{#if encrypted}
			<div class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,13rem)] sm:items-end">
				<FieldBlock
					id="{id}-passphrase"
					label="Encryption Passphrase"
					help="Only needed if no key on {runner} can unlock this backup already."
				>
					<Input
						id="{id}-passphrase"
						type="password"
						value={passphrase}
						placeholder="Optional"
						autocomplete="new-password"
						disabled={saving}
						oninput={(event) => (passphrase = event.currentTarget.value)}
					/>
				</FieldBlock>
				<Toggle
					id="{id}-remember"
					label="Remember It"
					help="Keep the passphrase in the cluster’s key store so later restores unlock on their own. Otherwise it’s used for this restore only."
					checked={remember && Boolean(passphrase)}
					disabled={saving}
					blocked={passphrase ? '' : 'Type a passphrase first'}
					onChange={(value) => (remember = value)}
				/>
			</div>
		{/if}

		{#if point}
			<div
				class="space-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2.5 text-sm"
				role="note"
			>
				<p class="flex items-center gap-2 font-medium">
					<span
						class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					{what} on {runner} is replaced
				</p>
				<ul class="text-muted-foreground list-disc space-y-1 pl-5">
					{#if original.mode === 'container'}
						<li>
							{members > 2
								? `All ${members} containers are`
								: members === 2
									? 'Both containers are'
									: 'It’s'} stopped, their volumes and settings go back to how they were on {pointDate(
								point
							)}, and the ones that were running are started again.
						</li>
						<li>
							Snapshots taken after it are deleted. The backups on {target} stay as they are.
						</li>
						<li>
							Folders on the host and datasets the backup left out aren’t changed; they must still
							exist.
						</li>
					{:else}
						<li>It goes back to how it was on {pointDate(point)}.</li>
						{#if original.mode === 'jail' || original.mode === 'vm'}
							<li>If it’s running, it’s stopped for the restore and started again afterwards.</li>
						{/if}
						<li>Its local snapshots are deleted. The backups on {target} stay as they are.</li>
					{/if}
					{#if point.childCount > 0 && original.mode !== 'container'}
						<li>
							{original.recursive
								? `Its ${point.childCount} child datasets are restored too.`
								: `Its ${point.childCount} child datasets aren’t restored, because the job doesn’t include child datasets.`}
						</li>
					{/if}
					{#if point.legacy && original.mode !== 'vm' && original.mode !== 'container'}
						<li>
							This point is in an older format that didn’t record child datasets. Make sure the
							job’s Include Child Datasets matches how it was taken.
						</li>
					{/if}
					{#if snapshotGenerationKey(point) !== 'active'}
						<li>It comes from an archived chain, which the job’s retention doesn’t count.</li>
					{/if}
				</ul>
			</div>
			{#if blockedPoint}
				{@render note('amber', 'icon-[lucide--ban]', blockedPoint)}
			{/if}
		{/if}
	{/if}
</EditDialog>
