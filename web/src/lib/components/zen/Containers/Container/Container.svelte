<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { storage } from '$lib';
	import { containerNodeOf, getNodes } from '$lib/api/cluster/cluster';
	import { getContainer, getContainers } from '$lib/api/container/container';
	import { getActiveLifecycleTasks } from '$lib/api/task/lifecycle';
	import MigrateModal from '$lib/components/custom/VM/MigrateModal.svelte';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import {
		containerTitle,
		type ContainerAction,
		type ContainerDetail
	} from '$lib/types/container/container';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, useResizeObserver, watch } from 'runed';
	import { onDestroy, type Snippet } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { SvelteSet } from 'svelte/reactivity';
	import { fade } from 'svelte/transition';
	import { cluster, loadCluster } from '../../cluster.svelte';
	import type { Tone } from '../../VMs/vms';
	import {
		confirmAction,
		containerStatus,
		deleteBlock,
		isRunning,
		itemOf,
		liveOf,
		migrateBlock,
		powerBlock,
		sendAction,
		updateBlock,
		webBlock,
		webUrl,
		type Item
	} from '../containers';
	import Delete from '../Delete.svelte';
	import { forgetContainer, recallContainer, rememberContainer } from './cache';
	import { setContainerPage } from './context';

	let { children }: { children?: Snippet } = $props();

	const hostname = String(page.params.node ?? '');
	const ocId = Number(page.params.ocid);
	const path = `/container/${ocId}`;
	const lifetime = new AbortController();
	const params = { node: hostname, ocid: String(ocId) };
	const PATHS: Record<string, string> = {
		summary: resolve('/[node]/container/[ocid]/summary', params),
		console: resolve('/[node]/container/[ocid]/console', params),
		hardware: resolve('/[node]/container/[ocid]/hardware', params),
		network: resolve('/[node]/container/[ocid]/network', params),
		storage: resolve('/[node]/container/[ocid]/storage', params),
		snapshots: resolve('/[node]/container/[ocid]/snapshots', params),
		backups: resolve('/[node]/container/[ocid]/backups', params),
		options: resolve('/[node]/container/[ocid]/options', params),
		permissions: resolve('/[node]/container/[ocid]/permissions', params)
	};
	const LIST = resolve('/[node]/container', { node: hostname });

	const remembered = recallContainer(hostname, ocId);

	let container = $state.raw<ContainerDetail | null>(remembered?.container ?? null);
	let pending = $state(remembered?.pending ?? '');
	let missing = $state(false);
	let movedTo = $state('');
	let failed = $state(false);
	let loading = $state(false);
	let refreshing = $state(false);
	let acting = $state(false);
	let now = $state(Date.now());
	let toolbar = $state.raw<Snippet | null>(null);
	let removing = $state.raw<{ target: Item; members: Item[] } | null>(null);
	let migrating = $state.raw<{ target: Item; members: Item[] } | null>(null);
	let migrateOpen = $state(false);
	let nodes = $state.raw<ClusterNode[]>([]);
	let generation = 0;

	let item = $derived(container ? itemOf(container) : null);
	let live = $derived(container ? liveOf(container, pending) : null);
	let status = $derived(item && live ? containerStatus(item, live, now) : null);
	let running = $derived(item ? isRunning(item) : false);
	let main = $derived<ContainerAction>(running ? 'stop' : 'start');
	let canPower = $derived(allowed('Guest.PowerMgmt', path));
	let canMigrate = $derived(
		allowed('Guest.Migrate', path) && allowed('Sys.Audit', '/') && allowed('Sys.Modify', '/')
	);
	let waiting = $derived(acting ? 'Wait for the last request to finish' : '');
	let current = $derived(page.route.id?.split('/').at(-1) ?? 'summary');
	let title = $derived(container ? containerTitle(container) : '');

	const TABS = [
		{ id: 'summary', label: 'Summary', need: null },
		{ id: 'console', label: 'Console', need: ['Guest.Console', path] },
		{ id: 'hardware', label: 'Hardware', need: null },
		{ id: 'network', label: 'Network', need: null },
		{ id: 'storage', label: 'Storage', need: null },
		{ id: 'snapshots', label: 'Snapshots', need: null },
		{ id: 'backups', label: 'Backups', need: ['Sys.Audit', '/'] },
		{ id: 'options', label: 'Options', need: null },
		{ id: 'permissions', label: 'Permissions', need: ['Sys.Audit', '/access'] }
	] as const;

	const TAB_TEXT =
		'inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-transparent px-2 py-1 text-sm font-medium @xl:px-3';

	let row = $state<HTMLElement | null>(null);
	let tools = $state<HTMLElement | null>(null);
	let measurer = $state<HTMLElement | null>(null);
	let space = $state(Infinity);
	let widths = $state.raw<number[]>([]);

	let activeIndex = $derived(TABS.findIndex((tab) => tab.id === current));
	let shown = $derived.by(() => {
		const count = TABS.length;
		if (widths.length !== 2 * count + 1) return count;
		const sum = (end: number) => widths.slice(0, end).reduce((total, width) => total + width, 0);
		if (sum(count) <= space) return count;
		for (let visible = count - 1; visible >= 0; visible--) {
			const more = activeIndex >= visible ? widths[count + activeIndex] : widths[2 * count];
			if (sum(visible) + more <= space) return visible;
		}
		return 0;
	});
	let hiddenActive = $derived(activeIndex >= shown ? TABS[activeIndex] : null);

	function measure() {
		if (row) space = row.clientWidth - (tools ? tools.offsetWidth + 8 : 0) - 8;
		if (measurer) {
			widths = [...measurer.children].map((child) => child.getBoundingClientRect().width);
		}
	}

	useResizeObserver(() => row, measure);
	useResizeObserver(() => tools, measure);
	useResizeObserver(() => measurer, measure);
	$effect(() => {
		void tools;
		measure();
	});

	async function load(force = false) {
		if (loading && !force) return;
		const mine = ++generation;
		loading = true;
		try {
			const [next, tasks] = await Promise.all([
				asResult(getContainer(ocId, { hostname, signal: lifetime.signal })),
				getActiveLifecycleTasks('container', ocId, hostname, lifetime.signal).catch(() => null)
			]);
			if (lifetime.signal.aborted || mine !== generation) return;
			if (Array.isArray(tasks)) pending = tasks[0]?.action ?? '';
			if (isAPIResponse(next)) {
				const wasMissing = missing;
				missing = next.message === 'container_not_found';
				failed = !missing;
				if (missing) {
					container = null;
					forgetContainer(hostname, ocId);
					if (!wasMissing) {
						const holder = await containerNodeOf(ocId, hostname, lifetime.signal);
						if (!lifetime.signal.aborted && mine === generation) movedTo = holder;
					}
				}
			} else {
				container = next;
				missing = false;
				failed = false;
				rememberContainer(hostname, next, pending);
			}
			now = Date.now();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || mine !== generation) return;
			failed = true;
		} finally {
			if (!lifetime.signal.aborted && mine === generation) loading = false;
		}
	}

	const refreshers = new SvelteSet<() => unknown>();

	setContainerPage({
		hostname,
		ocId,
		get container() {
			return container;
		},
		get item() {
			return item;
		},
		get live() {
			return live;
		},
		get now() {
			return now;
		},
		refresh: () => load(true),
		setToolbar: (next) => {
			toolbar = next;
			return () => {
				if (toolbar === next) toolbar = null;
			};
		},
		onRefresh: (listener) => {
			refreshers.add(listener);
			return () => refreshers.delete(listener);
		}
	});

	void load(true);
	void loadCluster();
	void asResult(getNodes(lifetime.signal)).then((result) => {
		if (!lifetime.signal.aborted && Array.isArray(result)) nodes = result;
	});

	const interval = useInterval(
		() =>
			storage.idle
				? 60_000
				: acting || pending || container?.creationPending
					? 2_000
					: running
						? 5_000
						: 10_000,
		{
			callback: () => {
				if (storage.visible) void load();
			}
		}
	);
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	async function refresh() {
		if (refreshing) return;
		refreshing = true;
		await Promise.all([
			load(true),
			...[...refreshers].map((listener) => Promise.resolve(listener()).catch(() => undefined))
		]);
		if (!lifetime.signal.aborted) refreshing = false;
	}

	async function act(action: ContainerAction) {
		if (!container || acting) return;
		const name = containerTitle(container);
		if (!(await confirmAction(ocId, name, action, hostname)) || lifetime.signal.aborted) return;
		acting = true;
		await sendAction(ocId, name, action, hostname);
		if (!lifetime.signal.aborted) {
			acting = false;
			void load(true);
		}
	}

	async function stackOf(target: Item): Promise<Item[] | null> {
		if (!target.stack) return [];
		const list = await asResult(getContainers(hostname, lifetime.signal)).catch(() => null);
		if (lifetime.signal.aborted) return null;
		return Array.isArray(list) ? list.filter((other) => other.stack === target.stack) : [];
	}

	async function remove() {
		if (!item) return;
		const target = item;
		const members = await stackOf(target);
		if (members) removing = { target, members };
	}

	async function migrate() {
		if (!item) return;
		const target = item;
		const members = await stackOf(target);
		if (!members) return;
		migrating = { target, members };
		migrateOpen = true;
	}

	function chooseTab(value: string) {
		if (!TABS.some((entry) => entry.id === value)) return;
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (value !== current) void goto(PATHS[value]);
	}
