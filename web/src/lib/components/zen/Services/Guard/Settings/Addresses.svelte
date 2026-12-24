<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setGuardSettings } from '$lib/api/services/guard';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { GuardSettings } from '$lib/types/services/guard';
	import { isRequestCancellation } from '$lib/utils/http';
	import { watch } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../../typing.svelte';
	import {
		FIELD_CLEARANCE,
		guardCode,
		neverBanEntries,
		revealFocused,
		rejectedEntry,
		requestError,
		SETTINGS_ERRORS,
		settingsDraft,
		settingsProblems,
		settingsRequest,
		type SettingsDraft,
		type SettingsField
	} from '../guard';

	let {
		hostname,
		settings,
		canModify,
		onSaved
	}: {
		hostname: string;
		settings: GuardSettings;
		canModify: boolean;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const first = settingsDraft(untrack(() => settings));

	let saved = $state<SettingsDraft>(first);
	let draft = $state<SettingsDraft>(structuredClone(first));
	let touched = $state<Partial<Record<SettingsField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<SettingsField, { message: string; value: string }>>>({});
	let locked = $derived(saving || !canModify);
	let issues = $derived(settingsProblems(draft));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let dirty = $derived(
		JSON.stringify(settingsRequest(draft)) !== JSON.stringify(settingsRequest(saved))
	);
	let pending = $derived(canModify && (dirty || saving || Boolean(saveError)));
	let form = $state<HTMLFormElement>();

	onDestroy(() => lifetime.abort());

	watch(
		() => pending,
		(now) => {
			if (now) revealFocused(form);
		},
		{ lazy: true }
	);

	watch(
		() => settings,
		(current) => {
			const next = settingsDraft(current);
			if (!dirty) draft = structuredClone(next);
			saved = next;
		},
		{ lazy: true }
	);

	function fieldValue(field: SettingsField): string {
		return JSON.stringify(settingsRequest(draft)[field]);
	}

	function problem(field: SettingsField): string {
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
			const response = await setGuardSettings(settingsRequest(value), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				saved = structuredClone(value);
				touched = {};
				attempted = false;
				serverErrors = {};
				toast.success('Guard settings saved', { position: 'bottom-center' });
				onSaved();
				return;
			}
			const code = guardCode(response);
			const detail = SETTINGS_ERRORS[code];
			if (detail) {
				const message =
					(detail.field === 'neverBan' &&
						rejectedEntry(response, neverBanEntries(value.neverBan))) ||
					detail.message;
				serverErrors[detail.field] = { message, value: fieldValue(detail.field) };
			} else saveError = requestError(response, 'The settings couldn’t be saved.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The settings couldn’t be saved.';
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

{#snippet header(field: SettingsField, text: string, help: string)}
	{@const error = problem(field)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{field}">{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, help)}
	</div>
{/snippet}

<form bind:this={form} class="space-y-4 {FIELD_CLEARANCE}" onsubmit={submit} novalidate>
	<section class="bg-card rounded-lg border" aria-labelledby="{id}-heading">
		<div class="flex items-center justify-between gap-2 border-b px-4 py-3">
			<h2 id="{id}-heading" class="text-sm font-semibold">Addresses</h2>
			{@render hint('Addresses', 'Which addresses Guard leaves alone, and how it groups IPv6.')}
		</div>
		<div class="space-y-4 p-4">
			<div class="min-w-0 space-y-2">
				{@render header(
					'neverBan',
					'Never Ban',
					'Addresses and networks Guard never bans, like 192.168.1.10 or 192.168.1.0/24. Put each on its own line.'
				)}
				<Textarea
					id="{id}-neverBan"
					value={draft.neverBan}
					rows={4}
					placeholder="One Address or Network per Line"
					class="font-mono text-sm"
					disabled={locked}
					spellcheck={false}
					oninput={(event) => (draft.neverBan = event.currentTarget.value)}
					onblur={() => (touched.neverBan = true)}
					aria-invalid={problem('neverBan') ? true : undefined}
					aria-describedby={problem('neverBan') ? `${id}-neverBan-error` : undefined}
				/>
			</div>
			<div class="min-w-0 space-y-2">
				{@render header(
					'ipv6Prefix',
					'IPv6 Prefix',
					'Failures and bans for an IPv6 address cover its whole network of this size, so moving to another address in it doesn’t help. 64 suits most networks. 32–128.'
				)}
				<div class="flex min-w-0">
					<span
						class="bg-muted text-muted-foreground border-input flex shrink-0 items-center rounded-l-md border border-r-0 px-3 font-mono text-sm"
						aria-hidden="true">/</span
					>
					<Input
						id="{id}-ipv6Prefix"
						value={draft.ipv6Prefix}
						placeholder="64"
						inputmode="numeric"
						class="min-w-0 rounded-l-none font-mono"
						disabled={locked}
						autocomplete="off"
						oninput={(event) => (draft.ipv6Prefix = event.currentTarget.value)}
						onblur={() => (touched.ipv6Prefix = true)}
						aria-invalid={problem('ipv6Prefix') ? true : undefined}
						aria-describedby={problem('ipv6Prefix') ? `${id}-ipv6Prefix-error` : undefined}
					/>
				</div>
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
							<span class="font-medium">Unsaved changes to Addresses.</span>
							Saving applies them right away.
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
