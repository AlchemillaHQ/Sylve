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
	import { getNodes } from '$lib/api/cluster/cluster';
	import { getJailByCTID, getJailState } from '$lib/api/jail/jail';
	import MigrateModal from '$lib/components/custom/VM/MigrateModal.svelte';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { Jail, JailLifecycleAction } from '$lib/types/jail/jail';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, useResizeObserver, watch } from 'runed';
	import { onDestroy, type Snippet } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { SvelteSet } from 'svelte/reactivity';
	import { fade } from 'svelte/transition';
	import { cluster, loadCluster } from '../../cluster.svelte';
	import { sourceNode, type Tone } from '../../VMs/vms';
	import Delete from '../Delete.svelte';
	import {
		confirmPower,
		deleteBlock,
		isRunning,
		jailStatus,
		migrateBlock,
		powerBlock,
		sendPower,
		type Live
	} from '../jails';
	import MakeTemplate from '../Templates/MakeTemplate.svelte';
	import { jailTemplateTasks } from '../Templates/tasks.svelte';
	import { captureBlock } from '../Templates/templates';
	import { setJailPage } from './context';

	let { children }: { children?: Snippet } = $props();

	const hostname = String(page.params.node ?? '');
	const ctId = Number(page.params.ctid);
	const lifetime = new AbortController();
	const params = { node: hostname, ctid: String(ctId) };
	const PATHS: Record<string, string> = {
		summary: resolve('/[node]/jail/[ctid]/summary', params),
		console: resolve('/[node]/jail/[ctid]/console', params),
		hardware: resolve('/[node]/jail/[ctid]/hardware', params),
		network: resolve('/[node]/jail/[ctid]/network', params),
		options: resolve('/[node]/jail/[ctid]/options', params),
		packages: resolve('/[node]/jail/[ctid]/packages', params),
		snapshots: resolve('/[node]/jail/[ctid]/snapshots', params),
		backups: resolve('/[node]/jail/[ctid]/backups', params),
		permissions: resolve('/[node]/jail/[ctid]/permissions', params)
	};
	const LIST = resolve('/[node]/jail', { node: hostname });

	let jail = $state.raw<Jail | null>(null);
	let live = $state.raw<Live | null>(null);
	let missing = $state(false);
	let failed = $state(false);
	let loading = $state(false);
	let refreshing = $state(false);
	let acting = $state(false);
	let now = $state(Date.now());
	let nodes = $state.raw<ClusterNode[]>([]);
	let toolbar = $state.raw<Snippet | null>(null);
	let removing = $state(false);
	let migrating = $state(false);
	let templating = $state(false);
	let generation = 0;

	let status = $derived(jail ? jailStatus(jail, live ?? undefined, now) : null);
	let running = $derived(isRunning(live ?? undefined));
	let main = $derived<JailLifecycleAction>(running ? 'stop' : 'start');
	let canPower = $derived(allowed('Guest.PowerMgmt', `/jail/${ctId}`));
	let canAllocate = $derived(allowed('Guest.Allocate', `/jail/${ctId}`));
	let canMigrate = $derived(
		allowed('Guest.Migrate', `/jail/${ctId}`) &&
			allowed('Sys.Audit', '/') &&
			allowed('Sys.Modify', '/')
	);
	let waiting = $derived(acting ? 'Wait for the last request to finish' : '');
	let current = $derived(page.route.id?.split('/').at(-1) ?? 'summary');

	const ALL_TABS = [
		{ id: 'summary', label: 'Summary', need: null },
		{ id: 'console', label: 'Console', need: ['Guest.Console', `/jail/${ctId}`] },
		{ id: 'hardware', label: 'Hardware', need: null },
		{ id: 'network', label: 'Network', need: null },
		{ id: 'options', label: 'Options', need: null },
		{ id: 'packages', label: 'Packages', need: null },
		{ id: 'snapshots', label: 'Snapshots', need: null },
		{ id: 'backups', label: 'Backups', need: ['Sys.Audit', '/'] },
		{ id: 'permissions', label: 'Permissions', need: ['Sys.Audit', '/access'] }
	] as const;
	let tabs = $derived(ALL_TABS.filter((tab) => tab.id !== 'packages' || jail?.type === 'freebsd'));

	const TAB_TEXT =
		'inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-transparent px-2 py-1 text-sm font-medium @xl:px-3';

	let row = $state<HTMLElement | null>(null);
	let tools = $state<HTMLElement | null>(null);
	let measurer = $state<HTMLElement | null>(null);
	let space = $state(Infinity);
	let widths = $state.raw<number[]>([]);

	let active = $derived(current);
	let activeIndex = $derived(tabs.findIndex((tab) => tab.id === active));
	let shown = $derived.by(() => {
		const count = tabs.length;
		if (widths.length !== 2 * count + 1) return count;
		const sum = (end: number) => widths.slice(0, end).reduce((total, width) => total + width, 0);
		if (sum(count) <= space) return count;
		for (let visible = count - 1; visible >= 0; visible--) {
			const more = activeIndex >= visible ? widths[count + activeIndex] : widths[2 * count];
			if (sum(visible) + more <= space) return visible;
		}
		return 0;
	});
	let hiddenActive = $derived(activeIndex >= shown ? tabs[activeIndex] : null);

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
			const options = { hostname, signal: lifetime.signal };
			const [nextJail, nextState] = await Promise.all([
				asResult(getJailByCTID(ctId, options)),
				asResult(getJailState(ctId, options))
			]);
			if (lifetime.signal.aborted || mine !== generation) return;
			if (isAPIResponse(nextJail)) {
				missing = nextJail.message === 'jail_not_found';
				failed = !missing;
			} else {
				jail = nextJail;
				missing = false;
				failed = false;
			}
			if (!isAPIResponse(nextState)) {
				live = {
					state: nextState.state,
					pending: nextState.pendingAction,
					pcpu: nextState.pcpu,
					memory: nextState.memory
				};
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

	setJailPage({
		hostname,
		ctId,
		get jail() {
			return jail;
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
		() => (storage.idle ? 60_000 : acting || live?.pending ? 2_000 : 10_000),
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

	async function power(action: JailLifecycleAction) {
		if (!jail || acting) return;
		const target = jail;
		if (!(await confirmPower(target, action, hostname)) || lifetime.signal.aborted) return;
		acting = true;
		await sendPower(target, action, hostname);
		if (!lifetime.signal.aborted) {
			acting = false;
			void load(true);
		}
	}

	function chooseTab(value: string) {
		if (!ALL_TABS.some((entry) => entry.id === value)) return;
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

{#snippet mainButton()}
	{@const blocked = waiting || powerBlock(live ?? undefined, main, canPower)}
	{@const label = main === 'start' ? 'Start' : 'Stop'}
	{#if blocked}
		<Tooltip.Root delayDuration={300}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button
						{...props}
						class="h-9 cursor-help gap-2 opacity-50"
						variant="outline"
						aria-disabled="true"
					>
						<span
							class="{main === 'start' ? 'icon-[lucide--play]' : 'icon-[lucide--square]'} size-4"
							aria-hidden="true"
						></span>
						{label}
						<span class="sr-only">: {blocked}</span>
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty"
				>{blocked}</Tooltip.Content
			>
		</Tooltip.Root>
	{:else}
		<Button
			class="h-9 gap-2"
			variant={main === 'start' ? 'default' : 'outline'}
			onclick={() => void power(main)}
		>
			<span
				class="{main === 'start' ? 'icon-[lucide--play]' : 'icon-[lucide--square]'} size-4"
				aria-hidden="true"
			></span>
			{label}
		</Button>
	{/if}
{/snippet}

<svelte:head>
	<title>{tabs[activeIndex]?.label ?? 'Summary'} · {jail?.name || ctId}</title>
</svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-4 flex flex-wrap items-start justify-between gap-3">
		<div class="flex min-w-0 items-start gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[hugeicons--prison] size-5"></span></span
			>
			<div class="grid min-w-0 gap-0.5">
				<Breadcrumb.Root class="min-w-0">
					<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
						<Breadcrumb.Item>
							<Breadcrumb.Link
								href={LIST}
								class="text-lg font-medium tracking-tight whitespace-nowrap sm:text-xl"
							>
								Jails
							</Breadcrumb.Link>
						</Breadcrumb.Item>
						<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
						<Breadcrumb.Item class="min-w-0">
							<h1
								class="flex min-w-0 items-center gap-2 text-lg leading-7 tracking-tight sm:text-xl"
							>
								{#if jail || missing}
									<Breadcrumb.Page class="truncate font-semibold">
										{jail?.name ?? 'Missing Jail'}
									</Breadcrumb.Page>
								{:else}
									<span class="bg-muted h-5 w-28 animate-pulse rounded-md" aria-hidden="true"
									></span>
									<span class="sr-only">Loading</span>
								{/if}
								<span
									class="bg-muted text-muted-foreground shrink-0 translate-y-[1.5px] rounded-md px-1.5 font-mono text-xs leading-5 font-normal tracking-normal"
									>{ctId}</span
								>
							</h1>
						</Breadcrumb.Item>
					</Breadcrumb.List>
				</Breadcrumb.Root>
				{#if status}
					<span class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs">
						{@render dot(status.tone)}
						<span class="truncate">{status.label}</span>
					</span>
				{:else if !missing}
					<span class="bg-muted my-0.5 h-3 w-24 animate-pulse rounded" aria-hidden="true"></span>
				{/if}
			</div>
		</div>
		<div class="flex items-center gap-2">
			{#if jail}
				{@const target = jail}
				{@render mainButton()}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								variant="outline"
								size="icon"
								class="size-9"
								aria-label="More actions for {target.name}"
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
							if (removing || migrating || templating) event.preventDefault();
						}}
					>
						<MenuAction
							label="Restart"
							icon="icon-[lucide--rotate-ccw]"
							blocked={waiting || powerBlock(live ?? undefined, 'restart', canPower)}
							onSelect={() => void power('restart')}
						/>
						<MenuAction
							label="Migrate"
							icon="icon-[lucide--send]"
							blocked={waiting ||
								migrateBlock(
									target,
									live ?? undefined,
									nodes,
									hostname,
									canMigrate,
									cluster.known ? cluster.enabled : null
								)}
							onSelect={() => (migrating = true)}
						/>
						<MenuAction
							label="Make Template…"
							icon="icon-[lucide--layout-template]"
							blocked={waiting ||
								captureBlock(
									target,
									live ?? undefined,
									canAllocate,
									jailTemplateTasks.on(hostname)
								)}
							onSelect={() => (templating = true)}
						/>
						<DropdownMenu.Separator />
						<MenuAction
							label="Delete"
							icon="icon-[lucide--trash-2]"
							destructive
							blocked={waiting || deleteBlock(live ?? undefined, canAllocate)}
							onSelect={() => (removing = true)}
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
				aria-label="Refresh this jail"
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
			<span class="icon-[lucide--search-x] text-muted-foreground size-8" aria-hidden="true"></span>
			<p class="font-medium">This jail no longer exists on {hostname}.</p>
			<Button variant="outline" href={LIST}>Back to Jails</Button>
		</div>
	{:else}
		<div bind:this={row} class="relative mb-4 flex items-center gap-2">
			<div class="pointer-events-none invisible absolute size-0 overflow-hidden" aria-hidden="true">
				<div bind:this={measurer} class="flex w-max">
					{#each tabs as tab (tab.id)}
						<span class={TAB_TEXT}>{tab.label}</span>
					{/each}
					{#each tabs as tab (tab.id)}
						<span class={TAB_TEXT}>{tab.label}<span class="size-4"></span></span>
					{/each}
					<span class={TAB_TEXT}>More<span class="size-4"></span></span>
				</div>
			</div>
			<div
				class="bg-background dark:bg-muted text-muted-foreground inline-flex min-w-0 items-center rounded-lg border p-[3px] dark:border-none"
			>
				<Tabs.Root value={active} onValueChange={chooseTab} class="min-w-0 gap-0">
					<Tabs.List
						class="h-auto flex-nowrap rounded-none border-0 bg-transparent p-0 dark:bg-transparent"
					>
						{#each tabs.slice(0, shown) as tab (tab.id)}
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
				{#if shown < tabs.length}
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
							{#each tabs.slice(shown) as tab (tab.id)}
								<MenuAction
									label={tab.label}
									icon={tab.id === active ? 'icon-[lucide--check]' : ''}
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
		{#if failed && !jail}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">The jail could not be loaded. Please try again.</p>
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

{#if jail && removing}
	<Delete
		{hostname}
		{jail}
		{running}
		onClose={() => (removing = false)}
		onDone={() => void goto(LIST)}
	/>
{/if}

{#if jail && templating}
	<MakeTemplate
		{hostname}
		jails={[jail]}
		states={new Map(live ? [[ctId, live]] : [])}
		{jail}
		onClose={() => (templating = false)}
	/>
{/if}

{#if jail && migrating}
	<MigrateModal
		bind:open={migrating}
		guestType="jail"
		guestId={ctId}
		guestName={jail.name}
		node={hostname}
		sourceNodeUuid={sourceNode(nodes, hostname, ctId)}
		onSuccess={(target: string) => {
			if (target) {
				void goto(resolve('/[node]/jail/[ctid]/summary', { node: target, ctid: String(ctId) }));
			}
		}}
	/>
{/if}
