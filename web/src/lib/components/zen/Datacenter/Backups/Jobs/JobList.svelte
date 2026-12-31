<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteBackupJob, runBackupJob, updateBackupJob } from '$lib/api/cluster/backups';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import type { BackupJob } from '$lib/types/cluster/backups';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Confirm from '../Confirm.svelte';
	import type { BackupData } from '../data.svelte';
	import Dot from '../Dot.svelte';
	import { errorText, failure, type Outcome } from '../shared';
	import Editor from './Editor.svelte';
	import Restore from './Restore.svelte';
	import {
		guestId,
		jobError,
		jobInput,
		lastRun,
		nextRun,
		nodeNameOf,
		retention,
		runnersOf,
		scheduleLabel,
		scopeNoun,
		sourceText,
		type GuestScope
	} from './jobs.svelte';

	let {
		data,
		localName,
		guest = null,
		creating = $bindable(false)
	}: {
		data: BackupData;
		localName: string;
		guest?: GuestScope | null;
		creating?: boolean;
	} = $props();

	type Dialog = { kind: 'edit' | 'delete' | 'restore' | 'move'; id: number };

	let jobs = $derived(
		guest
			? (data.jobs?.filter(
					(job) =>
						job.mode === guest.kind &&
						(guest.members?.length ? guest.members : [guest.id]).includes(guestId(job))
				) ?? null)
			: data.jobs
	);
	let targets = $derived(data.targets);
	let clustered = $derived(data.clustered);
	let dialog = $state<Dialog | null>(null);
	let now = $state(Date.now());

	const busy = new SvelteMap<number, string>();

	let block = $derived(
		data.canModify ? data.gate.reason : 'You don’t have permission to change backup jobs'
	);
	let runners = $derived(runnersOf(data, localName));
	let here = $derived(guest ? nodeName(guest.node) : '');
	let noun = $derived(guest ? scopeNoun(guest) : 'VM');
	const repairHint =
		'It was turned off when its guest moved. Check its error, then enable it again to repair it.';
	let current = $derived(dialog ? (jobs?.find((job) => job.id === dialog?.id) ?? null) : null);

	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(timer);
	});

	function nodeName(id: string): string {
		return nodeNameOf(data, localName, id);
	}

	function moved(job: BackupJob): boolean {
		return Boolean(
			guest?.node &&
			clustered &&
			job.runnerNodeId !== guest.node &&
			job.lastStatus !== 'runner_rebind_pending'
		);
	}

	function targetOf(job: BackupJob) {
		return targets?.find((target) => target.id === job.targetId);
	}

	function blocked(job: BackupJob, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(job.id)) return 'Wait until the current action on it finishes';
		return reasons.find(Boolean) ?? '';
	}

	function runBlock(job: BackupJob): string {
		const target = targetOf(job);
		return blocked(
			job,
			job.lastStatus === 'running' ? 'It’s running now' : '',
			job.lastStatus === 'runner_rebind_pending' ? 'Wait until it finishes moving' : '',
			moved(job) ? `Move it to ${here} first` : '',
			job.lastStatus === 'repair_required' ? repairHint : '',
			target && !target.enabled ? `Enable the target ${target.name} first` : ''
		);
	}

	function toggleBlock(job: BackupJob): string {
		const target = targetOf(job);
		return blocked(
			job,
			!job.enabled && target && !target.enabled ? `Enable the target ${target.name} first` : ''
		);
	}

	function restoreBlock(job: BackupJob): string {
		const target = targetOf(job);
		return blocked(
			job,
			job.lastStatus === 'running' ? 'Wait for the running backup to finish' : '',
			job.lastStatus === 'runner_rebind_pending' ? 'Wait until it finishes moving' : '',
			moved(job) ? `Move it to ${here} first` : '',
			job.lastStatus === 'repair_required' ? repairHint : '',
			target && !target.enabled ? `Enable the target ${target.name} first` : '',
			!job.lastRunAt && !job.lastStatus ? 'It hasn’t made a backup yet' : ''
		);
	}

	async function run(job: BackupJob) {
		busy.set(job.id, 'Starting…');
		try {
			const response = await runBackupJob(job.id).catch(() => null);
			if (data.destroyed) return;
			if (response?.status === 'success') {
				toast.success(`${job.name} started`, { position: 'bottom-center' });
				return;
			}
			const outcome = failure(response, jobError, 'It couldn’t be started.');
			toast.error(`${job.name}: ${outcome.error}`, { position: 'bottom-center' });
		} finally {
			busy.delete(job.id);
			if (!data.destroyed) void data.loadJobs();
		}
	}

	async function toggle(job: BackupJob) {
		const enabled = !job.enabled;
		busy.set(job.id, enabled ? 'Enabling…' : 'Disabling…');
		try {
			const response = await updateBackupJob(job.id, jobInput(job, { enabled })).catch(() => null);
			if (data.destroyed) return;
			if (response?.status === 'success') {
				toast.success(`${job.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
				return;
			}
			const outcome = failure(
				response,
				jobError,
				enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.'
			);
			toast.error(`${job.name}: ${outcome.error}`, { position: 'bottom-center' });
		} finally {
			busy.delete(job.id);
			if (!data.destroyed) void data.loadJobs();
		}
	}

	async function move(job: BackupJob): Promise<Outcome> {
		if (!guest) return { error: '' };
		const response = await updateBackupJob(
			job.id,
			jobInput(
				job,
				guest.kind === 'jail'
					? { runnerNodeId: guest.node, jailRootDataset: guest.path || job.jailRootDataset }
					: {
							runnerNodeId: guest.node,
							sourceDataset:
								guest.kind === 'container' ? job.sourceDataset : guest.path || job.sourceDataset,
							recursive: true
						}
			)
		).catch(() => null);
		if (response?.status === 'success') {
			toast.success(`${job.name} now runs on ${here}`, { position: 'bottom-center' });
			void data.loadJobs();
			return { error: '' };
		}
		return failure(response, jobError, 'It couldn’t be moved.');
	}

	async function remove(job: BackupJob): Promise<Outcome> {
		const response = await deleteBackupJob(job.id).catch(() => null);
		if (
			response?.status === 'success' ||
			(response && errorText(response).includes('backup_job_not_found'))
		) {
			toast.success(`${job.name} deleted`, { position: 'bottom-center' });
			void data.loadJobs();
			return { error: '' };
		}
		return failure(response, jobError, 'It couldn’t be deleted.');
	}

	function sourceLine(job: BackupJob): string {
		const text = sourceText(job);
		return text.name ? `${text.name} ${text.id}` : text.id || text.name;
	}

	function searchText(job: BackupJob): string {
		return [job.name, sourceLine(job), nodeName(job.runnerNodeId), targetOf(job)?.name ?? '']
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, BackupJob>();
	const columns = helper.columns([
		helper.accessor((job) => job.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((job) => targetOf(job)?.name ?? '', {
			id: 'route',
			header: 'Route',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(routeCell, row.original)
		}),
		helper.accessor((job) => job.nextRunAt ?? '', {
			id: 'schedule',
			header: 'Schedule',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(scheduleCell, row.original)
		}),
		helper.accessor((job) => job.lastRunAt ?? '', {
			id: 'lastRun',
			header: 'Last Run',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(lastRunCell, row.original)
		}),
		helper.accessor((job) => job.pruneKeepLast, {
			id: 'retention',
			header: 'Retention',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(retentionCell, row.original)
		}),
		helper.accessor((job) => (job.enabled ? 0 : 1), {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet rowActions(job: BackupJob)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {job.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-56"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				<MenuAction
					label="Run Now"
					icon="icon-[lucide--play]"
					blocked={runBlock(job)}
					onSelect={() => void run(job)}
				/>
				<MenuAction
					label="Restore…"
					icon="icon-[mdi--backup-restore]"
					blocked={restoreBlock(job)}
					onSelect={() => (dialog = { kind: 'restore', id: job.id })}
				/>
				<MenuAction
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={blocked(
						job,
						job.lastStatus === 'runner_rebind_pending' ? 'Wait until it finishes moving' : ''
					)}
					onSelect={() => (dialog = { kind: 'edit', id: job.id })}
				/>
				<MenuAction
					label={job.enabled ? 'Disable' : 'Enable'}
					icon={job.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
					blocked={toggleBlock(job)}
					onSelect={() => void toggle(job)}
				/>
				{#if moved(job)}
					<MenuAction
						label="Move to {here}…"
						icon="icon-[lucide--move-right]"
						blocked={blocked(
							job,
							job.lastStatus === 'running' ? 'Wait for the running backup to finish' : ''
						)}
						onSelect={() => (dialog = { kind: 'move', id: job.id })}
					/>
				{/if}
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={blocked(
						job,
						job.lastStatus === 'running' ? 'Wait for the running backup to finish' : ''
					)}
					onSelect={() => (dialog = { kind: 'delete', id: job.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(job: BackupJob)}
	{@const text = sourceText(job)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if blocked(job)}
			<span class="max-w-full truncate font-medium" title={job.name}>{job.name}</span>
		{:else}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="Edit {job.name}"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'edit', id: job.id })}
			>
				{job.name}
			</button>
		{/if}
		{#if guest}
			{#if job.encrypted}
				<span class="text-muted-foreground flex items-center gap-1 text-xs">
					<span
						class="icon-[lucide--lock] size-3 shrink-0 text-emerald-600 dark:text-emerald-400"
						aria-hidden="true"
					></span>
					Encrypted
				</span>
			{/if}
		{:else}
			<span
				class="text-muted-foreground flex max-w-full min-w-0 items-center gap-1.5 text-xs"
				title="{text.kind}: {sourceLine(job)}"
			>
				<span class="{text.icon} size-3.5 shrink-0" aria-hidden="true"></span>
				{#if text.name}
					<span class="truncate">{text.name}</span>
					<span class="shrink-0 font-mono">{text.id}</span>
				{:else}
					<span class="truncate font-mono">{text.id}</span>
				{/if}
				{#if job.encrypted}
					<span
						class="icon-[lucide--lock] size-3 shrink-0 text-emerald-600 dark:text-emerald-400"
						aria-label="Encrypted"
						role="img"
					></span>
				{/if}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet routeCell(job: BackupJob)}
	{@const target = targetOf(job)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-1.5">
			<span class="truncate">{nodeName(job.runnerNodeId)}</span>
			<span class="text-muted-foreground shrink-0" aria-label="to">→</span>
			{#if target}
				<span class="truncate">{target.name}</span>
			{:else if targets === null}
				<span class="bg-muted block h-4 w-12 animate-pulse rounded-md" aria-hidden="true"></span>
			{:else}
				<span class="text-muted-foreground truncate">Unknown target</span>
			{/if}
		</span>
		{#if moved(job)}
			<span class="truncate text-xs text-amber-600 dark:text-amber-400">
				The {noun} is on {here} now
			</span>
		{:else if target && !target.enabled}
			<span class="truncate text-xs text-amber-600 dark:text-amber-400">Target disabled</span>
		{/if}
	</div>
{/snippet}

{#snippet scheduleCell(job: BackupJob)}
	{@const next = nextRun(job, now)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate" title={job.cronExpr}>{scheduleLabel(job.cronExpr)}</span>
		{#if next.text}
			<span
				class="truncate text-xs {next.overdue
					? 'text-amber-600 dark:text-amber-400'
					: 'text-muted-foreground'}"
				title={job.nextRunAt ? new Date(job.nextRunAt).toLocaleString() : undefined}
			>
				{next.text}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet lastRunCell(job: BackupJob)}
	{@const state = lastRun(job)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if state.error}
			<Popover.Root>
				<Popover.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							class="focus-visible:ring-ring flex max-w-full min-w-0 cursor-pointer items-center gap-2 rounded-sm text-left focus-visible:ring-2 focus-visible:outline-none"
							aria-label="{state.label}: show the error"
						>
							<Dot tone={state.tone} busy={state.busy} />
							<span class="truncate underline decoration-dotted underline-offset-4">
								{state.label}
							</span>
						</button>
					{/snippet}
				</Popover.Trigger>
				<Popover.Content class="w-80 space-y-2 p-3" align="start" sideOffset={6}>
					<p class="text-sm font-medium">
						{jobError({ message: '', error: state.error }, 'The last run didn’t finish')}
					</p>
					<details class="text-muted-foreground text-xs" open>
						<summary class="cursor-pointer select-none">Technical Details</summary>
						<p class="mt-1 font-mono break-all">{state.error}</p>
					</details>
				</Popover.Content>
			</Popover.Root>
		{:else}
			<span class="flex max-w-full min-w-0 items-center gap-2">
				<Dot tone={state.tone} busy={state.busy} />
				<span class="truncate">{state.label}</span>
			</span>
		{/if}
		{#if state.detail}
			<span
				class="text-muted-foreground max-w-full truncate text-xs"
				title={job.lastRunAt ? new Date(job.lastRunAt).toLocaleString() : undefined}
			>
				{state.detail}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet retentionCell(job: BackupJob)}
	{@const keep = retention(job)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate {keep.tone === 'warning' ? 'text-amber-600 dark:text-amber-400' : ''}">
			{keep.label}
		</span>
		<span class="text-muted-foreground truncate text-xs" title={keep.detail}>{keep.detail}</span>
	</div>
{/snippet}

{#snippet statusCell(job: BackupJob)}
	{@const state = busy.get(job.id)}
	{#if state}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={job.enabled ? 'good' : 'muted'} />
			{job.enabled ? 'Enabled' : 'Disabled'}
		</span>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, BackupJob>)}
	{@const job = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(job)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(job)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Route</dt>
			<dd class="mt-1">{@render routeCell(job)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Schedule</dt>
			<dd class="mt-1">{@render scheduleCell(job)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Last Run</dt>
			<dd class="mt-1">{@render lastRunCell(job)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Retention</dt>
			<dd class="mt-1">{@render retentionCell(job)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(job)}</dd>
		</div>
	</dl>
{/snippet}

{#if jobs || !data.failed.jobs}
	<DataTable
		data={jobs ?? []}
		{columns}
		getRowId={(job) => String(job.id)}
		getRowLabel={(job) => job.name}
		globalFilterFn={(row, _columnId, value) =>
			searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialSorting={[{ id: 'name', desc: false }]}
		initialPageSize={guest ? 100 : 25}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{
			name: '25%',
			route: '16%',
			schedule: '16%',
			lastRun: '15%',
			retention: '14%',
			status: '8rem',
			actions: '3.5rem'
		}}
		columnClasses={{ actions: 'pr-3' }}
		loading={jobs === null}
		searchPlaceholder="Search names, sources, nodes or targets…"
		fullWidthSearch
		compact={Boolean(guest)}
		emptyMessage={guest
			? `This ${noun} isn’t backed up by any job yet.`
			: 'There are no backup jobs yet.'}
		{mobileRow}
	/>
{/if}

{#if creating}
	<Editor
		job={null}
		targets={targets ?? []}
		jobs={data.jobs ?? []}
		{runners}
		{clustered}
		guest={guest?.name && guest.node ? guest : null}
		onClose={() => (creating = false)}
		onDone={() => void data.loadJobs()}
	/>
{:else if dialog && current}
	{@const job = current}
	{#if dialog.kind === 'edit'}
		<Editor
			{job}
			targets={targets ?? []}
			jobs={data.jobs ?? []}
			{runners}
			{clustered}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadJobs()}
		/>
	{:else if dialog.kind === 'restore'}
		<Restore
			{job}
			runner={nodeName(job.runnerNodeId)}
			host={runners.find((entry) => entry.id === job.runnerNodeId)?.host ?? ''}
			target={targetOf(job)?.name ?? 'the target'}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadJobs()}
		/>
	{:else if dialog.kind === 'move'}
		<Confirm
			title="Move {job.name} to {here}?"
			icon="icon-[lucide--move-right]"
			action="Move Job"
			busy="Moving…"
			onConfirm={() => move(job)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				The {noun} now runs on <span class="text-foreground font-medium">{here}</span>, but this job
				still runs on <span class="text-foreground font-medium">{nodeName(job.runnerNodeId)}</span>.
				After the move, {here} takes its backups. Sylve checks that the {noun} really is on {here}
				before saving.
			</span>
		</Confirm>
	{:else if dialog.kind === 'delete'}
		{@const target = targetOf(job)}
		<Confirm
			title="Delete {job.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Job"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(job)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-words">{job.name}</span> stops running and
				its settings are removed. The backups it already made stay on
				<span class="text-foreground font-medium">{nodeName(job.runnerNodeId)}</span>
				and on <span class="text-foreground font-medium">{target?.name ?? 'the target'}</span>, but
				nothing prunes them anymore.
			</span>
		</Confirm>
	{/if}
{/if}
