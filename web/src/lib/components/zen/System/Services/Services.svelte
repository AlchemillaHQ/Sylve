<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getActiveDirectory } from '$lib/api/directory-services';
	import { getBasicSettings, setServiceEnabled } from '$lib/api/system/settings';
	import { getPools } from '$lib/api/zfs/pool';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ActiveDirectory } from '$lib/types/directory-services';
	import type { BasicSettings } from '$lib/types/system/settings';
	import type { Zpool } from '$lib/types/zfs/pool';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { setEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse, updateCache } from '$lib/utils/http';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import PoolsEditor from './PoolsEditor.svelte';
	import {
		blockOf,
		GROUPS,
		poolState,
		poolTone,
		recallServices,
		rememberServices,
		serviceProblem,
		SERVICES,
		type Info
	} from './services';
	import Switch from './Switch.svelte';

	let { hostname }: { hostname: string } = $props();

	type Dialog = { kind: 'pools' } | { kind: 'toggle'; info: Info; enable: boolean };

	const host = untrack(() => hostname);
	const remembered = recallServices(host);

	let settings = $state.raw<BasicSettings | null>(remembered?.settings ?? null);
	let pools = $state.raw<Zpool[] | null>(remembered?.pools ?? null);
	let ad = $state.raw<ActiveDirectory | null>(remembered?.ad ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let busy = $state<string | null>(null);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let modifyBlock = $derived(canModify ? '' : 'You can’t change services');
	let poolsBlock = $derived(
		modifyBlock ||
			(!settings || !pools ? (failed ? 'The pools couldn’t be loaded' : 'Loading…') : '')
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [basic, list, directory] = await Promise.all([
				getBasicSettings(host).catch(() => null),
				getPools(true, host).catch(() => null),
				getActiveDirectory({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			const next = basic && !isAPIResponse(basic) ? basic : null;
			failed = !next;
			if (list) pools = list;
			if (directory) ad = directory;
			if (next) {
				settings = next;
				setEnabledServicesForHostname(host, next.services);
				void updateCache('system-basic-settings', next, host);
			}
			if (settings) rememberServices(host, { settings, pools, ad });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(30_000, {
		callback: () => {
			if (storage.visible && !busy && !dialog) void load();
		}
	});
	onDestroy(() => (closed = true));

	function toggleBlock(info: Info): string {
		if (modifyBlock || !settings) return modifyBlock || 'Loading…';
		if (busy && busy !== info.key) return 'Wait for the current change to finish';
		return blockOf(info, settings, ad);
	}

	function request(info: Info) {
		if (!settings || toggleBlock(info) || busy) return;
		const enable = !settings.services.includes(info.key);
		if (!enable || info.on) {
			dialog = { kind: 'toggle', info, enable };
			return;
		}
		void change(info, enable).then((outcome) => {
			if (outcome.error) {
				toast.error(`${info.label} couldn’t be turned on`, {
					description: outcome.error,
					position: 'bottom-center'
				});
			}
		});
	}

	async function change(info: Info, enable: boolean): Promise<Outcome> {
		busy = info.key;
		try {
			const result = await setServiceEnabled(info.key, enable, host);
			if (closed) return { error: '' };
			if (result.status !== 'success') return { error: serviceProblem(result, info, enable) };
			if (settings) {
				const services = enable
					? [...new Set([...settings.services, info.key])]
					: settings.services.filter((service) => service !== info.key);
				settings = { ...settings, services };
				setEnabledServicesForHostname(host, services);
			}
			const verb = enable ? 'on' : 'off';
			if (
				result.message === 'nfs_configuration_saved_apply_pending' ||
				result.message === 'iscsi_configuration_saved_apply_pending'
			) {
				toast.warning(`Turned ${info.label} ${verb}, but applying it is still pending`, {
					position: 'bottom-center'
				});
			} else {
				toast.success(`Turned ${info.label} ${verb}`, {
					description: info.restart ? 'It takes effect once Sylve restarts.' : undefined,
					position: 'bottom-center'
				});
			}
			void load();
			return { error: '' };
		} catch {
			return { error: 'Sylve couldn’t be reached.' };
		} finally {
			if (!closed) busy = null;
		}
	}
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet serviceRow(info: Info, current: BasicSettings)}
	{@const on = current.services.includes(info.key)}
	<li class="flex min-w-0 items-center gap-3 py-3 first:pt-0 last:pb-0">
		<span
			class="bg-muted text-muted-foreground flex size-9 shrink-0 items-center justify-center rounded-md"
			aria-hidden="true"
		>
			<span class="{info.icon} size-5"></span>
		</span>
		<div class="min-w-0 flex-1">
			<p class="truncate font-medium">{info.label}</p>
			<p class="text-muted-foreground text-xs leading-5">
				{info.description}{info.restart ? ' Changes apply once Sylve restarts.' : ''}
			</p>
		</div>
		{#if info.link && on}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							href="/{hostname}/{info.link?.path}"
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							aria-label="Open {info.link?.label}"
						>
							<span class="icon-[lucide--arrow-up-right] size-4" aria-hidden="true"></span>
						</Button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="top" sideOffset={6}>{info.link.label}</Tooltip.Content>
			</Tooltip.Root>
		{/if}
		<Switch
			checked={on}
			label={info.label}
			busy={busy === info.key}
			blocked={toggleBlock(info)}
			onToggle={() => request(info)}
		/>
	</li>
{/snippet}

<svelte:head><title>Services · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[material-symbols--design-services-outline-rounded] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">System</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Services</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={loading}
			onclick={() => void load()}
			aria-label="Refresh services"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>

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
				{settings
					? 'The services couldn’t be refreshed. Showing the last known state.'
					: 'The services couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	{#if settings}
		{@const current = settings}
		<div class="grid gap-4">
			<Panel title="ZFS Pools" icon="icon-[bi--hdd-stack-fill]" divided>
				{#snippet aside()}
					<EditButton blocked={poolsBlock} onclick={() => (dialog = { kind: 'pools' })} />
				{/snippet}
				{#if current.pools.length}
					<ul class="divide-y">
						{#each current.pools as name (name)}
							{@const pool = pools?.find((entry) => entry.name === name)}
							<li
								class="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 py-2 first:pt-0 last:pb-0"
							>
								<span class="min-w-0 flex-1 truncate font-medium">{name}</span>
								{#if pool}
									<span class="text-muted-foreground flex items-center gap-2 text-sm">
										<Dot tone={poolTone(pool)} />
										{poolState(pool)}
									</span>
									<span class="text-muted-foreground text-sm whitespace-nowrap">
										{formatBytesBinary(pool.allocated)} used of {formatBytesBinary(pool.size)}
									</span>
								{:else if pools}
									<span class="text-muted-foreground text-sm">Not Imported</span>
								{/if}
							</li>
						{/each}
					</ul>
				{:else}
					<p class="text-muted-foreground text-sm">
						None yet. Pick a pool so Sylve can store guests.
					</p>
				{/if}
			</Panel>

			{#each GROUPS as group (group.id)}
				<Panel title={group.title} icon={group.icon} divided>
					<ul class="divide-y">
						{#each SERVICES.filter((info) => info.group === group.id) as info (info.key)}
							{@render serviceRow(info, current)}
						{/each}
					</ul>
				</Panel>
			{/each}
		</div>
	{:else if !failed}
		<div class="grid gap-4" role="status">
			<span class="sr-only">Loading services</span>
			{#each ['ZFS Pools', ...GROUPS.map((group) => group.title)] as title (title)}
				<Panel {title} icon="icon-[lucide--info]" divided>
					<div class="grid gap-4">
						{#each [0, 1, 2] as index (index)}
							<div class="flex items-center gap-3">
								{@render bar('size-9 shrink-0')}
								<div class="grid flex-1 gap-1.5">
									{@render bar('h-4 w-32')}
									{@render bar('h-3 w-56')}
								</div>
							</div>
						{/each}
					</div>
				</Panel>
			{/each}
		</div>
	{/if}
</div>

{#if dialog?.kind === 'pools' && settings && pools}
	<PoolsEditor
		hostname={host}
		used={settings.pools}
		{pools}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{:else if dialog?.kind === 'toggle'}
	{@const { info, enable } = dialog}
	<Confirm
		title="Turn {enable ? 'on' : 'off'} {info.label}?"
		icon={info.icon}
		action={enable ? 'Turn On' : 'Turn Off'}
		busy={enable ? 'Turning On…' : 'Turning Off…'}
		destructive={!enable}
		onConfirm={() => change(info, enable)}
		onClose={() => (dialog = null)}
	>
		<span class="block">{enable ? info.on : info.off}</span>
	</Confirm>
{/if}
