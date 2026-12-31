<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getSimpleContainers } from '$lib/api/container/container';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { useBackupData } from '$lib/components/zen/Datacenter/Backups/data.svelte';
	import JobList from '$lib/components/zen/Datacenter/Backups/Jobs/JobList.svelte';
	import {
		nodeIdOf,
		runnersOf,
		type GuestScope
	} from '$lib/components/zen/Datacenter/Backups/Jobs/jobs.svelte';
	import type { Seeds } from '$lib/components/zen/Datacenter/Backups/shared';
	import { containerTitle } from '$lib/types/container/container';
	import { onMount, untrack } from 'svelte';
	import { getContainerPage } from '../context';

	let { cached }: { cached: Seeds } = $props();

	const page = getContainerPage();
	const data = useBackupData(untrack(() => cached));
	let creating = $state(false);
	let members = $state.raw<number[] | null>(null);

	let item = $derived(page.item);
	let localName = $derived(storage.localHostname || storage.hostname || 'This node');
	let node = $derived(nodeIdOf(data, page.hostname));
	let guest = $derived<GuestScope>({
		kind: 'container',
		id: page.ocId,
		name: item ? containerTitle(item) : '',
		path: item ? `${item.pool}/sylve/containers/${page.ocId}` : '',
		node,
		members: members ?? [page.ocId],
		stack: item?.stack ? item.stackTitle || item.stack : ''
	});
	let block = $derived(
		data.canModify ? data.gate.reason : 'You don’t have permission to change backup jobs'
	);
	let createBlock = $derived(
		block ||
			(!item || members === null || data.jobs === null || data.targets === null
				? 'Loading…'
				: '') ||
			(data.targets?.some((target) => target.enabled)
				? ''
				: 'Add or enable a backup target in Data Center › Backups › Targets first') ||
			(node ? '' : 'Checking which node the container is on…') ||
			(runnersOf(data, localName).some((runner) => runner.id === node && !runner.blocked)
				? ''
				: `${page.hostname} can’t run backups right now`)
	);

	async function loadMembers(signal: AbortSignal) {
		const list = await getSimpleContainers(page.hostname, signal).catch(() => null);
		if (signal.aborted) return;
		const own = list?.find((entry) => entry.ocId === page.ocId);
		members = own?.stack
			? (list ?? []).filter((entry) => entry.stack === own.stack).map((entry) => entry.ocId)
			: [page.ocId];
	}

	onMount(() => {
		const lifetime = new AbortController();
		void loadMembers(lifetime.signal);
		const toolbar = page.setToolbar(newButton);
		const refresh = page.onRefresh(() => {
			void loadMembers(lifetime.signal);
			return data.refresh();
		});
		return () => {
			lifetime.abort();
			toolbar();
			refresh();
		};
	});
</script>

{#snippet newButton()}
	{@const blocked = createBlock}
	<div
		class="bg-background dark:bg-muted inline-flex items-center rounded-lg border p-[3px] dark:border-none"
	>
		{#if blocked}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<button
							{...props}
							type="button"
							aria-disabled="true"
							class="text-foreground dark:text-muted-foreground inline-flex cursor-help items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap opacity-50 @xl:px-3"
						>
							<span
								class="icon-[mdi--calendar-sync] text-muted-foreground size-4"
								aria-hidden="true"
							></span>
							New Backup Job
							<span class="sr-only">: {blocked}</span>
						</button>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="bottom" class="max-w-64 text-left text-pretty">
					{blocked}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			<button
				type="button"
				class="text-foreground dark:text-muted-foreground hover:bg-secondary/30 focus-visible:border-ring focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-transparent px-2 py-1 text-sm font-medium whitespace-nowrap transition-[color,box-shadow] focus-visible:ring-[3px] focus-visible:outline-1 @xl:px-3"
				onclick={() => (creating = true)}
			>
				<span class="icon-[mdi--calendar-sync] text-muted-foreground size-4" aria-hidden="true"
				></span>
				New Backup Job
			</button>
		{/if}
	</div>
{/snippet}

{#if (data.failed.jobs && !data.jobs) || (data.canModify && data.gate.failure)}
	<div
		class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
		role="status"
	>
		<span
			class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">
			{data.failed.jobs && !data.jobs ? 'The backup jobs couldn’t be loaded.' : data.gate.reason}
		</p>
		<Button
			variant="outline"
			size="sm"
			disabled={data.refreshing}
			onclick={() => void data.refresh()}
		>
			Try Again
		</Button>
	</div>
{/if}
{#if item?.stack}
	<p class="text-muted-foreground mb-3 text-sm">
		Jobs here back up the whole stack {item.stackTitle || item.stack}, with all its containers.
	</p>
{/if}
<JobList {data} {localName} {guest} bind:creating />
