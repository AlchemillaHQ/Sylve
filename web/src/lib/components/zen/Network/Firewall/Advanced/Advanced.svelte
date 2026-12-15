<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		getFirewallAdvancedPending,
		getFirewallAdvancedSettings,
		updateFirewallAdvancedSettings,
		type FirewallAdvancedRequest
	} from '$lib/api/network/firewall';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import {
		FirewallAdvancedPendingSchema,
		type FirewallAdvancedPending,
		type FirewallAdvancedSettings
	} from '$lib/types/network/firewall';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { watch } from 'runed';
	import { onDestroy, tick } from 'svelte';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { nodeResource } from '../../DHCP/resources.svelte';
	import ResetConnections from '../ResetConnections.svelte';
	import { validationDetail } from '../rules';
	import {
		draftFrom,
		isSettings,
		problems,
		request,
		requestError,
		SECTIONS,
		sectionError,
		type AdvancedData,
		type Draft,
		type SectionKey
	} from './advanced';
	import Keep from './Keep.svelte';
	import Preview from './Preview.svelte';

	let { data }: { data: AdvancedData } = $props();

	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	let initialFailure = $state(!isSettings(initial.settings));

	const settings = nodeResource<FirewallAdvancedSettings | null>({
		hostname,
		lifetime: lifetime.signal,
		load: async (options) => {
			const result = await getFirewallAdvancedSettings(options);
			if (isSettings(result)) initialFailure = false;
			return result;
		},
		valid: isSettings,
		initial: initial.settings,
		fallback: null,
		fresh: initial.fresh.settings
	});

	const initialDraft = settings.current ? draftFrom(settings.current) : null;
	let saved = $state<Draft | null>(initialDraft);
	let draft = $state<Draft | null>(initialDraft ? { ...initialDraft } : null);
	let active = $state<SectionKey>('preRules');
	let saving = $state(false);
	let saveError = $state('');
	let detail = $state('');
	let serverErrors = $state<
		Partial<Record<SectionKey, { message: string; value: string; line: number; detail: string }>>
	>({});
	let pending = $state.raw<FirewallAdvancedPending | null>(
		isAPIResponse(initial.pending) ? null : initial.pending
	);
	let preview = $state.raw<{ edits: FirewallAdvancedRequest | null } | null>(null);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('firewall'));
	let failed = $derived(initialFailure || Boolean(settings.error));
	let issues = $derived(draft ? problems(draft) : {});
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let dirty = $derived(SECTIONS.some(({ key }) => changed(key)));
	let current = $derived(SECTIONS.find((section) => section.key === active) ?? SECTIONS[0]);
	let value = $derived(draft?.[active] ?? '');
	let count = $derived(value.split('\n').length);
	let error = $derived(problem(active));
	let marked = $derived(serverError(active)?.line ?? 0);
	let pfDetail = $derived(serverError(active)?.detail ?? '');

	onDestroy(() => lifetime.abort());

	watch(
		() => settings.current,
		(next) => {
			if (!next) return;
			const text = draftFrom(next);
			if (!draft || !dirty) draft = text;
			saved = text;
		},
		{ lazy: true }
	);

	function serverError(key: SectionKey) {
		const server = serverErrors[key];
		return server && draft && server.value === draft[key].trim() ? server : null;
	}

	function problem(key: SectionKey): string {
		return serverError(key)?.message ?? issues[key] ?? '';
	}

	function changed(key: SectionKey): boolean {
		return Boolean(draft && saved && draft[key].trim() !== saved[key].trim());
	}

	async function markSection(response: APIResponse) {
		const found = sectionError(response);
		if (!found || !draft) return false;
		serverErrors[found.key] = {
			message: found.message,
			value: draft[found.key].trim(),
			line: found.line,
			detail: validationDetail(response)
		};
		active = found.key;
		await tick();
		document.getElementById(`${id}-editor`)?.focus();
		return true;
	}

	function refresh() {
		if (!settings.loading) void settings.refetch();
		void getFirewallAdvancedPending({ hostname, signal: lifetime.signal })
			.then((result) => {
				if (!lifetime.signal.aborted && !isAPIResponse(result)) pending = result;
			})
			.catch(() => null);
	}

	function reset() {
		if (saving || !saved) return;
		draft = { ...saved };
		saveError = '';
		detail = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !canModify || !draft || !valid || !dirty) return;
		void save(draft);
	}

	async function save(text: Draft) {
		saving = true;
		saveError = '';
		detail = '';
		const fallback = 'The Advanced settings couldn’t be saved.';
		try {
			const response = await updateFirewallAdvancedSettings(request(text, true), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				serverErrors = {};
				const held = FirewallAdvancedPendingSchema.safeParse(response.data);
				if (held.success) {
					pending = held.data;
				} else {
					toast.success(
						serviceOn
							? 'Advanced settings saved'
							: 'Advanced settings saved; they apply when the firewall is on',
						{ position: 'bottom-center' }
					);
				}
				await settings.refetch();
				return;
			}
			if (!(await markSection(response))) {
				saveError = requestError(response, fallback);
				detail = validationDetail(response);
			}
		} catch (failure) {
			if (lifetime.signal.aborted || isRequestCancellation(failure)) return;
			saveError = fallback;
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	async function settled(outcome: 'kept' | 'reverted' | 'expired') {
		const edits = draft ? { ...draft } : null;
		pending = null;
		if (outcome === 'kept') {
			toast.success('Changes kept', { position: 'bottom-center' });
		} else {
			toast.warning(
				outcome === 'reverted' ? 'Changes undone' : 'They weren’t kept, so they were undone',
				{ position: 'bottom-center' }
			);
		}
		await settings.refetch();
		if (outcome !== 'kept' && edits && !lifetime.signal.aborted) draft = edits;
	}
</script>

{#snippet mark(key: SectionKey)}
	{#if problem(key)}
		<span class="bg-destructive size-1.5 shrink-0 rounded-full" aria-hidden="true"></span>
		<span class="sr-only">, has a problem</span>
	{:else if changed(key)}
		<span class="bg-zen-highlight-foreground size-1.5 shrink-0 rounded-full" aria-hidden="true"
		></span>
		<span class="sr-only">, changed</span>
	{/if}
{/snippet}

<svelte:head><title>Advanced Firewall · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">Firewall</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Advanced</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify && serviceOn}
				<ResetConnections {hostname} />
			{/if}
			<Button
				variant="outline"
				class="h-9 gap-2"
				disabled={!draft || saving}
				onclick={() => (preview = { edits: canModify && draft && dirty ? request(draft) : null })}
			>
				<span class="icon-[lucide--file-code] size-4" aria-hidden="true"></span>Preview
			</Button>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={settings.loading}
				onclick={refresh}
				aria-label="Refresh Advanced settings"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={settings.loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if !serviceOn}
		<ServiceNotice
			message="The firewall is off, so this text is checked when you save but not applied."
		/>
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
					? 'Advanced settings could not be refreshed. Showing the last saved text.'
					: 'Advanced settings could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={settings.loading} onclick={refresh}>
				Try Again
			</Button>
		</div>
	{/if}
	{#if draft}
		<form class="space-y-4" onsubmit={submit} novalidate>
			<Tabs.Root
				value={active}
				onValueChange={(next) => (active = next as SectionKey)}
				class="hidden gap-0 sm:flex"
			>
				<Tabs.List
					class="h-auto max-w-full overflow-x-auto p-1"
					aria-label="Sections, in pf.conf order"
				>
					{#each SECTIONS as section (section.key)}
						<Tabs.Trigger
							value={section.key}
							class="h-8 flex-none gap-1.5 px-3 {problem(section.key) ? 'text-destructive' : ''}"
						>
							<span class="{section.icon} size-4" aria-hidden="true"></span>
							{section.label}{@render mark(section.key)}
						</Tabs.Trigger>
					{/each}
				</Tabs.List>
			</Tabs.Root>
			<Select.Root
				type="single"
				value={active}
				onValueChange={(next) => (active = next as SectionKey)}
			>
				<Select.Trigger
					class="bg-background dark:hover:bg-input/30 w-full sm:hidden"
					aria-label="Section"
				>
					<span class="flex min-w-0 items-center gap-2">
						<span class="{current.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
						></span>
						<span class="truncate">{current.label}</span>{@render mark(current.key)}
					</span>
				</Select.Trigger>
				<Select.Content class="max-h-80">
					{#each SECTIONS as section (section.key)}
						<Select.Item value={section.key} label={section.label}>
							<span class="flex min-w-0 items-center gap-2">
								<span
									class="{section.icon} text-muted-foreground size-4 shrink-0"
									aria-hidden="true"
								></span>
								<span class="truncate">{section.label}</span>{@render mark(section.key)}
							</span>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
			<section
				class="bg-card rounded-lg border {error ? 'border-destructive/60' : ''}"
				aria-labelledby="{id}-label"
			>
				<div class="flex min-h-12 items-center justify-between gap-3 px-3 py-2">
					<div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
						<label
							id="{id}-label"
							for="{id}-editor"
							class="flex items-center gap-2 self-center text-sm font-medium"
						>
							<span class="{current.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
							></span>
							{current.label}
						</label>
						{#if error}
							<span id="{id}-error" class="text-destructive text-xs">({error})</span>
						{/if}
					</div>
					<div class="flex shrink-0 items-center gap-1">
						<span class="text-muted-foreground text-xs tabular-nums">
							{value.trim() ? (count === 1 ? '1 line' : `${count} lines`) : 'Empty'}
						</span>
						<span id="{id}-help" class="sr-only">{current.help}</span>
						<Tooltip.Root delayDuration={150}>
							<Tooltip.Trigger
								type="button"
								aria-label="Help for {current.label}"
								aria-describedby="{id}-help"
								class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-6 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
							>
								<span class="icon-[lucide--circle-help] size-4" aria-hidden="true"></span>
							</Tooltip.Trigger>
							<Tooltip.Content
								side="top"
								align="end"
								sideOffset={6}
								class="max-w-80 text-left leading-5"
							>
								{current.help}
							</Tooltip.Content>
						</Tooltip.Root>
					</div>
				</div>
				<div
					class="focus-within:ring-ring/50 flex rounded-b-lg border-t font-mono text-xs leading-5 focus-within:ring-2"
				>
					<div
						class="text-muted-foreground bg-muted/30 shrink-0 rounded-bl-lg border-r px-2 py-2 text-right tabular-nums select-none"
						aria-hidden="true"
					>
						{#each { length: count } as _, index (index)}
							<div class={index + 1 === marked ? 'text-destructive font-semibold' : ''}>
								{index + 1}
							</div>
						{/each}
					</div>
					<textarea
						id="{id}-editor"
						class="placeholder:text-muted-foreground min-w-0 flex-1 resize-none overflow-x-auto bg-transparent px-3 py-2 whitespace-pre outline-none"
						rows={Math.max(16, count + 1)}
						wrap="off"
						spellcheck={false}
						autocomplete="off"
						placeholder="One PF statement per line"
						readonly={!canModify || saving}
						{value}
						oninput={(event) => {
							if (draft) draft[active] = event.currentTarget.value;
						}}
						aria-invalid={error ? true : undefined}
						aria-describedby={error ? `${id}-error ${id}-help` : `${id}-help`}
					></textarea>
				</div>
				{#if pfDetail}
					<pre
						class="bg-muted/40 text-muted-foreground max-h-32 overflow-auto rounded-b-lg border-t px-3 py-2 font-mono text-xs break-words whitespace-pre-wrap">{pfDetail}</pre>
				{/if}
			</section>
			{#if canModify}
				{@const attention = dirty || saving || Boolean(saveError)}
				<div
					class="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 {attention
						? 'bg-zen-highlight border-zen-highlight-foreground/40 sticky bottom-4 z-10 shadow-lg'
						: 'bg-card'}"
				>
					<div class="min-w-0 flex-1 text-sm">
						{#if saveError}
							<div class="space-y-2" role="alert">
								<p class="text-destructive break-words">{saveError}</p>
								{#if detail}
									<pre
										class="bg-background max-h-32 overflow-auto rounded-md border p-2 font-mono text-xs break-words whitespace-pre-wrap">{detail}</pre>
								{/if}
							</div>
						{:else if attention}
							<p class="flex items-center gap-2">
								<span
									class="icon-[lucide--circle-dot] text-zen-highlight-foreground size-4 shrink-0"
									aria-hidden="true"
								></span>
								<span>
									<span class="font-medium">Unsaved changes.</span>
									{serviceOn
										? 'Saving applies them at once, and you get a minute to keep them.'
										: 'The firewall is off, so saving checks and stores them.'}
								</span>
							</p>
						{:else}
							<p class="text-muted-foreground">
								{serviceOn
									? 'Saving applies the text at once, and you get a minute to keep it.'
									: 'The firewall is off, so saving checks and stores the text.'}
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
						<Button type="submit" class="h-9 gap-2" disabled={saving || !dirty || !valid}>
							{#if saving}
								<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
								></span>
							{/if}
							{saving ? 'Saving…' : 'Save Changes'}
						</Button>
					</div>
				</div>
			{:else}
				<p class="text-muted-foreground text-sm">You can view this text but not change it.</p>
			{/if}
		</form>
	{/if}
</div>

{#if preview}
	<Preview
		{hostname}
		edits={preview.edits}
		onSectionError={(response) => void markSection(response)}
		onClose={() => (preview = null)}
	/>
{/if}

{#if pending && canModify}
	<Keep {hostname} {pending} onDone={(outcome) => void settled(outcome)} />
{/if}
