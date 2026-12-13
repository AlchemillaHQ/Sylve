<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getDHCPConfig, getDHCPRanges, updateDHCPConfig } from '$lib/api/network/dhcp';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { isDHCPConfig, type DHCPRange } from '$lib/types/network/dhcp';
	import type { Iface } from '$lib/types/network/iface';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isRequestCancellation } from '$lib/utils/http';
	import { useInterval, watch } from 'runed';
	import { onDestroy, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import ValuesInput from '../../Objects/ValuesInput.svelte';
	import {
		dhcpSwitches,
		dnsServerProblem,
		rangeSwitchKey,
		requestError,
		settingsDraft,
		settingsFieldError,
		settingsProblems,
		settingsRequest,
		type DHCPData,
		type DHCPSwitch,
		type SettingsDraft,
		type SettingsField
	} from '../dhcp';
	import { isList, nodeResource } from '../resources.svelte';
	import { typing } from '../../../typing.svelte';

	let { data }: { data: DHCPData } = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(!isDHCPConfig(initial.config));

	const config = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: async (options) => {
			const result = await getDHCPConfig(options);
			if (isDHCPConfig(result)) initialFailure = false;
			return result;
		},
		valid: isDHCPConfig,
		initial: initial.config,
		fallback: null,
		fresh: initial.fresh.config
	});
	const ranges = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getDHCPRanges,
		valid: isList<DHCPRange>,
		initial: initial.ranges,
		fallback: [],
		fresh: initial.fresh.ranges
	});
	const interfaces = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getInterfaces,
		valid: isList<Iface>,
		initial: initial.interfaces,
		fallback: [],
		fresh: initial.fresh.interfaces,
		cache: 'network-interfaces'
	});
	const switches = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: (options) => getSwitches(options.hostname, options.signal),
		valid: isSwitchList,
		initial: initial.switches,
		fallback: emptySwitchList(),
		fresh: initial.fresh.switches,
		cache: 'network-switches'
	});

	const initialDraft = config.current ? settingsDraft(config.current) : null;
	let saved = $state<SettingsDraft | null>(initialDraft);
	let draft = $state<SettingsDraft | null>(initialDraft ? structuredClone(initialDraft) : null);
	let touched = $state<Partial<Record<SettingsField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<SettingsField, { message: string; value: string }>>>({});
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let locked = $derived(saving || !canModify);
	let failed = $derived(initialFailure || Boolean(config.error));
	let loading = $derived(
		config.loading || ranges.loading || interfaces.loading || switches.loading
	);
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('dhcp-server'));
	let list = $derived(dhcpSwitches(switches.current, interfaces.current));
	let withRanges = $derived(new Set(ranges.current.map((range) => rangeSwitchKey(range))));
	let problems = $derived(draft ? settingsProblems(draft) : {});
	let valid = $derived(Object.values(problems).every((problem) => !problem));
	let dirty = $derived(
		draft !== null &&
			saved !== null &&
			JSON.stringify(settingsRequest(draft)) !== JSON.stringify(settingsRequest(saved))
	);

	function fieldValue(field: SettingsField): string {
		if (!draft) return '';
		return JSON.stringify(
			field === 'switches'
				? [...draft.switches].sort()
				: field === 'domain'
					? draft.domain.trim()
					: draft.dnsServers
		);
	}

	function problem(field: SettingsField): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const value = problems[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted || field !== 'domain') return value;
		return touched.domain ? value : '';
	}

	function blockedReason(sw: DHCPSwitch, checked: boolean): string {
		if (!checked && sw.layer2) return 'It’s layer 2 only. Give it a host VLAN to serve DHCP.';
		if (checked && withRanges.has(sw.key)) return 'It has a DHCP range. Delete the range first.';
		return '';
	}

	function toggle(key: string, checked: boolean) {
		if (!draft) return;
		draft.switches = checked
			? [...new Set([...draft.switches, key])].sort()
			: draft.switches.filter((entry) => entry !== key);
	}

	watch(
		() => config.current,
		(current) => {
			if (!current) return;
			const next = settingsDraft(current);
			if (!draft || !dirty) draft = structuredClone(next);
			saved = next;
		},
		{ lazy: true }
	);

	function refresh() {
		for (const item of [config, ranges, interfaces, switches]) {
			if (!item.loading) void item.refetch();
		}
	}

	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible && !saving) refresh();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && !saving) refresh();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	function reset() {
		if (locked || !saved) return;
		draft = structuredClone($state.snapshot(saved));
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (locked || !draft || !valid || !dirty) return;
		void save();
	}

	async function save() {
		if (!draft) return;
		saving = true;
		saveError = '';
		const value = $state.snapshot(draft);
		try {
			const response = await updateDHCPConfig(settingsRequest(value), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				saved = structuredClone(value);
				touched = {};
				attempted = false;
				serverErrors = {};
				toast.success('DHCP settings saved', { position: 'bottom-center' });
				refresh();
				return;
			}
			const detail = settingsFieldError(response);
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
			} else saveError = requestError(response, 'The settings couldn’t be saved.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The settings couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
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
		<Tooltip.Content side="top" align="end" sideOffset={6} class="max-w-64 text-left leading-5">
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet label(key: SettingsField, text: string, description: string)}
	{@const error = problem(key)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{key}">{text}</Label>
			{#if error}
				<span id="{id}-{key}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, description)}
	</div>
{/snippet}

{#snippet section(title: string, help: string, body: Snippet, error = '')}
	{@const headingId = `${id}-section-${title.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`}
	<section class="bg-card rounded-lg border" aria-labelledby={headingId}>
		<div class="flex items-center justify-between gap-2 border-b px-4 py-3">
			<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
				<h2 id={headingId} class="text-sm font-semibold">{title}</h2>
				{#if error}
					<span id="{headingId}-error" class="text-destructive text-xs">({error})</span>
				{/if}
			</div>
			{@render hint(title, help)}
		</div>
		<div class="p-4">{@render body()}</div>
	</section>
{/snippet}

{#snippet switchRow(sw: DHCPSwitch)}
	{#if draft}
		{@const checked = draft.switches.includes(sw.key)}
		{@const blocked = canModify ? blockedReason(sw, checked) : ''}
		{@const addresses = sw.subnets.map((subnet) => subnet.cidr).join(', ')}
		<li class="flex min-h-12 min-w-0 items-center gap-3 px-3 py-2">
			{#if blocked}
				<Tooltip.Root delayDuration={500}>
					<Tooltip.Trigger
						type="button"
						role="checkbox"
						aria-checked={checked}
						aria-disabled="true"
						class="focus-visible:ring-ring flex size-4 shrink-0 cursor-help items-center justify-center self-center rounded-lg border opacity-50 shadow-xs focus-visible:ring-2 focus-visible:outline-none {checked
							? 'bg-primary text-primary-foreground border-primary'
							: 'border-input dark:bg-input/30'}"
					>
						{#if checked}<span class="icon-[lucide--check] size-3.5" aria-hidden="true"></span>{/if}
						<span class="sr-only">{sw.name}: {blocked}</span>
					</Tooltip.Trigger>
					<Tooltip.Content side="top" align="start" sideOffset={6} class="max-w-64 text-left">
						{blocked}
					</Tooltip.Content>
				</Tooltip.Root>
			{:else}
				<Checkbox
					id="{id}-switch-{sw.key}"
					{checked}
					disabled={locked}
					class="self-center"
					onCheckedChange={(value) => toggle(sw.key, value === true)}
				/>
			{/if}
			<label for={blocked ? undefined : `${id}-switch-${sw.key}`} class="grid min-w-0 flex-1">
				<span class="flex min-w-0 items-baseline gap-2">
					<span class="truncate font-medium {blocked ? 'text-muted-foreground' : ''}"
						>{sw.name}</span
					>
					<span class="text-muted-foreground truncate font-mono text-xs">{sw.iface || '—'}</span>
				</span>
				<span class="text-muted-foreground truncate font-mono text-xs">
					{sw.layer2 ? 'Layer 2 only' : addresses || 'No address'}
				</span>
			</label>
		</li>
	{/if}
{/snippet}

{#snippet switchFields()}
	{#if list.length}
		<ul
			id="{id}-switches"
			class="divide-y rounded-md border"
			aria-describedby={problem('switches') ? `${id}-section-switches-error` : undefined}
		>
			{#each list as sw (sw.key)}
				{@render switchRow(sw)}
			{/each}
		</ul>
	{:else}
		<p class="text-muted-foreground text-sm">There are no switches on this node.</p>
	{/if}
{/snippet}

{#snippet dnsFields()}
	{#if draft}
		<div class="grid gap-4 @xl:grid-cols-2">
			<div class="min-w-0 space-y-2">
				{@render label(
					'domain',
					'Local Domain',
					'The domain this node adds to client names, so a client called printer also answers as printer.lan. Leave empty for none.'
				)}
				<Input
					id="{id}-domain"
					bind:value={draft.domain}
					placeholder="None"
					autocomplete="off"
					spellcheck={false}
					disabled={locked}
					onblur={() => (touched.domain = true)}
					aria-invalid={problem('domain') ? true : undefined}
					aria-describedby={problem('domain') ? `${id}-domain-error` : undefined}
				/>
			</div>
			<div class="min-w-0 @xl:pt-7">
				<div
					class="border-input dark:bg-input/30 flex min-h-9 min-w-0 items-center justify-between gap-2 rounded-md border px-3 py-1.5 shadow-xs"
				>
					<div class="flex min-w-0 items-center gap-2">
						<Checkbox id="{id}-expandHosts" bind:checked={draft.expandHosts} disabled={locked} />
						<Label for="{id}-expandHosts">Expand Hosts</Label>
					</div>
					{@render hint(
						'Expand Hosts',
						'Also answers names from this node’s /etc/hosts with the local domain added.'
					)}
				</div>
			</div>
			<div class="min-w-0 space-y-2 @xl:col-span-2">
				{@render label(
					'dnsServers',
					'Upstream DNS Servers',
					'Where this node forwards lookups it can’t answer itself. Clients use this node as their DNS server. With none, it uses the servers in /etc/resolv.conf.'
				)}
				<ValuesInput
					id="{id}-dnsServers"
					value={draft.dnsServers}
					label="Upstream DNS servers"
					placeholder="1.1.1.1"
					problem={dnsServerProblem}
					disabled={locked}
					invalid={Boolean(problem('dnsServers'))}
					describedBy={problem('dnsServers') ? `${id}-dnsServers-error` : undefined}
					onChange={(next) => {
						if (draft) draft.dnsServers = next;
					}}
				/>
			</div>
		</div>
	{/if}
{/snippet}

<svelte:head><title>DHCP Settings · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">DHCP & DNS</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Settings</Breadcrumb.Page>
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
			onclick={refresh}
			aria-label="Refresh settings"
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
					? 'Settings could not be refreshed. Showing the last saved values.'
					: 'Settings could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if draft}
		<form class="space-y-4" onsubmit={submit} novalidate>
			{@render section(
				'Switches',
				'This node answers DHCP and DNS only on the switches turned on here. A switch needs to be on before it can have a range.',
				switchFields,
				problem('switches')
			)}
			{@render section('DNS', 'How this node answers DNS for its DHCP clients.', dnsFields)}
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
									{serviceOn
										? 'Saving restarts dnsmasq, which briefly interrupts DHCP and DNS.'
										: 'The DHCP server is off, so saving only stores the settings.'}
								</span>
							</p>
						{:else}
							<p class="text-muted-foreground">
								{serviceOn
									? 'Saving restarts dnsmasq.'
									: 'The DHCP server is off, so saving only stores the settings.'}
							</p>
						{/if}
					</div>
					<div class="flex items-center gap-2">
						<Button
							type="button"
							variant="outline"
							class="dark:bg-background dark:hover:bg-muted h-9"
							disabled={saving || !dirty}
							onclick={reset}
						>
							Reset
						</Button>
						<Button
							type="submit"
							class="h-9 gap-2"
							disabled={saving || !dirty || (attempted && !valid)}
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
					You can view these settings but not change them.
				</p>
			{/if}
		</form>
	{/if}
</div>
