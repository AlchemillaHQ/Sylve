<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		deleteBackupTarget,
		resetBackupTargetHostKey,
		updateBackupTarget,
		validateBackupTarget
	} from '$lib/api/cluster/backups';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import type { BackupJob, BackupTarget } from '$lib/types/cluster/backups';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { untrack } from 'svelte';
	import { SvelteMap } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../BlockedButton.svelte';
	import Confirm from '../Confirm.svelte';
	import Dot from '../Dot.svelte';
	import FromTarget from '../FromTarget.svelte';
	import { useBackupData } from '../data.svelte';
	import { errorText, technicalDetail, type Outcome, type Seeds } from '../shared';
	import Create from './Create.svelte';
	import Edit from './Edit.svelte';
	import ReplaceKey from './ReplaceKey.svelte';
	import { connection, endpoint, jobsLabel, requestError, updateInput } from './targets';

	let { cached }: { cached: Seeds } = $props();

	type Dialog =
		| { kind: 'create' }
		| { kind: 'edit' | 'key' | 'delete' | 'disable' | 'hostkey' | 'restore'; id: number };

	const data = useBackupData(untrack(() => cached));
	let targets = $derived(data.targets);
	let jobs = $derived(data.jobs);
	let details = $derived(data.details);
	let clustered = $derived(data.clustered);
	let names = $derived(data.names);
	let gate = $derived(data.gate);
	let dialog = $state<Dialog | null>(null);

	const busy = new SvelteMap<number, string>();
	const progress = new SvelteMap<number, { done: number; total: number }>();

	let block = $derived(
		data.canModify ? gate.reason : 'You don’t have permission to change backup targets'
	);
	let current = $derived(
		dialog && dialog.kind !== 'create'
			? (targets?.find((target) => target.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	function used(target: BackupTarget): BackupJob[] {
		return (jobs ?? []).filter((job) => job.targetId === target.id);
	}

	function jobNames(list: BackupJob[]): string {
		return list.map((job) => job.name).join(', ');
	}

	function blocked(target: BackupTarget, ...reasons: string[]): string {
		if (block) return block;
		if (busy.has(target.id)) return 'Wait until the current action on it finishes';
		return reasons.find(Boolean) ?? '';
	}

	function deleteBlock(target: BackupTarget): string {
		const list = used(target);
		return blocked(
			target,
			target.enabled ? 'Disable the target first' : '',
			jobs === null ? 'Checking which backup jobs use it…' : '',
			list.length > 0 ? `Used by ${jobsLabel(list.length)}: ${jobNames(list)}` : ''
		);
	}

	function testNodes(): string[] {
		if (!details || !clustered) return [''];
		const local = details.nodeId;
		return details.nodes
			.filter((node) => node.suffrage === 'voter')
			.map((node) => node.id)
			.sort((a, b) => Number(b === local) - Number(a === local));
	}

	async function test(target: BackupTarget) {
		if (busy.has(target.id)) return;
		const ids = testNodes();
		const failures: { node: string; reason: string }[] = [];
		busy.set(target.id, 'Testing…');
		progress.set(target.id, { done: 0, total: ids.length });
		try {
			for (const [index, nodeId] of ids.entries()) {
				const response = await validateBackupTarget(target.id, nodeId).catch(() => null);
				if (data.destroyed) return;
				if (response?.status !== 'success') {
					failures.push({
						node: names.get(nodeId) || nodeId.slice(0, 8),
						reason: response
							? requestError(response, 'The connection test failed')
							: 'The test couldn’t run'
					});
				}
				progress.set(target.id, { done: index + 1, total: ids.length });
			}
			await data.loadTargets();
		} finally {
			busy.delete(target.id);
			progress.delete(target.id);
		}
		if (failures.length === 0) {
			toast.success(
				ids.length > 1
					? `${target.name}: connected from all ${ids.length} nodes`
					: `${target.name}: connection works`,
				{ position: 'bottom-center' }
			);
			return;
		}
		const reasons = [...new Set(failures.map((failure) => failure.reason))];
		const where = clustered ? ` on ${failures.map((failure) => failure.node).join(', ')}` : '';
		toast.error(
			`${target.name}: ${reasons.length === 1 ? reasons[0] : 'the test failed'}${where}`,
			{ position: 'bottom-center' }
		);
	}

	async function setEnabled(target: BackupTarget, enabled: boolean): Promise<Outcome> {
		const fallback = enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.';
		busy.set(target.id, enabled ? 'Enabling…' : 'Disabling…');
		try {
			const response = await updateBackupTarget(target.id, updateInput(target, { enabled })).catch(
				() => null
			);
			if (response?.status === 'success') {
				toast.success(`${target.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
				return { error: '' };
			}
			return response
				? { error: requestError(response, fallback), detail: technicalDetail(response) }
				: { error: fallback };
		} finally {
			busy.delete(target.id);
			if (!data.destroyed) void data.loadTargets();
		}
	}

	function toggle(target: BackupTarget) {
		if (target.enabled && (jobs === null || used(target).length > 0)) {
			dialog = { kind: 'disable', id: target.id };
			return;
		}
		void setEnabled(target, !target.enabled).then((outcome) => {
			if (outcome.error && !data.destroyed) {
				toast.error(`${target.name}: ${outcome.error}`, { position: 'bottom-center' });
			}
		});
	}

	async function resetHostKey(target: BackupTarget): Promise<Outcome> {
		const fallback = 'The host key couldn’t be reset.';
		const response = await resetBackupTargetHostKey(target.id, target.hostKey?.revision ?? 0).catch(
			() => null
		);
		if (response?.status !== 'success') {
			return response
				? { error: requestError(response, fallback), detail: technicalDetail(response) }
				: { error: fallback };
		}
		toast.success(`${target.name}: host key reset. Testing the connection…`, {
			position: 'bottom-center'
		});
		void test(target);
		return { error: '' };
	}

	async function remove(target: BackupTarget): Promise<Outcome> {
		const fallback = 'It couldn’t be deleted.';
		const response = await deleteBackupTarget(target.id).catch(() => null);
		if (
			response?.status === 'success' ||
			(response && errorText(response).includes('backup_target_not_found'))
		) {
			toast.success(`${target.name} deleted`, { position: 'bottom-center' });
			void data.loadTargets();
			void data.loadJobs();
			return { error: '' };
		}
		return response
			? { error: requestError(response, fallback), detail: technicalDetail(response) }
			: { error: fallback };
	}

	function searchText(target: BackupTarget): string {
		return [target.name, target.description, endpoint(target), target.backupRoot]
			.join(' ')
			.toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, BackupTarget>();
	const columns = helper.columns([
		helper.accessor((target) => target.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((target) => target.backupRoot, {
			id: 'root',
			header: 'Backup Root',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(rootCell, row.original)
		}),
		helper.accessor((target) => connection(target, names, clustered).label, {
			id: 'connection',
			header: 'Connection',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(connectionCell, row.original)
		}),
		helper.accessor((target) => target.hostKey?.state ?? '', {
			id: 'hostKey',
			header: 'Host Key',
			sortFn: 'text',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(hostKeyCell, row.original)
		}),
		helper.accessor((target) => used(target).length, {
			id: 'jobs',
			header: 'Jobs',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(jobsCell, row.original)
		}),
		helper.accessor((target) => (target.enabled ? 0 : 1), {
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

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet rowActions(target: BackupTarget)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {target.name}"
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
					label="Edit"
					icon="icon-[lucide--pencil]"
					blocked={blocked(target)}
					onSelect={() => (dialog = { kind: 'edit', id: target.id })}
				/>
				<MenuAction
					label="Test Connection"
					icon="icon-[lucide--plug-zap]"
					blocked={blocked(target)}
					onSelect={() => void test(target)}
				/>
				<MenuAction
					label={target.enabled ? 'Disable' : 'Enable'}
					icon={target.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
					blocked={blocked(target)}
					onSelect={() => toggle(target)}
				/>
				<MenuAction
					label="Restore From Target…"
					icon="icon-[mdi--database-sync-outline]"
					blocked={blocked(target, target.enabled ? '' : 'Enable the target first')}
					onSelect={() => (dialog = { kind: 'restore', id: target.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Replace SSH Key…"
					icon="icon-[lucide--key-round]"
					blocked={blocked(target, target.enabled ? 'Disable the target first' : '')}
					onSelect={() => (dialog = { kind: 'key', id: target.id })}
				/>
				<MenuAction
					label="Reset Host Key…"
					icon="icon-[lucide--shield-off]"
					blocked={blocked(
						target,
						target.hostKey?.state === 'trusted' ? '' : 'No host key is stored yet'
					)}
					onSelect={() => (dialog = { kind: 'hostkey', id: target.id })}
				/>
				<DropdownMenu.Separator />
				<MenuAction
					label="Delete"
					icon="icon-[lucide--trash-2]"
					destructive
					blocked={deleteBlock(target)}
					onSelect={() => (dialog = { kind: 'delete', id: target.id })}
				/>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet nameCell(target: BackupTarget)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		{#if blocked(target)}
			<span class="max-w-full truncate font-medium" title={target.name}>{target.name}</span>
		{:else}
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="Edit {target.name}"
				aria-haspopup="dialog"
				onclick={() => (dialog = { kind: 'edit', id: target.id })}
			>
				{target.name}
			</button>
		{/if}
		<span
			class="text-muted-foreground max-w-full truncate font-mono text-xs"
			title={endpoint(target)}
		>
			{endpoint(target)}
		</span>
		{#if target.description}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={target.description}>
				{target.description}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet rootCell(target: BackupTarget)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="truncate font-mono text-sm" title={target.backupRoot}>{target.backupRoot}</span>
	</div>
{/snippet}

{#snippet connectionCell(target: BackupTarget)}
	{@const step = progress.get(target.id)}
	{#if step}
		<div class="grid grid-cols-[minmax(0,1fr)]" role="status">
			<span class="flex min-w-0 items-center gap-2"><Dot tone="muted" busy />Testing…</span>
			{#if step.total > 1}
				<span class="text-muted-foreground truncate text-xs">
					{step.done} of {step.total} nodes done
				</span>
			{/if}
		</div>
	{:else}
		{@const state = connection(target, names, clustered)}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			<Popover.Root>
				<Popover.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							class="focus-visible:ring-ring flex max-w-full min-w-0 cursor-pointer items-center gap-2 rounded-sm text-left focus-visible:ring-2 focus-visible:outline-none"
							aria-label="{state.label}: show the test from each node"
						>
							<Dot tone={state.tone} />
							<span class="truncate underline decoration-dotted underline-offset-4">
								{state.label}
							</span>
						</button>
					{/snippet}
				</Popover.Trigger>
				<Popover.Content class="w-80 p-0" align="start" sideOffset={6}>
					<p class="border-b px-3 py-2 text-sm font-medium">
						{clustered ? 'Connection Tests by Node' : 'Connection Test'}
					</p>
					<ul class="grid gap-3 p-3">
						{#each state.checks as check (check.nodeId)}
							<li class="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-2.5">
								<span class="mt-1.5 flex"><Dot tone={check.tone} /></span>
								<div class="min-w-0 space-y-0.5">
									<p class="flex flex-wrap items-baseline gap-x-1.5 text-sm">
										{#if check.node}
											<span class="font-medium">{check.node}</span>
											<span class="text-muted-foreground" aria-hidden="true">·</span>
										{/if}
										<span>{check.label}</span>
									</p>
									<p
										class="text-muted-foreground text-xs break-words"
										title={check.checkedAt ? new Date(check.checkedAt).toLocaleString() : undefined}
									>
										{check.detail}
									</p>
									{#if check.raw}
										<details class="text-muted-foreground text-xs">
											<summary class="cursor-pointer select-none">Technical Details</summary>
											<p class="mt-1 font-mono break-all">{check.raw}</p>
										</details>
									{/if}
								</div>
							</li>
						{:else}
							<li class="text-muted-foreground text-sm">No node has tested it yet.</li>
						{/each}
					</ul>
				</Popover.Content>
			</Popover.Root>
			<span class="text-muted-foreground max-w-full truncate text-xs" title={state.detail}>
				{state.detail}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet hostKeyCell(target: BackupTarget)}
	{#if target.hostKey?.state === 'trusted'}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span>Trusted</span>
			<span
				class="text-muted-foreground truncate font-mono text-xs"
				title={target.hostKey.fingerprint}
			>
				{target.hostKey.fingerprint || '—'}
			</span>
		</div>
	{:else if target.hostKey}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="text-muted-foreground">Not Stored</span>
			<span class="text-muted-foreground truncate text-xs">Learned on first connection</span>
		</div>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet jobsCell(target: BackupTarget)}
	{#if jobs === null}
		{@render bar('h-4 w-10')}
	{:else}
		{@const list = used(target)}
		{#if list.length === 0}
			<span class="text-muted-foreground">None</span>
		{:else}
			<div class="grid grid-cols-[minmax(0,1fr)]">
				<span class="tabular-nums">{list.length}</span>
				<span class="text-muted-foreground truncate text-xs" title={jobNames(list)}>
					{jobNames(list)}
				</span>
			</div>
		{/if}
	{/if}
{/snippet}

{#snippet statusCell(target: BackupTarget)}
	{@const state = busy.get(target.id)}
	{#if state && !progress.has(target.id)}
		<span class="flex min-w-0 items-center gap-2" role="status"
			><Dot tone="muted" busy />{state}</span
		>
	{:else}
		<span class="flex min-w-0 items-center gap-2">
			<Dot tone={target.enabled ? 'good' : 'muted'} />
			{target.enabled ? 'Enabled' : 'Disabled'}
		</span>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, BackupTarget>)}
	{@const target = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<div class="min-w-0 flex-1">{@render nameCell(target)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(target)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Backup Root</dt>
			<dd class="mt-1">{@render rootCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Connection</dt>
			<dd class="mt-1">{@render connectionCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Host Key</dt>
			<dd class="mt-1">{@render hostKeyCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Jobs</dt>
			<dd class="mt-1">{@render jobsCell(target)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Status</dt>
			<dd class="mt-1">{@render statusCell(target)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Targets · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--server-network] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Backups</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Targets</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="New Target"
				icon="icon-[lucide--plus]"
				reason={block || (targets === null ? 'Loading the targets…' : '')}
				onclick={() => (dialog = { kind: 'create' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh targets"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if (data.failed.targets && !targets) || (data.canModify && gate.failure)}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{data.failed.targets && !targets ? 'The backup targets couldn’t be loaded.' : gate.reason}
			</p>
			<Button
				variant="outline"
				size="sm"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
			>
				Try Again
			</Button>
		</div>
	{/if}
	{#if targets || !data.failed.targets}
		<DataTable
			data={targets ?? []}
			{columns}
			getRowId={(target) => String(target.id)}
			getRowLabel={(target) => target.name}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={25}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				name: '21%',
				root: '20%',
				connection: '22%',
				hostKey: '14%',
				jobs: '9%',
				status: '9rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			loading={targets === null}
			searchPlaceholder="Search names, hosts or backup roots…"
			fullWidthSearch
			emptyMessage="There are no backup targets yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if dialog?.kind === 'create'}
	<Create
		targets={targets ?? []}
		onClose={() => (dialog = null)}
		onDone={() => void data.loadTargets()}
	/>
{:else if dialog && current}
	{@const target = current}
	{#if dialog.kind === 'edit'}
		<Edit
			{target}
			targets={targets ?? []}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadTargets()}
		/>
	{:else if dialog.kind === 'restore'}
		<FromTarget
			{data}
			localName={storage.localHostname || storage.hostname || 'This node'}
			initialTarget={target.id}
			onClose={() => (dialog = null)}
			onDone={() => void data.loadJobs()}
		/>
	{:else if dialog.kind === 'key'}
		<ReplaceKey {target} onClose={() => (dialog = null)} onDone={() => void data.loadTargets()} />
	{:else if dialog.kind === 'delete'}
		<Confirm
			title="Delete {target.name}?"
			icon="icon-[lucide--trash-2]"
			action="Delete Target"
			busy="Deleting…"
			destructive
			onConfirm={() => remove(target)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				<span class="text-foreground font-semibold break-all">{target.name}</span> is removed from
				Sylve. The backups already in
				<span class="text-foreground font-mono text-xs break-words">{target.backupRoot}</span> on
				<span class="text-foreground font-mono text-xs break-words">{endpoint(target)}</span> are kept.
			</span>
		</Confirm>
	{:else if dialog.kind === 'disable'}
		{@const list = used(target)}
		<Confirm
			title="Disable {target.name}?"
			icon="icon-[lucide--circle-pause]"
			action="Disable Target"
			busy="Disabling…"
			onConfirm={() => setEnabled(target, false)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				While it’s disabled, backup jobs that use it skip their runs and nothing can be restored
				from it.
			</span>
			{#if list.length > 0}
				<span class="block">
					Affected: <span class="text-foreground font-medium">{jobNames(list)}</span>.
				</span>
			{/if}
		</Confirm>
	{:else if dialog.kind === 'hostkey'}
		<Confirm
			title="Reset the Host Key?"
			icon="icon-[lucide--shield-off]"
			action="Reset Host Key"
			busy="Resetting…"
			destructive
			onConfirm={() => resetHostKey(target)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve forgets the stored SSH host key of
				<span class="text-foreground font-mono text-xs break-words">{endpoint(target)}</span> and trusts
				whichever key it sees in the connection test that runs next. Only do this if you know the server’s
				key changed.
			</span>
			{#if target.hostKey?.fingerprint}
				<span class="block">
					Stored key:
					<span class="text-foreground font-mono text-xs break-words"
						>{target.hostKey.fingerprint}</span
					>
				</span>
			{/if}
		</Confirm>
	{/if}
{/if}
