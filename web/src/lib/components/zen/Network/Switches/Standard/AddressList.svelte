<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { NetworkObject } from '$lib/types/network/object';
	import { cidrProblem, type Family, type Source } from './standard';
	import { typing } from '../../../typing.svelte';

	let {
		id,
		family,
		value,
		objects,
		known,
		disabled,
		showErrors,
		onChange,
		onBlur
	}: {
		id: string;
		family: Family;
		value: Source[];
		objects: NetworkObject[];
		known: Map<number, NetworkObject>;
		disabled: boolean;
		showErrors: boolean;
		onChange: (next: Source[]) => void;
		onBlur: () => void;
	} = $props();

	let unused = $derived(
		objects.filter(
			(object) => !value.some((source) => 'objectId' in source && source.objectId === object.id)
		)
	);

	function update(index: number, next: Source | null) {
		const list = [...value];
		if (next) list[index] = next;
		else list.splice(index, 1);
		onChange(list);
	}
</script>

<div class="space-y-2">
	{#if value.length}
		<ol class="space-y-2" aria-label="IPv{family} addresses">
			{#each value as source, index (index)}
				<li class="flex min-w-0 items-center gap-2">
					{#if 'objectId' in source}
						{@const object = known.get(source.objectId)}
						<div
							class="bg-muted/40 flex h-9 min-w-0 flex-1 items-center gap-2 rounded-md border px-3 text-sm"
						>
							<span
								class="icon-[clarity--objects-solid] text-muted-foreground size-4 shrink-0"
								aria-hidden="true"
							></span>
							<span class="flex min-w-0 items-baseline gap-2">
								<span class="max-w-full shrink-0 truncate font-medium"
									>{object?.name ?? `Object ${source.objectId}`}</span
								>
								<span class="text-muted-foreground min-w-0 truncate font-mono text-xs">
									{(object?.entries ?? []).map((entry) => entry.value).join(', ')}
								</span>
							</span>
						</div>
					{:else}
						{@const issue = source.cidr.trim() ? cidrProblem(source.cidr, family) : ''}
						<Input
							id={index === 0 ? id : `${id}-${index}`}
							value={source.cidr}
							placeholder={family === 4 ? '192.168.10.1/24' : 'fd00:10::1/64'}
							class="min-w-0 flex-1 font-mono"
							{disabled}
							autocomplete="off"
							spellcheck={false}
							aria-label="IPv{family} address {index + 1}"
							aria-invalid={showErrors && issue && !typing(id) ? true : undefined}
							title={showErrors && issue && !typing(id) ? issue : undefined}
							oninput={(event) => update(index, { cidr: event.currentTarget.value })}
							onblur={onBlur}
						/>
					{/if}
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger
							type="button"
							class="bg-muted text-muted-foreground focus-visible:ring-ring inline-flex h-9 shrink-0 cursor-help items-center gap-1.5 rounded-md px-2.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
						>
							{#if index === 0}
								<span class="icon-[lucide--crown] size-3.5" aria-hidden="true"></span>
								Primary
							{:else}
								Alias
							{/if}
						</Tooltip.Trigger>
						<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
							{index === 0
								? 'The switch’s main address; it owns the route to its subnet.'
								: 'An extra address on the switch.'}
						</Tooltip.Content>
					</Tooltip.Root>
					{#if !disabled}
						<Button
							type="button"
							variant="outline"
							size="icon"
							class="size-9 shrink-0"
							aria-label="Remove IPv{family} address {index + 1}"
							onclick={() => {
								update(index, null);
								onBlur();
							}}
						>
							<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
						</Button>
					{/if}
				</li>
			{/each}
		</ol>
	{/if}
	{#if !disabled}
		<div class="flex flex-wrap gap-2">
			<Button
				type="button"
				variant="outline"
				size="sm"
				class="h-8 gap-1.5"
				onclick={() => onChange([...value, { cidr: '' }])}
			>
				<span class="icon-[lucide--plus] size-3.5" aria-hidden="true"></span>
				Add Address
			</Button>
			{#if unused.length}
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button {...props} type="button" variant="outline" size="sm" class="h-8 gap-1.5">
								<span class="icon-[clarity--objects-solid] size-3.5" aria-hidden="true"></span>
								Add Object
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="start" class="max-w-80">
						{#each unused as object (object.id)}
							<DropdownMenu.Item
								class="cursor-pointer"
								onSelect={() => {
									onChange([...value, { objectId: object.id }]);
									onBlur();
								}}
							>
								<span class="grid min-w-0">
									<span class="truncate">{object.name}</span>
									<span class="text-muted-foreground truncate font-mono text-xs">
										{(object.entries ?? []).map((entry) => entry.value).join(', ')}
									</span>
								</span>
							</DropdownMenu.Item>
						{/each}
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
		</div>
	{/if}
</div>
