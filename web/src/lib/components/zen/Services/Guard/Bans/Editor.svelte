<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createGuardBan } from '$lib/api/services/guard';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { GuardProtection, GuardProtectionName } from '$lib/types/services/guard';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../../typing.svelte';
	import {
		BAN_DURATIONS,
		BAN_ERRORS,
		banProblems,
		banRequest,
		exemptMessage,
		guardCode,
		protectionLabel,
		requestError,
		type BanDraft,
		type BanField
	} from '../guard';

	let {
		hostname,
		protections,
		ipv6Prefix,
		onClose,
		onSaved
	}: {
		hostname: string;
		protections: GuardProtection[];
		ipv6Prefix: number | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const choices = untrack(() => protections.map((protection) => protection.name));

	let draft = $state<BanDraft>({
		protection: choices[0] ?? 'sylve',
		address: '',
		duration: BAN_DURATIONS[1].value
	});
	let touched = $state<Partial<Record<BanField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<BanField, { message: string; value: string }>>>({});
	let issues = $derived(banProblems(draft));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let durationLabel = $derived(
		BAN_DURATIONS.find((entry) => entry.value === draft.duration)?.label ?? ''
	);

	onDestroy(() => lifetime.abort());

	function fieldValue(field: BanField): string {
		return JSON.stringify(banRequest(draft)[field]);
	}

	function problem(field: BanField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === fieldValue(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (saving || !valid || !choices.length) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const payload = banRequest(draft);
		try {
			const response = await createGuardBan(payload, { hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${payload.address} banned`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const exempt = exemptMessage(response);
			const detail = BAN_ERRORS[guardCode(response)];
			if (exempt) {
				serverErrors.address = { message: exempt, value: fieldValue('address') };
			} else if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
			} else saveError = requestError(response, 'The address couldn’t be banned.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The address couldn’t be banned.';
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

{#snippet header(field: BanField, text: string, help: string)}
	{@const error = problem(field)}
	<div class="flex min-h-6 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{field}">{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, help)}
	</div>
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
							class="icon-[lucide--shield-ban] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						Ban an Address
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						Ban an address or network by hand.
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
			<div class="min-h-0 flex-1 space-y-5 overflow-y-auto p-4">
				<div class="min-w-0 space-y-2">
					{@render header(
						'address',
						'Address or Network',
						`One address, like 203.0.113.5, or a network, like 203.0.113.0/24.${ipv6Prefix ? ` An IPv6 address bans its whole /${ipv6Prefix} network.` : ''}`
					)}
					<Input
						id="{id}-address"
						value={draft.address}
						placeholder="203.0.113.5 or 203.0.113.0/24"
						class="font-mono"
						disabled={saving}
						autocomplete="off"
						spellcheck={false}
						oninput={(event) => (draft.address = event.currentTarget.value)}
						onblur={() => (touched.address = true)}
						aria-invalid={problem('address') ? true : undefined}
						aria-describedby={problem('address') ? `${id}-address-error` : undefined}
					/>
				</div>
				<div class="grid gap-4 sm:grid-cols-2">
					<div class="min-w-0 space-y-2">
						{@render header(
							'protection',
							'Protection',
							'Which protection the ban belongs to. It blocks what that protection blocks. Only protections that are on can ban.'
						)}
						<Select.Root
							type="single"
							value={draft.protection}
							onValueChange={(value) => (draft.protection = value as GuardProtectionName)}
							disabled={saving}
						>
							<Select.Trigger
								id="{id}-protection"
								class="bg-background dark:hover:bg-input/30 w-full"
								aria-invalid={problem('protection') ? true : undefined}
								aria-describedby={problem('protection') ? `${id}-protection-error` : undefined}
							>
								{protectionLabel(draft.protection)}
							</Select.Trigger>
							<Select.Content class="z-60">
								{#each choices as name (name)}
									<Select.Item value={name} label={protectionLabel(name)} />
								{/each}
							</Select.Content>
						</Select.Root>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header('duration', 'Ban For', 'How long the ban lasts.')}
						<Select.Root
							type="single"
							value={draft.duration}
							onValueChange={(value) => (draft.duration = value)}
							disabled={saving}
						>
							<Select.Trigger
								id="{id}-duration"
								class="bg-background dark:hover:bg-input/30 w-full"
								aria-invalid={problem('duration') ? true : undefined}
								aria-describedby={problem('duration') ? `${id}-duration-error` : undefined}
							>
								{durationLabel}
							</Select.Trigger>
							<Select.Content class="z-60">
								{#each BAN_DURATIONS as entry (entry.value)}
									<Select.Item value={entry.value} label={entry.label} />
								{/each}
							</Select.Content>
						</Select.Root>
					</div>
				</div>
			</div>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-end gap-3 border-t p-4">
				<Button type="submit" class="h-9 gap-2" disabled={saving || (attempted && !valid)}>
					{#if saving}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Banning…
					{:else}
						Ban Address
					{/if}
				</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
