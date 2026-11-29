<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveISCSIInitiator } from '$lib/api/iscsi/initiator';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { ISCSIInitiator, ISCSIInitiatorInput } from '$lib/types/iscsi/initiator';
	import type { ISCSIAuthMethod } from '$lib/types/iscsi/target';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		authMethod,
		chapSecretProblem,
		chapUserProblem,
		fieldError,
		iqnProblem,
		nicknameProblem,
		pendingApply,
		requestError,
		targetAddressProblem
	} from './iscsi';
	import SecretInput from './SecretInput.svelte';

	let {
		hostname,
		initiator,
		initiators,
		connected = false,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		initiator?: ISCSIInitiator;
		initiators: ISCSIInitiator[];
		connected?: boolean;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Draft = {
		nickname: string;
		targetAddress: string;
		targetName: string;
		initiatorName: string;
		authMethod: ISCSIAuthMethod;
		chapName: string;
		chapSecret: string;
		mutualChapName: string;
		mutualChapSecret: string;
	};
	type Choice = { value: ISCSIAuthMethod; label: string; icon: string; description: string };

	const AUTH_CHOICES: Choice[] = [
		{
			value: 'None',
			label: 'None',
			icon: 'icon-[lucide--shield-off]',
			description: 'Connect without signing in'
		},
		{
			value: 'CHAP',
			label: 'CHAP',
			icon: 'icon-[lucide--key-round]',
			description: 'Sign in to the target with a user name and secret'
		},
		{
			value: 'MutualCHAP',
			label: 'Mutual CHAP',
			icon: 'icon-[lucide--shield-check]',
			description: 'Sign in, and check that the target is the one you expect'
		}
	];
	const TABS = [
		{ value: 'general', label: 'General', icon: 'icon-[lucide--server]' },
		{ value: 'auth', label: 'Authentication', icon: 'icon-[lucide--key-round]' }
	] as const;
	type Tab = (typeof TABS)[number]['value'];
	const TAB_FIELDS: Record<Tab, string[]> = {
		general: ['nickname', 'targetAddress', 'targetName', 'initiatorName'],
		auth: ['authMethod', 'chapName', 'chapSecret', 'mutualChapName', 'mutualChapSecret']
	};

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => initiator);
	const others = untrack(() => initiators.filter((entry) => entry.id !== saved?.id));
	const keepChap = saved?.authMethod === 'CHAP' || saved?.authMethod === 'MutualCHAP';
	const keepMutual = saved?.authMethod === 'MutualCHAP';

	const initial: Draft = {
		nickname: saved?.nickname ?? '',
		targetAddress: saved?.targetAddress ?? '',
		targetName: saved?.targetName ?? '',
		initiatorName: saved?.initiatorName ?? '',
		authMethod: authMethod(saved?.authMethod ?? 'None'),
		chapName: saved?.chapName ?? '',
		chapSecret: '',
		mutualChapName: saved?.tgtChapName ?? '',
		mutualChapSecret: ''
	};

	let draft = $state<Draft>({ ...initial });
	let touched = $state<Record<string, boolean>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Record<string, { message: string; value: string }>>({});
	let tab = $state<Tab>('general');
	let confirming = $state(false);
	let locked = $derived(saving || readOnly);
	let title = $derived(saved?.nickname ?? '');

	let changed = $derived(
		!saved || JSON.stringify(normalized(draft)) !== JSON.stringify(normalized(initial))
	);
	let problems = $derived<Record<string, string>>({
		nickname:
			nicknameProblem(draft.nickname) ||
			(others.some((other) => other.nickname === draft.nickname.trim())
				? 'Another initiator uses this nickname'
				: ''),
		targetAddress: targetAddressProblem(draft.targetAddress),
		targetName: changedFrom('targetName') ? iqnProblem(draft.targetName) : '',
		initiatorName: changedFrom('initiatorName') ? iqnProblem(draft.initiatorName, false) : '',
		chapName: draft.authMethod === 'None' ? '' : chapUserProblem(draft.chapName),
		chapSecret: draft.authMethod === 'None' ? '' : chapSecretProblem(draft.chapSecret, keepChap),
		mutualChapName: draft.authMethod === 'MutualCHAP' ? chapUserProblem(draft.mutualChapName) : '',
		mutualChapSecret:
			draft.authMethod === 'MutualCHAP' ? chapSecretProblem(draft.mutualChapSecret, keepMutual) : ''
	});
	let valid = $derived(Object.values(problems).every((problem) => !problem));

	function changedFrom(key: 'targetName' | 'initiatorName'): boolean {
		return !saved || draft[key].trim() !== initial[key];
	}

	function normalized(value: Draft): Draft {
		const method = value.authMethod;
		return {
			nickname: value.nickname.trim(),
			targetAddress: value.targetAddress.trim(),
			targetName: value.targetName.trim(),
			initiatorName: value.initiatorName.trim(),
			authMethod: method,
			chapName: method === 'None' ? '' : value.chapName.trim(),
			chapSecret: method === 'None' ? '' : value.chapSecret,
			mutualChapName: method === 'MutualCHAP' ? value.mutualChapName.trim() : '',
			mutualChapSecret: method === 'MutualCHAP' ? value.mutualChapSecret : ''
		};
	}

	function problem(key: string): string {
		const value = key in draft ? String(draft[key as keyof Draft]) : '';
		const server = serverErrors[key];
		if (server && server.value === value) return server.message;
		const issue = problems[key] ?? '';
		if (!issue || attempted) return issue;
		return touched[key] && value.trim() ? issue : '';
	}

	function tabHasError(value: Tab): boolean {
		return TAB_FIELDS[value].some((key) => problem(key));
	}

	onDestroy(() => lifetime.abort());

	function reset() {
		if (locked) return;
		draft = { ...initial };
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function input(): ISCSIInitiatorInput {
		const value = normalized(draft);
		return {
			nickname: value.nickname,
			targetAddress: value.targetAddress,
			targetName: value.targetName,
			initiatorName: value.initiatorName,
			authMethod: value.authMethod,
			chapName: value.chapName,
			chapSecret: value.chapSecret,
			tgtChapName: value.mutualChapName,
			tgtChapSecret: value.mutualChapSecret
		};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (readOnly) return;
		attempted = true;
		if (saving || !valid || !changed) {
			if (!tabHasError(tab)) {
				const next = TABS.find((entry) => tabHasError(entry.value));
				if (next) tab = next.value;
			}
			return;
		}
		if (saved && connected) {
			confirming = true;
			return;
		}
		void save();
	}

	async function save() {
		confirming = false;
		saving = true;
		saveError = '';
		const name = draft.nickname.trim();
		try {
			const response = await saveISCSIInitiator(saved?.id ?? null, input(), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				if (pendingApply(response)) {
					toast.warning('Saved, but the session couldn’t be started yet.', {
						position: 'bottom-center'
					});
				} else {
					toast.success(saved ? `${name} saved` : `${name} added`, { position: 'bottom-center' });
				}
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response);
			if (detail && TABS.some((entry) => TAB_FIELDS[entry.value].includes(detail.field))) {
				serverErrors[detail.field] = {
					message: detail.message,
					value: String(draft[detail.field as keyof Draft])
				};
				const owner = TABS.find((entry) => TAB_FIELDS[entry.value].includes(detail.field));
				if (owner) tab = owner.value;
			} else {
				saveError = requestError(response, 'The initiator couldn’t be saved.');
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The initiator couldn’t be saved.';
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

{#snippet label(key: string, text: string, description: string)}
	{@const error = problem(key)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{key}">{text}</Label>
			{#if error}
				<span id="{id}-{key}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, description)}
	</div>
{/snippet}

{#snippet textField(
	key: keyof Draft,
	text: string,
	placeholder: string,
	description: string,
	mono = false
)}
	{@const error = problem(key)}
	<div class="min-w-0 space-y-2">
		{@render label(key, text, description)}
		<Input
			id="{id}-{key}"
			value={draft[key]}
			{placeholder}
			disabled={locked}
			autocomplete="off"
			autocapitalize="off"
			spellcheck={false}
			class={mono ? 'font-mono' : ''}
			oninput={(event) => {
				if (key !== 'authMethod') draft[key] = event.currentTarget.value;
			}}
			onblur={() => (touched[key] = true)}
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${key}-error` : undefined}
		/>
	</div>
{/snippet}

{#snippet secretField(key: 'chapSecret' | 'mutualChapSecret', text: string, keep: boolean)}
	{@const error = problem(key)}
	<div class="min-w-0 space-y-2">
		{@render label(key, text, 'CHAP secrets are 12 to 16 printable characters.')}
		<SecretInput
			id="{id}-{key}"
			value={draft[key]}
			placeholder={keep ? 'Unchanged' : '12 to 16 Characters'}
			disabled={locked}
			invalid={Boolean(error)}
			describedBy={error ? `${id}-${key}-error` : undefined}
			onChange={(value) => (draft[key] = value)}
			onBlur={() => (touched[key] = true)}
		/>
	</div>
{/snippet}

{#snippet scroller(text: string, content: Snippet)}
	<ScrollArea
		class="h-full"
		fade
		scrollbarYClasses="hidden"
		viewportProps={{
			class: 'overscroll-contain',
			role: 'region',
			'aria-label': text,
			tabindex: 0
		}}
	>
		<div class="px-4 pb-4">{@render content()}</div>
	</ScrollArea>
{/snippet}

{#snippet general()}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render textField(
			'nickname',
			'Nickname',
			'Backup Disk',
			'A short name for this connection. Sylve uses it to manage the session.'
		)}
		{@render textField(
			'targetAddress',
			'Target Address',
			'192.168.1.10',
			'The address of the iSCSI server, with an optional port, like 192.168.1.10:3260 or storage.example.com.',
			true
		)}
		<div class="sm:col-span-2">
			{@render textField(
				'targetName',
				'Target IQN',
				'iqn.2026-11.com.example:disk',
				'The name of the target on the server, as the server shows it.',
				true
			)}
		</div>
		<div class="sm:col-span-2">
			{@render textField(
				'initiatorName',
				'Initiator IQN',
				'Default',
				'Optional. The name this node presents to the target. The server may only allow certain names.',
				true
			)}
		</div>
	</div>
{/snippet}

{#snippet authentication()}
	<div class="space-y-5">
		<section class="space-y-3" aria-labelledby="{id}-authMethod-heading">
			<div class="flex min-h-5 items-center justify-between gap-2">
				<h3 id="{id}-authMethod-heading" class="text-sm font-medium">Authentication</h3>
				{@render hint(
					'Authentication',
					'How this node proves who it is to the target. It has to match the target’s settings.'
				)}
			</div>
			<RadioGroup.Root
				value={draft.authMethod}
				onValueChange={(value) => (draft.authMethod = authMethod(value))}
				disabled={locked}
				class="grid gap-2 sm:grid-cols-3"
				aria-labelledby="{id}-authMethod-heading"
			>
				{#each AUTH_CHOICES as choice (choice.value)}
					<label
						for="{id}-auth-{choice.value}"
						class="group has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-2 rounded-lg border p-3 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
					>
						<span class="flex items-center justify-between gap-2">
							<span
								class="bg-muted text-muted-foreground group-has-[[data-state=checked]]:bg-zen-highlight group-has-[[data-state=checked]]:text-zen-highlight-foreground flex size-8 items-center justify-center rounded-md"
								aria-hidden="true"
							>
								<span class="{choice.icon} size-4"></span>
							</span>
							<RadioGroup.Item value={choice.value} id="{id}-auth-{choice.value}" />
						</span>
						<span class="min-w-0 space-y-1">
							<span class="block text-sm leading-tight font-medium">{choice.label}</span>
							<span class="text-muted-foreground block text-xs leading-snug"
								>{choice.description}</span
							>
						</span>
					</label>
				{/each}
			</RadioGroup.Root>
		</section>
		{#if draft.authMethod !== 'None'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render textField(
					'chapName',
					'User',
					'Initiator',
					'The user name this node signs in with, as set on the target.'
				)}
				{@render secretField('chapSecret', 'Secret', keepChap)}
			</div>
		{/if}
		{#if draft.authMethod === 'MutualCHAP'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render textField(
					'mutualChapName',
					'Target User',
					'Target',
					'The user name the target presents back to this node.'
				)}
				{@render secretField('mutualChapSecret', 'Target Secret', keepMutual)}
			</div>
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:h-[min(34rem,90dvh)] sm:max-w-2xl"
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
							{saved ? (readOnly ? title : `Edit Initiator — ${title}`) : 'New Initiator'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{readOnly
							? `The settings of the iSCSI initiator ${title}.`
							: saved
								? `Change the settings of the iSCSI initiator ${title}.`
								: 'Connect this node to an iSCSI target.'}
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
			<Tabs.Root bind:value={tab} class="min-h-0 min-w-0 flex-1 gap-0">
				<div class="shrink-0 px-4 pt-4">
					<Tabs.List class="mb-4 w-full">
						{#each TABS as entry (entry.value)}
							{@const error = tabHasError(entry.value)}
							<Tabs.Trigger
								value={entry.value}
								class="gap-1 px-1 text-xs sm:gap-1.5 sm:px-2 sm:text-sm"
								aria-label={error ? `${entry.label}: has errors` : undefined}
							>
								<span class="{entry.icon} size-3.5" aria-hidden="true"></span>{entry.label}
								{#if error}
									<span class="bg-destructive size-1.5 shrink-0 rounded-full" aria-hidden="true"
									></span>
								{/if}
							</Tabs.Trigger>
						{/each}
					</Tabs.List>
				</div>
				<Tabs.Content value="general" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('General', general)}
				</Tabs.Content>
				<Tabs.Content value="auth" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('Authentication', authentication)}
				</Tabs.Content>
			</Tabs.Root>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if readOnly}
					<p class="text-muted-foreground text-sm">
						You can view this initiator but not change it.
					</p>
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
						{/if}
						{#if saved}
							{saving ? 'Saving…' : 'Save Changes'}
						{:else}
							{saving ? 'Adding…' : 'Add Initiator'}
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

{#if confirming}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) confirming = false;
		}}
	>
		<AlertDialog.Content>
			<AlertDialog.Header class="text-left">
				<AlertDialog.Title>Reconnect Initiator?</AlertDialog.Title>
				<AlertDialog.Description class="text-pretty">
					Saving disconnects and reconnects {title}, so its disks are briefly unavailable.
				</AlertDialog.Description>
			</AlertDialog.Header>
			<AlertDialog.Footer>
				<AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
				<AlertDialog.Action onclick={() => void save()}>Save and Reconnect</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
