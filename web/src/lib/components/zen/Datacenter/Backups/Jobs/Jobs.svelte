<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { untrack } from 'svelte';
	import BlockedButton from '../BlockedButton.svelte';
	import { useBackupData } from '../data.svelte';
	import FromTarget from '../FromTarget.svelte';
	import type { Seeds } from '../shared';
	import JobList from './JobList.svelte';
	import { runnersOf } from './jobs.svelte';

	let { cached }: { cached: Seeds } = $props();

	const data = useBackupData(untrack(() => cached));
	let creating = $state(false);
	let restoring = $state(false);

	let localName = $derived(storage.localHostname || storage.hostname || 'This node');
	let block = $derived(
		data.canModify ? data.gate.reason : 'You don’t have permission to change backup jobs'
	);
	let fromTargetBlock = $derived(
		block ||
			(data.targets === null ? 'Loading the targets…' : '') ||
			(data.targets?.some((target) => target.enabled) ? '' : 'Add or enable a backup target first')
	);
	let createBlock = $derived(
		block ||
			(data.jobs === null || data.targets === null ? 'Loading the jobs…' : '') ||
			(data.targets?.length === 0 ? 'Add a backup target first' : '') ||
			(data.targets?.some((target) => target.enabled) ? '' : 'Enable a backup target first') ||
			(runnersOf(data, localName).length === 0 ? 'No node can run backups right now' : '')
	);
</script>

<svelte:head><title>Jobs · Data Center</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--calendar-sync] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Backups</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Jobs</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			<BlockedButton
				label="Restore From Target…"
				icon="icon-[mdi--database-sync-outline]"
				variant="outline"
				reason={fromTargetBlock}
				onclick={() => (restoring = true)}
			/>
			<BlockedButton
				label="New Job"
				icon="icon-[lucide--plus]"
				reason={createBlock}
				onclick={() => (creating = true)}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={data.refreshing}
				onclick={() => void data.refresh()}
				aria-label="Refresh jobs"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={data.refreshing}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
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
	<JobList {data} {localName} bind:creating />
</div>

{#if restoring}
	<FromTarget
		{data}
		{localName}
		onClose={() => (restoring = false)}
		onDone={() => void data.loadJobs()}
	/>
{/if}
