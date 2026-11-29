<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveNetworkObject } from '$lib/api/network/object';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { NetworkObject, NetworkObjectKind } from '$lib/types/network/object';
	import { isRequestCancellation } from '$lib/utils/http';
	import {
		NETWORK_OBJECT_MAX_LIST_SOURCES,
		NETWORK_OBJECT_MAX_VALUES,
		networkObjectNameCode,
		networkObjectValuesCode
	} from '$lib/utils/network/object';
	import { generateUnicastMAC } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		codeMessage,
		fieldError,
		firstFamily,
		inUseReason,
		LIST_PRESETS,
		objectValues,
		requestError,
		TYPE_CHOICES,
		typeChoice,
		usageIcon,
		usageKind,
		usageName,
		valueProblem,
		type Field
	} from './objects';
	import ValuesInput from './ValuesInput.svelte';

	let {
		hostname,
		object,
		objects,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		object?: NetworkObject;
		objects: NetworkObject[];
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Draft = { name: string; type: NetworkObjectKind; values: string[] };

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => object);
	const others = untrack(() => objects.filter((entry) => entry.id !== saved?.id));
	const usageReason = saved ? inUseReason(saved) : '';
	const used = Boolean(usageReason);
	const usages = saved?.usedBy ?? [];
	const initial: Draft = {
		name: saved?.name ?? '',
		type: saved?.type ?? 'Host',
		values: saved ? objectValues(saved) : []
	};
	const choices = TYPE_CHOICES.filter(
		(entry) => entry.value !== 'Country' || initial.type === 'Country'
	);

	let draft = $state<Draft>({ ...initial, values: [...initial.values] });
	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let choice = $derived(typeChoice(draft.type));
	let family = $derived(firstFamily(draft.type, draft.values));
	let changed = $derived(!saved || snapshot(draft) !== snapshot(initial));
	let problems = $derived<Record<Field, string>>({
		name:
			codeMessage(networkObjectNameCode(draft.name)) ||
			(others.some((other) => other.name === draft.name.trim())
				? 'Another object uses this name'
				: ''),
		type: '',
		values: codeMessage(networkObjectValuesCode(draft.type, draft.values))
	});
	let valid = $derived(Object.values(problems).every((issue) => !issue));
	let busyLabel = $derived(
		draft.type === 'List'
			? 'Downloading…'
			: draft.type === 'FQDN'
				? 'Looking Up…'
				: saved
					? 'Saving…'
					: 'Adding…'
	);

	function snapshot(value: Draft): string {
		return JSON.stringify([value.name.trim(), value.type, value.values]);
	}

	function current(field: Field): string {
		if (field === 'name') return draft.name.trim();
		if (field === 'type') return draft.type;
		return JSON.stringify([draft.type, draft.values]);
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === current(field)) return server.message;
		const issue = problems[field];
		if (!issue || attempted) return issue;
		const filled = field === 'values' ? draft.values.length > 0 : draft[field].trim() !== '';
		return touched[field] && filled ? issue : '';
	}

	onDestroy(() => lifetime.abort());

	function reset() {
		if (locked) return;
		draft = { ...initial, values: [...initial.values] };
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function addValue(value: string) {
		if (!draft.values.includes(value)) draft.values = [...draft.values, value];
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (readOnly) return;
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const name = draft.name.trim();
		const type = draft.type;
		try {
			const response = await saveNetworkObject(
				saved?.id ?? null,
				{ name, type, values: [...draft.values] },
				{ hostname, signal: lifetime.signal }
			);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? `${name} saved` : `${name} added`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response, type);
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: current(detail.field) };
			} else {
				saveError = requestError(response, 'The object couldn’t be saved.');
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The object couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet hint(label: string, description: string)}
	{@const helpId = `${id}-${label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-help`}
	<span id={helpId} class="sr-only">{description}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {label}"
			aria-describedby={helpId}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content
			side="top"
			align="end"
			sideOffset={6}
			class="z-60 max-w-64 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet heading(field: Field, text: string, labelFor?: string)}
	{@const error = problem(field)}
	<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
		{#if labelFor}
			<Label for={labelFor}>{text}</Label>
		{:else}
			<span id="{id}-{field}-heading" class="text-sm leading-none font-medium">{text}</span>
		{/if}
		{#if error}
			<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
		{/if}
	</div>
{/snippet}

{#snippet usedByField()}
	<section class="min-w-0 space-y-2" aria-labelledby="{id}-usedby-heading">
		<div class="flex min-h-5 items-center justify-between gap-2">
			<span id="{id}-usedby-heading" class="text-sm leading-none font-medium">Used By</span>
			{@render hint(
				'Used By',
				`${usageReason}. Saved changes apply to ${usages.length === 1 ? 'it' : 'them'} right away, and the object’s type can’t change while it’s in use.`
			)}
		</div>
		{#if usages.length}
			<ul class="flex flex-wrap gap-1.5">
				{#each usages.slice(0, 8) as usage (`${usage.type}-${usage.id}`)}
					<li
						class="bg-muted inline-flex max-w-56 min-w-0 items-center gap-1.5 rounded border px-1.5 py-0.5 text-xs leading-5"
					>
						<span
							class="{usageIcon(usage)} text-muted-foreground size-3.5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="text-muted-foreground shrink-0">{usageKind(usage)}</span>
						<span class="truncate font-medium">{usageName(usage)}</span>
					</li>
				{/each}
				{#if usages.length > 8}
					<li>
						<Tooltip.Root delayDuration={300}>
							<Tooltip.Trigger
								type="button"
								class="focus-visible:ring-ring text-muted-foreground hover:text-foreground inline-flex h-6 cursor-help items-center rounded border border-dashed px-1.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
							>
								+{usages.length - 8} more
							</Tooltip.Trigger>
							<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-72 text-left">
								<ul class="space-y-0.5">
									{#each usages.slice(8, 28) as usage (`${usage.type}-${usage.id}`)}
										<li class="truncate">{usageKind(usage)}: {usageName(usage)}</li>
									{/each}
									{#if usages.length > 28}
										<li>and {usages.length - 28} more</li>
									{/if}
								</ul>
							</Tooltip.Content>
						</Tooltip.Root>
					</li>
				{/if}
			</ul>
		{:else}
			<p class="text-muted-foreground text-sm">In use</p>
		{/if}
	</section>
{/snippet}

{#snippet typePicker()}
	<section class="space-y-3" aria-labelledby="{id}-type-heading">
		<div class="flex min-h-5 items-center justify-between gap-2">
			{@render heading('type', 'Type')}
			<div class="flex items-center gap-1">
				{#if used && !readOnly}
					<Tooltip.Root delayDuration={500}>
						<Tooltip.Trigger
							type="button"
							aria-label="Why the type is locked"
							class="text-muted-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
						>
							<span class="icon-[lucide--lock] size-3.5" aria-hidden="true"></span>
						</Tooltip.Trigger>
						<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
							It’s in use, so its type can’t change
						</Tooltip.Content>
					</Tooltip.Root>
				{/if}
				{@render hint(
					'Type',
					'What the object holds. Firewall rules, switches, DHCP leases, routes and guests refer to objects, so they all pick up changes to it.'
				)}
			</div>
		</div>
		<RadioGroup.Root
			value={draft.type}
			onValueChange={(value) => (draft.type = value as NetworkObjectKind)}
			disabled={locked || used}
			class="flex flex-wrap gap-2"
			aria-labelledby="{id}-type-heading"
			aria-describedby={problem('type') ? `${id}-type-error` : undefined}
		>
			{#each choices as entry (entry.value)}
				<label
					for="{id}-type-{entry.value}"
					class="group grow basis-[calc(50%_-_0.25rem)] sm:basis-[calc(25%_-_0.375rem)] has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1.5 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-60 has-[:disabled]:has-[[data-state=checked]]:opacity-100"
				>
					<span class="flex items-center justify-between gap-2">
						<span class="flex min-w-0 items-center gap-2">
							<span
								class="bg-muted text-muted-foreground group-has-[[data-state=checked]]:bg-zen-highlight group-has-[[data-state=checked]]:text-zen-highlight-foreground flex size-7 shrink-0 items-center justify-center rounded-md"
								aria-hidden="true"
							>
								<span class="{entry.icon} size-4"></span>
							</span>
							<span class="truncate text-sm leading-tight font-medium">{entry.label}</span>
						</span>
						<RadioGroup.Item value={entry.value} id="{id}-type-{entry.value}" />
					</span>
					<span class="text-muted-foreground text-xs leading-snug">{entry.description}</span>
				</label>
			{/each}
		</RadioGroup.Root>
	</section>
{/snippet}

{#snippet valuesField()}
	{@const error = problem('values')}
	<div class="min-w-0 space-y-2">
		<div class="flex min-h-7 items-center justify-between gap-2">
			{@render heading('values', draft.type === 'List' ? 'URLs' : 'Values', `${id}-values`)}
			<div class="flex shrink-0 items-center gap-1">
				{#if draft.values.length}
					{@const limit =
						draft.type === 'List' ? NETWORK_OBJECT_MAX_LIST_SOURCES : NETWORK_OBJECT_MAX_VALUES}
					<span
						class="mr-1 inline-flex h-7 items-center rounded-md px-2 text-xs tabular-nums {draft
							.values.length > limit
							? 'bg-destructive/10 text-destructive'
							: 'bg-muted text-muted-foreground'}"
					>
						<span aria-hidden="true">
							{draft.type === 'List'
								? `${draft.values.length}/${limit}`
								: draft.values.length.toLocaleString()}
						</span>
						<span class="sr-only">
							{draft.type === 'List'
								? `${draft.values.length} of ${limit} URLs`
								: `${draft.values.length.toLocaleString()} ${draft.values.length === 1 ? 'value' : 'values'}`}
						</span>
					</span>
				{/if}
				{#if !locked}
					{#if draft.type === 'Mac'}
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-7 gap-1.5 px-2 text-xs"
							onclick={() => addValue(generateUnicastMAC())}
						>
							<span class="icon-[lucide--dices] size-3.5" aria-hidden="true"></span>
							Add Random MAC
						</Button>
					{:else if draft.type === 'List'}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button
										{...props}
										type="button"
										variant="outline"
										size="sm"
										class="h-7 gap-1.5 px-2 text-xs"
									>
										<span class="icon-[lucide--list-plus] size-3.5" aria-hidden="true"></span>
										Add Preset
									</Button>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end" class="w-64">
								{#each LIST_PRESETS as group, index (group.label)}
									{#if index > 0}
										<DropdownMenu.Separator />
									{/if}
									<DropdownMenu.Group>
										<DropdownMenu.GroupHeading>{group.label}</DropdownMenu.GroupHeading>
										{#each group.items as preset (preset.value)}
											{@const added = draft.values.includes(preset.value)}
											<DropdownMenu.Item
												class="cursor-pointer"
												disabled={added}
												onSelect={() => addValue(preset.value)}
											>
												<span class="min-w-0 flex-1 truncate">{preset.label}</span>
												{#if added}
													<span class="icon-[lucide--check] size-4" aria-hidden="true"></span>
													<span class="sr-only">(added)</span>
												{/if}
											</DropdownMenu.Item>
										{/each}
									</DropdownMenu.Group>
								{/each}
							</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
					{#if draft.values.length > 1}
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-7 gap-1.5 px-2 text-xs"
							onclick={() => (draft.values = [])}
						>
							<span class="icon-[lucide--eraser] size-3.5" aria-hidden="true"></span>
							Clear All
						</Button>
					{/if}
				{/if}
				{@render hint(
					draft.type === 'List' ? 'URLs' : 'Values',
					`${choice.hint} Type or paste them; spaces${draft.type === 'List' ? '' : ', commas'} and new lines separate them.`
				)}
			</div>
		</div>
		<ValuesInput
			id="{id}-values"
			value={draft.values}
			label={draft.type === 'List' ? 'URLs' : 'Values'}
			placeholder={choice.placeholder}
			commas={draft.type !== 'List'}
			stacked={draft.type === 'List'}
			problem={(entry) => valueProblem(draft.type, entry, family)}
			disabled={locked}
			invalid={Boolean(error)}
			describedBy={error ? `${id}-values-error` : undefined}
			onChange={(next) => (draft.values = next)}
			onBlur={() => (touched.values = true)}
		/>
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:h-[min(38rem,90dvh)] sm:max-w-2xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={submit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{readOnly
								? 'icon-[lucide--eye]'
								: saved
									? 'icon-[lucide--pencil]'
									: 'icon-[lucide--plus]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved ? (readOnly ? saved.name : `Edit Object — ${saved.name}`) : 'New Object'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{readOnly
							? `The settings of the network object ${saved?.name ?? ''}.`
							: saved
								? `Change the network object ${saved.name}.`
								: 'Name a set of addresses, ports or lists to use in rules, switches and leases.'}
					</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
			<ScrollArea
				class="min-h-0 flex-1"
				fade
				scrollbarYClasses="hidden"
				viewportProps={{
					class: 'overscroll-contain',
					role: 'region',
					'aria-label': 'Object settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					{#if used}
						{@render usedByField()}
					{/if}
					<div class="min-w-0 space-y-2">
						<div class="flex min-h-5 items-center justify-between gap-2">
							{@render heading('name', 'Name', `${id}-name`)}
							{@render hint(
								'Name',
								'How the object is shown wherever it’s used. Names are case-sensitive.'
							)}
						</div>
						<Input
							id="{id}-name"
							value={draft.name}
							placeholder="Web Servers"
							disabled={locked}
							autocomplete="off"
							spellcheck={false}
							oninput={(event) => (draft.name = event.currentTarget.value)}
							onblur={() => (touched.name = true)}
							aria-invalid={problem('name') ? true : undefined}
							aria-describedby={problem('name') ? `${id}-name-error` : undefined}
						/>
					</div>
					{@render typePicker()}
					{@render valuesField()}
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if readOnly}
					<p class="text-muted-foreground text-sm">You can view this object but not change it.</p>
					<Dialog.Close>
						{#snippet child({ props })}
							<Button {...props} variant="outline" class="h-9">Close</Button>
						{/snippet}
					</Dialog.Close>
				{:else}
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || (Boolean(saved) && !changed)}
						onclick={reset}
					>
						Reset
					</Button>
					<Button
						type="submit"
						class="h-9 gap-2"
						disabled={saving || (Boolean(saved) && !changed) || (attempted && !valid)}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							{busyLabel}
						{:else}
							{saved ? 'Save Changes' : 'Add Object'}
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
