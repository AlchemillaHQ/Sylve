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
		getNetworkGlobalConfig,
		updateNetworkGlobalConfig
	} from '$lib/api/network/global-config';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { NetworkGlobalConfig } from '$lib/types/network/global-config';
	import type { Iface } from '$lib/types/network/iface';
	import { isSwitchList } from '$lib/types/network/switch';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { firewallInterfaceChoices } from '../Firewall/rules';
	import ValuesInput from '../Objects/ValuesInput.svelte';
	import {
		dnsServerIssue,
		draftOf,
		hasProblems,
		hostDraft,
		nameIssue,
		problemsOf,
		requestError,
		requestOf,
		serverProblem,
		WARNINGS,
		type Draft,
		type GlobalConfigData,
		type HostField,
		type ServerProblem
	} from './globalConfig';
	import { typing } from '../../typing.svelte';

	let { data }: { data: GlobalConfigData } = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const interfaces: Iface[] = Array.isArray(initial.interfaces) ? initial.interfaces : [];
	const switches = isSwitchList(initial.switches) ? initial.switches : null;
	const labels = new Map(
		firewallInterfaceChoices(interfaces, switches, []).map((choice) => [choice.value, choice.label])
	);
	const first = isAPIResponse(initial.config) ? null : initial.config;

	let config = $state.raw<NetworkGlobalConfig | null>(first);
	let failed = $state(!first);
	let saved = $state<Draft | null>(first ? draftOf(first) : null);
	let draft = $state<Draft | null>(first ? draftOf(first) : null);
	let base = $state(first?.revision ?? 0);
	let attempted = $state(false);
	let touched = new SvelteSet<string>();
	let saving = $state(false);
	let loading = $state(false);
	let saveError = $state('');
	let rejected = $state<{ problem: ServerProblem; request: string } | null>(null);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let locked = $derived(saving || !canModify);
	let problems = $derived(draft && config ? problemsOf(draft, config.otherHosts) : null);
	let request = $derived(draft ? JSON.stringify(requestOf(draft, 0)) : '');
	let dirty = $derived(
		draft !== null && saved !== null && request !== JSON.stringify(requestOf(saved, 0))
	);
	let dnsBlocked = $derived(
		config && !config.resolverManaged
			? 'resolv.conf on this node isn’t written by resolvconf, so Sylve can’t manage DNS.'
			: ''
	);

	function hostProblem(row: number, part: HostField): string {
		if (rejected && rejected.request === request && rejected.problem.field === 'host') {
			const problem = rejected.problem;
			if (problem.row === row && problem.part === part) return problem.message;
		}
		const issue = problems?.hosts[row]?.[part] ?? '';
		const key = draft ? `${draft.hosts[row]?.key}-${part}` : '';
		if (typing(`${id}-host-${key}`)) return '';
		return attempted || (touched.has(key) && issue !== 'Required') ? issue : '';
	}

	function listProblem(field: 'dnsServers' | 'searchDomains'): string {
		if (rejected?.request === request && rejected.problem.field === field) {
			return rejected.problem.message;
		}
		const issue = problems?.[field] ?? '';
		return attempted || issue !== 'Required' ? issue : '';
	}

	watch(
		() => config,
		(current) => {
			if (!current) return;
			const next = draftOf(current);
			if (!draft || !dirty) {
				draft = next;
				base = current.revision;
			}
			saved = next;
		},
		{ lazy: true }
	);

	let generation = 0;

	async function load(force = false) {
		if (loading && !force) return;
		const current = ++generation;
		loading = true;
		try {
			const next = await asResult(getNetworkGlobalConfig({ hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted || current !== generation) return;
			failed = isAPIResponse(next);
			if (!isAPIResponse(next)) config = next;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error) || current !== generation) return;
			failed = true;
		} finally {
			if (!lifetime.signal.aborted && current === generation) loading = false;
		}
	}

	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible && !saving) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && !saving) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function reset() {
		if (locked || !config) return;
		draft = draftOf(config);
		saved = draftOf(config);
		base = config.revision;
		attempted = false;
		touched.clear();
		saveError = '';
		rejected = null;
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (locked || !draft || !problems || hasProblems(problems) || !dirty) return;
		void save();
	}

	async function save() {
		if (!draft) return;
		saving = true;
		saveError = '';
		rejected = null;
		const value = $state.snapshot(draft);
		try {
			const response = await updateNetworkGlobalConfig(requestOf(value, base), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				saved = structuredClone(value);
				attempted = false;
				touched.clear();
				toast.success('Global configuration saved', { position: 'bottom-center' });
				void load(true);
				return;
			}
			const problem = serverProblem(response, value);
			if (problem) {
				rejected = { problem, request: JSON.stringify(requestOf(value, 0)) };
			} else saveError = requestError(response, 'The configuration couldn’t be saved.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The configuration couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	function gateway(
		address: string | null,
		iface: string
	): { value: string; detail: string; mono: boolean } {
		if (address === null) return { value: 'Unknown', detail: '', mono: false };
		const [plain] = address.split('%');
		const through = iface ? `${labels.get(iface) ?? iface} · ${iface}` : '';
		if (!plain && iface) return { value: 'Through the Interface', detail: through, mono: false };
		return { value: plain || 'None', detail: through, mono: Boolean(plain) };
	}
</script>

{#snippet hint(label: string, description: string)}
	{@const helpId = `${id}-${label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-help`}
	<span id={helpId} class="sr-only">{description}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {label}"
			aria-describedby={helpId}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" align="end" sideOffset={6} class="max-w-72 text-left leading-5">
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet cardHeader(title: string, help: string)}
	{@const headingId = `${id}-${title.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`}
	<div class="flex items-center justify-between gap-2 border-b px-4 py-3">
		<h2 id={headingId} class="text-sm font-semibold">{title}</h2>
		{@render hint(title, help)}
	</div>
{/snippet}

{#snippet fact(label: string, values: string[], detail = '', mono = true)}
	<div class="min-w-0 space-y-1">
		<dt class="text-muted-foreground text-xs">{label}</dt>
		<dd class="grid min-w-0 text-sm">
			{#each values as value (value)}
				<span class="truncate {mono ? 'font-mono' : ''}" title={value}>{value}</span>
			{:else}
				<span class="text-muted-foreground">None</span>
			{/each}
			{#if detail}
				<span class="text-muted-foreground truncate text-xs">{detail}</span>
			{/if}
		</dd>
	</div>
{/snippet}

{#snippet toggleRow(key: 'manualDNS' | 'searchOverride', text: string, help: string)}
	{#if draft}
		{@const checked = draft[key]}
		{@const blocked = !checked && canModify ? dnsBlocked : ''}
		<div
			class="border-input dark:bg-input/30 flex min-h-9 min-w-0 items-center justify-between gap-2 rounded-md border px-3 py-1.5 shadow-xs"
		>
			<div class="flex min-w-0 items-center gap-2">
				{#if blocked}
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger
							type="button"
							role="checkbox"
							aria-checked="false"
							aria-disabled="true"
							class="focus-visible:ring-ring border-input dark:bg-input/30 flex size-4 shrink-0 cursor-help items-center justify-center rounded-[4px] border opacity-50 shadow-xs focus-visible:ring-2 focus-visible:outline-none"
						>
							<span class="sr-only">{text}: {blocked}</span>
						</Tooltip.Trigger>
						<Tooltip.Content side="top" align="start" sideOffset={6} class="max-w-64 text-left">
							{blocked}
						</Tooltip.Content>
					</Tooltip.Root>
					<span class="text-muted-foreground text-sm font-medium">{text}</span>
				{:else}
					<Checkbox
						id="{id}-{key}"
						{checked}
						disabled={locked}
						onCheckedChange={(value) => {
							if (draft) draft[key] = value === true;
						}}
					/>
					<Label for="{id}-{key}">{text}</Label>
				{/if}
			</div>
			{@render hint(text, help)}
		</div>
	{/if}
{/snippet}

{#snippet listLabel(field: 'dnsServers' | 'searchDomains', text: string)}
	{@const error = listProblem(field)}
	<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
		<Label for="{id}-{field}">{text}</Label>
		{#if error}
			<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
		{/if}
	</div>
{/snippet}

<svelte:head><title>Global Configuration · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--cog-outline] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Network</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Global Configuration</Breadcrumb.Page>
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
			aria-label="Refresh global configuration"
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
				{draft
					? 'The configuration could not be refreshed. Showing the last loaded values.'
					: 'The configuration could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
				>Try Again</Button
			>
		</div>
	{/if}

	{#if config && draft && problems}
		{@const ipv4 = gateway(config.ipv4Gateway, config.ipv4GatewayInterface)}
		{@const ipv6 = gateway(config.ipv6Gateway, config.ipv6GatewayInterface)}
		<form class="space-y-4" onsubmit={submit} novalidate>
			<section class="bg-card rounded-lg border" aria-labelledby="{id}-this-node">
				{@render cardHeader(
					'This Node',
					'What this node uses right now. The hostname and gateways are set elsewhere: the gateways on the Routes page and by DHCP.'
				)}
				<dl class="grid gap-4 p-4 @lg:grid-cols-2 @3xl:grid-cols-5">
					{@render fact('Hostname', [config.hostname])}
					{@render fact('IPv4 Gateway', [ipv4.value], ipv4.detail, ipv4.mono)}
					{@render fact('IPv6 Gateway', [ipv6.value], ipv6.detail, ipv6.mono)}
					{@render fact('DNS Servers in Use', config.effectiveDnsServers)}
					{@render fact('Search Domains in Use', config.effectiveSearchDomains)}
				</dl>
				{#each config.warnings as warning (warning)}
					<p class="flex items-center gap-2 border-t px-4 py-2 text-sm">
						<span
							class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
							aria-hidden="true"
						></span>
						{WARNINGS[warning] ?? warning}
					</p>
				{/each}
			</section>

			<section class="bg-card rounded-lg border" aria-labelledby="{id}-dns">
				{@render cardHeader(
					'DNS',
					'Where this node looks up names. By default it uses what DHCP or router adverts provide.'
				)}
				<div class="grid gap-x-4 gap-y-3 p-4 @xl:grid-cols-2">
					<div class="min-w-0 @xl:order-1">
						{@render toggleRow(
							'manualDNS',
							'Use My Own DNS Servers',
							'Off: this node uses the DNS servers DHCP or router adverts give it. On: it always uses the ones listed here, up to three.'
						)}
					</div>
					{#if draft.manualDNS}
						<div
							class="min-w-0 space-y-2 @xl:order-3 {draft.searchOverride ? '' : '@xl:col-span-2'}"
						>
							{@render listLabel('dnsServers', 'DNS Servers')}
							<ValuesInput
								id="{id}-dnsServers"
								value={draft.dnsServers}
								label="DNS servers"
								placeholder="Up to Three Addresses"
								problem={dnsServerIssue}
								disabled={locked}
								invalid={Boolean(listProblem('dnsServers'))}
								describedBy={listProblem('dnsServers') ? `${id}-dnsServers-error` : undefined}
								onChange={(next) => {
									if (draft) draft.dnsServers = next;
								}}
							/>
						</div>
					{/if}
					<div class="min-w-0 @xl:order-2">
						{@render toggleRow(
							'searchOverride',
							'Use My Own Search Domains',
							'Names without a dot, like files, are also tried in these domains. Leave the list empty to turn searching off.'
						)}
					</div>
					{#if draft.searchOverride}
						<div class="min-w-0 space-y-2 @xl:order-4 {draft.manualDNS ? '' : '@xl:col-span-2'}">
							{@render listLabel('searchDomains', 'Search Domains')}
							<ValuesInput
								id="{id}-searchDomains"
								value={draft.searchDomains}
								label="Search domains"
								placeholder="Up to Six Domains, or None"
								problem={nameIssue}
								disabled={locked}
								invalid={Boolean(listProblem('searchDomains'))}
								describedBy={listProblem('searchDomains') ? `${id}-searchDomains-error` : undefined}
								onChange={(next) => {
									if (draft) draft.searchDomains = next;
								}}
							/>
						</div>
					{/if}
				</div>
			</section>

			<section class="bg-card rounded-lg border" aria-labelledby="{id}-host-aliases">
				{@render cardHeader(
					'Host Aliases',
					'Names this node always resolves to a fixed address, written to /etc/hosts. Programs on this node, jails sharing its resolver, and Samba use them too.'
				)}
				<div class="space-y-3 p-4">
					{#if draft.hosts.length}
						<div
							class="text-muted-foreground hidden gap-2 text-xs font-medium @xl:grid @xl:grid-cols-[minmax(0,12rem)_minmax(0,1fr)_minmax(0,1fr)_2.25rem]"
							aria-hidden="true"
						>
							<span>Address</span>
							<span>Hostname</span>
							<span>More Names</span>
						</div>
						<ul class="space-y-3">
							{#each draft.hosts as host, row (host.key)}
								{@const errors = (['address', 'hostname', 'aliases'] as const)
									.map((part) => [part, hostProblem(row, part)] as const)
									.filter(([, message]) => message)}
								<li class="space-y-1">
									<div
										class="grid gap-2 @xl:grid-cols-[minmax(0,12rem)_minmax(0,1fr)_minmax(0,1fr)_2.25rem]"
									>
										<Input
											id="{id}-host-{host.key}-address"
											bind:value={host.address}
											placeholder="Address"
											class="font-mono"
											aria-label="Address of alias {row + 1}"
											autocomplete="off"
											spellcheck={false}
											disabled={locked}
											onblur={() => touched.add(`${host.key}-address`)}
											aria-invalid={hostProblem(row, 'address') ? true : undefined}
										/>
										<Input
											id="{id}-host-{host.key}-hostname"
											bind:value={host.hostname}
											placeholder="Hostname"
											class="font-mono"
											aria-label="Hostname of alias {row + 1}"
											autocomplete="off"
											spellcheck={false}
											disabled={locked}
											onblur={() => touched.add(`${host.key}-hostname`)}
											aria-invalid={hostProblem(row, 'hostname') ? true : undefined}
										/>
										<ValuesInput
											id="{id}-host-{host.key}-aliases"
											value={host.aliases}
											label="More names for alias {row + 1}"
											placeholder="Optional"
											problem={(name) => (name ? nameIssue(name) : '')}
											disabled={locked}
											invalid={Boolean(hostProblem(row, 'aliases'))}
											onChange={(next) => (host.aliases = next)}
											onBlur={() => touched.add(`${host.key}-aliases`)}
										/>
										<Button
											type="button"
											variant="outline"
											size="icon"
											class="text-muted-foreground hover:text-destructive size-9 justify-self-end"
											aria-label="Remove alias {row + 1}"
											disabled={locked}
											onclick={() => {
												if (draft) draft.hosts = draft.hosts.filter((entry) => entry !== host);
											}}
										>
											<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
										</Button>
									</div>
									{#each errors as [part, message] (part)}
										<p class="text-destructive text-xs">
											{part === 'address'
												? 'Address'
												: part === 'hostname'
													? 'Hostname'
													: 'More Names'}
											({message})
										</p>
									{/each}
								</li>
							{/each}
						</ul>
					{:else}
						<p class="text-muted-foreground text-sm">No host aliases yet.</p>
					{/if}
					{#if canModify}
						<Button
							type="button"
							variant="secondary"
							size="sm"
							class="gap-1.5"
							disabled={locked || draft.hosts.length >= 128}
							onclick={() => {
								if (draft) draft.hosts = [...draft.hosts, hostDraft()];
							}}
						>
							<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>
							Add Alias
						</Button>
					{/if}
					{#if config.otherHosts.length}
						<div class="space-y-2 border-t pt-3">
							<p class="text-muted-foreground text-xs">Also in /etc/hosts, added outside Sylve:</p>
							<ul class="grid gap-1 text-sm">
								{#each config.otherHosts as entry, index (index)}
									<li class="flex min-w-0 items-baseline gap-3">
										<span class="text-muted-foreground w-40 shrink-0 truncate font-mono text-xs"
											>{entry.address}</span
										>
										<span class="min-w-0 truncate font-mono text-xs"
											>{[entry.hostname, ...entry.aliases].join(' ')}</span
										>
									</li>
								{/each}
							</ul>
						</div>
					{/if}
				</div>
			</section>

			{#if canModify}
				{@const pending = dirty || saving || Boolean(saveError)}
				<div
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 {pending
						? 'bg-zen-highlight border-zen-highlight-foreground/40 sticky bottom-4 z-10 shadow-lg'
						: 'bg-card'}"
				>
					<div class="min-w-0 flex-1 text-sm">
						{#if saveError}
							<p class="text-destructive break-words" role="alert">{saveError}</p>
						{:else if pending}
							<p class="flex items-center gap-2">
								<span
									class="icon-[lucide--circle-dot] text-zen-highlight-foreground size-4 shrink-0"
									aria-hidden="true"
								></span>
								<span>
									<span class="font-medium">Unsaved changes.</span>
									Saving updates the resolver and /etc/hosts on this node right away.
								</span>
							</p>
						{:else}
							<p class="text-muted-foreground">Saving updates this node right away.</p>
						{/if}
					</div>
					<div class="flex items-center gap-2">
						<Button
							type="button"
							variant="outline"
							class="dark:bg-background dark:hover:bg-muted h-9"
							disabled={saving || (!dirty && !saveError)}
							onclick={reset}
						>
							Reset
						</Button>
						<Button
							type="submit"
							class="h-9 gap-2"
							disabled={saving || !dirty || (attempted && hasProblems(problems))}
						>
							{#if saving}
								<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
								></span>
							{/if}
							{saving ? 'Saving…' : 'Save Changes'}
						</Button>
					</div>
				</div>
			{:else}
				<p class="text-muted-foreground text-sm">
					You can view this configuration but not change it.
				</p>
			{/if}
		</form>
	{/if}
</div>
