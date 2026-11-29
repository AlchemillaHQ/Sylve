<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getISCSIConfig, getISCSISavedConfig, updateISCSIConfig } from '$lib/api/iscsi/config';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import {
		ISCSIConfigSchema,
		ISCSIConfigValidationSchema,
		type ISCSIConfig
	} from '$lib/types/iscsi/config';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		configProblem,
		configReason,
		rememberConfig,
		rememberedConfig,
		targetServiceState,
		type SettingsData
	} from './iscsi';

	let { data }: { data: SettingsData } = $props();

	const MAX_BYTES = 256 * 1024;
	const PLACEHOLDER = 'portal-group lab { listen 127.0.0.1:3261 }';
	const HELP =
		'Extra auth-group, portal-group, transport-group, lun, target and controller sections added to the targets Sylve manages. Names starting with pg- or ag-, and default, are reserved. It can hold secrets, so only people who can change this node see it.';
	const id = $props.id();
	// svelte-ignore state_referenced_locally
	const hostname = data.hostname;
	const lifetime = new AbortController();

	const remembered = rememberedConfig(hostname);
	let config = $state<ISCSIConfig | null>(remembered?.config ?? null);
	let saved = $state<string | null>(remembered?.text ?? null);
	let draft = $state(remembered?.text ?? '');
	let loading = $state(false);
	let loadFailed = $state(false);
	let checking = $state(false);
	let checkFailed = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverError = $state<{ message: string; value: string } | null>(null);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let bytes = $derived(new TextEncoder().encode(draft).length);
	let dirty = $derived(saved !== null && draft !== saved);
	let pending = $derived(dirty || saving || Boolean(saveError));
	let problem = $derived(
		serverError && serverError.value === draft
			? serverError.message
			: bytes > MAX_BYTES
				? 'Use at most 256 KiB'
				: draft.includes('\0')
					? 'Remove the null character'
					: ''
	);

	function applyText(text: string) {
		if (saved === null || !dirty) draft = text;
		saved = text;
		rememberConfig(hostname, { text });
	}

	async function loadText() {
		if (loading) return;
		loading = true;
		loadFailed = false;
		try {
			const result = await getISCSISavedConfig({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) loadFailed = true;
			else applyText(result.extraTargetConfig);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			loadFailed = true;
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	async function check() {
		if (checking) return;
		checking = true;
		checkFailed = false;
		try {
			const result = await getISCSIConfig({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				checkFailed = true;
				return;
			}
			config = result;
			applyText(result.extraTargetConfig);
			rememberConfig(hostname, { text: result.extraTargetConfig, config: result });
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			checkFailed = true;
		} finally {
			if (!lifetime.signal.aborted) checking = false;
		}
	}

	function load() {
		if (!canModify) return;
		void loadText();
		void check();
	}

	load();
	onDestroy(() => lifetime.abort());

	function reset() {
		if (saving || saved === null) return;
		draft = saved;
		saveError = '';
		serverError = null;
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !dirty || problem) return;
		saving = true;
		saveError = '';
		const value = draft;
		try {
			const response = await updateISCSIConfig(value, { hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				const parsed = ISCSIConfigSchema.safeParse(response.data);
				saved = value;
				serverError = null;
				if (parsed.success) config = parsed.data;
				rememberConfig(hostname, { text: value, config: parsed.success ? parsed.data : null });
				if (!parsed.success || parsed.data.applyStatus === 'pending') {
					toast.warning('Saved, but the iSCSI service couldn’t apply it yet.', {
						position: 'bottom-center'
					});
					void check();
				} else {
					toast.success('iSCSI settings saved', { position: 'bottom-center' });
				}
				return;
			}
			const detail = ISCSIConfigValidationSchema.safeParse(response.data);
			if (detail.success && detail.data.reasonCode) {
				serverError = {
					message: configProblem(detail.data.reasonCode, detail.data.lineNumber),
					value
				};
			} else {
				const reason =
					typeof response.message === 'string'
						? configReason(response.message.split(':')[0], '')
						: '';
				saveError = reason ? `${reason}.` : 'The settings couldn’t be saved.';
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The settings couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

<svelte:head><title>iSCSI Settings · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[carbon--block-storage-alt] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">iSCSI</span>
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
		{#if canModify}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading || checking}
				onclick={load}
				aria-label="Check the configuration again"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading || checking}
					aria-hidden="true"
				></span>
			</Button>
		{/if}
	</header>

	{#if !canModify}
		<p class="bg-card text-muted-foreground rounded-lg border px-4 py-3 text-sm">
			Changing iSCSI settings needs the Sys.Modify permission on this node.
		</p>
	{:else if loadFailed && saved === null}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">The iSCSI settings could not be loaded. Please try again.</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={load}>Try Again</Button>
		</div>
	{:else if saved === null}
		<p class="text-muted-foreground flex items-center gap-2 text-sm">
			<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
			Loading the saved configuration…
		</p>
	{:else}
		<form class="space-y-4" onsubmit={save} novalidate>
			<section class="bg-card rounded-lg border" aria-labelledby="{id}-status">
				<h2 id="{id}-status" class="border-b px-4 py-3 text-sm font-semibold">Target Service</h2>
				<div class="flex flex-wrap items-start gap-x-6 gap-y-2 p-4 text-sm" role="status">
					{#if config}
						{@const state = targetServiceState(config)}
						<span class="flex items-center gap-2 font-medium">
							<span class="size-2 shrink-0 rounded-full {state.tone}" aria-hidden="true"></span>
							{state.label}
						</span>
						<span class="text-muted-foreground min-w-0 flex-1 break-words">{state.detail}</span>
					{/if}
					{#if checking}
						<span class="text-muted-foreground flex items-center gap-2">
							<span class="icon-[lucide--loader-circle] size-3.5 animate-spin" aria-hidden="true"
							></span>
							{config ? 'Checking again…' : 'Checking the configuration…'}
						</span>
					{:else if checkFailed}
						<span class="text-muted-foreground">
							{config ? 'The status couldn’t be checked again.' : 'The status couldn’t be checked.'}
						</span>
					{/if}
				</div>
			</section>
			<section class="bg-card rounded-lg border" aria-labelledby="{id}-extra-heading">
				<h2 id="{id}-extra-heading" class="border-b px-4 py-3 text-sm font-semibold">
					Extra Target Configuration
				</h2>
				<div class="space-y-2 p-4">
					<div class="flex min-h-5 items-center justify-between gap-2">
						<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
							<Label for="{id}-extra">ctl.conf Sections</Label>
							{#if problem}
								<span id="{id}-extra-error" class="text-destructive text-xs">({problem})</span>
							{/if}
						</div>
						<div class="flex items-center gap-2">
							<span class="text-muted-foreground text-xs whitespace-nowrap">
								{formatBytesBinary(bytes)} of 256 KiB
							</span>
							<span id="{id}-extra-help" class="sr-only">{HELP}</span>
							<Tooltip.Root delayDuration={150}>
								<Tooltip.Trigger
									type="button"
									aria-label="Help for ctl.conf Sections"
									aria-describedby="{id}-extra-help"
									class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
								>
									<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
								</Tooltip.Trigger>
								<Tooltip.Content
									side="top"
									align="end"
									sideOffset={6}
									class="max-w-72 text-left leading-5"
								>
									{HELP}
								</Tooltip.Content>
							</Tooltip.Root>
						</div>
					</div>
					<Textarea
						id="{id}-extra"
						bind:value={draft}
						rows={16}
						disabled={saving}
						spellcheck={false}
						autocapitalize="off"
						placeholder={PLACEHOLDER}
						class="min-h-72 font-mono text-xs"
						aria-invalid={problem ? true : undefined}
						aria-describedby={problem ? `${id}-extra-error` : undefined}
					/>
				</div>
			</section>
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
							<span class="font-medium">Unsaved changes.</span>
						</p>
					{:else}
						<p class="text-muted-foreground">No unsaved changes.</p>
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
					<Button type="submit" class="h-9 gap-2" disabled={saving || !dirty || Boolean(problem)}>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
						{/if}
						{saving ? 'Saving…' : 'Save Changes'}
					</Button>
				</div>
			</div>
		</form>
	{/if}
</div>
