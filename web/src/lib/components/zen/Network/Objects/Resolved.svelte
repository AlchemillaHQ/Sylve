<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNetworkObjectResolved } from '$lib/api/network/object';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		addresses,
		isDynamic,
		objectValues,
		refreshState,
		requestError,
		typeChoice
	} from './objects';

	let {
		hostname,
		object,
		onClose
	}: {
		hostname: string;
		object: NetworkObject;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const target = untrack(() => object);
	const dynamic = isDynamic(target.type);
	const sources = objectValues(target);
	const refreshed = refreshState(target, Date.now());

	let loading = $state(dynamic);
	let failed = $state('');
	let values = $state<string[]>(dynamic ? [] : sources);
	let total = $state(dynamic ? 0 : sources.length);
	let query = $state('');
	let needle = $derived(query.trim().toLowerCase());
	let column = $derived(Math.max(4, ...values.map((value) => value.length)));
	let shown = $derived(
		needle ? values.filter((value) => value.toLowerCase().includes(needle)) : values
	);
	let summary = $derived(
		needle
			? `${shown.length.toLocaleString()} of ${values.length.toLocaleString()} match`
			: values.length < total
				? `Showing the first ${values.length.toLocaleString()} of ${total.toLocaleString()}`
				: counted(total)
	);

	function counted(count: number): string {
		return dynamic
			? addresses(count)
			: `${count.toLocaleString()} ${count === 1 ? 'value' : 'values'}`;
	}

	async function load() {
		loading = true;
		failed = '';
		try {
			const result = await getNetworkObjectResolved(target.id, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				failed = requestError(result, 'The addresses couldn’t be loaded.');
				return;
			}
			values = result.values;
			total = result.total;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failed = 'The addresses couldn’t be loaded.';
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	async function copy() {
		try {
			await navigator.clipboard.writeText(values.join('\n'));
			toast.success(`Copied ${counted(values.length)}`, { position: 'bottom-center' });
		} catch {
			toast.error('They couldn’t be copied.', { position: 'bottom-center' });
		}
	}

	onMount(() => {
		if (dynamic) void load();
	});
	onDestroy(() => lifetime.abort());
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
		aria-busy={loading}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="{typeChoice(target.type).icon} text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">
						{dynamic ? 'Addresses' : 'Values'} — {target.name}
					</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					{dynamic
						? `The addresses ${target.name} currently resolves to.`
						: `The values of ${target.name}.`}
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<div class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
			{#if dynamic}
				<dl class="grid shrink-0 grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm">
					<dt class="text-muted-foreground">{target.type === 'List' ? 'URLs' : 'Names'}</dt>
					<dd class="grid grid-cols-[minmax(0,1fr)]">
						{#each sources.slice(0, 3) as source (source)}
							<span class="truncate font-mono text-xs leading-5" title={source}>{source}</span>
						{/each}
						{#if sources.length > 3}
							<span class="text-muted-foreground text-xs">+{sources.length - 3} more</span>
						{/if}
					</dd>
					{#if refreshed}
						<dt class="text-muted-foreground">Refreshed</dt>
						<dd class="flex min-w-0 items-start gap-2">
							<span
								class="mt-1.5 size-2 shrink-0 rounded-full {refreshed.tone === 'good'
									? 'bg-emerald-500'
									: refreshed.tone === 'warning'
										? 'bg-amber-500'
										: 'bg-muted-foreground/50'}"
								aria-hidden="true"
							></span>
							<span class="min-w-0 text-pretty break-words">
								{refreshed.tone === 'good' ? refreshed.label : refreshed.detail}
							</span>
						</dd>
					{/if}
				</dl>
			{/if}
			<div class="flex shrink-0 items-center gap-2">
				<div class="relative min-w-0 flex-1">
					<span
						class="icon-[lucide--search] text-muted-foreground pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2"
						aria-hidden="true"
					></span>
					<Input
						id="{id}-filter"
						bind:value={query}
						class="h-9 pl-9"
						placeholder={dynamic ? 'Filter Addresses' : 'Filter Values'}
						aria-label={dynamic ? 'Filter addresses' : 'Filter values'}
						autocomplete="off"
						spellcheck={false}
						disabled={loading || Boolean(failed) || values.length === 0}
					/>
				</div>
				<Button
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					aria-label="Copy {dynamic ? 'addresses' : 'values'}"
					disabled={loading || values.length === 0}
					onclick={copy}
				>
					<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
				</Button>
			</div>
			<div
				class="border-input dark:bg-input/30 shrink-0 overflow-hidden rounded-md border bg-transparent shadow-xs"
			>
				{#if loading}
					<div
						class="text-muted-foreground flex min-h-24 items-center justify-center gap-2 p-4 text-sm"
						role="status"
					>
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Loading addresses…
					</div>
				{:else if failed}
					<div
						class="flex min-h-24 flex-col items-center justify-center gap-3 p-4 text-center text-sm"
						role="alert"
					>
						<p class="text-destructive">{failed}</p>
						<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
					</div>
				{:else if values.length === 0}
					<p class="text-muted-foreground flex min-h-24 items-center justify-center p-4 text-sm">
						It doesn’t resolve to any addresses yet.
					</p>
				{:else if shown.length === 0}
					<p class="text-muted-foreground flex min-h-24 items-center justify-center p-4 text-sm">
						Nothing matches “{query.trim()}”.
					</p>
				{:else}
					<ScrollArea
						fade
						scrollbarYClasses="hidden"
						viewportProps={{
							class: 'max-h-72',
							role: 'region',
							'aria-label': dynamic ? 'Addresses' : 'Values',
							tabindex: 0
						}}
					>
						<ul
							class="grid gap-1.5 px-2 py-1.5 font-mono text-xs"
							style:grid-template-columns="repeat(auto-fill, minmax(min(100%, calc({column}ch +
							0.875rem)), 1fr))"
						>
							{#each shown as value (value)}
								<li
									class="bg-muted min-w-0 truncate rounded border px-1.5 py-0.5 leading-5"
									title={value}
								>
									{value}
								</li>
							{/each}
						</ul>
					</ScrollArea>
				{/if}
			</div>
			{#if !loading && !failed && values.length > 0}
				<p class="text-muted-foreground shrink-0 text-xs" role="status">{summary}</p>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
