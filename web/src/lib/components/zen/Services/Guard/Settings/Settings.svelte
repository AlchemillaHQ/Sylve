<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getGuardProtections, getGuardSettings } from '$lib/api/services/guard';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { GuardProtection, GuardSettings } from '$lib/types/services/guard';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import type { GuardData } from '../guard';
	import Status from '../Status.svelte';
	import Addresses from './Addresses.svelte';
	import Protection from './Protection.svelte';

	let { data }: { data: GuardData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

	let settings = $state.raw<GuardSettings | null>(
		isAPIResponse(initial.settings) ? null : initial.settings
	);
	let protections = $state.raw<GuardProtection[]>(
		Array.isArray(initial.protections) ? initial.protections : []
	);
	let failed = $state(isAPIResponse(initial.settings) || !Array.isArray(initial.protections));
	let loading = $state(false);
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('guard'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let loaded = $derived(settings !== null || protections.length > 0);

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const options = { hostname, signal: lifetime.signal };
			const [nextSettings, nextProtections] = await Promise.all([
				asResult(getGuardSettings(options)),
				asResult(getGuardProtections(options))
			]);
			if (lifetime.signal.aborted) return;
			failed = isAPIResponse(nextSettings) || !Array.isArray(nextProtections);
			if (!isAPIResponse(nextSettings)) settings = nextSettings;
			if (Array.isArray(nextProtections)) protections = nextProtections;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failed = true;
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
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
</script>

<svelte:head><title>Guard Settings · {hostname}</title></svelte:head>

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
						<span class="text-lg font-medium tracking-tight sm:text-xl">Guard</span>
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
		<ServiceNotice message="Guard is off on this node." />
	{:else}
		{#if settings}
			<Status {settings} {protections} />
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
					{loaded
						? 'Settings could not be refreshed. Showing the last saved values.'
						: 'Settings could not be loaded. Please try again.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}
					>Try Again</Button
				>
			</div>
		{/if}
		<div class="space-y-4">
			{#each protections as protection (protection.name)}
				<Protection {hostname} {protection} {canModify} onSaved={() => void load()} />
			{/each}
			{#if settings}
				<Addresses {hostname} {settings} {canModify} onSaved={() => void load()} />
			{/if}
			{#if loaded && !canModify}
				<p class="text-muted-foreground text-sm">
					You can view these settings but not change them.
				</p>
			{/if}
		</div>
	{/if}
</div>
