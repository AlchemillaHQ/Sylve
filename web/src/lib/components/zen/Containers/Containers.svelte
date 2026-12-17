<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getNodes } from '$lib/api/cluster/cluster';
	import { checkContainerUpdates, getContainers } from '$lib/api/container/container';
	import MigrateModal from '$lib/components/custom/VM/MigrateModal.svelte';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { APIResponse } from '$lib/types/common';
	import { containerTitle, type ContainerAction } from '$lib/types/container/container';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { cluster, loadCluster } from '../cluster.svelte';
	import BlockedButton from '../Datacenter/Backups/BlockedButton.svelte';
	import ServiceNotice from '../Shares/iSCSI/ServiceNotice.svelte';
	import type { Tone } from '../VMs/vms';
	import {
		confirmAction,
		containerStatus,
		deleteBlock,
		entries,
		imageParts,
		isRunning,
		liveStates,
		migrateBlock,
		networkLabel,
		powerBlock,
		sendAction,
		stackDeleteBlock,
		stackMigrateBlock,
		stackPowerBlock,
		stackStatus,
		stackUpdateBlock,
		toastProblem,
		updateBlock,
		webBlock,
		webUrl,
		type ContainersData,
		type Entry,
		type Item,
		type Live
	} from './containers';
	import { rememberContainers } from './Container/cache';
	import Create from './Create/Create.svelte';
	import Delete from './Delete.svelte';
	import RenameStack from './RenameStack.svelte';

	let { data }: { data: ContainersData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let fetched = $state.raw<Item[] | APIResponse>(initial.containers);
	let containers = $state.raw<Item[]>(Array.isArray(initial.containers) ? initial.containers : []);
	let live = $state.raw<Map<number, Live>>(new Map());
	let loading = $state(false);
	let checking = $state(false);
	let now = $state(Date.now());
	let removing = $state.raw<{
		target: { kind: 'container'; container: Item } | { kind: 'stack'; title: string };
		members: Item[];
	} | null>(null);
	let renaming = $state.raw<{ stack: string; title: string } | null>(null);
	let migrating = $state.raw<{ container: Item; title: string; members: Item[] } | null>(null);
	let migrateOpen = $state(false);
	let nodes = $state.raw<ClusterNode[]>([]);
	let creating = $state(0);
	const acting = new SvelteSet<number>();
	let generation = 0;

	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('containers'));
	let canCreate = $derived(allowed('Guest.Allocate', '/container/*'));
	let canCheck = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let failed = $derived(!Array.isArray(fetched));
	let rows = $derived(entries(containers));
	let busy = $derived(
		acting.size > 0 ||
			containers.some((container) => container.state === 'creating') ||
			[...live.values()].some((entry) => entry.pending)
	);

	async function load(force = false) {
		if (loading && !force) return;
		const current = ++generation;
		loading = true;
		try {
			const next = await asResult(getContainers(hostname, lifetime.signal));
			if (lifetime.signal.aborted || current !== generation) return;
			if (Array.isArray(next)) rememberContainers(hostname, next);
			const states = Array.isArray(next) ? await liveStates(hostname, next, lifetime.signal) : null;
			if (lifetime.signal.aborted || current !== generation) return;
			fetched = next;
			if (Array.isArray(next)) containers = next;
			if (states) live = states;
			now = Date.now();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || current !== generation) return;
			fetched = { status: 'error', message: 'containers_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted && current === generation) loading = false;
		}
	}

	void load(true);
	void loadCluster();
	void asResult(getNodes(lifetime.signal)).then((result) => {
		if (!lifetime.signal.aborted && Array.isArray(result)) nodes = result;
	});
	const interval = useInterval(() => (storage.idle ? 60_000 : busy ? 2_000 : 10_000), {
		callback: () => {
			if (storage.visible && serviceOn) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && serviceOn) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	async function act(container: Item, action: ContainerAction) {
		if (acting.has(container.ocId)) return;
		const name = containerTitle(container);
		if (!(await confirmAction(container.ocId, name, action, hostname))) return;
		if (lifetime.signal.aborted) return;
		acting.add(container.ocId);
		await sendAction(container.ocId, name, action, hostname);
		if (!lifetime.signal.aborted) {
			acting.delete(container.ocId);
			void load(true);
		}
	}

	async function stackPower(entry: Extract<Entry, { kind: 'stack' }>, action: 'start' | 'stop') {
		const targets =
			action === 'start'
				? entry.members.filter((member) => !isRunning(member))
				: entry.members.filter(isRunning).reverse();
		if (!targets.length || targets.some((member) => acting.has(member.ocId))) return;
		if (!(await confirmAction(targets[0].ocId, entry.title, action, hostname))) return;
		if (lifetime.signal.aborted) return;
		for (const member of targets) acting.add(member.ocId);
		let sent = 0;
		for (const member of targets) {
			if (await sendAction(member.ocId, containerTitle(member), action, hostname, true)) sent++;
			if (lifetime.signal.aborted) return;
		}
		if (sent) {
			toast.success(`${action === 'start' ? 'Starting' : 'Stopping'} ${entry.title}`, {
				position: 'bottom-center'
			});
		}
		for (const member of targets) acting.delete(member.ocId);
		void load(true);
	}

	async function stackUpdate(entry: Extract<Entry, { kind: 'stack' }>) {
		const member = entry.members.find((candidate) => candidate.updateDigest);
		if (!member || acting.has(member.ocId)) return;
		if (!(await confirmAction(member.ocId, entry.title, 'upgrade-stack', hostname))) return;
		if (lifetime.signal.aborted) return;
		acting.add(member.ocId);
		await sendAction(member.ocId, entry.title, 'upgrade-stack', hostname);
		if (!lifetime.signal.aborted) {
			acting.delete(member.ocId);
			void load(true);
		}
	}

	async function checkUpdates() {
		if (checking) return;
		checking = true;
		try {
			const result = await checkContainerUpdates(hostname);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result) && result.status !== 'success') {
				toastProblem('Updates couldn’t be checked.', result);
				return;
			}
			await load(true);
			const count = containers.filter((container) => container.updateDigest).length;
			toast.success(
				count
					? `${count} ${count === 1 ? 'container has' : 'containers have'} a newer image`
					: 'Every container runs the newest image',
				{ position: 'bottom-center' }
			);
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) {
				toastProblem('Updates couldn’t be checked.');
			}
		} finally {
			if (!lifetime.signal.aborted) checking = false;
		}
	}

	function canEach(members: Item[], privilege: string): boolean {
		return members.every((member) => allowed(privilege, `/container/${member.ocId}`));
	}

	function canMigrate(members: Item[]): boolean {
		return (
			canEach(members, 'Guest.Migrate') && allowed('Sys.Audit', '/') && allowed('Sys.Modify', '/')
		);
	}

	function migrate(container: Item, title: string, members: Item[]) {
		migrating = { container, title, members };
		migrateOpen = true;
	}

	function reach(container: Item, state: Live | undefined): string {
		if (!container.network) return '';
		if (container.ports.length) {
			return container.ports
				.map(
					(port) =>
						`${port.hostPort} → ${port.containerPort}${port.protocol === 'udp' ? '/udp' : ''}`
				)
				.join(', ');
		}
		return (state?.ips[0] || container.ip).split('/')[0];
	}

	function stackOf(container: Item): Item[] {
		return container.stack ? containers.filter((other) => other.stack === container.stack) : [];
	}

	const helper = createColumnHelper<DataTableFeatures, Entry>();
	const columns = helper.columns([
		helper.accessor(
			(entry) =>
				entry.kind === 'stack'
					? [
							entry.title,
							entry.stack,
							...entry.members.map(
								(member) => `${containerTitle(member)} ${member.name} ${member.ocId}`
							)
						].join(' ')
					: [
							containerTitle(entry.container),
							entry.container.name,
							entry.container.ocId,
							entry.container.stackTitle,
							entry.container.stack
						].join(' '),
			{
				id: 'name',
				header: 'Name',
				cell: ({ row }) => renderSnippet(nameCell, row)
			}
		),
		helper.accessor(
			(entry) =>
				entry.kind === 'stack'
					? `${entry.members.length} containers ${entry.members.map((member) => member.image).join(' ')}`
					: entry.container.image,
			{
				id: 'image',
				header: 'Image',
				cell: ({ row }) => renderSnippet(imageCell, row.original)
			}
		),
		helper.accessor(
			(entry) =>
				entry.kind === 'stack'
					? entry.stack
					: `${networkLabel(entry.container)} ${reach(entry.container, live.get(entry.container.ocId))}`,
			{
				id: 'network',
				header: 'Network',
				enableSorting: false,
				cell: ({ row }) => renderSnippet(networkCell, row.original)
			}
		),
		helper.accessor(
			(entry) =>
				entry.kind === 'container' && entry.container.cores
					? entry.container.cores
					: Number.MAX_SAFE_INTEGER,
			{
				id: 'cpu',
				header: 'CPU',
				enableGlobalFilter: false,
				cell: ({ row }) => renderSnippet(cpuCell, row.original)
			}
		),
		helper.accessor(
			(entry) =>
				entry.kind === 'container' && entry.container.memory
					? entry.container.memory
					: Number.MAX_SAFE_INTEGER,
			{
				id: 'memory',
				header: 'Memory',
				enableGlobalFilter: false,
				cell: ({ row }) => renderSnippet(memoryCell, row.original)
			}
		),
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

{#snippet dot(tone: Tone)}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'idle'
				? 'bg-amber-500'
				: tone === 'bad'
					? 'bg-destructive'
					: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet nameCell(row: Row<DataTableFeatures, Entry>)}
	{@const entry = row.original}
	{#if entry.kind === 'stack'}
		{@const status = stackStatus(entry.members, live)}
		{@const open = row.getIsExpanded()}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
			<button
				type="button"
				class="group focus-visible:ring-ring flex max-w-full min-w-0 items-center gap-1.5 rounded-sm text-left focus-visible:ring-2 focus-visible:outline-none"
				aria-expanded={open}
				onclick={row.getToggleExpandedHandler()}
			>
				<span
					class="text-zen-highlight-foreground min-w-0 truncate font-medium underline-offset-4 group-hover:underline"
					title={entry.title}>{entry.title}</span
				>
				{#if entry.title.toLowerCase() !== entry.stack.toLowerCase()}
					<span class="text-muted-foreground min-w-0 truncate font-mono text-xs">{entry.stack}</span
					>
				{/if}
				<span
					class="icon-[lucide--chevron-right] text-muted-foreground group-hover:text-foreground size-4 shrink-0 transition-transform {open
						? 'rotate-90'
						: ''}"
					aria-hidden="true"
				></span>
			</button>
			<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-2 text-xs">
				{@render dot(status.tone)}
				<span class="truncate" title={status.label}>{status.label}</span>
			</span>
		</div>
	{:else}
		{@const container = entry.container}
		{@const status = containerStatus(container, live.get(container.ocId), now)}
		{@const title = containerTitle(container)}
		<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start {row.depth > 0 ? 'pl-4' : ''}">
			<span class="flex max-w-full min-w-0 items-baseline gap-1.5">
				<a
					href="/{hostname}/container/{container.ocId}/summary"
					class="focus-visible:ring-ring text-zen-highlight-foreground min-w-0 truncate rounded-sm font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				>
					{title}
				</a>
				<span class="text-muted-foreground shrink-0 font-mono text-xs">{container.ocId}</span>
			</span>
			<span class="text-muted-foreground flex max-w-full min-w-0 items-center gap-2 text-xs">
				{@render dot(status.tone)}
				<span class="shrink-0" title={status.label}>{status.label}</span>
				{#if title.toLowerCase() !== container.name.toLowerCase()}
					<span class="min-w-0 truncate font-mono" title={container.name}>· {container.name}</span>
				{/if}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet imageCell(entry: Entry)}
	{#if entry.kind === 'stack'}
		{@const updates = entry.members.filter((member) => member.updateDigest).length}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">{entry.members.length} containers</span>
			{#if updates}
				<span class="text-zen-highlight-foreground flex min-w-0 items-center gap-1 text-xs">
					<span class="icon-[lucide--circle-arrow-up] size-3 shrink-0" aria-hidden="true"></span>
					<span class="truncate">
						{updates === 1 ? '1 update available' : `${updates} updates available`}
					</span>
				</span>
			{/if}
		</div>
	{:else}
		{@const parts = imageParts(entry.container.image)}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate" title={entry.container.image}>{parts.name}</span>
			{#if entry.container.updateDigest}
				<span class="text-zen-highlight-foreground flex min-w-0 items-center gap-1 text-xs">
					<span class="icon-[lucide--circle-arrow-up] size-3 shrink-0" aria-hidden="true"></span>
					<span class="truncate">Update available</span>
				</span>
			{:else if parts.registry}
				<span class="text-muted-foreground truncate text-xs" title={parts.registry}
					>{parts.registry}</span
				>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet networkCell(entry: Entry)}
	{#if entry.kind === 'stack'}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate" title={entry.stack}>{entry.stack}</span>
			<span class="text-muted-foreground truncate text-xs">Its own network</span>
		</div>
	{:else}
		{@const detail = reach(entry.container, live.get(entry.container.ocId))}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">{networkLabel(entry.container)}</span>
			{#if detail}
				<span class="text-muted-foreground truncate font-mono text-xs" title={detail}>{detail}</span
				>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet none()}
	<span class="text-muted-foreground">—</span>
{/snippet}

{#snippet cpuCell(entry: Entry)}
	{#if entry.kind === 'stack'}
		{@render none()}
	{:else}
		{@const container = entry.container}
		{@const state = live.get(container.ocId)}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">
				{container.cores
					? `${container.cores} ${container.cores === 1 ? 'core' : 'cores'}`
					: 'No Limit'}
			</span>
			{#if isRunning(container) && state?.cpu !== null && state?.cpu !== undefined}
				<span class="text-muted-foreground truncate text-xs tabular-nums">
					{Math.round(state.cpu)}% used
				</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet memoryCell(entry: Entry)}
	{#if entry.kind === 'stack'}
		{@render none()}
	{:else}
		{@const container = entry.container}
		{@const state = live.get(container.ocId)}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate">
				{container.memory ? formatBytesBinary(container.memory, { fallback: '0 B' }) : 'No Limit'}
			</span>
			{#if isRunning(container) && state?.memory !== null && state?.memory !== undefined}
				<span class="text-muted-foreground truncate text-xs tabular-nums">
					{Math.round(state.memory)}% used
				</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet trigger(label: string)}
	<DropdownMenu.Trigger>
		{#snippet child({ props })}
			<Button variant="ghost" size="icon" class="size-9 shrink-0" aria-label={label} {...props}>
				<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
			</Button>
		{/snippet}
	</DropdownMenu.Trigger>
{/snippet}

{#snippet rowActions(entry: Entry)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			{#if entry.kind === 'stack'}
				{@const members = entry.members}
				{@const canPower = canEach(members, 'Guest.PowerMgmt')}
				{@const waiting = members.some((member) => acting.has(member.ocId))
					? 'Wait for the last request to finish'
					: ''}
				{@render trigger(`Actions for ${entry.title}`)}
				<DropdownMenu.Content
					align="end"
					class="w-56"
					onCloseAutoFocus={(event) => {
						if (removing || renaming) event.preventDefault();
					}}
				>
					<MenuAction
						label="Start All"
						icon="icon-[lucide--play]"
						blocked={waiting || stackPowerBlock(members, live, 'start', canPower)}
						onSelect={() => void stackPower(entry, 'start')}
					/>
					<MenuAction
						label="Stop All"
						icon="icon-[lucide--square]"
						blocked={waiting || stackPowerBlock(members, live, 'stop', canPower)}
						onSelect={() => void stackPower(entry, 'stop')}
					/>
					<MenuAction
						label="Update Stack"
						icon="icon-[lucide--circle-arrow-up]"
						blocked={waiting || stackUpdateBlock(members, live, canPower)}
						onSelect={() => void stackUpdate(entry)}
					/>
					<MenuAction
						label="Rename…"
						icon="icon-[lucide--pencil]"
						blocked={canEach(members, 'Guest.ConfigOptions')
							? ''
							: 'You can’t change all of its containers'}
						onSelect={() => (renaming = { stack: entry.stack, title: entry.title })}
					/>
					<MenuAction
						label="Migrate…"
						icon="icon-[lucide--send]"
						blocked={waiting ||
							stackMigrateBlock(
								members,
								live,
								nodes,
								hostname,
								canMigrate(members),
								cluster.known ? cluster.enabled : null
							)}
						onSelect={() => migrate(members[0], entry.title, members)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete…"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={waiting || stackDeleteBlock(members, live, canEach(members, 'Guest.Allocate'))}
						onSelect={() => (removing = { target: { kind: 'stack', title: entry.title }, members })}
					/>
				</DropdownMenu.Content>
			{:else}
				{@const container = entry.container}
				{@const state = live.get(container.ocId)}
				{@const path = `/container/${container.ocId}`}
				{@const canPower = allowed('Guest.PowerMgmt', path)}
				{@const waiting = acting.has(container.ocId) ? 'Wait for the last request to finish' : ''}
				{@render trigger(`Actions for ${containerTitle(container)}`)}
				<DropdownMenu.Content
					align="end"
					class="w-56"
					onCloseAutoFocus={(event) => {
						if (removing) event.preventDefault();
					}}
				>
					<MenuAction
						label="Start"
						icon="icon-[lucide--play]"
						blocked={waiting || powerBlock(container, state, 'start', canPower)}
						onSelect={() => void act(container, 'start')}
					/>
					<MenuAction
						label="Stop"
						icon="icon-[lucide--square]"
						blocked={waiting || powerBlock(container, state, 'stop', canPower)}
						onSelect={() => void act(container, 'stop')}
					/>
					<MenuAction
						label="Restart"
						icon="icon-[lucide--rotate-ccw]"
						blocked={waiting || powerBlock(container, state, 'restart', canPower)}
						onSelect={() => void act(container, 'restart')}
					/>
					<MenuAction
						label="Kill"
						icon="icon-[lucide--octagon-x]"
						blocked={waiting || powerBlock(container, state, 'kill', canPower)}
						onSelect={() => void act(container, 'kill')}
					/>
					<MenuAction
						label="Update Image"
						icon="icon-[lucide--circle-arrow-up]"
						blocked={waiting || updateBlock(container, state, canPower)}
						onSelect={() => void act(container, 'upgrade')}
					/>
					<MenuAction
						label="Open Web UI"
						icon="icon-[lucide--external-link]"
						blocked={webBlock(container, state, hostname)}
						onSelect={() =>
							window.open(webUrl(container, state, hostname), '_blank', 'noopener,noreferrer')}
					/>
					<MenuAction
						label={container.stack ? 'Migrate Stack…' : 'Migrate…'}
						icon="icon-[lucide--send]"
						blocked={waiting ||
							(container.stack
								? stackMigrateBlock(
										stackOf(container),
										live,
										nodes,
										hostname,
										canMigrate(stackOf(container)),
										cluster.known ? cluster.enabled : null
									)
								: migrateBlock(
										container,
										state,
										nodes,
										hostname,
										canMigrate([container]),
										cluster.known ? cluster.enabled : null
									))}
						onSelect={() =>
							migrate(
								container,
								container.stack
									? container.stackTitle || container.stack
									: containerTitle(container),
								stackOf(container)
							)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete…"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={waiting || deleteBlock(container, state, allowed('Guest.Allocate', path))}
						onSelect={() =>
							(removing = {
								target: { kind: 'container', container },
								members: stackOf(container)
							})}
					/>
				</DropdownMenu.Content>
			{/if}
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Entry>)}
	{@const entry = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(row)}
			<p class="text-muted-foreground truncate text-xs {row.depth > 0 ? 'pl-4' : ''}">
				{#if entry.kind === 'stack'}
					{entry.members.length} containers · {entry.stack}
				{:else}
					{imageParts(entry.container.image).name} · {networkLabel(entry.container)}
				{/if}
			</p>
		</div>
		{@render rowActions(entry)}
	</div>
{/snippet}

<svelte:head><title>Containers · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--container] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Containers</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Instances</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		{#if serviceOn}
			<div class="flex flex-wrap items-center gap-2">
				<BlockedButton
					label="New Container"
					icon="icon-[lucide--plus]"
					reason={canCreate ? '' : 'You can’t create containers'}
					onclick={() => (creating += 1)}
				/>
				{#if checking}
					<Button variant="outline" class="h-9 gap-2" disabled>
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Checking…
					</Button>
				{:else}
					<BlockedButton
						label="Check for Updates"
						icon="icon-[lucide--package-search]"
						variant="outline"
						reason={canCheck ? '' : 'You can’t check this node for image updates'}
						onclick={() => void checkUpdates()}
					/>
				{/if}
				<Button
					variant="outline"
					size="icon"
					class="size-9"
					disabled={loading}
					onclick={() => void load(true)}
					aria-label="Refresh containers"
				>
					<span
						class="icon-[lucide--refresh-cw] size-4"
						class:animate-spin={loading}
						aria-hidden="true"
					></span>
				</Button>
			</div>
		{/if}
	</header>

	{#if !serviceOn}
		<ServiceNotice message="Containers are off on this node." />
	{:else}
		{#if failed}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{containers.length
						? 'The containers could not be refreshed. Showing the last loaded state.'
						: 'The containers could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load(true)}
					>Try Again</Button
				>
			</div>
		{/if}
		<DataTable
			data={rows}
			{columns}
			getRowId={(entry) => entry.id}
			getRowLabel={(entry) =>
				entry.kind === 'stack' ? entry.title : containerTitle(entry.container)}
			getSubRows={(entry) => entry.children}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ name: '28%', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search names, IDs, images or stacks…"
			fullWidthSearch
			emptyMessage="There are no containers on this node yet."
			{mobileRow}
		/>
	{/if}
</div>

{#if removing}
	{@const target = removing}
	<Delete
		{hostname}
		target={target.target}
		members={target.members}
		onClose={() => (removing = null)}
		onDone={() => void load(true)}
	/>
{/if}

{#if migrating && migrateOpen}
	{@const target = migrating}
	<MigrateModal
		bind:open={migrateOpen}
		guestType="container"
		guestId={target.container.ocId}
		guestName={target.title}
		guestLabel={target.members.length ? 'stack' : undefined}
		taskGuestId={target.members.length
			? Math.min(...target.members.map((member) => member.ocId))
			: target.container.ocId}
		notice={target.members.length > 1
			? `The whole stack moves: ${target.members.map((member) => member.name).join(', ')}.`
			: ''}
		node={hostname}
		onSuccess={() => void load(true)}
	/>
{/if}

{#if renaming}
	{@const target = renaming}
	<RenameStack
		{hostname}
		stack={target.stack}
		title={target.title}
		onClose={() => (renaming = null)}
		onDone={() => void load(true)}
	/>
{/if}

{#if creating}
	{#key creating}
		<Create
			{hostname}
			{containers}
			onClose={() => (creating = 0)}
			onCreated={() => void load(true)}
		/>
	{/key}
{/if}
