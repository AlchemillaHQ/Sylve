<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { CatalogApp } from '$lib/types/container/catalog';
	import AppIcon from './AppIcon.svelte';

	let {
		id,
		hostname,
		apps,
		failure,
		opening,
		query = $bindable(''),
		category = $bindable(''),
		disabled = false,
		onPick,
		onCustom,
		onRetry
	}: {
		id: string;
		hostname: string;
		apps: CatalogApp[] | null;
		failure: string;
		opening: string;
		query?: string;
		category?: string;
		disabled?: boolean;
		onPick: (app: CatalogApp) => void;
		onCustom: () => void;
		onRetry: () => void;
	} = $props();

	const ALL = '__all';

	let categories = $derived([...new Set((apps ?? []).map((app) => app.category))].sort());
	let shown = $derived(
		(apps ?? []).filter(
			(app) =>
				(!category || app.category === category) &&
				`${app.name} ${app.description} ${app.category}`
					.toLowerCase()
					.includes(query.trim().toLowerCase())
		)
	);
	let custom = $derived(
		apps !== null &&
			!category &&
			(!query.trim() || 'custom image'.includes(query.trim().toLowerCase()))
	);

	const key = (app: CatalogApp) => `${app.source}/${app.id}`;
</script>

{#snippet chip(text: string, title: string)}
	<span
		class="text-muted-foreground bg-muted shrink-0 rounded px-1.5 py-0.5 text-[11px] leading-none font-medium"
		{title}>{text}</span
	>
{/snippet}

<div class="space-y-3">
	<div class="flex flex-col gap-2 sm:flex-row">
		<div class="relative min-w-0 flex-1">
			<span
				class="icon-[lucide--search] text-muted-foreground pointer-events-none absolute top-2.5 left-3 size-4"
				aria-hidden="true"
			></span>
			<Input
				id="{id}-search"
				type="search"
				class="pl-9"
				placeholder="Search apps…"
				aria-label="Search apps"
				value={query}
				oninput={(event) => (query = event.currentTarget.value)}
			/>
		</div>
		<Select.Root
			type="single"
			value={category || ALL}
			onValueChange={(value) => (category = value === ALL ? '' : value)}
		>
			<Select.Trigger
				class="bg-background h-9 w-full sm:w-52 dark:hover:bg-input/30"
				aria-label="Category"
			>
				{category || 'All Categories'}
			</Select.Trigger>
			<Select.Content class="z-60">
				<Select.Item value={ALL} label="All Categories">All Categories</Select.Item>
				{#each categories as name (name)}
					<Select.Item value={name} label={name}>{name}</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</div>

	{#if failure}
		<div
			class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2.5 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				The app catalog couldn’t be loaded ({failure}). You can still run any image.
			</p>
			<Button type="button" variant="outline" size="sm" onclick={onRetry}>Try Again</Button>
		</div>
	{/if}

	<ul class="grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-3" aria-label="Apps">
		{#if custom}
			<li>
				<button
					type="button"
					class="hover:border-foreground/30 hover:bg-muted/40 focus-visible:ring-ring flex h-full min-h-24 w-full items-start gap-3 rounded-lg border border-dashed p-3 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:opacity-60"
					{disabled}
					onclick={onCustom}
				>
					<span
						class="bg-zen-highlight text-zen-highlight-foreground flex size-10 shrink-0 items-center justify-center rounded-md"
						aria-hidden="true"
					>
						<span class="icon-[lucide--package-plus] size-5"></span>
					</span>
					<span class="grid min-w-0 gap-1">
						<span class="truncate font-medium">Custom Image</span>
						<span class="text-muted-foreground line-clamp-2 text-sm">
							Run any image from a registry and set it up yourself.
						</span>
					</span>
				</button>
			</li>
		{/if}
		{#each shown as app (key(app))}
			<li>
				<button
					type="button"
					class="hover:border-foreground/30 hover:bg-muted/40 focus-visible:ring-ring relative flex h-full min-h-24 w-full items-start gap-3 rounded-lg border p-3 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:opacity-60"
					disabled={disabled || Boolean(opening)}
					aria-busy={opening === key(app)}
					onclick={() => onPick(app)}
				>
					<AppIcon source={app.source} app={app.id} name={app.name} {hostname} />
					<span class="grid min-w-0 flex-1 gap-1">
						<span class="flex min-w-0 items-center gap-1.5">
							<span class="truncate font-medium">{app.name}</span>
							{#if app.os === 'linux'}
								{@render chip(
									'Linux',
									'Runs through FreeBSD’s Linux compatibility. Most apps work well; a few may not.'
								)}
							{/if}
							{#if app.stack}
								{@render chip('Stack', 'Runs as several containers')}
							{/if}
						</span>
						<span class="text-muted-foreground line-clamp-2 text-sm">{app.description}</span>
					</span>
					{#if opening === key(app)}
						<span
							class="bg-background/70 absolute inset-0 flex items-center justify-center rounded-lg"
						>
							<span class="icon-[lucide--loader-circle] size-5 animate-spin" aria-hidden="true"
							></span>
							<span class="sr-only">Loading {app.name}…</span>
						</span>
					{/if}
				</button>
			</li>
		{/each}
	</ul>

	{#if apps === null && !failure}
		<p
			class="text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm"
			role="status"
		>
			<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
			Loading apps…
		</p>
	{:else if apps && !shown.length && !custom}
		<p class="text-muted-foreground py-6 text-center text-sm">No apps match.</p>
	{/if}
	{#if apps?.length}
		<p class="text-muted-foreground text-xs">Apps come from the daemonless catalog.</p>
	{/if}
</div>
