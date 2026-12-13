<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getJailPackageDetails } from '$lib/api/jail/packages';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import {
		packageKindLabel,
		packageReason,
		safeAdvisoryURL,
		type JailPackage,
		type PackageDetails
	} from '$lib/types/jail/packages';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import { onMount, untrack } from 'svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';

	let {
		hostname,
		ctId,
		pkg,
		available,
		stale,
		blocked,
		onUpgrade,
		onClose
	}: {
		hostname: string;
		ctId: number;
		pkg: JailPackage;
		available: string;
		stale: boolean;
		blocked: string;
		onUpgrade: () => void;
		onClose: () => void;
	} = $props();

	const target = untrack(() => pkg);

	let details = $state.raw<PackageDetails | null>(null);
	let error = $state('');

	onMount(() => {
		const controller = new AbortController();
		void getJailPackageDetails(ctId, target.name, { hostname, signal: controller.signal })
			.then((result) => {
				if (controller.signal.aborted) return;
				if (isAPIResponse(result)) {
					error = packageReason(result.message, 'The package details aren’t available.');
				} else {
					details = result;
				}
			})
			.catch(() => {
				if (!controller.signal.aborted) error = 'The package details aren’t available.';
			});
		return () => controller.abort();
	});
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--package] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">{target.name}</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground font-mono text-xs break-all">
					{target.origin}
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
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-5 p-4 text-sm">
				<dl class="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-4">
					<Fact label="Installed" value={target.version} mono />
					<Fact label="Available" value={available || '—'} mono={Boolean(available)} />
					<Fact label="Size" value={formatBytesBinary(target.size, { fallback: '0 B' })} />
					<Fact label="Installed As" value={target.automatic ? 'Dependency' : 'Requested'} />
					<Fact label="Repository" value={target.repository || '—'} />
					<Fact label="Type" value={packageKindLabel(target.kind)} />
					<Fact label="Locked" value={target.locked ? 'Yes' : 'No'} />
				</dl>

				<section class="space-y-2 border-t pt-4">
					<h3 class="font-medium">Vulnerabilities</h3>
					{#if target.advisories.length === 0}
						<p class="text-muted-foreground">
							{stale
								? 'None recorded, but the last audit may be out of date.'
								: 'No known vulnerabilities.'}
						</p>
					{:else}
						{#if stale}
							<p class="text-muted-foreground text-xs">
								These come from an earlier audit and may be out of date.
							</p>
						{/if}
						<ul class="divide-y rounded-md border">
							{#each target.advisories as advisory (advisory.id)}
								{@const url = safeAdvisoryURL(advisory.url)}
								<li class="grid gap-1 px-3 py-2.5">
									<p class="leading-relaxed">{advisory.description}</p>
									<p class="text-muted-foreground text-xs break-all">
										{#if url}
											<a
												class="underline underline-offset-2"
												href={url}
												target="_blank"
												rel="noopener noreferrer">{advisory.id}</a
											>
										{:else}
											{advisory.id}
										{/if}
										{#if advisory.cves.length}· {advisory.cves.join(', ')}{/if}
									</p>
								</li>
							{/each}
						</ul>
					{/if}
				</section>

				<section class="space-y-2 border-t pt-4">
					<h3 class="font-medium">Dependencies</h3>
					{#if error}
						<p class="text-destructive" role="alert">{error}</p>
					{:else if !details}
						<div class="grid gap-2" role="status">
							<span class="sr-only">Loading the dependencies</span>
							{#each [0, 1, 2] as index (index)}
								<span class="bg-muted block h-5 animate-pulse rounded-md" aria-hidden="true"></span>
							{/each}
						</div>
					{:else if !details.dependenciesAvailable}
						<p class="text-muted-foreground">They can’t be read right now.</p>
					{:else if details.dependencies.length === 0}
						<p class="text-muted-foreground">None</p>
					{:else}
						<ul class="grid gap-x-6 gap-y-1 sm:grid-cols-2">
							{#each details.dependencies as dependency (dependency.name)}
								<li class="flex min-w-0 items-baseline gap-2" title={dependency.origin}>
									<span class="truncate">{dependency.name}</span>
									<span class="text-muted-foreground shrink-0 font-mono text-xs"
										>{dependency.version}</span
									>
								</li>
							{/each}
						</ul>
					{/if}
				</section>
			</div>
		</ScrollArea>
		<div class="flex shrink-0 justify-end border-t p-4">
			{#if blocked}
				<Tooltip.Root delayDuration={300}>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<Button {...props} class="cursor-help opacity-50" aria-disabled="true">
								Preview Upgrade
								<span class="sr-only">: {blocked}</span>
							</Button>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
						{blocked}
					</Tooltip.Content>
				</Tooltip.Root>
			{:else}
				<Button onclick={onUpgrade}>Preview Upgrade</Button>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