</script>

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

{#snippet blockedButton(label: string, icon: string, blocked: string)}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<Button
					{...props}
					class="h-9 cursor-help gap-2 opacity-50"
					variant="outline"
					aria-disabled="true"
				>
					<span class="{icon} size-4" aria-hidden="true"></span>
					{label}
					<span class="sr-only">: {blocked}</span>
				</Button>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty">{blocked}</Tooltip.Content
		>
	</Tooltip.Root>
{/snippet}

{#snippet mainButton()}
	{@const blocked =
		waiting || (item && live ? powerBlock(item, live, main as 'start' | 'stop', canPower) : '')}
	{@const label = main === 'start' ? 'Start' : 'Stop'}
	{@const icon = main === 'start' ? 'icon-[lucide--play]' : 'icon-[lucide--square]'}
	{#if blocked}
		{@render blockedButton(label, icon, blocked)}
	{:else}
		<Button
			class="h-9 gap-2"
			variant={main === 'start' ? 'default' : 'outline'}
			onclick={() => void act(main)}
		>
			<span class="{icon} size-4" aria-hidden="true"></span>
			{label}
		</Button>
	{/if}
{/snippet}

<svelte:head>
	<title>{TABS[activeIndex]?.label ?? 'Summary'} · {title || ocId}</title>
</svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-4 flex flex-wrap items-start justify-between gap-3">
		<div class="flex min-w-0 items-start gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[lucide--container] size-5"></span></span
			>
			<div class="grid min-w-0 gap-0.5">
				<Breadcrumb.Root class="min-w-0">
					<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
						<Breadcrumb.Item>
							<Breadcrumb.Link
								href={LIST}
								class="text-lg font-medium tracking-tight whitespace-nowrap sm:text-xl"
							>
								Containers
							</Breadcrumb.Link>
						</Breadcrumb.Item>
						<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
						<Breadcrumb.Item class="min-w-0">
							<h1
								class="flex min-w-0 items-center gap-2 text-lg leading-7 tracking-tight sm:text-xl"
							>
								{#if container || missing}
									<Breadcrumb.Page class="truncate font-semibold">
										{title || (movedTo ? 'Moved Container' : 'Missing Container')}
									</Breadcrumb.Page>
								{:else}
									<span class="bg-muted h-5 w-28 animate-pulse rounded-md" aria-hidden="true"
									></span>
									<span class="sr-only">Loading</span>
								{/if}
								<span
									class="bg-muted text-muted-foreground shrink-0 translate-y-[1.5px] rounded-md px-1.5 font-mono text-xs leading-5 font-normal tracking-normal"
									>{ocId}</span
								>
							</h1>
						</Breadcrumb.Item>
					</Breadcrumb.List>
				</Breadcrumb.Root>
				{#if status}
					<span class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs">
						{@render dot(status.tone)}
						<span class="shrink-0">{status.label}</span>
						{#if container?.stack}
							<span class="truncate">· {container.stackTitle || container.stack} Stack</span>
						{/if}
					</span>
				{:else if !missing}
					<span class="bg-muted my-0.5 h-3 w-24 animate-pulse rounded" aria-hidden="true"></span>
				{/if}
			</div>
		</div>
		<div class="flex items-center gap-2">
			{#if container && item && live}
				{@const target = item}
				{@const state = live}
				{@const canAllocate = allowed('Guest.Allocate', path)}
				{#if container.webPort}
					{@const blocked = webBlock(target, state, hostname)}
					{#if blocked}
						{@render blockedButton('Open', 'icon-[lucide--external-link]', blocked)}
					{:else}
						<Button
							variant="outline"
							class="h-9 gap-2"
							href={webUrl(target, state, hostname)}
							target="_blank"
							rel="noopener noreferrer"
						>
							<span class="icon-[lucide--external-link] size-4" aria-hidden="true"></span>
							Open
						</Button>
					{/if}
				{/if}
				{@render mainButton()}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								variant="outline"
								size="icon"
								class="size-9"
								aria-label="More actions for {title}"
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
							if (removing) event.preventDefault();
						}}
					>
						<MenuAction
							label="Restart"
							icon="icon-[lucide--rotate-ccw]"
							blocked={waiting || powerBlock(target, state, 'restart', canPower)}
							onSelect={() => void act('restart')}
						/>
						<MenuAction
							label="Kill"
							icon="icon-[lucide--octagon-x]"
							blocked={waiting || powerBlock(target, state, 'kill', canPower)}
							onSelect={() => void act('kill')}
						/>
						<MenuAction
							label="Update Image"
							icon="icon-[lucide--circle-arrow-up]"
							blocked={waiting || updateBlock(target, state, canPower)}
							onSelect={() => void act('upgrade')}
						/>
						<MenuAction
							label={target.stack ? 'Migrate Stack…' : 'Migrate…'}
							icon="icon-[lucide--send]"
							blocked={waiting ||
								migrateBlock(
									target,
									state,
									nodes,
									hostname,
									canMigrate,
									cluster.known ? cluster.enabled : null
								)}
							onSelect={() => void migrate()}
						/>
						<DropdownMenu.Separator />
						<MenuAction
							label="Delete…"
							icon="icon-[lucide--trash-2]"
							destructive
							blocked={waiting || deleteBlock(target, state, canAllocate)}
							onSelect={() => void remove()}
						/>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={refreshing}
				onclick={() => void refresh()}
				aria-label="Refresh this container"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if missing}
		<div
			class="bg-card flex flex-col items-center gap-3 rounded-lg border px-6 py-12 text-center"
			role="status"
		>
			{#if movedTo}
				<span
					class="icon-[lucide--arrow-right-left] text-muted-foreground size-8"
					aria-hidden="true"
				></span>
				<p class="font-medium">This container is now on {movedTo}.</p>
				<div class="flex flex-wrap justify-center gap-2">
					<Button
						href={resolve('/[node]/container/[ocid]/summary', {
							node: movedTo,
							ocid: String(ocId)
						})}
					>
						Open on {movedTo}
					</Button>
					<Button variant="outline" href={LIST}>Back to Containers</Button>
				</div>
			{:else}
				<span class="icon-[lucide--search-x] text-muted-foreground size-8" aria-hidden="true"
				></span>
				<p class="font-medium">This container no longer exists on {hostname}.</p>
				<Button variant="outline" href={LIST}>Back to Containers</Button>
			{/if}
		</div>
	{:else}
		<div bind:this={row} class="relative mb-4 flex items-center gap-2">
			<div class="pointer-events-none invisible absolute size-0 overflow-hidden" aria-hidden="true">
				<div bind:this={measurer} class="flex w-max">
					{#each TABS as tab (tab.id)}
						<span class={TAB_TEXT}>{tab.label}</span>
					{/each}
					{#each TABS as tab (tab.id)}
						<span class={TAB_TEXT}>{tab.label}<span class="size-4"></span></span>
					{/each}
					<span class={TAB_TEXT}>More<span class="size-4"></span></span>
				</div>
			</div>
			<div
				class="bg-background dark:bg-muted text-muted-foreground inline-flex min-w-0 items-center rounded-lg border p-[3px] dark:border-none"
			>
				<Tabs.Root value={current} onValueChange={chooseTab} class="min-w-0 gap-0">
					<Tabs.List
						class="h-auto flex-nowrap rounded-none border-0 bg-transparent p-0 dark:bg-transparent"
					>
						{#each TABS.slice(0, shown) as tab (tab.id)}
							{@const blocked =
								tab.need && !allowed(tab.need[0], tab.need[1])
									? 'You don’t have access to this'
									: ''}
							{#if blocked}
								<Tooltip.Root delayDuration={300}>
									<Tooltip.Trigger>
										{#snippet child({ props })}
											<span {...props} class="inline-flex cursor-help">
												<Tabs.Trigger value={tab.id} disabled class="px-2 text-sm @xl:px-3">
													{tab.label}
												</Tabs.Trigger>
											</span>
										{/snippet}
									</Tooltip.Trigger>
									<Tooltip.Content side="bottom">{blocked}</Tooltip.Content>
								</Tooltip.Root>
							{:else}
								<Tabs.Trigger value={tab.id} class="px-2 text-sm @xl:px-3">{tab.label}</Tabs.Trigger
								>
							{/if}
						{/each}
					</Tabs.List>
				</Tabs.Root>
				{#if shown < TABS.length}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<button
									{...props}
									type="button"
									data-state={hiddenActive ? 'active' : 'inactive'}
									class="{TAB_TEXT} text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 data-[state=active]:bg-muted dark:data-[state=active]:text-foreground dark:data-[state=active]:border-secondary dark:data-[state=active]:bg-secondary cursor-pointer transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 data-[state=active]:shadow-sm"
									aria-label={hiddenActive
										? `More tabs, ${hiddenActive.label} is open`
										: 'More tabs'}
								>
									{hiddenActive?.label ?? 'More'}
									<span class="icon-[lucide--chevron-down] size-4" aria-hidden="true"></span>
								</button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="start" class="w-48">
							{#each TABS.slice(shown) as tab (tab.id)}
								<MenuAction
									label={tab.label}
									icon={tab.id === current ? 'icon-[lucide--check]' : ''}
									blocked={tab.need && !allowed(tab.need[0], tab.need[1])
										? 'You don’t have access to this'
										: ''}
									onSelect={() => chooseTab(tab.id)}
								/>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
			</div>
			{#if toolbar}
				<div bind:this={tools} class="ml-auto shrink-0">{@render toolbar()}</div>
			{/if}
		</div>
		{#if failed && !container}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">The container could not be loaded. Please try again.</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load(true)}
					>Try Again</Button
				>
			</div>
		{/if}
		{#key current}
			<div in:fade={{ duration: prefersReducedMotion.current ? 0 : 160 }}>
				{@render children?.()}
			</div>
		{/key}
	{/if}
</div>

{#if removing}
	{@const target = removing}
	<Delete
		{hostname}
		target={{ kind: 'container', container: target.target }}
		members={target.members}
		onClose={() => (removing = null)}
		onDone={() => void goto(LIST)}
	/>
{/if}

{#if migrating && migrateOpen}
	{@const target = migrating.target}
	{@const members = migrating.members}
	<MigrateModal
		bind:open={migrateOpen}
		guestType="container"
		guestId={ocId}
		guestName={target.stack ? target.stackTitle || target.stack : title}
		guestLabel={target.stack ? 'stack' : undefined}
		taskGuestId={members.length ? Math.min(...members.map((member) => member.ocId)) : ocId}
		notice={members.length > 1
			? `The whole stack moves: ${members.map((member) => member.name).join(', ')}.`
			: ''}
		node={hostname}
		onSuccess={(next: string) => {
			if (next) {
				void goto(resolve('/[node]/container/[ocid]/summary', { node: next, ocid: String(ocId) }));
			}
		}}
	/>
{/if}
