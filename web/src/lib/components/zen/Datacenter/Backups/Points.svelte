<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { SnapshotInfo } from '$lib/types/cluster/backups';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import {
		buildGenerationAliasMap,
		buildGenerationOptions,
		filterSnapshotsByGeneration,
		snapshotGenerationKey
	} from '$lib/utils/zfs';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import { pointDate } from './shared';

	let {
		id,
		points,
		value,
		more,
		loadingMore,
		moreError,
		disabled = false,
		onPick,
		onLoadOlder
	}: {
		id: string;
		points: SnapshotInfo[];
		value: string;
		more: boolean;
		loadingMore: boolean;
		moreError: string;
		disabled?: boolean;
		onPick: (name: string) => void;
		onLoadOlder: () => void;
	} = $props();

	let picked = $derived(points.find((entry) => entry.name === value));
	let chain = $derived(
		picked
			? snapshotGenerationKey(picked)
			: points.length
				? snapshotGenerationKey(points[points.length - 1])
				: 'active'
	);
	let aliases = $derived(buildGenerationAliasMap(points));
	let chains = $derived(
		buildGenerationOptions(points, aliases).map((option) => ({
			value: option.value,
			label: option.label.replace(/^Current/, 'Current Chain').replace(/^Gen /, 'Archived Chain ')
		}))
	);
	let visible = $derived([...filterSnapshotsByGeneration(points, chain)].reverse());

	function bytes(raw: string): string {
		const number = Number(raw);
		return Number.isFinite(number) ? formatBytesBinary(number) : raw;
	}
</script>

<FieldBlock
	id="{id}-point"
	label="Backup Point"
	help={chains.length > 1
		? 'Newest first. When a backup chain had to start over, the older chain was archived; choose it from the chain menu to see its points.'
		: 'Newest first. The data goes back to how it was at the point you pick.'}
	labelFor={false}
>
	{#snippet extra()}
		{#if chains.length > 1}
			<Select.Root
				type="single"
				value={chain}
				onValueChange={(next) => {
					const list = filterSnapshotsByGeneration(points, next);
					onPick(list[list.length - 1]?.name ?? '');
				}}
				{disabled}
			>
				<Select.Trigger
					size="sm"
					class="bg-background h-7 gap-1.5 text-xs dark:hover:bg-input/30"
					aria-label="Backup chain"
				>
					{chains.find((option) => option.value === chain)?.label ?? 'Chain'}
				</Select.Trigger>
				<Select.Content class="z-60" align="end">
					{#each chains as option (option.value)}
						<Select.Item value={option.value} label={option.label} />
					{/each}
				</Select.Content>
			</Select.Root>
		{/if}
	{/snippet}
	<div class="overflow-hidden rounded-md border">
		<ScrollArea
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'max-h-64 overscroll-contain' }}
		>
			<RadioGroup.Root
				{value}
				onValueChange={onPick}
				{disabled}
				class="gap-0 divide-y"
				aria-labelledby="{id}-point-heading"
			>
				{#each visible as entry, index (entry.name)}
					<label
						for="{id}-point-{index}"
						class="has-[[data-state=checked]]:bg-muted/50 flex cursor-pointer items-center gap-3 px-3 py-2"
						title={entry.name}
					>
						<RadioGroup.Item value={entry.name} id="{id}-point-{index}" />
						<span class="flex min-w-0 flex-1 items-center gap-2 text-sm">
							<span class="truncate">{pointDate(entry)}</span>
							{#if index === 0 && chain === 'active'}
								<span
									class="bg-zen-highlight text-zen-highlight-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
									>Latest</span
								>
							{/if}
							{#if entry.legacy}
								<span
									class="bg-muted text-muted-foreground shrink-0 rounded px-1.5 text-[11px] leading-5 font-medium"
									>Old Format</span
								>
							{/if}
						</span>
						<span class="text-muted-foreground shrink-0 text-right text-xs tabular-nums">
							{bytes(entry.refer)}
							<span class="block">+{bytes(entry.used)} new</span>
						</span>
					</label>
				{:else}
					<p class="text-muted-foreground px-3 py-4 text-sm">No backup points in this chain.</p>
				{/each}
			</RadioGroup.Root>
		</ScrollArea>
		{#if more || moreError}
			<div class="flex items-center justify-between gap-3 border-t px-3 py-1.5 text-xs">
				<span class="text-muted-foreground min-w-0 truncate" aria-live="polite">
					{moreError || `${points.length} loaded`}
				</span>
				<Button
					variant="ghost"
					size="sm"
					class="h-7 gap-1.5 text-xs"
					disabled={loadingMore || disabled}
					onclick={onLoadOlder}
				>
					{#if loadingMore}
						<span class="icon-[lucide--loader-circle] size-3.5 animate-spin" aria-hidden="true"
						></span>Loading…
					{:else}
						<span class="icon-[lucide--chevron-down] size-3.5" aria-hidden="true"></span>
						{moreError ? 'Try Again' : 'Load Older'}
					{/if}
				</Button>
			</div>
		{/if}
	</div>
</FieldBlock>
