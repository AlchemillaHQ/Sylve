<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createMdnsRecord, updateMdnsRecord } from '$lib/api/network/mdns';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { MdnsRecordWithManaged } from '$lib/types/network/mdns';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import Interfaces from '../Interfaces.svelte';
	import {
		NOT_FOUND,
		RECORD_ERRORS,
		recordDraft,
		recordProblems,
		recordRequest,
		requestError,
		SERVICE_TYPES,
		type InterfaceChoice,
		type RecordDraft,
		type RecordField
	} from '../mdns';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		record,
		records,
		choices,
		defaults,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		record?: MdnsRecordWithManaged;
		records: MdnsRecordWithManaged[];
		choices: InterfaceChoice[];
		defaults: string;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => record);
	const others = untrack(() => records);
	const initial = recordDraft(saved);

	let draft = $state<RecordDraft>(structuredClone(initial));
	let touched = $state<Partial<Record<RecordField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state(savedProblem());
	let locked = $derived(saving || readOnly);
	let issues = $derived(recordProblems(draft, others, saved?.id));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(recordRequest(draft)) !== JSON.stringify(recordRequest(initial))
	);

	onDestroy(() => lifetime.abort());

	function fieldValue(field: RecordField, from: RecordDraft = draft): string {
		return JSON.stringify(from[field]);
	}

	function savedProblem(): Partial<Record<RecordField, { message: string; value: string }>> {
		const detail = RECORD_ERRORS[saved?.problem ?? ''];
		return detail
			? { [detail.field]: { message: detail.message, value: fieldValue(detail.field, initial) } }
			: {};
	}

	function problem(field: RecordField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === fieldValue(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function reset() {
		draft = structuredClone(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = savedProblem();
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
		const payload = recordRequest(draft);
		const fallback = saved ? 'The record couldn’t be saved.' : 'The record couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateMdnsRecord(saved.id, payload, options)
				: await createMdnsRecord(payload, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? `${payload.name} saved` : `${payload.name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === NOT_FOUND) {
				toast.error(`${payload.name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = RECORD_ERRORS[errorCode(response)];
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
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
			class="z-60 max-w-72 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet header(field: RecordField, text: string, help: string, extra?: Snippet)}
	{@const error = problem(field)}
	<div class="flex min-h-6 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{field}">{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		<div class="flex items-center gap-1">
			{#if extra && !readOnly}
				{@render extra()}
			{/if}
			{@render hint(text, help)}
		</div>
	</div>
{/snippet}

{#snippet commonTypes()}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger disabled={locked}>
			{#snippet child({ props })}
				<Button
					{...props}
					type="button"
					variant="secondary"
					size="sm"
					class="h-6 gap-1.5 px-2 text-xs"
					disabled={locked}
				>
					<span class="icon-[lucide--list] size-3.5" aria-hidden="true"></span>
					Common Types
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="z-60 max-h-80 w-64 overflow-y-auto">
			{#each SERVICE_TYPES as service (service.type)}
				<DropdownMenu.Item
					onSelect={() => {
						draft.type = service.type;
						draft.port = String(service.port);
						touched.type = true;
						touched.port = true;
					}}
				>
					<span class="flex min-w-0 flex-1 items-baseline justify-between gap-2">
						<span class="truncate">{service.label}</span>
						<span class="text-muted-foreground font-mono text-xs">{service.type}</span>
					</span>
				</DropdownMenu.Item>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet field(
	key: 'name' | 'type' | 'port',
	placeholder: string,
	options: { mono?: boolean; numeric?: boolean } = {}
)}
	<Input
		id="{id}-{key}"
		value={draft[key]}
		{placeholder}
		class={options.mono ? 'font-mono' : ''}
		inputmode={options.numeric ? 'numeric' : undefined}
		disabled={locked}
		autocomplete="off"
		spellcheck={false}
		oninput={(event) => (draft[key] = event.currentTarget.value)}
		onblur={() => (touched[key] = true)}
		aria-invalid={problem(key) ? true : undefined}
		aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
	/>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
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
							{saved ? (readOnly ? saved.name : `Edit Record — ${saved.name}`) : 'New Record'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						A service this node advertises to other devices over mDNS.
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
				class="flex min-h-0 flex-1 flex-col"
				fade
				scrollbarYClasses="hidden"
				viewportProps={{
					class: 'min-h-0 flex-1 overscroll-contain',
					role: 'region',
					'aria-label': 'Record settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="min-w-0 space-y-2">
						{@render header(
							'name',
							'Name',
							'How the service appears on other devices, like Office Printer. Up to 63 bytes.'
						)}
						{@render field('name', 'Name Shown on the Network')}
					</div>
					<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_9rem]">
						<div class="min-w-0 space-y-2">
							{@render header(
								'type',
								'Service Type',
								'What kind of service it is, like _http._tcp for a website or _ipp._tcp for a printer. Devices browse for services by type.',
								commonTypes
							)}
							{@render field('type', 'Like _http._tcp', { mono: true })}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header('port', 'Port', 'The port the service listens on.')}
							{@render field('port', '1–65535', { mono: true, numeric: true })}
						</div>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'txt',
							'TXT Entries',
							'Extra details for the service, one per line: key=value like path=/admin, or a key on its own like color. Leave empty for none.'
						)}
						<Textarea
							id="{id}-txt"
							value={draft.txt}
							rows={3}
							placeholder="One key=value or key per Line"
							class="font-mono text-sm"
							disabled={locked}
							spellcheck={false}
							oninput={(event) => (draft.txt = event.currentTarget.value)}
							onblur={() => (touched.txt = true)}
							aria-invalid={problem('txt') ? true : undefined}
							aria-describedby={problem('txt') ? `${id}-txt-error` : undefined}
						/>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'interfaces',
							'Interfaces',
							'Advertise it only on these interfaces. Leave it empty to use the ones from mDNS Settings.'
						)}
						<Interfaces
							id="{id}-interfaces"
							{choices}
							selected={draft.interfaces}
							placeholder="Same as mDNS Settings ({defaults})"
							disabled={locked}
							invalid={Boolean(problem('interfaces'))}
							describedBy={problem('interfaces') ? `${id}-interfaces-error` : undefined}
							onChange={(next) => (draft.interfaces = next)}
						/>
					</div>
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			{#if readOnly}
				<p class="text-muted-foreground shrink-0 border-t p-4 text-sm">
					{saved?.managed
						? 'Samba advertises this record for its shares. Change it in Samba settings.'
						: 'You can view this record but not change it.'}
				</p>
			{:else}
				<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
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
							{saved ? 'Save Changes' : 'Add Record'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
