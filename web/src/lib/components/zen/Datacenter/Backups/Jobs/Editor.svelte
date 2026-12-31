<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createBackupJob, updateBackupJob, type BackupJobInput } from '$lib/api/cluster/backups';
	import { getContainers } from '$lib/api/container/container';
	import { getContainerBackupSources } from '$lib/api/container/snapshots';
	import { getJails } from '$lib/api/jail/jail';
	import { getVMsResult } from '$lib/api/vm/vm';
	import { getDatasetsResult } from '$lib/api/zfs/datasets';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { BackupJob, BackupJobMode, BackupTarget } from '$lib/types/cluster/backups';
	import {
		containerTitle,
		type ContainerBackupSources,
		type ContainerListItem
	} from '$lib/types/container/container';
	import type { Jail } from '$lib/types/jail/jail';
	import type { VM } from '$lib/types/vm/vm';
	import { GZFSDatasetTypeSchema, type Dataset } from '$lib/types/zfs/dataset';
	import { isAPIResponse } from '$lib/utils/http';
	import { cronToHuman } from '$lib/utils/time';
	import { vmBaseDataset } from '$lib/utils/vm/vm';
	import { watch } from 'runed';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import {
		isEncrypted,
		isPoolRoot,
		isSylveDataset
	} from '../../../Storage/FileSystems/filesystems';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { typing } from '../../../typing.svelte';
	import { technicalDetail } from '../shared';
	import {
		countIssue,
		cronIssue,
		cronOf,
		CUSTOM,
		frequencyOf,
		jobError,
		jobInput,
		jobModes,
		MANUAL,
		nameIssue,
		presets,
		scopeNoun,
		skippedText,
		sourcePath,
		sourceText,
		type Choice,
		type Runner,
		type GuestScope
	} from './jobs.svelte';
	import Picker from './Picker.svelte';

	type Field = 'name' | 'node' | 'source' | 'target' | 'cron' | 'keepLast' | 'keepGenerations';

	let {
		job,
		targets,
		jobs,
		runners,
		clustered,
		guest = null,
		onClose,
		onDone
	}: {
		job: BackupJob | null;
		targets: BackupTarget[];
		jobs: BackupJob[];
		runners: Runner[];
		clustered: boolean;
		guest?: GuestScope | null;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => job);
	const scope = untrack(() => (original ? null : guest));
	const fallback = original ? 'The changes couldn’t be saved.' : 'The job couldn’t be created.';
	const firstRunner = untrack(() => runners.find((runner) => !runner.blocked) ?? runners[0]);
	const firstTarget = untrack(() => targets.find((target) => target.enabled));

	let draft = $state({
		name: original?.name ?? '',
		mode: (original?.mode ?? scope?.kind ?? 'dataset') as BackupJobMode,
		node: original?.runnerNodeId ?? scope?.node ?? firstRunner?.id ?? '',
		source: '',
		targetId: original ? String(original.targetId) : firstTarget ? String(firstTarget.id) : '',
		frequency: original ? frequencyOf(original.cronExpr) : '0 * * * *',
		cron: original?.cronExpr ?? '0 * * * *',
		keepLast: String(original?.pruneKeepLast ?? 7),
		keepGenerations: String(original?.pruneKeepGenerations ?? 0),
		pruneTarget: original?.pruneTarget ?? false,
		recursive: original?.recursive ?? scope?.kind === 'vm',
		stopFirst: original?.stopBeforeBackup ?? false,
		includeImages: original?.includeImages ?? false,
		enabled: original?.enabled ?? true
	});
	let draftTarget = $derived(targets.find((target) => String(target.id) === draft.targetId));
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	let datasets = $state.raw<Dataset[] | null>(null);
	let vms = $state.raw<VM[] | null>(null);
	let jails = $state.raw<Jail[] | null>(null);
	let containers = $state.raw<ContainerListItem[] | null>(null);
	let coverage = $state.raw<ContainerBackupSources | null>(null);
	let listFailed = $state(false);
	let loadRound = 0;
	let coverageRound = 0;

	onDestroy(() => (closed = true));

	let runner = $derived(runners.find((entry) => entry.id === draft.node));
	let cronText = $derived(
		draft.frequency === CUSTOM && !cronIssue(draft.cron) ? cronToHuman(draft.cron.trim()) : ''
	);

	function jailRoot(jail: Jail): string {
		const base = jail.storages?.find((storage) => storage.isBase);
		return base ? `${base.pool}/sylve/jails/${jail.ctId}` : '';
	}

	function stackOf(ocId: number): ContainerListItem[] {
		const container = containers?.find((entry) => entry.ocId === ocId);
		if (!container) return [];
		if (!container.stack) return [container];
		return (containers ?? [])
			.filter((entry) => entry.stack === container.stack)
			.sort((a, b) => a.ocId - b.ocId);
	}

	let choices = $derived.by((): Choice[] | null => {
		if (draft.mode === 'container') {
			if (!containers) return null;
			const seen: string[] = [];
			return containers
				.slice()
				.sort((a, b) => a.ocId - b.ocId)
				.flatMap((container): Choice[] => {
					if (!container.stack) {
						return [
							{
								value: String(container.ocId),
								label: containerTitle(container),
								detail: String(container.ocId),
								icon: 'icon-[lucide--container]'
							}
						];
					}
					if (seen.includes(container.stack)) return [];
					seen.push(container.stack);
					const count = stackOf(container.ocId).length;
					return [
						{
							value: String(container.ocId),
							label: container.stackTitle || container.stack,
							detail: `Stack · ${count === 1 ? '1 container' : `${count} containers`}`,
							icon: 'icon-[lucide--layers]'
						}
					];
				});
		}
		if (draft.mode === 'dataset') {
			return (
				datasets
					?.filter((dataset) => !isPoolRoot(dataset) && !isSylveDataset(dataset.name))
					.sort((a, b) => a.name.localeCompare(b.name))
					.map((dataset) => ({
						value: dataset.name,
						label: dataset.name,
						icon:
							dataset.type === GZFSDatasetTypeSchema.enum.VOLUME
								? 'icon-[carbon--volume-block-storage]'
								: 'icon-[eos-icons--file-system]',
						detail: isEncrypted(dataset) ? 'Encrypted' : ''
					})) ?? null
			);
		}
		if (draft.mode === 'vm') {
			return (
				vms
					?.slice()
					.sort((a, b) => a.rid - b.rid)
					.map((vm) => ({
						value: String(vm.id),
						label: vm.name,
						detail: String(vm.rid),
						icon: 'icon-[material-symbols--monitor-outline]',
						blocked: vmBaseDataset(vm) ? '' : 'No disk on a pool'
					})) ?? null
			);
		}
		return (
			jails
				?.slice()
				.sort((a, b) => a.ctId - b.ctId)
				.map((jail) => ({
					value: String(jail.id),
					label: jail.name,
					detail: String(jail.ctId),
					icon: 'icon-[hugeicons--prison]',
					blocked: jailRoot(jail) ? '' : 'No root dataset'
				})) ?? null
		);
	});

	let path = $derived.by(() => {
		if (scope) return scope.path;
		if (!draft.source) return '';
		if (draft.mode === 'dataset') return draft.source;
		if (draft.mode === 'vm') {
			const vm = vms?.find((entry) => String(entry.id) === draft.source);
			return vm ? vmBaseDataset(vm) : '';
		}
		if (draft.mode === 'container') {
			const container = containers?.find((entry) => String(entry.ocId) === draft.source);
			return container ? `${container.pool}/sylve/containers/${container.ocId}` : '';
		}
		const jail = jails?.find((entry) => String(entry.id) === draft.source);
		return jail ? jailRoot(jail) : '';
	});

	let covered = $derived(
		scope?.kind === 'container' && scope.members?.length
			? new Set(scope.members.map((ocId) => scope.path.replace(/\/\d+$/, `/${ocId}`)))
			: draft.mode === 'container' && draft.source
				? new Set(
						stackOf(Number(draft.source)).map(
							(container) => `${container.pool}/sylve/containers/${container.ocId}`
						)
					)
				: new Set([path])
	);
	let duplicate = $derived(
		path && draft.targetId
			? jobs.find(
					(entry) =>
						entry.id !== original?.id &&
						entry.targetId === Number(draft.targetId) &&
						entry.mode === draft.mode &&
						covered.has(sourcePath(entry))
				)
			: undefined
	);

	let issues = $derived<Record<Field, string>>({
		name: nameIssue(draft.name),
		node: original || !clustered ? '' : draft.node ? '' : 'Required',
		source: original
			? ''
			: scope && !path
				? scope.kind === 'vm'
					? 'This VM has no disk on a pool'
					: scope.kind === 'container'
						? 'This container has no dataset yet'
						: 'This jail has no root dataset'
				: !scope && !draft.source
					? 'Required'
					: '',
		target: original ? '' : draft.targetId ? '' : 'Required',
		cron: draft.frequency === CUSTOM ? cronIssue(draft.cron) : '',
		keepLast: countIssue(draft.keepLast),
		keepGenerations: countIssue(draft.keepGenerations)
	});

	function problem(field: Field): string {
		if (typing(`${id}-${field}`)) return '';
		const issue = issues[field];
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	async function loadSources() {
		if (original || scope) return;
		const round = ++loadRound;
		const mode = draft.mode;
		const host = runner?.host ?? '';
		datasets = null;
		vms = null;
		jails = null;
		containers = null;
		listFailed = false;
		try {
			if (mode === 'container') {
				const result = await getContainers(host || undefined);
				if (round !== loadRound || closed) return;
				containers = result;
			} else if (mode === 'dataset') {
				const [filesystems, volumes] = await Promise.all([
					getDatasetsResult(GZFSDatasetTypeSchema.enum.FILESYSTEM, host),
					getDatasetsResult(GZFSDatasetTypeSchema.enum.VOLUME, host)
				]);
				if (round !== loadRound || closed) return;
				if (isAPIResponse(filesystems) || isAPIResponse(volumes)) listFailed = true;
				else datasets = [...filesystems, ...volumes];
			} else if (mode === 'vm') {
				const result = await getVMsResult({ hostname: host || undefined });
				if (round !== loadRound || closed) return;
				if (isAPIResponse(result)) listFailed = true;
				else vms = result;
			} else {
				const result = await getJails(host || undefined);
				if (round !== loadRound || closed) return;
				jails = result;
			}
		} catch {
			if (round === loadRound && !closed) listFailed = true;
		}
	}

	watch([() => draft.mode, () => draft.node], () => {
		draft.source = '';
		touched.delete('source');
		void loadSources();
	});

	function setMode(mode: BackupJobMode) {
		draft.mode = mode;
		if (mode === 'vm' || mode === 'container') draft.recursive = true;
		if (mode === 'dataset') draft.stopFirst = false;
	}

	let coveredOCID = $derived(
		draft.mode !== 'container'
			? 0
			: original
				? Number(original.sourceDataset.split('/').pop())
				: scope?.kind === 'container'
					? scope.id
					: Number(draft.source)
	);

	watch(
		() => coveredOCID,
		(ocId) => {
			const round = ++coverageRound;
			coverage = null;
			if (!ocId) return;
			const node = original?.runnerNodeId ?? draft.node;
			const hostname = runners.find((entry) => entry.id === node)?.host || undefined;
			void getContainerBackupSources(ocId, { hostname }).then((result) => {
				if (round === coverageRound && !closed && !isAPIResponse(result)) coverage = result;
			});
		}
	);

	let coverageNote = $derived.by(() => {
		if (!coverage) return '';
		const count = coverage.members.length;
		if (count < 2) return '';
		const container = containers?.find((entry) => entry.ocId === coveredOCID);
		const stack = container
			? container.stackTitle || container.stack
			: scope?.stack || original?.friendlySrc || 'its stack';
		return `Backs up ${count === 2 ? 'both containers' : `all ${count} containers`} in ${stack}.`;
	});

	let encrypted = $derived(
		draft.mode === 'dataset'
			? datasets?.find((dataset) => dataset.name === draft.source)
			: undefined
	);
	let cronExpr = $derived(cronOf(draft.frequency, draft.cron));
	let settings = $derived<Partial<BackupJobInput>>({
		name: draft.name.trim(),
		cronExpr,
		pruneKeepLast: Number(draft.keepLast.trim()),
		pruneKeepGenerations: Number(draft.keepGenerations.trim()),
		pruneTarget: draft.pruneTarget,
		recursive: draft.mode === 'vm' || draft.mode === 'container' ? true : draft.recursive,
		stopBeforeBackup: draft.mode === 'dataset' ? false : draft.stopFirst,
		includeImages: draft.mode === 'container' ? draft.includeImages : false,
		enabled: draft.enabled
	});
	let changed = $derived(
		!original ||
			Object.entries(settings).some(
				([key, value]) => jobInput(original)[key as keyof BackupJobInput] !== value
			)
	);

	async function submit() {
		attempted = true;
		if (saving || Object.values(issues).some(Boolean) || !changed) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = original
				? await updateBackupJob(original.id, jobInput(original, settings))
				: await createBackupJob({
						...(settings as BackupJobInput),
						targetId: Number(draft.targetId),
						runnerNodeId: draft.node,
						mode: draft.mode,
						sourceDataset: draft.mode === 'jail' ? '' : path,
						jailRootDataset: draft.mode === 'jail' ? path : '',
						...(encrypted ? { encrypted: isEncrypted(encrypted) } : {})
					});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = jobError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`${draft.name.trim()} ${original ? 'saved' : 'created'}`, {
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

{#snippet section(title: string, body: Snippet)}
	<section class="space-y-4 border-t pt-4 first:border-t-0 first:pt-0" aria-label={title}>
		{#if title === 'Source' && !original && !scope}
			<h3 class="text-sm font-semibold">{title}</h3>
		{/if}
		{@render body()}
	</section>
{/snippet}

{#snippet number(field: 'keepLast' | 'keepGenerations', label: string, help: string)}
	{@const error = problem(field)}
	<FieldBlock id="{id}-{field}" {label} {help} {error}>
		<Input
			id="{id}-{field}"
			value={draft[field]}
			inputmode="numeric"
			placeholder={label}
			disabled={saving}
			oninput={(event) => (draft[field] = event.currentTarget.value)}
			onblur={() => touched.add(field)}
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${field}-error` : undefined}
		/>
	</FieldBlock>
{/snippet}

{#snippet select(
	field: 'node' | 'target',
	label: string,
	help: string,
	value: string,
	options: { value: string; label: string; blocked: string }[],
	onChange: (value: string) => void
)}
	{@const error = problem(field)}
	<FieldBlock id="{id}-{field}" {label} {help} {error}>
		<Select.Root type="single" {value} onValueChange={onChange} disabled={saving}>
			<Select.Trigger
				id="{id}-{field}"
				class="bg-background w-full dark:hover:bg-input/30"
				aria-invalid={error ? true : undefined}
				aria-describedby={error ? `${id}-${field}-error` : undefined}
			>
				<span class="truncate {value ? '' : 'text-muted-foreground'}">
					{options.find((option) => option.value === value)?.label ?? 'Choose one'}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each options as option (option.value)}
					<Select.Item value={option.value} label={option.label} disabled={Boolean(option.blocked)}>
						<span class="truncate">{option.label}</span>
						{#if option.blocked}
							<span class="text-muted-foreground ml-auto text-xs">{option.blocked}</span>
						{/if}
					</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
{/snippet}

{#snippet duplicateNote()}
	{#if duplicate}
		<p class="text-xs leading-snug text-amber-600 dark:text-amber-400" role="note">
			{duplicate.name} already backs this up to the same target. This job keeps a separate copy.
		</p>
	{/if}
{/snippet}

{#snippet coverageInfo()}
	{#if coverage && (coverageNote || coverage.skipped.length)}
		<div class="text-muted-foreground space-y-1 text-xs leading-snug">
			{#if coverageNote}
				<p>{coverageNote}</p>
			{/if}
			{#if coverage.skipped.length}
				<p>Left out of the backup:</p>
				<ul class="list-disc space-y-0.5 pl-4">
					{#each coverage.skipped as skipped (`${skipped.ocId}:${skipped.source}`)}
						<li class="break-words">{skippedText(skipped)}</li>
					{/each}
				</ul>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet sourceBody()}
	{#if original}
		{@const text = sourceText(original)}
		<FieldBlock
			id="{id}-fixed"
			label="Source and Target"
			help="These can’t change once the job exists. To back up something else or somewhere else, create a new job."
			labelFor={false}
		>
			<dl
				class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2"
				aria-labelledby="{id}-fixed-heading"
			>
				<Fact label="Type" value={jobModes().find((mode) => mode.value === original.mode)?.label} />
				<Fact label="Source">
					<span class="font-mono text-xs break-words">
						{text.name ? `${text.name} (${text.id})` : text.id}
					</span>
				</Fact>
				{#if clustered}
					<Fact
						label="Runs On"
						value={runners.find((entry) => entry.id === original.runnerNodeId)?.name ||
							original.runnerNodeId}
					/>
				{/if}
				<Fact
					label="Target"
					value={targets.find((target) => target.id === original.targetId)?.name ||
						String(original.targetId)}
				/>
			</dl>
		</FieldBlock>
		{@render coverageInfo()}
	{:else if scope}
		{@const sourceError = problem('source')}
		<FieldBlock
			id="{id}-fixed"
			label="Source"
			help="New jobs on this tab back up this {scopeNoun(scope)} from the node it’s on."
			error={sourceError}
			labelFor={false}
		>
			<dl
				class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2"
				aria-labelledby="{id}-fixed-heading"
			>
				<Fact
					label={scope.kind === 'vm'
						? 'Virtual Machine'
						: scope.kind === 'jail'
							? 'Jail'
							: scope.stack
								? 'Stack'
								: 'Container'}
				>
					{scope.stack || scope.name}
					{#if !scope.stack}
						<span class="text-muted-foreground font-mono text-xs">{scope.id}</span>
					{/if}
				</Fact>
				{#if clustered}
					<Fact
						label="Runs On"
						value={runners.find((entry) => entry.id === scope.node)?.name || scope.node}
					/>
				{/if}
			</dl>
		</FieldBlock>
		{@render coverageInfo()}
		{@render select(
			'target',
			'Target',
			'The backup server the snapshots are sent to. Disabled targets can’t be chosen.',
			draft.targetId,
			targets.map((target) => ({
				value: String(target.id),
				label: target.name,
				blocked: target.enabled ? '' : 'Disabled'
			})),
			(value) => {
				draft.targetId = value;
				touched.add('source');
			}
		)}
		{@render duplicateNote()}
	{:else}
		{@const sourceError = problem('source')}
		<RadioGroup.Root
			value={draft.mode}
			onValueChange={(value) => setMode(value as BackupJobMode)}
			disabled={saving}
			class="grid gap-2 sm:grid-cols-2 lg:grid-cols-4"
			aria-label="What to back up"
		>
			{#each jobModes() as mode (mode.value)}
				<label
					for="{id}-mode-{mode.value}"
					class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
				>
					<span class="flex items-center justify-between gap-2">
						<span class="flex min-w-0 items-center gap-2 text-sm leading-tight font-medium">
							<span class="{mode.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
							></span>
							<span class="truncate">{mode.label}</span>
						</span>
						<RadioGroup.Item value={mode.value} id="{id}-mode-{mode.value}" />
					</span>
					<span class="text-muted-foreground truncate text-xs leading-snug">{mode.description}</span
					>
				</label>
			{/each}
		</RadioGroup.Root>
		<div class="grid gap-4 {clustered ? 'sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]' : ''}">
			{#if clustered}
				{@render select(
					'node',
					'Runs On',
					'The node that takes and sends the backups. VMs, jails and containers can only be backed up from the node they’re on. Only voting members can run backups.',
					draft.node,
					runners.map((entry) => ({ value: entry.id, label: entry.name, blocked: entry.blocked })),
					(value) => (draft.node = value)
				)}
			{/if}
			<FieldBlock
				id="{id}-source"
				label={draft.mode === 'dataset'
					? 'Dataset'
					: draft.mode === 'vm'
						? 'VM'
						: draft.mode === 'container'
							? 'Container or Stack'
							: 'Jail'}
				help={draft.mode === 'dataset'
					? 'A file system or volume on this node. Datasets Sylve manages for VMs, jails and containers aren’t listed; choose one of those types instead.'
					: draft.mode === 'vm'
						? 'Every disk of the VM is backed up together.'
						: draft.mode === 'container'
							? 'The container’s volumes and settings. A stack is backed up whole, with its folders.'
							: 'The jail’s root dataset is backed up.'}
				error={sourceError}
			>
				<Picker
					id="{id}-source"
					{choices}
					value={draft.source}
					placeholder={draft.mode === 'dataset'
						? 'Choose a dataset'
						: draft.mode === 'vm'
							? 'Choose a VM'
							: draft.mode === 'container'
								? 'Choose a container or stack'
								: 'Choose a jail'}
					search={draft.mode === 'dataset' ? 'Search datasets…' : 'Search names or IDs…'}
					empty={draft.mode === 'dataset'
						? 'No matching datasets.'
						: draft.mode === 'vm'
							? 'No VMs on this node.'
							: draft.mode === 'container'
								? 'No containers on this node.'
								: 'No jails on this node.'}
					failed={listFailed}
					disabled={saving}
					error={sourceError}
					onRetry={() => void loadSources()}
					onPick={(value) => {
						draft.source = value;
						touched.add('source');
					}}
				/>
			</FieldBlock>
		</div>
		{@render coverageInfo()}
		{@render select(
			'target',
			'Target',
			'The backup server the snapshots are sent to. Disabled targets can’t be chosen.',
			draft.targetId,
			targets.map((target) => ({
				value: String(target.id),
				label: target.name,
				blocked: target.enabled ? '' : 'Disabled'
			})),
			(value) => (draft.targetId = value)
		)}
		{@render duplicateNote()}
	{/if}
{/snippet}

{#snippet scheduleBody()}
	<div class="grid gap-4 {draft.frequency === CUSTOM ? 'sm:grid-cols-2' : ''}">
		<FieldBlock
			id="{id}-frequency"
			label="How Often"
			help="Every Day, Week and Month run at midnight UTC; weeks start on Sunday. Use Custom (Cron) for anything else, like 0 3 * * 1-5 for 3 AM UTC on weekdays."
		>
			<Select.Root
				type="single"
				value={draft.frequency}
				onValueChange={(value) => {
					if (value === CUSTOM && draft.frequency !== CUSTOM) {
						draft.cron = cronOf(draft.frequency, '');
					}
					draft.frequency = value;
				}}
				disabled={saving}
			>
				<Select.Trigger id="{id}-frequency" class="bg-background w-full dark:hover:bg-input/30">
					<span class="truncate">
						{presets().find((preset) => preset.value === draft.frequency)?.label ??
							(draft.frequency === MANUAL ? 'Only When Run Manually' : 'Custom (Cron)')}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each presets() as preset (preset.value)}
						<Select.Item value={preset.value} label={preset.label} />
					{/each}
					<Select.Item value={MANUAL} label="Only When Run Manually" />
					<Select.Item value={CUSTOM} label="Custom (Cron)" />
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{#if draft.frequency === CUSTOM}
			{@const error = problem('cron')}
			<FieldBlock
				id="{id}-cron"
				label="Cron Expression"
				help="Five fields: minute, hour, day of month, month and day of week, in UTC."
				{error}
			>
				<div class="relative" title={cronText && !error ? cronText : undefined}>
					<Input
						id="{id}-cron"
						value={draft.cron}
						placeholder="Cron Expression"
						class="font-mono"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (draft.cron = event.currentTarget.value)}
						onblur={() => touched.add('cron')}
						aria-invalid={error ? true : undefined}
						aria-describedby={error ? `${id}-cron-error` : cronText ? `${id}-cron-text` : undefined}
					/>
					{#if cronText && !error}
						<span
							id="{id}-cron-text"
							class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center font-mono text-sm"
							style="max-width: calc(100% - {draft.cron.length + 4}ch)"
						>
							<span class="truncate font-sans text-xs">{cronText}</span>
						</span>
					{/if}
				</div>
			</FieldBlock>
		{/if}
	</div>
{/snippet}

{#snippet keepBody()}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render number(
			'keepLast',
			'Snapshots to Keep',
			'How many backup snapshots to keep, newest first. Older ones are deleted on this node, and on the target too if Prune on Target is on. 0 keeps every snapshot.'
		)}
		{@render number(
			'keepGenerations',
			'Archived Chains to Keep',
			'When a backup has to start over with a full copy, the old chain is archived on the target. With Prune on Target on, this many archived chains are kept. 0 keeps them all.'
		)}
	</div>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-pruneTarget"
			label="Prune on Target"
			help="Also delete old snapshots and archived chains on the target, keeping the numbers above. When off, the target keeps every backup."
			checked={draft.pruneTarget}
			disabled={saving}
			onChange={(value) => (draft.pruneTarget = value)}
		/>
		<Toggle
			id="{id}-recursive"
			label="Include Child Datasets"
			help={original
				? 'Back up child datasets too. Changing this archives the current backup chain and starts over with a full copy.'
				: 'Back up the dataset’s child datasets too.'}
			checked={draft.mode === 'vm' || draft.mode === 'container' ? true : draft.recursive}
			disabled={saving}
			blocked={draft.mode === 'vm'
				? 'VM backups always include every disk'
				: draft.mode === 'container'
					? 'Container backups always include every volume'
					: ''}
			onChange={(value) => (draft.recursive = value)}
		/>
		<Toggle
			id="{id}-stopFirst"
			label="Stop Guest First"
			help="Stop the VM, jail or containers while the snapshot is taken, then start them again. The copy is consistent, at the cost of a short outage."
			checked={draft.mode === 'dataset' ? false : draft.stopFirst}
			disabled={saving}
			blocked={draft.mode === 'dataset' ? 'Only for VM, jail and container backups' : ''}
			onChange={(value) => (draft.stopFirst = value)}
		/>
		<Toggle
			id="{id}-includeImages"
			label="Include Images"
			help="Save each container’s image in the backup, so it can be restored without its registry, as for images built on this node. Each image takes extra space once, until it changes."
			checked={draft.mode === 'container' ? draft.includeImages : false}
			disabled={saving}
			blocked={draft.mode === 'container' ? '' : 'Only for container backups'}
			onChange={(value) => (draft.includeImages = value)}
		/>
		<div class="sm:col-span-2">
			<Toggle
				id="{id}-enabled"
				label="Enabled"
				help="Only enabled jobs run on their schedule. You can still run a disabled job by hand."
				checked={draft.enabled}
				disabled={saving}
				blocked={!draft.enabled && draftTarget && !draftTarget.enabled
					? `Enable the target ${draftTarget.name} first`
					: ''}
				onChange={(value) => (draft.enabled = value)}
			/>
		</div>
	</div>
{/snippet}

<EditDialog
	title={original ? `Edit ${original.name}` : 'New Backup Job'}
	icon={original ? 'icon-[lucide--pencil]' : 'icon-[mdi--calendar-sync]'}
	description={original
		? 'Change the schedule, retention and options of this backup job.'
		: 'Back up a dataset, VM, jail or container to a backup target on a schedule.'}
	action={original ? 'Save Changes' : 'Create Job'}
	busy={original ? 'Saving…' : 'Creating…'}
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{@const nameError = problem('name')}
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="Shown in the job list, events and restores."
		error={nameError}
	>
		<Input
			id="{id}-name"
			value={draft.name}
			placeholder="Name"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft.name = event.currentTarget.value)}
			onblur={() => touched.add('name')}
			aria-invalid={nameError ? true : undefined}
			aria-describedby={nameError ? `${id}-name-error` : undefined}
		/>
	</FieldBlock>
	{@render section('Source', sourceBody)}
	{@render section('Schedule', scheduleBody)}
	{@render section('Retention and Options', keepBody)}
</EditDialog>
