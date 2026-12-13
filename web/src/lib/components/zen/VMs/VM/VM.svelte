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
	import { getVMDomain, getVmByIdResult } from '$lib/api/vm/vm';
	import MigrateModal from '$lib/components/custom/VM/MigrateModal.svelte';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { setInterface } from '$lib/stores/interface.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { VM, VMDomain } from '$lib/types/vm/vm';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, useResizeObserver, watch } from 'runed';
	import { onDestroy, type Snippet } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { fade } from 'svelte/transition';
	import Delete from '../Delete.svelte';
	import MakeTemplate from '../Templates/MakeTemplate.svelte';
	import { templateTasks } from '../Templates/tasks.svelte';
	import { captureBlock } from '../Templates/templates';
	import Reregister from '../Reregister.svelte';
	import {
		confirmPower,
		deleteBlock,
		isOn,
		migrateBlock,
		orphanBlock,
		powerBlock,
		sendPower,
		sourceNode,
		vmCode,
		vmStatus,
		withDomain,
		type PowerAction,
		type Tone
	} from '../vms';
	import { forgetVM, recallVM, rememberVM } from './cache';
	import { cluster, loadCluster } from '../../cluster.svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { setVMPage } from './context';

	let { children }: { children?: Snippet } = $props();

	const hostname = String(page.params.node ?? '');
	const rid = Number(page.params.rid);
	const lifetime = new AbortController();
	const params = { node: hostname, rid: String(rid) };
	const PATHS: Record<string, string> = {
		summary: resolve('/[node]/vm/[rid]/summary', params),
		console: resolve('/[node]/vm/[rid]/console', params),
		hardware: resolve('/[node]/vm/[rid]/hardware', params),
		storage: resolve('/[node]/vm/[rid]/storage', params),
		network: resolve('/[node]/vm/[rid]/network', params),
		snapshots: resolve('/[node]/vm/[rid]/snapshots', params),
		backups: resolve('/[node]/vm/[rid]/backups', params),
		options: resolve('/[node]/vm/[rid]/options', params),
		permissions: resolve('/[node]/vm/[rid]/permissions', params)
	};
	const LIST = resolve('/[node]/vm', { node: hostname });
	const initialDomain = (page.data as { domain?: VMDomain | null }).domain ?? null;

	let vm = $state.raw<VM | null>(recallVM(hostname, rid));
	let domain = $state.raw<VMDomain | null>(initialDomain);
	let unreachable = $state(false);
	let missing = $state(false);
	let failed = $state(false);
	let loading = $state(false);
	let refreshing = $state(false);
	let acting = $state(false);
	let now = $state(Date.now());
	let nodes = $state.raw<ClusterNode[]>([]);
	let coming = $state<string | null>(null);
	let toolbar = $state.raw<Snippet | null>(null);
	let removing = $state<'delete' | 'stale' | null>(null);
	let reregistering = $state(false);
	let migrating = $state(false);
	let templating = $state(false);
	let generation = 0;

	let live = $derived(vm ? withDomain(vm, domain, unreachable) : null);
	let status = $derived(live ? vmStatus(live, now) : null);
	let main = $derived<PowerAction>(live && isOn(live) ? 'shutdown' : 'start');
	let canPower = $derived(allowed('Guest.PowerMgmt', `/vm/${rid}`));
	let canAllocate = $derived(allowed('Guest.Allocate', `/vm/${rid}`));
	let canMigrate = $derived(
		allowed('Guest.Migrate', `/vm/${rid}`) &&
			allowed('Sys.Audit', '/') &&
			allowed('Sys.Modify', '/')
	);
	let waiting = $derived(acting ? 'Wait for the last request to finish' : '');
	let current = $derived(page.route.id?.split('/').at(-1) ?? 'summary');

	const TABS = [
		{ id: 'summary', label: 'Summary', built: true, need: null },
		{ id: 'console', label: 'Console', built: true, need: ['Guest.Console', `/vm/${rid}`] },
		{ id: 'hardware', label: 'Hardware', built: true, need: null },
		{ id: 'storage', label: 'Storage', built: true, need: null },
		{ id: 'network', label: 'Network', built: true, need: null },
		{ id: 'snapshots', label: 'Snapshots', built: true, need: null },
		{ id: 'backups', label: 'Backups', built: true, need: ['Sys.Audit', '/'] },
		{ id: 'options', label: 'Options', built: true, need: null },
		{ id: 'permissions', label: 'Permissions', built: true, need: ['Sys.Audit', '/access'] }
	] as const;

	const TAB_TEXT =
		'inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-transparent px-2 py-1 text-sm font-medium @xl:px-3';

	let row = $state<HTMLElement | null>(null);
	let tools = $state<HTMLElement | null>(null);
	let measurer = $state<HTMLElement | null>(null);
	let space = $state(Infinity);
	let widths = $state.raw<number[]>([]);

	let active = $derived(coming ?? current);
	let activeIndex = $derived(TABS.findIndex((tab) => tab.id === active));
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
		const current = ++generation;
		loading = true;
		try {
			const options = { hostname, signal: lifetime.signal };
			const [nextVM, nextDomain] = await Promise.all([
				asResult(getVmByIdResult(rid, options)),
				asResult(getVMDomain(rid, options))
			]);
			if (lifetime.signal.aborted || current !== generation) return;
			if (isAPIResponse(nextVM)) {
				missing = vmCode(nextVM) === 'vm_not_found';
				failed = !missing;
				if (missing) forgetVM(hostname, rid);
			} else {
				vm = { ...nextVM, usage: nextVM.usage ?? vm?.usage ?? null };
				rememberVM(hostname, vm);
				missing = false;
				failed = false;
			}
			if (isAPIResponse(nextDomain)) {
				unreachable = vmCode(nextDomain) === 'libvirt_connection_unavailable';
			} else {
				domain = nextDomain;
				unreachable = false;
			}
			now = Date.now();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || current !== generation) return;
			failed = true;
		} finally {
			if (!lifetime.signal.aborted && current === generation) loading = false;
		}
	}

	const refreshers = new SvelteSet<() => unknown>();

	setVMPage({
		hostname,
		rid,
		get vm() {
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
		() => (storage.idle ? 60_000 : acting || live?.pendingAction ? 2_000 : 10_000),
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

	async function power(action: PowerAction) {
		if (!live || acting) return;
		const target = live;
		if (!(await confirmPower(target, action, hostname)) || lifetime.signal.aborted) return;
		acting = true;
		await sendPower(target, action, hostname);
		if (!lifetime.signal.aborted) {
			acting = false;
			void load(true);
		}
	}

	function chooseTab(value: string) {
		const tab = TABS.find((entry) => entry.id === value);
		if (!tab) return;
		if (!tab.built) {
			coming = tab.id;
			return;
		}
		coming = null;
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (tab.id !== current) void goto(PATHS[tab.id]);
	}

	async function openClassic() {
		const target = PATHS[coming ?? 'summary'];
		await setInterface('classic');
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		await goto(target);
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

{#snippet mainButton(target: VM)}
	{@const blocked = waiting || powerBlock(target, main, canPower)}
	{@const label = main === 'start' ? 'Start' : 'Shut Down'}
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
							class="{main === 'start' ? 'icon-[lucide--play]' : 'icon-[lucide--power]'} size-4"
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
				class="{main === 'start' ? 'icon-[lucide--play]' : 'icon-[lucide--power]'} size-4"
				aria-hidden="true"
			></span>
			{label}
		</Button>
	{/if}
{/snippet}

<svelte:head>
	<title>{TABS[activeIndex]?.label ?? 'Summary'} · {vm?.name || rid}</title>
</svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-4 flex flex-wrap items-start justify-between gap-3">
		<div class="flex min-w-0 items-start gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[material-symbols--monitor-outline] size-5"></span></span
			>
			<div class="grid min-w-0 gap-0.5">
				<Breadcrumb.Root class="min-w-0">
					<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
						<Breadcrumb.Item>
							<Breadcrumb.Link
								href={LIST}
								class="text-lg font-medium tracking-tight whitespace-nowrap sm:text-xl"
							>
								Virtual Machines
							</Breadcrumb.Link>
						</Breadcrumb.Item>
						<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
						<Breadcrumb.Item class="min-w-0">
							<h1
								class="flex min-w-0 items-center gap-2 text-lg leading-7 tracking-tight sm:text-xl"
							>
								{#if vm || missing}
									<Breadcrumb.Page class="truncate font-semibold">
										{vm?.name ?? 'Missing VM'}
									</Breadcrumb.Page>
								{:else}
									<span class="bg-muted h-5 w-28 animate-pulse rounded-md" aria-hidden="true"
									></span>
									<span class="sr-only">Loading</span>
								{/if}
								<span
									class="bg-muted text-muted-foreground shrink-0 translate-y-[1.5px] rounded-md px-1.5 font-mono text-xs leading-5 font-normal tracking-normal"
									>{rid}</span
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
			{#if live}
				{@render mainButton(live)}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								variant="outline"
								size="icon"
								class="size-9"
								aria-label="More actions for {live.name}"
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
							if (removing || reregistering || migrating || templating) event.preventDefault();
						}}
					>
						<MenuAction
							label="Reboot"
							icon="icon-[lucide--rotate-ccw]"
							blocked={waiting || powerBlock(live, 'reboot', canPower)}
							onSelect={() => void power('reboot')}
						/>
						<MenuAction
							label="Force Stop"
							icon="icon-[lucide--octagon-x]"
							destructive
							blocked={waiting || powerBlock(live, 'stop', canPower)}
							onSelect={() => void power('stop')}
						/>
						<MenuAction
							label="Migrate"
							icon="icon-[lucide--send]"
							blocked={waiting ||
								migrateBlock(
									live,
									nodes,
									hostname,
									canMigrate,
									cluster.known ? cluster.enabled : null
								)}
							onSelect={() => (migrating = true)}
						/>
						<MenuAction
							label="Make Template…"
							icon="icon-[mdi--monitor-shimmer]"
							blocked={waiting || captureBlock(live, canAllocate, templateTasks.on(hostname))}
							onSelect={() => (templating = true)}
						/>
						<DropdownMenu.Separator />
						{#if live.orphaned}
							<MenuAction
								label="Re-register"
								icon="icon-[lucide--file-cog]"
								blocked={waiting || orphanBlock(live, canAllocate)}
								onSelect={() => (reregistering = true)}
							/>
							<MenuAction
								label="Remove Stale Entry"
								icon="icon-[lucide--eraser]"
								destructive
								blocked={waiting || orphanBlock(live, canAllocate)}
								onSelect={() => (removing = 'stale')}
							/>
						{:else}
							<MenuAction
								label="Delete"
								icon="icon-[lucide--trash-2]"
								destructive
								blocked={waiting || deleteBlock(live, canAllocate)}
								onSelect={() => (removing = 'delete')}
							/>
						{/if}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={refreshing}
				onclick={() => void refresh()}
				aria-label="Refresh this VM"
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
			<p class="font-medium">This VM no longer exists on {hostname}.</p>
			<Button variant="outline" href={LIST}>Back to Virtual Machines</Button>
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
				<Tabs.Root value={active} onValueChange={chooseTab} class="min-w-0 gap-0">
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
			{#if toolbar && !coming}
				<div bind:this={tools} class="ml-auto shrink-0">{@render toolbar()}</div>
			{/if}
		</div>
		{#if failed && !vm}
			<div
				class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">The VM could not be loaded. Please try again.</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load(true)}
					>Try Again</Button
				>
			</div>
		{/if}
		{#key coming ?? current}
			<div in:fade={{ duration: prefersReducedMotion.current ? 0 : 160 }}>
				{#if coming}
					{@const tab = TABS.find((entry) => entry.id === coming)}
					<div
						class="bg-card flex flex-col items-center gap-3 rounded-lg border px-6 py-12 text-center"
						role="status"
					>
						<span
							class="icon-[lucide--construction] text-muted-foreground size-8"
							aria-hidden="true"
						></span>
						<p class="font-medium">{tab?.label} isn’t in Zen yet.</p>
						<p class="text-muted-foreground text-sm">You can open it in the classic interface.</p>
						<Button variant="outline" onclick={() => void openClassic()}>Open in Classic</Button>
					</div>
				{:else}
					{@render children?.()}
				{/if}
			</div>
		{/key}
	{/if}
</div>

{#if live && removing}
	<Delete
		{hostname}
		vm={live}
		stale={removing === 'stale'}
		onClose={() => (removing = null)}
		onDone={() => {
			forgetVM(hostname, rid);
			void goto(LIST);
		}}
	/>
{/if}

{#if live && reregistering}
	<Reregister
		{hostname}
		vm={live}
		onClose={() => (reregistering = false)}
		onDone={() => void load(true)}
	/>
{/if}

{#if live && templating}
	<MakeTemplate {hostname} vms={[live]} vm={live} onClose={() => (templating = false)} />
{/if}

{#if live && migrating}
	<MigrateModal
		bind:open={migrating}
		guestType="vm"
		guestId={rid}
		guestName={live.name}
		node={hostname}
		sourceNodeUuid={sourceNode(nodes, hostname, rid)}
		onSuccess={(target: string) => {
			if (target) {
				void goto(resolve('/[node]/vm/[rid]/summary', { node: target, rid: String(rid) }));
			}
		}}
	/>
{/if}
