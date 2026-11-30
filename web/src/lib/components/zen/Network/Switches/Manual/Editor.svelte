<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createManualSwitch, updateManualSwitch } from '$lib/api/network/switch';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		fieldError,
		inUseReason,
		nameProblem,
		requestError,
		usageChips,
		vlanState,
		type Field,
		type Item,
		type Member
	} from './manual';

	let {
		hostname,
		item,
		bridges,
		taken,
		membersOf,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		item?: Item;
		bridges: string[];
		taken: string[];
		membersOf: (bridge: string) => Member[] | null;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Draft = { name: string; bridge: string };

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => item);
	const choices = untrack(() => bridges);
	const others = untrack(() => taken);
	const usageReason = saved ? inUseReason(saved.sw) : '';
	const usages = saved?.sw.usedBy ?? [];
	const vlan = saved ? vlanState(saved) : null;
	const initial: Draft = {
		name: saved?.sw.name ?? '',
		bridge: saved?.sw.bridge ?? (choices.length === 1 ? choices[0] : '')
	};

	let draft = $state<Draft>({ ...initial });
	let fixed = $derived(readOnly || Boolean(usageReason));
	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let changed = $derived(draft.name.trim() !== initial.name || draft.bridge !== initial.bridge);
	let problems = $derived<Record<Field, string>>({
		name: saved ? '' : nameProblem(draft.name, others),
		bridge: draft.bridge ? '' : 'Required'
	});
	let valid = $derived(!problems.name && !problems.bridge);
	let members = $derived(draft.bridge ? membersOf(draft.bridge) : null);

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === draft[field].trim()) return server.message;
		const issue = problems[field];
		if (!issue || attempted) return issue;
		return touched[field] && draft[field].trim() !== '' ? issue : '';
	}

	onDestroy(() => lifetime.abort());

	function reset() {
		draft = { ...initial };
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (fixed) return;
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const name = draft.name.trim();
		const bridge = draft.bridge;
		const fallback = saved ? 'The switch couldn’t be saved.' : 'The switch couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateManualSwitch(saved.sw.id, bridge, options)
				: await createManualSwitch(name, bridge, options);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response) || response.status === 'success') {
				toast.success(saved ? `${name} now uses ${bridge}` : `${name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'manual_switch_not_found') {
				toast.error(`${name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response);
			if (detail) {
				serverErrors[detail.field] = {
					message: detail.message,
					value: detail.field === 'name' ? name : bridge
				};
			} else {
				saveError = requestError(response, fallback);
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = fallback;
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

{#snippet lock(label: string, reason: string)}
	<Tooltip.Root delayDuration={500}>
		<Tooltip.Trigger
			type="button"
			aria-label={label}
			class="text-muted-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--lock] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
			{reason}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet heading(field: Field, text: string)}
	{@const error = problem(field)}
	<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
		<Label for="{id}-{field}">{text}</Label>
		{#if error}
			<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
		{/if}
	</div>
{/snippet}

{#snippet chips(entries: Member[])}
	<ul class="flex flex-wrap gap-1.5">
		{#each entries.slice(0, 8) as entry (entry.key)}
			<li
				class="bg-muted inline-flex max-w-56 min-w-0 items-center gap-1.5 rounded border px-1.5 py-0.5 text-xs leading-5"
				title="{entry.kind}: {entry.label}"
			>
				<span class="{entry.icon} text-muted-foreground size-3.5 shrink-0" aria-hidden="true"
				></span>
				<span class="sr-only">{entry.kind}:</span>
				<span class="truncate font-medium">{entry.label}</span>
			</li>
		{/each}
		{#if entries.length > 8}
			<li>
				<Tooltip.Root delayDuration={300}>
					<Tooltip.Trigger
						type="button"
						class="focus-visible:ring-ring text-muted-foreground hover:text-foreground inline-flex h-6 cursor-help items-center rounded border border-dashed px-1.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
					>
						+{entries.length - 8} more
					</Tooltip.Trigger>
					<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-72 text-left">
						<ul class="space-y-0.5">
							{#each entries.slice(8, 28) as entry (entry.key)}
								<li class="truncate">{entry.kind}: {entry.label}</li>
							{/each}
							{#if entries.length > 28}
								<li>and {entries.length - 28} more</li>
							{/if}
						</ul>
					</Tooltip.Content>
				</Tooltip.Root>
			</li>
		{/if}
	</ul>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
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
							class="{fixed
								? 'icon-[lucide--eye]'
								: saved
									? 'icon-[lucide--pencil]'
									: 'icon-[lucide--plus]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved ? (fixed ? saved.sw.name : `Edit Switch — ${saved.sw.name}`) : 'New Switch'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{saved
							? `The manual switch ${saved.sw.name} on the bridge ${saved.sw.bridge}.`
							: 'Let guests use a bridge you manage yourself.'}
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
					'aria-label': 'Switch settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					{#if usageReason}
						<section class="min-w-0 space-y-2" aria-labelledby="{id}-usedby-heading">
							<div class="flex min-h-5 items-center justify-between gap-2">
								<span id="{id}-usedby-heading" class="text-sm leading-none font-medium"
									>Used By</span
								>
								{@render hint(
									'Used By',
									`${usageReason}. A switch can only move to another bridge or be deleted when nothing uses it.`
								)}
							</div>
							{@render chips(usageChips(usages))}
						</section>
					{/if}
					<div class="min-w-0 space-y-2">
						<div class="flex min-h-5 items-center justify-between gap-2">
							{@render heading('name', 'Name')}
							<div class="flex items-center gap-1">
								{#if saved && !readOnly}
									{@render lock(
										'Why the name is locked',
										'Names can’t change, because permissions are granted on them'
									)}
								{/if}
								{@render hint(
									'Name',
									'How guests, DHCP and permissions refer to the switch. Letters, numbers, - and _.'
								)}
							</div>
						</div>
						<Input
							id="{id}-name"
							value={draft.name}
							placeholder="Lab"
							disabled={saving || Boolean(saved)}
							autocomplete="off"
							spellcheck={false}
							maxlength={128}
							oninput={(event) => (draft.name = event.currentTarget.value)}
							onblur={() => (touched.name = true)}
							aria-invalid={problem('name') ? true : undefined}
							aria-describedby={problem('name') ? `${id}-name-error` : undefined}
						/>
					</div>
					<div class="min-w-0 space-y-2">
						<div class="flex min-h-5 items-center justify-between gap-2">
							{@render heading('bridge', 'Bridge')}
							<div class="flex items-center gap-1">
								{#if usageReason && !readOnly}
									{@render lock(
										'Why the bridge is locked',
										'It’s in use, so its bridge can’t change'
									)}
								{/if}
								{@render hint(
									'Bridge',
									'An existing bridge on this node that no other switch uses. Sylve only attaches guests to it; its members, addresses and VLAN settings stay as you set them up.'
								)}
							</div>
						</div>
						<Select.Root
							type="single"
							value={draft.bridge}
							onValueChange={(value) => {
								draft.bridge = value;
								touched.bridge = true;
							}}
							disabled={saving || fixed}
						>
							<Select.Trigger
								id="{id}-bridge"
								class="bg-background dark:hover:bg-input/30 w-full font-mono"
								aria-invalid={problem('bridge') ? true : undefined}
								aria-describedby={problem('bridge') ? `${id}-bridge-error` : undefined}
							>
								{#if draft.bridge}
									{draft.bridge}
								{:else}
									<span class="text-muted-foreground font-sans">
										{choices.length ? 'Choose a Bridge' : 'No Unused Bridges'}
									</span>
								{/if}
							</Select.Trigger>
							<Select.Content>
								{#each choices as bridge (bridge)}
									{@const preview = membersOf(bridge)}
									<Select.Item value={bridge} label={bridge}>
										<div class="grid min-w-0">
											<span class="truncate font-mono">{bridge}</span>
											<span class="text-muted-foreground truncate text-xs">
												{preview?.length
													? preview.map((member) => member.label).join(', ')
													: 'No members'}
											</span>
										</div>
									</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
					</div>
					{#if draft.bridge}
						<section class="min-w-0 space-y-2" aria-labelledby="{id}-members-heading">
							<div class="flex min-h-5 items-center justify-between gap-2">
								<span id="{id}-members-heading" class="text-sm leading-none font-medium"
									>Members</span
								>
								{@render hint(
									'Members',
									'Interfaces on the bridge right now. Guests appear while they run.'
								)}
							</div>
							{#if members === null}
								<p class="text-sm text-amber-600 dark:text-amber-400">
									The bridge isn’t on this node.
								</p>
							{:else if members.length}
								{@render chips(members)}
							{:else}
								<p class="text-muted-foreground text-sm">No members</p>
							{/if}
						</section>
					{/if}
					{#if vlan && draft.bridge === initial.bridge}
						<div class="min-w-0 space-y-2">
							<div class="flex min-h-5 items-center justify-between gap-2">
								<span class="text-sm leading-none font-medium">VLAN Filtering</span>
								{@render hint(
									'VLAN Filtering',
									'Read from the bridge. Sylve doesn’t change it; set it up on the host.'
								)}
							</div>
							<p class="text-sm">
								{vlan.label}{#if vlan.detail}<span class="text-muted-foreground">
										· {vlan.detail}</span
									>{/if}
							</p>
						</div>
					{/if}
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if fixed}
					<p class="text-muted-foreground min-w-0 text-sm">
						{readOnly
							? 'You can view this switch but not change it.'
							: `${usageReason}, so it can’t change.`}
					</p>
					<Dialog.Close>
						{#snippet child({ props })}
							<Button {...props} variant="outline" class="h-9 shrink-0">Close</Button>
						{/snippet}
					</Dialog.Close>
				{:else}
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || !changed}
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
							{saved ? 'Saving…' : 'Adding…'}
						{:else}
							{saved ? 'Save Changes' : 'Add Switch'}
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
