<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		createReplicationPolicy,
		updateReplicationPolicy,
		type ReplicationPolicyInput
	} from '$lib/api/cluster/replication';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { ReplicationPolicy } from '$lib/types/cluster/replication';
	import { cronToHuman } from '$lib/utils/time';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { typing } from '../../../typing.svelte';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import { CUSTOM, cronIssue, cronOf, MANUAL } from '../../Backups/Jobs/jobs.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import Picker from '../../Permissions/Picker.svelte';
	import type { Option } from '../../Permissions/access.svelte';
	import type { ReplicationData } from '../data.svelte';
	import {
		descriptionTooLong,
		failoverModes,
		guestIcon,
		guestKind,
		guests,
		nodeName,
		ownerOf,
		replicationError,
		scheduleOf,
		schedules,
		scheduleText,
		sourceModes,
		unfencedNodes
	} from '../replication.svelte';

	let {
		policy,
		data,
		onClose,
		onDone
	}: {
		policy?: ReplicationPolicy;
		data: ReplicationData;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	type Step = 'workload' | 'failover' | 'targets' | 'advanced' | 'review';
	type Field =
		| 'name'
		| 'description'
		| 'guest'
		| 'confirmForce'
		| 'targets'
		| 'cron'
		| 'sourceNodeId'
		| 'crashRestartMax'
		| 'poolCapacityPct';

	const STEPS: { id: Step; label: string }[] = [
		{ id: 'workload', label: 'Guest' },
		{ id: 'failover', label: 'Failover' },
		{ id: 'targets', label: 'Targets' },
		{ id: 'advanced', label: 'Advanced' },
		{ id: 'review', label: 'Review' }
	];
	const FIELD_STEP: Record<Field, Step> = {
		name: 'workload',
		description: 'workload',
		guest: 'workload',
		confirmForce: 'failover',
		targets: 'targets',
		cron: 'targets',
		sourceNodeId: 'advanced',
		crashRestartMax: 'advanced',
		poolCapacityPct: 'advanced'
	};

	const id = $props.id();
	const original = untrack(() => policy);
	const editing = original !== undefined;
	let nextKey = 0;

	let step = $state<Step>('workload');
	let name = $state(original?.name ?? '');
	let description = $state(original?.description ?? '');
	let guest = $state(original ? `${original.guestType}:${original.guestId}` : '');
	let enabled = $state(original?.enabled ?? true);
	let failoverMode = $state<ReplicationPolicyInput['failoverMode']>(
		original?.failoverMode ?? 'manual'
	);
	let confirmForce = $state(original?.failoverMode === 'auto_force');
	let targets = $state(
		(original?.targets.length ? original.targets : [{ nodeId: '', weight: 100 }]).map((target) => ({
			key: nextKey++,
			nodeId: target.nodeId,
			weight: String(target.weight)
		}))
	);
	let frequency = $state(scheduleOf(original?.cronExpr ?? '*/15 * * * *'));
	let cron = $state(original?.cronExpr ?? '*/15 * * * *');
	let sourceMode = $state<ReplicationPolicyInput['sourceMode']>(
		original?.sourceMode ?? 'follow_active'
	);
	let sourceNodeId = $state(original?.sourceNodeId ?? '');
	let failbackMode = $state<ReplicationPolicyInput['failbackMode']>(
		original?.failbackMode ?? 'manual'
	);
	let crashRecovery = $state(original?.crashRecovery ?? true);
	let crashRestartMax = $state(String(original?.crashRestartMax ?? 3));
	let poolHealthCheck = $state(original?.poolHealthCheck ?? true);
	let poolCapacityPct = $state(String(original?.poolCapacityPct ?? 90));
	let poolDegradedFailover = $state(original?.poolDegradedFailover ?? false);
	let touched = $state(new Set<Field>());
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let nodes = $derived(data.nodes ?? []);
	let index = $derived(STEPS.findIndex((entry) => entry.id === step));
	let last = $derived(index === STEPS.length - 1);
	let all = $derived(guests(data.resources ?? []));
	let chosen = $derived(all.find((entry) => `${entry.type}:${entry.id}` === guest));
	let guestNode = $derived(editing ? ownerOf(original) : (chosen?.nodeId ?? ''));
	let filled = $derived(targets.filter((target) => target.nodeId));
	let schedule = $derived(cronOf(frequency, cron));
	let cronText = $derived(frequency === CUSTOM && !cronIssue(cron) ? cronToHuman(cron.trim()) : '');
	let others = $derived(nodes.filter((node) => node.nodeUUID !== guestNode));
	let primaryChoices = $derived(
		nodes.filter(
			(node) =>
				node.nodeUUID === guestNode || filled.some((target) => target.nodeId === node.nodeUUID)
		)
	);
	let effectiveFailback = $derived(failoverMode === 'manual' ? 'manual' : failbackMode);
	let unfenced = $derived(
		unfencedNodes(nodes, [guestNode, ...filled.map((target) => target.nodeId)])
	);

	let guestOptions = $derived(
		all.map((entry): Option => {
			const holder = (data.policies ?? []).find(
				(other) =>
					other.guestType === entry.type && other.guestId === entry.id && other.id !== original?.id
			);
			return {
				value: `${entry.type}:${entry.id}`,
				label: entry.name,
				detail: `${guestKind(entry.type)} ${entry.id} · ${entry.node}`,
				icon: guestIcon(entry.type),
				reason: holder
					? `Already protected by ${holder.name}`
					: entry.filesystem
						? 'Uses filesystem storage, which can’t be replicated'
						: undefined
			};
		})
	);

	let issues = $derived<Record<Field, string>>({
		name: !name.trim()
			? 'Required'
			: [...name.trim()].length < 2
				? 'At least 2 characters'
				: [...name.trim()].length > 128
					? 'Up to 128 characters'
					: '',
		description: descriptionTooLong(description) ? 'Up to 1024 bytes' : '',
		guest: editing || chosen ? '' : 'Required',
		confirmForce:
			failoverMode !== 'auto_force'
				? ''
				: !confirmForce
					? 'Required'
					: enabled && unfenced.length
						? `No working fencing on ${unfenced.join(', ')}`
						: '',
		targets: targetsIssue(),
		cron: frequency === CUSTOM ? cronIssue(cron) : '',
		sourceNodeId:
			sourceMode !== 'pinned_primary'
				? ''
				: !sourceNodeId
					? 'Required'
					: primaryChoices.some((node) => node.nodeUUID === sourceNodeId)
						? ''
						: 'Pick the node the guest runs on or one of its targets',
		crashRestartMax: crashRecovery && !whole(crashRestartMax, 1, 100) ? 'From 1 to 100' : '',
		poolCapacityPct: poolHealthCheck && !whole(poolCapacityPct, 11, 99) ? 'From 11 to 99' : ''
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));

	function whole(text: string, min: number, max: number): boolean {
		const value = Number(text);
		return Number.isInteger(value) && value >= min && value <= max;
	}

	function targetsIssue(): string {
		if (filled.length === 0) return 'Add at least one target node';
		if (targets.some((target) => target.nodeId && !whole(target.weight, 1, 1000))) {
			return 'Priorities are whole numbers from 1 to 1000';
		}
		if (guestNode && filled.every((target) => target.nodeId === guestNode)) {
			return `Add a node other than ${nodeName(nodes, guestNode)}`;
		}
		return '';
	}

	function problem(field: Field): string {
		const issue = issues[field];
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function flagged(target: Step): boolean {
		return (Object.keys(FIELD_STEP) as Field[]).some(
			(field) => FIELD_STEP[field] === target && Boolean(problem(field))
		);
	}

	function touch(field: Field) {
		touched = new Set([...touched, field]);
	}

	function go(offset: number) {
		const next = STEPS[index + offset];
		if (next) step = next.id;
	}

	function targetChoices(key: number) {
		const elsewhere = new Set(
			targets.filter((target) => target.key !== key).map((target) => target.nodeId)
		);
		return others.filter((node) => !elsewhere.has(node.nodeUUID));
	}

	function payload(): ReplicationPolicyInput {
		return {
			name: name.trim(),
			description: description.trim(),
			guestType: editing ? original.guestType : (chosen?.type ?? 'vm'),
			guestId: editing ? original.guestId : (chosen?.id ?? 0),
			enabled,
			cronExpr: schedule,
			targets: filled.map((target) => ({ nodeId: target.nodeId, weight: Number(target.weight) })),
			failbackMode: effectiveFailback,
			failoverMode,
			sourceMode,
			sourceNodeId: sourceMode === 'pinned_primary' ? sourceNodeId : '',
			crashRecovery,
			crashRestartMax: crashRecovery ? Number(crashRestartMax) : (original?.crashRestartMax ?? 3),
			poolHealthCheck,
			poolCapacityPct: poolHealthCheck
				? Number(poolCapacityPct)
				: (original?.poolCapacityPct ?? 90),
			poolDegradedFailover: poolHealthCheck && poolDegradedFailover
		};
	}

	async function save() {
		attempted = true;
		if (saving) return;
		if (!valid) {
			const first = STEPS.find((entry) => flagged(entry.id));
			if (first) step = first.id;
			return;
		}
		const fallback = editing ? 'The policy couldn’t be saved.' : 'The policy couldn’t be created.';
		const input = payload();
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = editing
				? await updateReplicationPolicy(original.id, input)
				: await createReplicationPolicy(input);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = replicationError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(editing ? `Saved ${input.name}` : `Created ${input.name}`, {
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

	function onsubmit(event: SubmitEvent) {
		event.preventDefault();
		if (!last) go(1);
		else void save();
	}
</script>

{#snippet number(
	field: Field,
	label: string,
	help: string,
	value: string,
	set: (value: string) => void
)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			type="number"
			{value}
			placeholder={label}
			disabled={saving}
			oninput={(event) => set(event.currentTarget.value)}
			onblur={() => touch(field)}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		/>
	</FieldBlock>
{/snippet}

{#snippet cards(
	label: string,
	value: string,
	options: readonly { value: string; label: string; description: string }[],
	set: (value: string) => void,
	danger = ''
)}
	<RadioGroup.Root
		{value}
		onValueChange={set}
		disabled={saving}
		class="grid gap-2"
		aria-label={label}
	>
		{#each options as option (option.value)}
			<label
				for="{id}-{label}-{option.value}"
				class="has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 {option.value ===
				danger
					? 'has-[[data-state=checked]]:border-red-500/60'
					: 'has-[[data-state=checked]]:border-primary'}"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm font-medium">{option.label}</span>
					<RadioGroup.Item value={option.value} id="{id}-{label}-{option.value}" />
				</span>
				<span class="text-muted-foreground text-xs leading-snug">{option.description}</span>
			</label>
		{/each}
	</RadioGroup.Root>
{/snippet}

{#snippet workloadStep()}
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="Shown in the list and in replication events."
		error={problem('name')}
	>
		<Input
			id="{id}-name"
			value={name}
			placeholder="Policy Name"
			autocomplete="off"
			disabled={saving}
			oninput={(event) => (name = event.currentTarget.value)}
			onblur={() => touch('name')}
			aria-invalid={problem('name') ? true : undefined}
			aria-describedby={problem('name') ? `${id}-name-error` : undefined}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Optional notes, up to 1024 bytes."
		error={problem('description')}
	>
		<Textarea
			id="{id}-description"
			value={description}
			placeholder="Optional"
			rows={2}
			disabled={saving}
			oninput={(event) => (description = event.currentTarget.value)}
			onblur={() => touch('description')}
			aria-invalid={problem('description') ? true : undefined}
		/>
	</FieldBlock>
	{#if editing}
		<FieldBlock
			id="{id}-guest"
			label="Guest"
			help="A policy always protects the same guest. To protect another, create a new policy."
			labelFor={false}
		>
			<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
				<Fact label={guestKind(original.guestType)}>
					{#if chosen}
						{chosen.name}
						<span class="text-muted-foreground font-mono text-xs">{original.guestId}</span>
					{:else}
						{guestKind(original.guestType)} {original.guestId}
					{/if}
				</Fact>
				<Fact label="Active On" value={nodeName(nodes, ownerOf(original))} />
			</dl>
		</FieldBlock>
	{:else}
		<FieldBlock
			id="{id}-guest"
			label="Guest"
			help="The VM or jail to keep a copy of on other nodes. Sylve finds the node it runs on."
			error={problem('guest')}
		>
			<Picker
				id="{id}-guest"
				value={guest}
				options={guestOptions}
				placeholder="Choose a VM or Jail"
				search="Search VMs and jails…"
				empty={data.resources === null ? 'Loading…' : 'No VMs or jails match.'}
				disabled={saving}
				invalid={Boolean(problem('guest'))}
				describedBy={problem('guest') ? `${id}-guest-error` : undefined}
				onChange={(value) => {
					guest = value;
					targets = targets.map((target) =>
						target.nodeId === all.find((entry) => `${entry.type}:${entry.id}` === value)?.nodeId
							? { ...target, nodeId: '' }
							: target
					);
				}}
			/>
		</FieldBlock>
	{/if}
	<Toggle
		id="{id}-enabled"
		label="Enabled"
		help="When off, nothing is copied and the guest isn’t protected. Settings and replicas are kept."
		checked={enabled}
		disabled={saving}
		onChange={(value) => (enabled = value)}
	/>
{/snippet}

{#snippet failoverStep()}
	<FieldBlock
		id="{id}-failover"
		label="When the Active Node Fails"
		help="Whether Sylve may move the guest to another node without an admin."
		labelFor={false}
	>
		{@render cards(
			'failover',
			failoverMode,
			failoverModes(),
			(value) => {
				failoverMode = value as ReplicationPolicyInput['failoverMode'];
				if (value !== 'auto_force') confirmForce = false;
			},
			'auto_force'
		)}
	</FieldBlock>
	{#if failoverMode === 'auto_force'}
		<div class="rounded-md border border-red-500/40 bg-red-500/5">
			<Toggle
				id="{id}-confirmForce"
				label="I Understand Automatic Force Recovery Can Lose the Newest Writes"
				help="Force recovery starts the guest from the freshest copy on another node. Anything written after that copy is lost. Every node it uses needs working fencing, or the old copy may still be running."
				checked={confirmForce}
				disabled={saving}
				onChange={(value) => (confirmForce = value)}
			/>
		</div>
		{#if enabled && unfenced.length}
			<p class="text-destructive text-xs">
				Automatic force recovery needs working fencing on every node it uses. Missing on {unfenced.join(
					', '
				)}.
			</p>
		{:else if problem('confirmForce')}
			<p id="{id}-confirmForce-error" class="text-destructive text-xs">
				Tick this to use automatic force recovery.
			</p>
		{/if}
	{/if}
{/snippet}

{#snippet targetsStep()}
	<FieldBlock id="{id}-targets" label="Replicate To" error={problem('targets')} labelFor={false}>
		{#snippet extra()}
			<BlockedButton
				label="Add Target"
				icon="icon-[lucide--plus]"
				variant="outline"
				class="w-39"
				reason={saving
					? 'Wait until the policy is saved'
					: targets.length >= others.length
						? 'Every other node is already a target'
						: ''}
				onclick={() => (targets = [...targets, { key: nextKey++, nodeId: '', weight: '100' }])}
			/>
		{/snippet}
		<ul class="space-y-2" aria-labelledby="{id}-targets-heading">
			{#each targets as target, position (target.key)}
				<li class="grid grid-cols-[minmax(0,1fr)_7rem_auto] items-center gap-2">
					<Select.Root
						type="single"
						value={target.nodeId}
						onValueChange={(value) => (target.nodeId = value)}
						disabled={saving}
					>
						<Select.Trigger
							class="bg-background h-9 w-full dark:hover:bg-input/30"
							aria-label="Target node {position + 1}"
						>
							<span class="truncate {target.nodeId ? '' : 'text-muted-foreground'}">
								{target.nodeId ? nodeName(nodes, target.nodeId) : 'Choose a Node'}
							</span>
						</Select.Trigger>
						<Select.Content class="z-60">
							{#each targetChoices(target.key) as node (node.nodeUUID)}
								<Select.Item value={node.nodeUUID} label={node.hostname}>
									{node.hostname}
									{#if node.status !== 'online'}
										<span class="text-muted-foreground ml-auto text-xs">Offline</span>
									{/if}
								</Select.Item>
							{:else}
								<p class="text-muted-foreground px-2 py-1.5 text-sm">No other nodes.</p>
							{/each}
						</Select.Content>
					</Select.Root>
					<Input
						type="number"
						value={target.weight}
						placeholder="Priority"
						min={1}
						max={1000}
						disabled={saving}
						aria-label="Priority of target {position + 1}"
						oninput={(event) => (target.weight = event.currentTarget.value)}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="hover:text-destructive size-9"
						disabled={saving || targets.length <= 1}
						aria-label="Remove target {position + 1}"
						onclick={() => (targets = targets.filter((entry) => entry.key !== target.key))}
					>
						<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
					</Button>
				</li>
			{/each}
		</ul>
	</FieldBlock>
	<div class="grid gap-4 {frequency === CUSTOM ? 'sm:grid-cols-2' : ''}">
		<FieldBlock
			id="{id}-frequency"
			label="How Often"
			help="How often the latest changes are copied to the targets. Every Day, Week and Month run at midnight UTC. Use Custom (Cron) for anything else."
		>
			<Select.Root
				type="single"
				value={frequency}
				onValueChange={(value) => {
					if (value === CUSTOM && frequency !== CUSTOM) cron = cronOf(frequency, '');
					frequency = value;
				}}
				disabled={saving}
			>
				<Select.Trigger id="{id}-frequency" class="bg-background h-9 w-full dark:hover:bg-input/30">
					<span class="truncate">
						{schedules().find((preset) => preset.value === frequency)?.label ??
							(frequency === MANUAL ? 'Only When Run Manually' : 'Custom (Cron)')}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each schedules() as preset (preset.value)}
						<Select.Item value={preset.value} label={preset.label} />
					{/each}
					<Select.Item value={MANUAL} label="Only When Run Manually" />
					<Select.Item value={CUSTOM} label="Custom (Cron)" />
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{#if frequency === MANUAL}
			<p class="text-muted-foreground text-xs">
				Without a schedule, a copy counts as ready for only 5 minutes after each sync. After that,
				Sylve won’t fail over to it until you run Sync Now again.
			</p>
		{/if}
		{#if frequency === CUSTOM}
			<FieldBlock
				id="{id}-cron"
				label="Cron Expression"
				help="Five fields: minute, hour, day of month, month and day of week, in UTC."
				error={problem('cron')}
			>
				<div class="relative" title={cronText || undefined}>
					<Input
						id="{id}-cron"
						value={cron}
						placeholder="Cron Expression"
						class="font-mono"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (cron = event.currentTarget.value)}
						onblur={() => touch('cron')}
						aria-invalid={problem('cron') ? true : undefined}
						aria-describedby={problem('cron') ? `${id}-cron-error` : undefined}
					/>
					{#if cronText && !problem('cron')}
						<span
							class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center font-mono text-sm"
							style="max-width: calc(100% - {cron.length + 4}ch)"
						>
							<span class="truncate font-sans text-xs">{cronText}</span>
						</span>
					{/if}
				</div>
			</FieldBlock>
		{/if}
	</div>
{/snippet}

{#snippet advancedStep()}
	<FieldBlock
		id="{id}-source"
		label="Replicate From"
		help="Which node copies are taken from in normal operation."
		labelFor={false}
	>
		{@render cards('source', sourceMode, sourceModes(), (value) => {
			sourceMode = value as ReplicationPolicyInput['sourceMode'];
		})}
	</FieldBlock>
	{#if sourceMode === 'pinned_primary'}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-sourceNodeId"
				label="Preferred Primary"
				help="The node the guest should normally run on."
				error={problem('sourceNodeId')}
			>
				<Select.Root
					type="single"
					value={sourceNodeId}
					onValueChange={(value) => (sourceNodeId = value)}
					disabled={saving}
				>
					<Select.Trigger
						id="{id}-sourceNodeId"
						class="bg-background aria-invalid:border-destructive h-9 w-full dark:hover:bg-input/30"
						aria-invalid={problem('sourceNodeId') ? true : undefined}
					>
						<span class="truncate {sourceNodeId ? '' : 'text-muted-foreground'}">
							{sourceNodeId ? nodeName(nodes, sourceNodeId) : 'Choose a Node'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each primaryChoices as node (node.nodeUUID)}
							<Select.Item value={node.nodeUUID} label={node.hostname} />
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
			<FieldBlock
				id="{id}-failback"
				label="When It Comes Back"
				help={failoverMode === 'manual'
					? 'With manual failover, the guest only moves when an admin moves it.'
					: 'What happens after the guest moved away and the preferred primary has a ready copy again.'}
			>
				<Select.Root
					type="single"
					value={effectiveFailback}
					onValueChange={(value) =>
						(failbackMode = value as ReplicationPolicyInput['failbackMode'])}
					disabled={saving || failoverMode === 'manual'}
				>
					<Select.Trigger
						id="{id}-failback"
						class="bg-background h-9 w-full dark:hover:bg-input/30"
					>
						<span class="truncate">
							{effectiveFailback === 'auto'
								? 'Move Back Automatically'
								: 'Stay Until an Admin Moves It'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						<Select.Item value="manual" label="Stay Until an Admin Moves It" />
						<Select.Item value="auto" label="Move Back Automatically" />
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		</div>
	{/if}
	<div class="grid gap-x-4 gap-y-2 sm:grid-cols-2">
		<div class="order-1 sm:order-none">
			<Toggle
				id="{id}-crashRecovery"
				label="Restart Crashed Guests"
				help="Detect a crashed guest and restart it on the same node. After too many restarts, move it to another node."
				checked={crashRecovery}
				disabled={saving}
				onChange={(value) => (crashRecovery = value)}
			/>
		</div>
		<div class="order-3 sm:order-none">
			<Toggle
				id="{id}-poolHealthCheck"
				label="Watch Pool Health"
				help="Watch the guest's ZFS pools. A DEGRADED pool raises a warning, unless Also Move When DEGRADED is on. In an automatic mode, a pool that stays too full hands the guest to a replica with room. With Auto (force), a broken pool stops the guest and starts it from the last good copy on a replica, losing the newest writes. Manual mode only warns."
				checked={poolHealthCheck}
				disabled={saving}
				onChange={(value) => (poolHealthCheck = value)}
			/>
		</div>
		<div class="order-5 sm:order-none sm:col-span-2">
			<Toggle
				id="{id}-poolDegradedFailover"
				label="Also Move When DEGRADED"
				help="Hand the guest off to a replica when its pool loses redundancy, instead of only warning."
				checked={poolHealthCheck && poolDegradedFailover}
				disabled={saving || !poolHealthCheck || failoverMode === 'manual'}
				onChange={(value) => (poolDegradedFailover = value)}
			/>
		</div>
		{#if crashRecovery}
			<div class="order-2 flex flex-col justify-end sm:order-none sm:col-start-1">
				{@render number(
					'crashRestartMax',
					'Restarts Before Moving',
					'How many times to restart it on the same node before moving it.',
					crashRestartMax,
					(value) => (crashRestartMax = value)
				)}
			</div>
		{/if}
		{#if poolHealthCheck}
			<div class="order-4 flex flex-col justify-end sm:order-none sm:col-start-2">
				{@render number(
					'poolCapacityPct',
					'Move When Full (%)',
					'How full the pool can get, in percent, before the guest is moved.',
					poolCapacityPct,
					(value) => (poolCapacityPct = value)
				)}
			</div>
		{/if}
	</div>
{/snippet}

{#snippet reviewStep()}
	<div class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
		<dl class="grid content-start gap-3">
			<Fact label="Name" value={name.trim() || '—'} muted={!name.trim()} />
			<Fact label="Replicate To">
				{#if filled.length}
					{filled
						.map((target) => `${nodeName(nodes, target.nodeId)} (${target.weight})`)
						.join(', ')}
				{:else}
					<span class="text-muted-foreground">—</span>
				{/if}
			</Fact>
			<Fact
				label="When the Active Node Fails"
				value={failoverModes().find((mode) => mode.value === failoverMode)?.label}
			/>
			<Fact
				label="Restart Crashed Guests"
				value={crashRecovery ? `Yes, up to ${crashRestartMax} times` : 'No'}
			/>
			<Fact label="Enabled" value={enabled ? 'Yes' : 'No'} />
		</dl>
		<dl class="grid content-start gap-3">
			<Fact label="Guest">
				{#if editing}
					{chosen?.name ?? `${guestKind(original.guestType)} ${original.guestId}`}
				{:else if chosen}
					{chosen.name}
					<span class="text-muted-foreground text-xs"
						>{guestKind(chosen.type)} {chosen.id} · {chosen.node}</span
					>
				{:else}
					<span class="text-muted-foreground">—</span>
				{/if}
			</Fact>
			<Fact label="How Often" value={scheduleText(schedule)} />
			<Fact label="Replicate From">
				{sourceModes().find((mode) => mode.value === sourceMode)?.label}
				{#if sourceMode === 'pinned_primary'}
					<span class="text-muted-foreground text-xs">
						{sourceNodeId ? nodeName(nodes, sourceNodeId) : '—'} · {effectiveFailback === 'auto'
							? 'moves back automatically'
							: 'stays until moved'}
					</span>
				{/if}
			</Fact>
			<Fact
				label="Watch Pool Health"
				value={poolHealthCheck
					? `Yes, move at ${poolCapacityPct}%${poolDegradedFailover ? ', also when DEGRADED' : ''}`
					: 'No'}
			/>
		</dl>
		{#if description.trim()}
			<dl class="sm:col-span-2">
				<Fact label="Description" value={description.trim()} />
			</dl>
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[min(42rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior="ignore"
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" {onsubmit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="icon-[carbon--ibm-data-replication] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">{editing ? `Edit ${original.name}` : 'New Policy'}</span
						>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{editing ? 'Change this replication policy.' : 'Keep copies of a guest on other nodes.'}
					</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
			<div class="flex min-h-0 flex-1 flex-col md:flex-row">
				<nav
					class="flex shrink-0 gap-1 overflow-x-auto border-b p-2 md:w-48 md:flex-col md:overflow-visible md:border-r md:border-b-0"
					aria-label="Steps"
				>
					{#each STEPS as entry, position (entry.id)}
						{@const warn = flagged(entry.id)}
						<button
							type="button"
							class="focus-visible:ring-ring flex shrink-0 items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-sm focus-visible:ring-2 focus-visible:outline-none {entry.id ===
							step
								? 'bg-muted text-foreground font-medium'
								: 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'}"
							aria-current={entry.id === step ? 'step' : undefined}
							onclick={() => (step = entry.id)}
						>
							<span
								class="flex size-6 shrink-0 items-center justify-center rounded-full border text-xs tabular-nums {warn
									? 'border-destructive text-destructive'
									: entry.id === step
										? 'border-primary text-primary'
										: ''}"
								aria-hidden="true"
							>
								{#if warn}
									<span class="icon-[lucide--alert-circle] size-3.5"></span>
								{:else}
									{position + 1}
								{/if}
							</span>
							<span class="truncate">{entry.label}</span>
							{#if warn}
								<span class="sr-only">(needs attention)</span>
							{/if}
						</button>
					{/each}
				</nav>
				<ScrollArea
					class="flex min-h-0 flex-1 flex-col"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{
						class: 'min-h-0 flex-1 overscroll-contain',
						role: 'region',
						'aria-label': STEPS[index]?.label ?? 'Policy settings',
						tabindex: 0
					}}
				>
					<div class="space-y-4 p-4">
						{#if step === 'workload'}
							{@render workloadStep()}
						{:else if step === 'failover'}
							{@render failoverStep()}
						{:else if step === 'targets'}
							{@render targetsStep()}
						{:else if step === 'advanced'}
							{@render advancedStep()}
						{:else}
							{@render reviewStep()}
						{/if}
					</div>
				</ScrollArea>
			</div>
			{#if saveError}
				<div class="shrink-0 space-y-2 border-t px-4 py-3" role="alert">
					<p class="text-destructive text-sm break-words">{saveError}</p>
					{#if saveDetail}
						<details class="text-muted-foreground text-xs">
							<summary class="cursor-pointer select-none">Technical Details</summary>
							<p class="mt-1 font-mono break-all">{saveDetail}</p>
						</details>
					{/if}
				</div>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				<Button
					type="button"
					variant="outline"
					class="h-9"
					disabled={saving || index === 0}
					onclick={() => go(-1)}
				>
					Back
				</Button>
				<div class="flex items-center gap-2">
					{#if !last}
						<Button type="submit" variant="outline" class="h-9" disabled={saving}>Next</Button>
					{/if}
					<Button
						type="button"
						class="h-9 gap-2"
						disabled={saving || (attempted && !valid)}
						onclick={() => void save()}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							{editing ? 'Saving…' : 'Creating…'}
						{:else}
							{editing ? 'Save Changes' : 'Create Policy'}
						{/if}
					</Button>
				</div>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
