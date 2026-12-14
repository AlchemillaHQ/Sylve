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
	import type { ContainerMount } from '$lib/types/container/container';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import type { Draft, Field, Suggestion } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		datasets,
		suggestions = [],
		app = '',
		hostAdmin,
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		datasets: string[];
		suggestions?: Suggestion[];
		app?: string;
		hostAdmin: boolean;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();

	const TYPES: { value: ContainerMount['type']; label: string; admin: boolean }[] = [
		{ value: 'volume', label: 'Volume', admin: false },
		{ value: 'dataset', label: 'ZFS Dataset', admin: true },
		{ value: 'path', label: 'Host Directory', admin: true }
	];

	let options = $derived(datasets.map((name) => ({ value: name, label: name })));

	function setType(index: number, type: ContainerMount['type']) {
		draft.mounts[index].type = type;
		draft.mounts[index].source = '';
		touch('mounts');
	}

	function add(mount: ContainerMount) {
		draft.mounts.push(mount);
	}
</script>

{#if suggestions.length}
	<div class="space-y-2 rounded-md border px-3 py-2.5">
		<p class="text-sm font-medium">Where {app || 'the app'} keeps its data</p>
		<div class="flex flex-wrap gap-1.5">
			{#each suggestions as suggestion (suggestion.target)}
				{#if draft.mounts.some((mount) => mount.target.trim() === suggestion.target)}
					<span
						class="text-muted-foreground inline-flex min-w-0 items-center gap-1.5 rounded-md border px-2 py-1 text-xs"
					>
						<span class="icon-[lucide--check] size-3.5 shrink-0 text-emerald-600" aria-hidden="true"
						></span>
						<span class="truncate">{suggestion.label}</span>
						<code class="truncate text-[11px]">{suggestion.target}</code>
						<span class="sr-only">(mounted)</span>
					</span>
				{:else}
					<button
						type="button"
						class="hover:bg-muted focus-visible:ring-ring inline-flex min-w-0 items-center gap-1.5 rounded-md border border-dashed px-2 py-1 text-xs focus-visible:ring-2 focus-visible:outline-none"
						{disabled}
						onclick={() =>
							add({
								type: 'volume',
								source: suggestion.volume,
								target: suggestion.target,
								owner: suggestion.owner || undefined,
								readOnly: false
							})}
					>
						<span class="icon-[lucide--plus] size-3.5 shrink-0" aria-hidden="true"></span>
						<span class="truncate">{suggestion.label}</span>
						<code class="truncate text-[11px]">{suggestion.target}</code>
					</button>
				{/if}
			{/each}
		</div>
	</div>
{/if}

<FieldBlock
	id="{id}-mounts"
	label="Mounts"
	help="Volumes are kept by Sylve on the container’s pool. ZFS datasets and host directories that already exist on the node can be mounted too, by node admins."
	error={problem('mounts')}
	labelFor={false}
>
	<div class="space-y-3">
		{#each draft.mounts as mount, index (index)}
			<div
				class="grid gap-2 rounded-md border p-2 sm:grid-cols-[9rem_minmax(0,1fr)_minmax(0,1fr)_auto] sm:border-0 sm:p-0"
			>
				<Select.Root
					type="single"
					value={mount.type}
					onValueChange={(value) => setType(index, value as ContainerMount['type'])}
					{disabled}
				>
					<Select.Trigger
						class="bg-background h-9 w-full dark:hover:bg-input/30"
						aria-label="Mount {index + 1} type"
					>
						{TYPES.find((type) => type.value === mount.type)?.label}
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each TYPES as type (type.value)}
							<Select.Item
								value={type.value}
								label={type.label}
								disabled={type.admin && !hostAdmin}
							>
								{type.label}
								{#if type.admin && !hostAdmin}
									<span class="text-muted-foreground ml-auto pl-3 text-xs">Node admins only</span>
								{/if}
							</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
				{#if mount.type === 'dataset'}
					<Picker
						id="{id}-mounts-{index}-source"
						value={mount.source}
						{options}
						placeholder="Choose a Dataset"
						search="Search datasets…"
						empty="No datasets on this node."
						{disabled}
						onChange={(value) => {
							draft.mounts[index].source = value;
							touch('mounts');
						}}
					/>
				{:else}
					<Input
						id="{id}-mounts-{index}-source"
						value={mount.source}
						placeholder={mount.type === 'volume' ? 'Volume Name' : 'Host Directory'}
						autocomplete="off"
						spellcheck={false}
						class="font-mono placeholder:font-sans"
						{disabled}
						aria-label="Mount {index + 1} source"
						oninput={(event) => (draft.mounts[index].source = event.currentTarget.value)}
						onblur={() => touch('mounts')}
					/>
				{/if}
				<Input
					id="{id}-mounts-{index}-target"
					value={mount.target}
					placeholder="Path in Container"
					autocomplete="off"
					spellcheck={false}
					class="font-mono placeholder:font-sans"
					{disabled}
					aria-label="Mount {index + 1} path in the container"
					oninput={(event) => (draft.mounts[index].target = event.currentTarget.value)}
					onblur={() => touch('mounts')}
				/>
				<div class="flex justify-end gap-2">
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 {mount.readOnly ? 'text-amber-600 dark:text-amber-400' : ''}"
						{disabled}
						aria-pressed={mount.readOnly}
						aria-label="Mount {index + 1} read-only"
						title={mount.readOnly ? 'Read-only' : 'Writable'}
						onclick={() => (draft.mounts[index].readOnly = !mount.readOnly)}
					>
						<span
							class="{mount.readOnly ? 'icon-[lucide--lock]' : 'icon-[lucide--lock-open]'} size-4"
							aria-hidden="true"
						></span>
					</Button>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9"
						{disabled}
						aria-label="Remove mount {index + 1}"
						onclick={() => draft.mounts.splice(index, 1)}
					>
						<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
					</Button>
				</div>
			</div>
		{:else}
			<p
				class="text-muted-foreground rounded-md border border-dashed px-3 py-4 text-center text-sm"
			>
				No mounts. Data written in the container is lost when it’s recreated.
			</p>
		{/each}
		<Button
			type="button"
			variant="outline"
			size="sm"
			class="h-8 gap-1.5"
			{disabled}
			onclick={() => add({ type: 'volume', source: '', target: '', readOnly: false })}
		>
			<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Mount
		</Button>
	</div>
</FieldBlock>
