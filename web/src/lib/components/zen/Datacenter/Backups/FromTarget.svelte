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
		listBackupTargetDatasets,
		listBackupTargetDatasetSnapshots,
		restoreBackupFromTarget
	} from '$lib/api/cluster/backups';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { SnapshotInfo } from '$lib/types/cluster/backups';
	import { APIRequestError, isAPIResponse } from '$lib/utils/http';
	import { getNextGuestId } from '$lib/utils/vm/vm';
	import { snapshotGenerationKey } from '$lib/utils/zfs';
	import { watch } from 'runed';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../typing.svelte';
	import type { BackupData } from './data.svelte';
	import Picker from './Jobs/Picker.svelte';
	import Points from './Points.svelte';
	import {
		destinationIssue,
		groups,
		guestIssue,
		guestOwners,
		restoreError,
		sourcePool,
		type Group
	} from './restore';
	import { pointDate, technicalDetail } from './shared';

	let {
		data,
		localName,
		initialTarget = 0,
		onClose,
		onDone
	}: {
		data: BackupData;
		localName: string;
		initialTarget?: number;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	type Field = 'destination' | 'guest' | 'pool' | 'point' | 'stack' | 'subnet';

	const id = $props.id();
	const fallback = 'The restore couldn’t be started.';
	const firstTarget = untrack(
		() =>
			data.targets?.find((target) => target.id === initialTarget && target.enabled) ??
			data.targets?.find((target) => target.enabled)
	);

	let targetId = $state(firstTarget ? String(firstTarget.id) : '');
	let backups = $state.raw<Group[] | null>(null);
	let listError = $state('');
	let listDetail = $state('');
	let running = $state.raw<number[] | null>(null);
	let checkingRunning = $state(false);
	let dataset = $state('');
	let points = $state.raw<SnapshotInfo[]>([]);
	let pointsLoading = $state(false);
	let pointsError = $state('');
	let picked = $state('');
	let cursor = $state('');
	let more = $state(false);
	let loadingMore = $state(false);
	let moreError = $state('');
	let node = $state(untrack(() => data.details?.nodeId ?? ''));
	let pools = $state.raw<string[] | null>(null);
	let poolsFailed = $state(false);
	let pool = $state('');
	let guest = $state('');
	let network = $state(true);
	let copy = $state(false);
	let stackName = $state('');
	let subnet = $state('');
	let destination = $state('');
	let passphrase = $state('');
	let remember = $state(false);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let operation = { id: '', key: '' };
	let targetRound = 0;
	let pointsRound = 0;
	let poolsRound = 0;
	let closed = false;

	onDestroy(() => (closed = true));

	let targets = $derived(data.targets ?? []);
	let target = $derived(targets.find((entry) => String(entry.id) === targetId));
	let group = $derived(backups?.find((entry) => entry.dataset === dataset));
	let guestKind = $derived(group?.kind === 'dataset' ? null : (group?.kind ?? null));
	let guestLabel = $derived(
		guestKind === 'vm' ? 'VM' : guestKind === 'container' ? 'Container' : 'Jail'
	);
	let stackCopy = $derived(guestKind === 'container' && copy && Boolean(group?.stack));
	let point = $derived(points.find((entry) => entry.name === picked));
	let encrypted = $derived(Boolean(point?.encrypted || group?.encrypted));
	let lineageRunning = $derived(
		Boolean(group && group.jobId > 0 && running?.includes(group.jobId))
	);

	function nodeName(nodeId: string): string {
		return (
			data.names.get(nodeId) || (nodeId === data.details?.nodeId ? localName : nodeId.slice(0, 8))
		);
	}

	let nodes = $derived.by(() => {
		const details = data.details;
		if (!details || !data.clustered) return [];
		return details.nodes
			.map((entry) => {
				const health = data.nodes?.find((item) => item.nodeUUID === entry.id);
				return {
					value: entry.id,
					label: nodeName(entry.id),
					blocked: health && health.status !== 'online' ? 'Offline' : ''
				};
			})
			.sort((a, b) => Number(b.value === details.nodeId) - Number(a.value === details.nodeId));
	});
	let at = $derived(node || data.details?.nodeId || '');
	let host = $derived(data.clustered ? (data.names.get(at) ?? '') : '');
	let used = $derived(guestOwners(data.details?.nodes ?? [], data.nodes ?? [], nodeName));
	let blockedPoint = $derived(
		point?.legacy && guestKind === 'vm'
			? 'This backup point is too old to restore a VM safely: it can’t prove every disk is complete.'
			: ''
	);
	let destinationPath = $derived(
		guestKind
			? `${pool}/sylve/${guestKind === 'vm' ? 'virtual-machines' : guestKind === 'container' ? 'containers' : 'jails'}/${guest.trim()}`
			: destination.trim()
	);

	let issues = $derived<Record<Field, string>>({
		destination: guestKind ? '' : destinationIssue(destination),
		guest: !guestKind
			? ''
			: guestKind === 'container' && !copy && used.has(Number(guest))
				? `In use on ${used.get(Number(guest))}; restore it as a copy`
				: guestIssue(guest, used),
		pool: guestKind && !pool ? 'Required' : '',
		point: point ? '' : 'Required',
		stack: !stackCopy
			? ''
			: !stackName.trim()
				? 'Required'
				: /^[A-Za-z0-9][A-Za-z0-9-]{0,62}$/.test(stackName.trim())
					? ''
					: 'Use letters, digits and dashes',
		subnet:
			!stackCopy || !subnet.trim() || /^\d{1,3}(\.\d{1,3}){3}\/\d{1,2}$/.test(subnet.trim())
				? ''
				: 'Use CIDR notation, like 10.89.5.0/24'
	});

	function problem(field: Field): string {
		if (typing(`${id}-${field}`)) return '';
		const issue = issues[field];
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	let ready = $derived(
		Boolean(group && point) &&
			!blockedPoint &&
			!lineageRunning &&
			running !== null &&
			!pointsLoading &&
			Boolean(at || !data.clustered)
	);

	function failureText(error: unknown, text: string): { message: string; detail: string } {
		if (error instanceof APIRequestError) {
			return { message: text, detail: technicalDetail(error.response) || error.message };
		}
		return { message: text, detail: error instanceof Error ? error.message : '' };
	}

	async function loadRunning(id: number, round: number) {
		checkingRunning = true;
		const result = await getTargetRunningJobIds(id).catch(() => null);
		if (closed || round !== targetRound) return;
		running = result;
		checkingRunning = false;
	}

	async function loadTarget() {
		const round = ++targetRound;
		pointsRound++;
		backups = null;
		listError = '';
		listDetail = '';
		running = null;
		dataset = '';
		points = [];
		picked = '';
		const id = Number(targetId);
		if (!id) return;
		void loadRunning(id, round);
		try {
			const list = await listBackupTargetDatasets(id);
			if (closed || round !== targetRound) return;
			backups = groups(list, data.jobs ?? []);
			if (backups[0]) choose(backups[0].dataset);
		} catch (error) {
			if (closed || round !== targetRound) return;
			const failure = failureText(
				error,
				`The backups on ${target?.name ?? 'this target'} couldn’t be listed`
			);
			listError = failure.message;
			listDetail = failure.detail;
		}
	}

	function choose(value: string) {
		dataset = value;
		const entry = backups?.find((item) => item.dataset === value);
		if (entry && entry.kind !== 'dataset') {
			const owners = used;
			copy = entry.kind === 'container' && owners.has(entry.guest);
			stackName = entry.stack ? `${entry.stack}-restore` : '';
			subnet = '';
			guest = String(
				entry.guest > 0 && !owners.has(entry.guest) ? entry.guest : getNextGuestId(data.nodes ?? [])
			);
			const from = sourcePool(entry.dataset);
			if (pools?.includes(from)) pool = from;
		} else {
			destination = '';
		}
		touched.clear();
		void loadPoints();
	}

	async function loadPoints() {
		const round = ++pointsRound;
		const id = Number(targetId);
		const value = dataset;
		points = [];
		picked = '';
		cursor = '';
		more = false;
		moreError = '';
		pointsError = '';
		if (!id || !value) return;
		pointsLoading = true;
		try {
			const page = await listBackupTargetDatasetSnapshots(id, value);
			if (closed || round !== pointsRound) return;
			points = page.items;
			cursor = page.nextCursor;
			more = page.hasMore && cursor !== '';
			picked = points[points.length - 1]?.name ?? '';
		} catch (error) {
			if (closed || round !== pointsRound) return;
			pointsError = failureText(error, 'The backup points couldn’t be loaded').message;
		} finally {
			if (!closed && round === pointsRound) pointsLoading = false;
		}
	}

	async function loadOlder() {
		if (!more || loadingMore) return;
		const round = pointsRound;
		loadingMore = true;
		moreError = '';
		try {
			const page = await listBackupTargetDatasetSnapshots(Number(targetId), dataset, cursor);
			if (closed || round !== pointsRound) return;
			const known = new Set(points.map((entry) => entry.name));
			const empty = points.length === 0;
			points = [...page.items.filter((entry) => !known.has(entry.name)), ...points];
			cursor = page.nextCursor;
			more = page.hasMore && cursor !== '';
			if (empty) picked = points[points.length - 1]?.name ?? '';
		} catch {
			if (!closed && round === pointsRound) moreError = 'Older points couldn’t be loaded';
		} finally {
			if (!closed && round === pointsRound) loadingMore = false;
		}
	}

	async function loadPools() {
		const round = ++poolsRound;
		pools = null;
		poolsFailed = false;
		if (data.clustered && !host) return;
		const result = await getPoolsResult(false, { hostname: host || undefined }).catch(() => null);
		if (closed || round !== poolsRound) return;
		if (!result || isAPIResponse(result)) {
			poolsFailed = true;
			return;
		}
		pools = result.map((entry) => entry.name);
		const from = group ? sourcePool(group.dataset) : '';
		if (!pools.includes(pool)) pool = pools.includes(from) ? from : (pools[0] ?? '');
	}

	watch(
		() => targetId,
		() => void loadTarget()
	);
	watch(
		() => host,
		() => void loadPools()
	);

	async function submit() {
		attempted = true;
		if (saving || !ready || !group || !point || Object.values(issues).some(Boolean)) return;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const id = Number(targetId);
			const active = await getTargetRunningJobIds(id).catch(() => null);
			if (closed) return;
			if (active === null) {
				saveError = 'Sylve couldn’t check for running backups. Try again.';
				return;
			}
			running = active;
			if (group.jobId > 0 && active.includes(group.jobId)) return;
			const request = {
				remoteDataset: group.dataset,
				snapshot: point.name,
				destinationDataset: destinationPath,
				restoreNodeId: at,
				restoreNetwork: guestKind ? network : true,
				...(guestKind === 'container' && copy
					? {
							containerCopy: true,
							containerStack: stackName.trim(),
							containerSubnet: subnet.trim()
						}
					: {})
			};
			const key = JSON.stringify({ id, ...request });
			if (operation.key !== key) operation = { id: crypto.randomUUID(), key };
			const response = await restoreBackupFromTarget(id, {
				...request,
				operationId: operation.id,
				encryptionKey: encrypted ? passphrase : '',
				encryptionKeyFormat: 'passphrase',
				rememberEncryptionKey: encrypted && Boolean(passphrase) && remember
			});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = restoreError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success('Restore started. Its progress shows in Backups › Events.', {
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
		<h3 class="text-sm font-semibold">{title}</h3>
		{@render body()}
	</section>
{/snippet}

{#snippet status(
	tone: 'amber' | 'muted' | 'error',
	body: string,
	action?: () => void,
	label?: string
)}
	<div
		class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2.5 text-sm {tone === 'amber'
			? 'border-amber-500/40 bg-amber-500/10'
			: tone === 'muted'
				? 'bg-muted/40'
				: ''}"
		role={tone === 'error' ? 'alert' : 'status'}
	>
		<span class="min-w-0 flex-1 break-words {tone === 'error' ? 'text-destructive' : ''}">
			{body}
		</span>
		{#if action}
			<Button variant="outline" size="sm" onclick={action}>{label}</Button>
		{/if}
	</div>
{/snippet}

{#snippet backupBody()}
	<div class="grid gap-4 sm:grid-cols-[minmax(0,13rem)_minmax(0,1fr)]">
		<FieldBlock
			id="{id}-target"
			label="Target"
			help="The backup server to restore from. Disabled targets can’t be used."
		>
			<Select.Root
				type="single"
				value={targetId}
				onValueChange={(value) => (targetId = value)}
				disabled={saving}
			>
				<Select.Trigger id="{id}-target" class="bg-background w-full dark:hover:bg-input/30">
					<span class="truncate {target ? '' : 'text-muted-foreground'}">
						{target?.name ?? 'Choose a target'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each targets as entry (entry.id)}
						<Select.Item value={String(entry.id)} label={entry.name} disabled={!entry.enabled}>
							<span class="truncate">{entry.name}</span>
							{#if !entry.enabled}
								<span class="text-muted-foreground ml-auto text-xs">Disabled</span>
							{/if}
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		<FieldBlock
			id="{id}-backup"
			label="Backup"
			help="Everything backed up to this target, including backups whose job was deleted. VMs, jails and containers come back as new guests."
		>
			<Picker
				id="{id}-backup"
				choices={listError
					? []
					: (backups?.map((entry) => ({
							value: entry.dataset,
							label: entry.label,
							detail:
								entry.kind === 'dataset'
									? entry.count
										? `${entry.count} points`
										: ''
									: entry.members > 1
										? `Stack · ${entry.members} containers`
										: String(entry.guest),
							icon: entry.icon
						})) ?? null)}
				value={dataset}
				placeholder="Choose a backup"
				search="Search backups…"
				empty={listError ? 'Couldn’t list the backups.' : 'No backups on this target.'}
				disabled={saving || !targetId}
				onRetry={() => void loadTarget()}
				onPick={choose}
			/>
		</FieldBlock>
	</div>
	{#if listError}
		<div class="space-y-2">
			{@render status('error', listError, () => void loadTarget(), 'Try Again')}
			{#if listDetail}
				<details class="text-muted-foreground text-xs">
					<summary class="cursor-pointer select-none">Technical Details</summary>
					<p class="mt-1 font-mono break-all">{listDetail}</p>
				</details>
			{/if}
		</div>
	{:else if backups && backups.length === 0}
		{@render status('muted', `There are no backups on ${target?.name ?? 'this target'} yet.`)}
	{:else if group}
		{#if running === null && !checkingRunning}
			{@render status(
				'amber',
				'Sylve couldn’t check for running backups, so restoring is off until it can.',
				() => void loadRunning(Number(targetId), targetRound),
				'Check Again'
			)}
		{:else if lineageRunning}
			{@render status(
				'amber',
				'A backup of this is running. You can restore once it finishes.',
				() => void loadRunning(Number(targetId), targetRound),
				'Check Again'
			)}
		{/if}
		{#if pointsLoading}
			<div class="space-y-2" role="status">
				<span class="sr-only">Loading the backup points</span>
				{#each [0, 1, 2] as row (row)}
					<span class="bg-muted block h-11 animate-pulse rounded-md" aria-hidden="true"></span>
				{/each}
			</div>
		{:else if pointsError}
			{@render status('error', pointsError, () => void loadPoints(), 'Try Again')}
		{:else if points.length === 0 && !more}
			{@render status('muted', 'This backup has no points yet. A backup may still be running.')}
		{:else}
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
		{/if}
	{/if}
{/snippet}

{#snippet destinationBody()}
	<div class="grid gap-4 {data.clustered ? 'sm:grid-cols-[minmax(0,13rem)_minmax(0,1fr)]' : ''}">
		{#if data.clustered}
			<FieldBlock id="{id}-node" label="Node" help="The node the data is restored on.">
				<Select.Root
					type="single"
					value={at}
					onValueChange={(value) => (node = value)}
					disabled={saving}
				>
					<Select.Trigger id="{id}-node" class="bg-background w-full dark:hover:bg-input/30">
						<span class="truncate"
							>{nodes.find((entry) => entry.value === at)?.label ?? 'Choose a node'}</span
						>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each nodes as entry (entry.value)}
							<Select.Item
								value={entry.value}
								label={entry.label}
								disabled={Boolean(entry.blocked)}
							>
								<span class="truncate">{entry.label}</span>
								{#if entry.blocked}
									<span class="text-muted-foreground ml-auto text-xs">{entry.blocked}</span>
								{/if}
							</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{/if}
		{#if guestKind}
			{@const poolError = problem('pool')}
			{@const guestError = problem('guest')}
			<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_8rem]">
				<FieldBlock
					id="{id}-pool"
					label="Pool"
					help={guestKind === 'vm'
						? 'Where the VM’s main disk goes. Disks that were on other pools keep their pool names, which must exist on this node.'
						: guestKind === 'container'
							? 'The pool the containers, their volumes and the stack’s folders are restored to.'
							: 'The pool the jail is restored to.'}
					error={poolsFailed ? 'Couldn’t load' : poolError}
				>
					<Select.Root
						type="single"
						value={pool}
						onValueChange={(value) => {
							pool = value;
							touched.add('pool');
						}}
						disabled={saving || !pools?.length}
					>
						<Select.Trigger
							id="{id}-pool"
							class="bg-background w-full dark:hover:bg-input/30"
							aria-invalid={poolError ? true : undefined}
						>
							<span class="truncate {pool ? '' : 'text-muted-foreground'}">
								{pool || (pools === null && !poolsFailed ? 'Loading…' : 'Choose a pool')}
							</span>
						</Select.Trigger>
						<Select.Content class="z-60">
							{#each pools ?? [] as name (name)}
								<Select.Item value={name} label={name} />
							{/each}
						</Select.Content>
					</Select.Root>
				</FieldBlock>
				<FieldBlock
					id="{id}-guest"
					label="{guestLabel} ID"
					help={guestKind === 'container'
						? copy
							? `The copy gets this ID${group?.stack ? '; the stack’s other containers get the next free ones' : ''}. It can’t be in use anywhere in the cluster.`
							: 'Restored with the IDs it had; none of them can be in use anywhere in the cluster.'
						: `The restored ${guestKind === 'vm' ? 'VM' : 'jail'} is a new guest with this ID. It can’t be in use anywhere in the cluster; the backup’s own ID is suggested while it’s free.`}
					error={guestError}
				>
					<Input
						id="{id}-guest"
						value={guest}
						inputmode="numeric"
						placeholder="{guestLabel} ID"
						class="font-mono"
						disabled={saving || (guestKind === 'container' && !copy)}
						oninput={(event) => (guest = event.currentTarget.value)}
						onblur={() => touched.add('guest')}
						aria-invalid={guestError ? true : undefined}
						aria-describedby={guestError ? `${id}-guest-error` : undefined}
					/>
				</FieldBlock>
			</div>
		{:else}
			{@const destinationError = problem('destination')}
			<FieldBlock
				id="{id}-destination"
				label="Destination Dataset"
				help="A dataset on the node, like tank/restored. If it exists, it’s replaced. Datasets under pool/sylve can’t be used."
				error={destinationError}
			>
				<Input
					id="{id}-destination"
					value={destination}
					placeholder="Destination Dataset"
					class="font-mono"
					autocomplete="off"
					spellcheck={false}
					disabled={saving}
					oninput={(event) => (destination = event.currentTarget.value)}
					onblur={() => touched.add('destination')}
					aria-invalid={destinationError ? true : undefined}
					aria-describedby={destinationError ? `${id}-destination-error` : undefined}
				/>
			</FieldBlock>
		{/if}
	</div>
	{#if guestKind === 'container'}
		<Toggle
			id="{id}-copy"
			label="Restore as a Copy"
			help="Restore next to the original with new IDs and names. The copy is created stopped, without published ports or fixed addresses, and a stack gets a network of its own."
			checked={copy}
			disabled={saving}
			blocked={group && used.has(group.guest)
				? 'Its ID is in use, so it can only come back as a copy'
				: ''}
			onChange={(value) => {
				copy = value;
				if (!value && group) guest = String(group.guest);
				else if (value && used.has(Number(guest))) guest = String(getNextGuestId(data.nodes ?? []));
				touched.add('guest');
			}}
		/>
		{#if stackCopy}
			{@const stackError = problem('stack')}
			{@const subnetError = problem('subnet')}
			<div class="grid gap-4 sm:grid-cols-2">
				<FieldBlock
					id="{id}-stack"
					label="Stack Name"
					help="The copy’s stack and network are named after it. Its containers are named after it too."
					error={stackError}
				>
					<Input
						id="{id}-stack"
						value={stackName}
						placeholder="Stack Name"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (stackName = event.currentTarget.value)}
						onblur={() => touched.add('stack')}
						aria-invalid={stackError ? true : undefined}
						aria-describedby={stackError ? `${id}-stack-error` : undefined}
					/>
				</FieldBlock>
				<FieldBlock
					id="{id}-subnet"
					label="Network Subnet"
					help="The subnet of the copy’s own network. Leave it empty to use a free one."
					error={subnetError}
				>
					<Input
						id="{id}-subnet"
						value={subnet}
						placeholder="Free one"
						class="font-mono"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (subnet = event.currentTarget.value)}
						onblur={() => touched.add('subnet')}
						aria-invalid={subnetError ? true : undefined}
						aria-describedby={subnetError ? `${id}-subnet-error` : undefined}
					/>
				</FieldBlock>
			</div>
		{/if}
	{:else if guestKind}
		<Toggle
			id="{id}-network"
			label="Restore Network Settings"
			help="Bring back the {guestKind === 'vm'
				? 'VM’s'
				: 'jail’s'} network interfaces and their switches. Turn this off to restore it without networking."
			checked={network}
			disabled={saving}
			onChange={(value) => (network = value)}
		/>
	{/if}
	{#if encrypted}
		<div class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,13rem)] sm:items-end">
			<FieldBlock
				id="{id}-passphrase"
				label="Encryption Passphrase"
				help="Only needed if no key on {nodeName(at)} can unlock this backup already."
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
				{#if guestKind === 'container'}
					{group?.stack && copy
						? `Restored on ${nodeName(at)} as the stack ${stackName.trim() || '…'}`
						: group?.stack
							? `Restored on ${nodeName(at)} as the stack ${group.stack}`
							: `Restored on ${nodeName(at)} as container ${guest.trim() || '…'}`}
				{:else if guestKind}
					Restored on {nodeName(at)} as a new {guestKind === 'vm' ? 'VM' : 'jail'}
					{guest.trim() || '…'}
				{:else}
					{destination.trim() || 'The destination'} on {nodeName(at)} is replaced if it exists
				{/if}
			</p>
			<ul class="text-muted-foreground list-disc space-y-1 pl-5">
				<li>It holds the data from {pointDate(point)}.</li>
				{#if guestKind === 'container'}
					<li>
						{copy
							? 'It’s created stopped, without published ports or fixed addresses. Start it once you’ve checked it.'
							: 'It’s created stopped, with the names, addresses and ports it had.'}
					</li>
					<li>
						Folders on the host and datasets the backup left out aren’t restored; they must exist on
						this node.
					</li>
				{/if}
				<li>The backups on {target?.name ?? 'the target'} stay as they are.</li>
				{#if point.legacy && guestKind !== 'vm' && guestKind !== 'container'}
					<li>
						This point is in an older format that didn’t record child datasets, so only the dataset
						itself may come back.
					</li>
				{/if}
				{#if snapshotGenerationKey(point) !== 'active'}
					<li>It comes from an archived chain.</li>
				{/if}
			</ul>
		</div>
		{#if blockedPoint}
			{@render status('amber', blockedPoint)}
		{/if}
	{/if}
{/snippet}

<EditDialog
	title="Restore From Target"
	icon="icon-[mdi--database-sync-outline]"
	description="Restore any backup on a target into a dataset, as a new guest, or as a copy of containers."
	action="Restore"
	busy="Starting…"
	size="sm:max-w-2xl"
	{saving}
	changed={ready}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<section class="space-y-4" aria-label="Backup">
		{@render backupBody()}
	</section>
	{#if group && !listError}
		{@render section('Restore To', destinationBody)}
	{/if}
</EditDialog>
