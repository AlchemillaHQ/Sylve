<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setGuardProtection } from '$lib/api/services/guard';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { GuardProtection, GuardScope } from '$lib/types/services/guard';
	import { isRequestCancellation } from '$lib/utils/http';
	import { watch } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Switch from '../../../System/Services/Switch.svelte';
	import { typing } from '../../../typing.svelte';
	import {
		FIELD_CLEARANCE,
		guardCode,
		revealFocused,
		PROTECTION_ERRORS,
		PROTECTION_NOT_FOUND,
		PROTECTIONS,
		protectionIcon,
		portsLabel,
		problemText,
		protectionDraft,
		protectionProblems,
		protectionRequest,
		requestError,
		UNIT_LABEL,
		units,
		type ProtectionDraft,
		type ProtectionField,
		type Unit
	} from '../guard';

	type DurationField = 'findTime' | 'banTime' | 'maxBanTime';

	let {
		hostname,
		protection,
		canModify,
		onSaved
	}: {
		hostname: string;
		protection: GuardProtection;
		canModify: boolean;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const first = protectionDraft(untrack(() => protection));
	const info = untrack(() => PROTECTIONS.find((entry) => entry.name === protection.name));
	const label = info?.label ?? untrack(() => protection.name);
	const icon = protectionIcon(untrack(() => protection.name));
	const description =
		untrack(() => protection.name) === 'ssh'
			? 'Counts failed SSH logins, read from /var/log/auth.log.'
			: 'Counts wrong passwords and unknown users when signing in to Sylve.';

	let saved = $state<ProtectionDraft>(first);
	let draft = $state<ProtectionDraft>(structuredClone(first));
	let touched = $state<Partial<Record<ProtectionField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<ProtectionField, { message: string; value: string }>>>(
		{}
	);
	let locked = $derived(saving || !canModify);
	let issues = $derived(protectionProblems(draft));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let dirty = $derived(
		JSON.stringify(protectionRequest(draft)) !== JSON.stringify(protectionRequest(saved))
	);
	let pending = $derived(canModify && (dirty || saving || Boolean(saveError)));
	let form = $state<HTMLFormElement>();
	let scopes = $derived<{ value: GuardScope; label: string; description: string }[]>([
		{
			value: 'ports',
			label: portsLabel(protection.ports),
			description: 'Banned addresses can still reach everything else on this node.'
		},
		{
			value: 'all',
			label: 'All Traffic from the Address',
			description: 'Banned addresses can’t reach anything on this node.'
		}
	]);

	onDestroy(() => lifetime.abort());

	watch(
		() => pending,
		(now) => {
			if (now) revealFocused(form);
		},
		{ lazy: true }
	);

	watch(
		() => protection,
		(current) => {
			const next = protectionDraft(current);
			if (!dirty) draft = structuredClone(next);
			saved = next;
		},
		{ lazy: true }
	);

	function fieldValue(field: ProtectionField): string {
		return JSON.stringify(protectionRequest(draft)[field]);
	}

	function problem(field: ProtectionField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === fieldValue(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function reset() {
		if (locked) return;
		draft = structuredClone($state.snapshot(saved));
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (locked || !valid || !dirty) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const value = $state.snapshot(draft);
		try {
			const response = await setGuardProtection(protection.name, protectionRequest(value), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				saved = structuredClone(value);
				touched = {};
				attempted = false;
				serverErrors = {};
				toast.success(`${label} protection saved`, { position: 'bottom-center' });
				onSaved();
				return;
			}
			const code = guardCode(response);
			const detail = code === PROTECTION_NOT_FOUND ? undefined : PROTECTION_ERRORS[code];
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
			} else saveError = requestError(response, 'The protection couldn’t be saved.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The protection couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet hint(text: string, help: string)}
	{@const helpId = `${id}-${text.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-help`}
	<span id={helpId} class="sr-only">{help}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {text}"
			aria-describedby={helpId}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" align="end" sideOffset={6} class="max-w-64 text-left leading-5">
			{help}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet header(field: ProtectionField, text: string, help: string, target = `${id}-${field}`)}
	{@const error = problem(field)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for={target}>{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, help)}
	</div>
{/snippet}

{#snippet duration(field: DurationField, off = false, name = '')}
	{@const value = draft[field]}
	<div class="flex min-w-0 gap-2">
		<Input
			id="{id}-{field}"
			value={value.amount}
			placeholder="Amount"
			inputmode="numeric"
			class="min-w-0 flex-1"
			aria-label={name || undefined}
			disabled={locked || off}
			autocomplete="off"
			oninput={(event) => (draft[field].amount = event.currentTarget.value)}
			onblur={() => (touched[field] = true)}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		/>
		<Select.Root
			type="single"
			value={value.unit}
			onValueChange={(next) => {
				draft[field].unit = next as Unit;
				touched[field] = true;
			}}
			disabled={locked || off}
		>
			<Select.Trigger class="bg-background dark:hover:bg-input/30 w-28 shrink-0" aria-label="Unit">
				{UNIT_LABEL[value.unit]}
			</Select.Trigger>
			<Select.Content>
				{#each units(value.unit) as unit (unit)}
					<Select.Item value={unit} label={UNIT_LABEL[unit]} />
				{/each}
			</Select.Content>
		</Select.Root>
	</div>
{/snippet}

<form bind:this={form} class="space-y-4 {FIELD_CLEARANCE}" onsubmit={submit} novalidate>
	<section class="bg-card rounded-lg border" aria-labelledby="{id}-heading">
		<div class="flex items-center justify-between gap-2 border-b px-4 py-3">
			<h2 id="{id}-heading" class="flex min-w-0 items-center gap-2 text-sm font-semibold">
				<span class="{icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"></span>
				<span class="truncate">{label}</span>
			</h2>
			{@render hint(label, description)}
		</div>
		<div class="space-y-4 p-4">
			{#if protection.problem}
				<p
					class="flex min-w-0 items-start gap-2.5 rounded-md border border-amber-500/40 bg-amber-500/5 px-3 py-2 text-sm"
					role="alert"
				>
					<span
						class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-words">{problemText(protection.problem)}</span>
				</p>
			{/if}
			<div class="flex min-w-0 items-center gap-2 rounded-md border py-1.5 pr-3 pl-1.5">
				{#if canModify}
					<Switch
						checked={draft.enabled}
						label="Watch {info?.watches ?? label}"
						busy={saving}
						onToggle={() => {
							draft.enabled = !draft.enabled;
							touched.enabled = true;
						}}
					/>
				{:else}
					<span class="flex h-9 w-12 shrink-0 items-center justify-center" aria-hidden="true">
						<span
							class="size-2 rounded-full {draft.enabled
								? 'bg-emerald-500'
								: 'bg-muted-foreground/50'}"
						></span>
					</span>
				{/if}
				<div class="grid min-w-0 flex-1">
					<span class="flex min-w-0 flex-wrap items-baseline gap-x-1 text-sm font-medium">
						{draft.enabled ? 'On' : 'Off'}
						{#if problem('enabled')}
							<span class="text-destructive text-xs font-normal">({problem('enabled')})</span>
						{/if}
					</span>
					<span class="text-muted-foreground text-xs">
						Turning this off lifts its bans until you turn it back on.
					</span>
				</div>
			</div>
			<div class="grid gap-4 @2xl:grid-cols-3">
				<div class="min-w-0 space-y-2">
					{@render header(
						'maxFailures',
						'Failures Before a Ban',
						'How many failures from one address within the window lead to a ban. 1–100.'
					)}
					<Input
						id="{id}-maxFailures"
						value={draft.maxFailures}
						placeholder="1–100"
						inputmode="numeric"
						disabled={locked}
						autocomplete="off"
						oninput={(event) => (draft.maxFailures = event.currentTarget.value)}
						onblur={() => (touched.maxFailures = true)}
						aria-invalid={problem('maxFailures') ? true : undefined}
						aria-describedby={problem('maxFailures') ? `${id}-maxFailures-error` : undefined}
					/>
				</div>
				<div class="min-w-0 space-y-2">
					{@render header(
						'findTime',
						'Window',
						'Failures older than this stop counting. 1 minute to 1 day.'
					)}
					{@render duration('findTime')}
				</div>
				<div class="min-w-0 space-y-2">
					{@render header(
						'banTime',
						'Ban Time',
						'How long a first ban lasts. 1 minute to 365 days.'
					)}
					{@render duration('banTime')}
				</div>
			</div>
			<div class="grid gap-4 @2xl:grid-cols-3">
				<div
					class="border-input dark:bg-input/30 flex min-h-9 min-w-0 items-center justify-between gap-2 rounded-md border px-3 py-1.5 shadow-xs @2xl:col-span-2"
				>
					<div class="flex min-w-0 items-center gap-2">
						<Checkbox
							id="{id}-escalate"
							checked={draft.escalate}
							disabled={locked}
							onCheckedChange={(value) => (draft.escalate = value === true)}
						/>
						<Label for="{id}-escalate">Ban Repeat Offenders for Longer</Label>
					</div>
					<div class="flex shrink-0 items-center gap-2">
						<span class="text-muted-foreground text-sm">Up To</span>
						{@render hint(
							'Ban Repeat Offenders for Longer',
							'Each new ban for the same address lasts twice as long as the one before, up to the longest ban next to this: at least the ban time, at most 365 days.'
						)}
					</div>
				</div>
				<div class="min-w-0 space-y-1">
					{@render duration('maxBanTime', !draft.escalate, 'Longest ban')}
					{#if problem('maxBanTime')}
						<p id="{id}-maxBanTime-error" class="text-destructive text-xs">
							{problem('maxBanTime')}
						</p>
					{/if}
				</div>
			</div>
			<div class="min-w-0 space-y-2">
				{@render header(
					'scope',
					'Block',
					'What a ban blocks in the Firewall. Sylve sign-ins are refused either way.',
					`${id}-scope-ports`
				)}
				<RadioGroup.Root
					value={draft.scope}
					onValueChange={(value) => (draft.scope = value as GuardScope)}
					disabled={locked}
					class="grid gap-2 @xl:grid-cols-2"
					aria-label="Block"
					aria-describedby={problem('scope') ? `${id}-scope-error` : undefined}
				>
					{#each scopes as option (option.value)}
						<label
							for="{id}-scope-{option.value}"
							class="has-[[data-state=checked]]:bg-muted/40 has-[[data-state=checked]]:border-primary flex min-w-0 flex-col gap-1 rounded-lg border p-2.5 {locked
								? 'cursor-not-allowed opacity-70'
								: 'cursor-pointer'}"
						>
							<span class="flex items-center justify-between gap-2">
								<span class="min-w-0 text-sm font-medium break-words">{option.label}</span>
								<RadioGroup.Item value={option.value} id="{id}-scope-{option.value}" />
							</span>
							<span class="text-muted-foreground text-xs leading-snug">{option.description}</span>
						</label>
					{/each}
				</RadioGroup.Root>
			</div>
		</div>
	</section>
	{#if pending}
		<div
			class="bg-zen-highlight border-zen-highlight-foreground/40 sticky bottom-4 z-10 flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3 shadow-lg"
		>
			<div class="min-w-0 flex-1 text-sm">
				{#if saveError}
					<p class="text-destructive break-words" role="alert">{saveError}</p>
				{:else}
					<p class="flex items-center gap-2">
						<span
							class="icon-[lucide--circle-dot] text-zen-highlight-foreground size-4 shrink-0"
							aria-hidden="true"
						></span>
						<span>
							<span class="font-medium">Unsaved changes to {label}.</span>
							{draft.enabled === saved.enabled
								? 'Saving applies them right away.'
								: draft.enabled
									? 'Saving turns it on right away.'
									: 'Saving turns it off and lifts its bans until it’s back on.'}
						</span>
					</p>
				{/if}
			</div>
			<div class="flex items-center gap-2">
				<Button
					type="button"
					variant="outline"
					class="dark:bg-background dark:hover:bg-muted h-9"
					disabled={saving || !dirty}
					onclick={reset}
				>
					Reset
				</Button>
				<Button
					type="submit"
					class="h-9 gap-2"
					disabled={saving || !dirty || (attempted && !valid)}
				>
					{#if saving}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
					{/if}
					{saving ? 'Saving…' : 'Save Changes'}
				</Button>
			</div>
		</div>
	{/if}
</form>
