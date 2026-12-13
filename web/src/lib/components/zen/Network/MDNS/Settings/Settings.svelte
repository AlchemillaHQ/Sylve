<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getMdnsSettings, setMdnsSettings } from '$lib/api/network/mdns';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { Iface } from '$lib/types/network/iface';
	import type { MdnsSettings } from '$lib/types/network/mdns';
	import { isSwitchList } from '$lib/types/network/switch';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { errorCode } from '../../../Shares/shared';
	import Interfaces from '../Interfaces.svelte';
	import {
		hostnameIssue,
		interfaceChoices,
		requestError,
		SETTINGS_ERRORS,
		splitInterfaces,
		type MdnsData,
		type SettingsField
	} from '../mdns';
	import Status from '../Status.svelte';
	import { typing } from '../../../typing.svelte';

	type Draft = { hostname: string; interfaces: string[] };

	let { data }: { data: MdnsData } = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const interfaces: Iface[] = Array.isArray(initial.interfaces) ? initial.interfaces : [];
	const switches = isSwitchList(initial.switches) ? initial.switches : null;

	const draftOf = (value: MdnsSettings): Draft => ({
		hostname: value.hostname,
		interfaces: splitInterfaces(value.interfaces)
	});
	const request = (value: Draft) => ({
		hostname: value.hostname.trim(),
		interfaces: value.interfaces.join(',')
	});

	const first = isAPIResponse(initial.settings) ? null : initial.settings;

	let settings = $state.raw<MdnsSettings | null>(first);
	let failed = $state(!first);
	let saved = $state<Draft | null>(first ? draftOf(first) : null);
	let draft = $state<Draft | null>(first ? draftOf(first) : null);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let loading = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<SettingsField, { message: string; value: string }>>>({});
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('mdns'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let locked = $derived(saving || !canModify);
	let choices = $derived(
		interfaceChoices(interfaces, switches, settings ? splitInterfaces(settings.interfaces) : [])
	);
	let issue = $derived(draft ? hostnameIssue(draft.hostname) : '');
	let dirty = $derived(
		draft !== null &&
			saved !== null &&
			JSON.stringify(request(draft)) !== JSON.stringify(request(saved))
	);

	function fieldValue(field: SettingsField): string {
		if (!draft) return '';
		return field === 'hostname' ? draft.hostname.trim() : draft.interfaces.join(',');
	}

	function problem(field: SettingsField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === fieldValue(field)) return rejected.message;
		if (field !== 'hostname') return '';
		return !typing(`${id}-hostname`) && (attempted || touched) ? issue : '';
	}

	watch(
		() => settings,
		(current) => {
			if (!current) return;
			const next = draftOf(current);
			if (!draft || !dirty) draft = next;
			saved = next;
		},
		{ lazy: true }
	);

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const next = await asResult(getMdnsSettings({ hostname, signal: lifetime.signal }));
			if (lifetime.signal.aborted) return;
			failed = isAPIResponse(next);
			if (!isAPIResponse(next)) settings = next;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failed = true;
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible && !saving && serviceOn) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle && !saving && serviceOn) void load();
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
		touched = false;
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (locked || !draft || issue || !dirty) return;
		void save();
	}

	async function save() {
		if (!draft) return;
		saving = true;
		saveError = '';
		const value = $state.snapshot(draft);
		try {
			const response = await setMdnsSettings(request(value), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				saved = structuredClone(value);
				touched = false;
				attempted = false;
				serverErrors = {};
				toast.success('mDNS settings saved', { position: 'bottom-center' });
				void load();
				return;
			}
			const detail = SETTINGS_ERRORS[errorCode(response)];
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

<svelte:head><title>mDNS Settings · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">mDNS</span>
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
			disabled={loading || !serviceOn}
			onclick={() => void load()}
			aria-label="Refresh settings"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</header>

	{#if !serviceOn}
		<ServiceNotice message="mDNS is off on this node." />
	{:else}
		{#if settings}
			<Status {settings} />
		{/if}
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
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
					>Try Again</Button
				>
			</div>
		{/if}
		{#if draft}
			<form class="space-y-4" onsubmit={submit} novalidate>
				{#if settings}
					<section class="bg-card rounded-lg border" aria-labelledby="{id}-advertising">
						<div class="flex items-center justify-between gap-2 border-b px-4 py-3">
							<h2 id="{id}-advertising" class="text-sm font-semibold">Advertising</h2>
							{@render hint('Advertising', 'How this node appears to other devices over mDNS.')}
						</div>
						<div class="p-4">
							<div class="grid gap-4 @xl:grid-cols-2">
								<div class="min-w-0 space-y-2">
									{@render label(
										'hostname',
										'Hostname',
										'The name other devices use to reach this node. mDNS names always end in .local, so only the part before it can change. Leave it empty to use the system hostname. Samba shares are advertised under this name too.'
									)}
									<div class="flex min-w-0">
										<Input
											id="{id}-hostname"
											bind:value={draft.hostname}
											placeholder={settings.systemHostname
												? `System Hostname (${settings.systemHostname})`
												: 'System Hostname'}
											class="min-w-0 rounded-r-none font-mono"
											autocomplete="off"
											spellcheck={false}
											disabled={locked}
											onblur={() => (touched = true)}
											aria-invalid={problem('hostname') ? true : undefined}
											aria-describedby={problem('hostname')
												? `${id}-hostname-error`
												: `${id}-suffix`}
										/>
										<span
											id="{id}-suffix"
											class="bg-muted text-muted-foreground border-input flex shrink-0 items-center rounded-r-md border border-l-0 px-3 font-mono text-sm"
											>.local</span
										>
									</div>
								</div>
								<div class="min-w-0 space-y-2">
									{@render label(
										'interfaces',
										'Interfaces',
										'mDNS answers only on these interfaces. Leave it empty to answer on every interface except WireGuard tunnels. A record can pick its own interfaces instead.'
									)}
									<Interfaces
										id="{id}-interfaces"
										{choices}
										selected={draft.interfaces}
										placeholder="Every Interface Except WireGuard"
										disabled={locked}
										invalid={Boolean(problem('interfaces'))}
										describedBy={problem('interfaces') ? `${id}-interfaces-error` : undefined}
										onChange={(next) => {
											if (draft) draft.interfaces = next;
										}}
									/>
								</div>
							</div>
						</div>
					</section>
				{/if}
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
										Saving restarts advertising, so devices may lose this node for a moment.
									</span>
								</p>
							{:else}
								<p class="text-muted-foreground">Saving restarts advertising.</p>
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
								disabled={saving || !dirty || (attempted && Boolean(issue))}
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
	{/if}
</div>
