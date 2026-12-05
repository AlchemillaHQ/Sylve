<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		getRenderedConfigOnDisk,
		previewRenderedConfig,
		type FirewallAdvancedRequest
	} from '$lib/api/network/firewall';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import type { APIResponse } from '$lib/types/common';
	import type { RenderedConfig } from '$lib/types/network/firewall';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { validationDetail } from '../rules';
	import { requestError, SECTIONS, sectionError } from './advanced';

	type File = keyof RenderedConfig;

	let {
		hostname,
		edits,
		onSectionError,
		onClose
	}: {
		hostname: string;
		edits: FirewallAdvancedRequest | null;
		onSectionError: (response: APIResponse) => void;
		onClose: () => void;
	} = $props();

	const FILES: { value: File; label: string }[] = [
		{ value: 'pfConf', label: 'pf.conf' },
		{ value: 'natRules', label: 'NAT Rules' },
		{ value: 'trafficRules', label: 'Traffic Rules' },
		{ value: 'objectTables', label: 'Object Tables' }
	];

	const lifetime = new AbortController();
	const candidate = untrack(() => edits);
	let file = $state<File>('pfConf');
	let rendered = $state<RenderedConfig | null>(null);
	let failure = $state<{ message: string; detail: string } | null>(null);
	let loading = $state(true);
	let lines = $derived(
		(rendered?.[file] ?? '').split('\n').reduce<{ text: string; mine: boolean }[]>((all, text) => {
			const previous = all.at(-1);
			const start = text.startsWith('# --- sylve: ') && !text.startsWith('# --- sylve: end ');
			const mine =
				start || (previous?.mine === true && !previous.text.startsWith('# --- sylve: end '));
			all.push({ text, mine: file === 'pfConf' && mine });
			return all;
		}, [])
	);

	onDestroy(() => lifetime.abort());

	onMount(async () => {
		const fallback = candidate
			? 'The preview couldn’t be built.'
			: 'The applied files couldn’t be read.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = candidate
				? await previewRenderedConfig(candidate, options)
				: await getRenderedConfigOnDisk(options);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(response)) {
				const found = sectionError(response);
				const label = SECTIONS.find((section) => section.key === found?.key)?.label;
				failure = {
					message:
						found && label ? `${label} (${found.message})` : requestError(response, fallback),
					detail: validationDetail(response)
				};
				if (found) onSectionError(response);
				return;
			}
			rendered = response;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = { message: fallback, detail: '' };
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	});
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[min(calc(100dvh-2rem),32rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--file-code] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Firewall Configuration
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					The pf.conf Sylve writes, and the files it loads into its anchors.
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
		<div class="shrink-0 border-b px-4 py-2">
			<Tabs.Root value={file} onValueChange={(value) => (file = value as File)}>
				<Tabs.List>
					{#each FILES as entry (entry.value)}
						<Tabs.Trigger value={entry.value} class="px-2 text-xs sm:px-3 sm:text-sm">
							{entry.label}
						</Tabs.Trigger>
					{/each}
				</Tabs.List>
			</Tabs.Root>
		</div>
		{#if failure}
			<div class="shrink-0 space-y-2 border-b px-4 py-3" role="alert">
				<p class="text-destructive text-sm break-words">{failure.message}</p>
				{#if failure.detail}
					<pre
						class="bg-muted/40 max-h-32 overflow-auto rounded-md border p-2 font-mono text-xs break-words whitespace-pre-wrap">{failure.detail}</pre>
				{/if}
			</div>
		{/if}
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{
				class: 'min-h-0 flex-1 overscroll-contain',
				role: 'region',
				'aria-label': FILES.find((entry) => entry.value === file)?.label,
				tabindex: 0
			}}
		>
			{#if loading}
				<p class="text-muted-foreground flex items-center gap-2 p-4 text-sm">
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Loading…
				</p>
			{:else if rendered}
				{#if rendered[file].trim()}
					<div class="py-2 font-mono text-xs leading-5">
						{#each lines as line, index (index)}
							<div
								class="pr-4 pl-8 -indent-4 whitespace-pre-wrap [overflow-wrap:anywhere] {line.mine
									? 'bg-zen-highlight/60'
									: ''}"
							>
								{line.text || ' '}
							</div>
						{/each}
					</div>
				{:else}
					<p class="text-muted-foreground p-4 text-sm">This file is empty.</p>
				{/if}
			{/if}
		</ScrollArea>
		{#if rendered && file === 'pfConf'}
			<p class="text-muted-foreground flex shrink-0 items-center gap-2 border-t px-4 py-2 text-xs">
				<span class="bg-zen-highlight/60 inline-block size-3 rounded-sm border" aria-hidden="true"
				></span>
				Your Advanced text
			</p>
		{/if}
	</Dialog.Content>
</Dialog.Root>
