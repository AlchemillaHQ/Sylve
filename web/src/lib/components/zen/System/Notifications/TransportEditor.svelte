<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createNotificationTransport, updateNotificationTransport } from '$lib/api/notifications';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { User } from '$lib/types/auth';
	import type { NotificationTransportInput } from '$lib/types/notifications';
	import { isAPIResponse } from '$lib/utils/http';
	import { isValidEmail } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		httpProblem,
		problemOf,
		PUSHOVER_KEY,
		randomTopic,
		TYPES,
		type Field,
		type Transport,
		type TransportType
	} from './notifications';
	import TransportIcon from './TransportIcon.svelte';

	let {
		transport,
		users,
		onClose,
		onSaved
	}: {
		transport?: Transport;
		users: User[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => transport);
	const editing = original !== undefined;

	let type = $state<TransportType | ''>(original?.type ?? '');
	let name = $state(original?.name ?? '');
	let enabled = $state(original?.enabled ?? true);
	let baseUrl = $state(original?.ntfy?.baseUrl ?? 'https://ntfy.sh');
	let topic = $state(original?.ntfy?.topic ?? '');
	let token = $state('');
	let forgetToken = $state(false);
	let apiToken = $state('');
	let userKey = $state('');
	let host = $state(original?.email?.smtpHost ?? '');
	let port = $state(String(original?.email?.smtpPort ?? 587));
	let username = $state(original?.email?.smtpUsername ?? '');
	let password = $state('');
	let forgetPassword = $state(false);
	let from = $state(original?.email?.smtpFrom ?? '');
	let recipients = $state((original?.email?.recipients ?? []).join('\n'));
	let tls = $state(original?.email?.smtpUseTls ?? true);
	let webhook = $state(original?.discord?.webhookUrl ?? '');
	let revealed = $state(false);

	let touched = $state<Partial<Record<Field | 'type', boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let serverError = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let list = $derived(
		recipients
			.split(/[\n,]/)
			.map((entry) => entry.trim())
			.filter(Boolean)
	);
	let suggestions = $derived(
		[...new Set(users.map((user) => user.email.trim()).filter(Boolean))]
			.filter((email) => !list.includes(email))
			.sort((a, b) => a.localeCompare(b))
	);
	let savedToken = $derived(Boolean(original?.ntfy?.hasAuthToken));
	let savedPassword = $derived(Boolean(original?.email?.hasPassword));

	function build(): NotificationTransportInput {
		return {
			name: name.trim(),
			type: type as TransportType,
			enabled,
			ntfy:
				type === 'ntfy'
					? {
							baseUrl: baseUrl.trim(),
							topic: topic.trim(),
							...(token.trim() ? { authToken: token.trim() } : forgetToken ? { authToken: '' } : {})
						}
					: null,
			pushover:
				type === 'pushover'
					? {
							...(apiToken.trim() ? { apiToken: apiToken.trim() } : {}),
							...(userKey.trim() ? { userKey: userKey.trim() } : {})
						}
					: null,
			email:
				type === 'smtp'
					? {
							smtpHost: host.trim(),
							smtpPort: Number(port),
							smtpUsername: username.trim(),
							smtpFrom: from.trim(),
							smtpUseTls: tls,
							recipients: [...new Set(list)],
							...(password.trim()
								? { smtpPassword: password.trim() }
								: forgetPassword
									? { smtpPassword: '' }
									: {})
						}
					: null,
			discord: type === 'discord' ? { webhookUrl: webhook.trim() } : null
		};
	}

	let snapshot = $derived(JSON.stringify(build()));
	let issues = $derived.by(() => {
		const found: Partial<Record<Field | 'type', string>> = {};
		if (!type) found.type = 'Choose one';
		if (!name.trim()) found.name = 'Required';
		if (type === 'ntfy') {
			const problem = httpProblem(baseUrl, false);
			if (problem) found.baseUrl = problem;
			if (!topic.trim()) found.topic = 'Required';
			else if (!/^[A-Za-z0-9_-]{1,64}$/.test(topic.trim())) {
				found.topic = 'Up to 64 letters, digits, - and _';
			}
		}
		if (type === 'pushover') {
			if (!apiToken.trim() && !original?.pushover?.hasApiToken) found.apiToken = 'Required';
			else if (apiToken.trim() && !PUSHOVER_KEY.test(apiToken.trim())) {
				found.apiToken = '30 letters and digits';
			}
			if (!userKey.trim() && !original?.pushover?.hasUserKey) found.userKey = 'Required';
			else if (userKey.trim() && !PUSHOVER_KEY.test(userKey.trim())) {
				found.userKey = '30 letters and digits';
			}
		}
		if (type === 'smtp') {
			if (!host.trim()) found.host = 'Required';
			if (!/^\d+$/.test(port.trim()) || Number(port) < 1 || Number(port) > 65535) {
				found.port = '1 to 65535';
			}
			if (!from.trim()) found.from = 'Required';
			else if (!isValidEmail(from.trim())) found.from = 'Not a valid email address';
			if (!list.length) found.recipients = 'Required';
			else {
				const bad = list.find((entry) => !isValidEmail(entry));
				if (bad) found.recipients = `${bad} isn’t a valid email address`;
			}
		}
		if (type === 'discord') {
			if (!webhook.trim()) found.webhook = 'Required';
			else {
				const problem = httpProblem(webhook, true);
				if (problem) found.webhook = problem;
			}
		}
		return found;
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));

	function problem(field: Field | 'type'): string {
		if (field !== 'type' && serverError?.field === field && serverError.value === snapshot) {
			return serverError.message;
		}
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid) return;
		const label = name.trim();
		const fallback = editing
			? 'The changes couldn’t be saved.'
			: 'The transport couldn’t be added.';
		const value = snapshot;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const payload = build();
			const response = original
				? await updateNotificationTransport(original.id, payload)
				: await createNotificationTransport(payload);
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, fallback);
				if (found.field) serverError = { field: found.field, message: found.message, value };
				else {
					saveError = found.message;
					saveDetail = found.detail;
				}
				return;
			}
			toast.success(editing ? `Saved ${label}` : `Added ${label}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(
	field: Field,
	label: string,
	help: string,
	value: string,
	set: (next: string) => void,
	options: { placeholder?: string; mono?: boolean; secret?: boolean; className?: string } = {}
)}
	{@const issue = problem(field)}
	<FieldBlock id="{id}-{field}" {label} {help} error={issue} class={options.className ?? ''}>
		<div class="flex items-center gap-2">
			<Input
				id="{id}-{field}"
				type={options.secret && !revealed ? 'password' : 'text'}
				{value}
				placeholder={options.placeholder ?? label}
				autocomplete={options.secret ? 'new-password' : 'off'}
				spellcheck={false}
				class="min-w-0 flex-1 {options.mono ? 'font-mono placeholder:font-sans' : ''}"
				disabled={saving}
				oninput={(event) => set(event.currentTarget.value)}
				onblur={() => (touched[field] = true)}
				aria-invalid={issue ? true : undefined}
			/>
			{#if options.secret}
				<Button
					type="button"
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					disabled={saving}
					onclick={() => (revealed = !revealed)}
					aria-label={revealed ? 'Hide secrets' : 'Show secrets'}
					aria-pressed={revealed}
				>
					<span
						class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
						aria-hidden="true"
					></span>
				</Button>
			{/if}
		</div>
	</FieldBlock>
{/snippet}

<EditDialog
	title={original ? `Edit ${original.name}` : 'New Transport'}
	icon="icon-[lucide--send]"
	description="Choose where Sylve sends notifications."
	size="sm:max-w-2xl"
	action={editing ? 'Save Changes' : 'Add Transport'}
	busy={editing ? 'Saving…' : 'Adding…'}
	{saving}
	changed={!(attempted && !valid)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-type"
		label="Type"
		help={editing ? 'Create a new transport to use another type.' : 'Where notifications go.'}
		error={problem('type')}
		labelFor={false}
	>
		<div role="radiogroup" aria-labelledby="{id}-type-heading" class="grid gap-2 sm:grid-cols-2">
			{#each TYPES as option (option.value)}
				{@const selected = type === option.value}
				{@const locked = editing && !selected}
				<button
					type="button"
					role="radio"
					aria-checked={selected}
					aria-disabled={locked || saving ? 'true' : undefined}
					title={locked ? 'Create a new transport to use another type' : undefined}
					class="focus-visible:ring-ring grid gap-1 rounded-lg border p-3 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none {selected
						? 'border-zen-highlight-foreground bg-zen-highlight/40'
						: locked
							? 'cursor-help opacity-50'
							: 'hover:bg-muted/50'}"
					onclick={() => {
						if (locked || saving) return;
						type = option.value;
					}}
				>
					<span class="flex items-center gap-2 text-sm font-medium">
						<TransportIcon type={option.value} />
						{option.label}
					</span>
					<span class="text-muted-foreground text-xs leading-5">{option.summary}</span>
				</button>
			{/each}
		</div>
	</FieldBlock>

	{#if type}
		{#if type === 'smtp'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render text(
					'name',
					'Name',
					'Shown in Sylve, so you can tell transports apart.',
					name,
					(next) => (name = next)
				)}
				<FieldBlock
					id="{id}-username"
					label="Username"
					help="Only if the server needs you to sign in. Often your email address."
				>
					<Input
						id="{id}-username"
						value={username}
						placeholder="Optional"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (username = event.currentTarget.value)}
					/>
				</FieldBlock>
			</div>
		{:else}
			{@render text(
				'name',
				'Name',
				'Shown in Sylve, so you can tell transports apart.',
				name,
				(next) => (name = next)
			)}
		{/if}

		{#if type === 'ntfy'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render text(
					'baseUrl',
					'Server',
					'The ntfy server. Leave it as ntfy.sh unless you run your own.',
					baseUrl,
					(next) => (baseUrl = next),
					{ mono: true }
				)}
				<FieldBlock
					id="{id}-topic"
					label="Topic"
					help="Subscribe to this topic in the ntfy app. Anyone who knows it can read it, so keep it hard to guess."
					error={problem('topic')}
				>
					<div class="flex items-center gap-2">
						<Input
							id="{id}-topic"
							value={topic}
							placeholder="Topic"
							autocomplete="off"
							spellcheck={false}
							class="min-w-0 flex-1 font-mono placeholder:font-sans"
							disabled={saving}
							oninput={(event) => (topic = event.currentTarget.value)}
							onblur={() => (touched.topic = true)}
							aria-invalid={problem('topic') ? true : undefined}
						/>
						<Button
							type="button"
							variant="outline"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
							onclick={() => (topic = randomTopic())}
							aria-label="Make up a topic"
							title="Make up a topic"
						>
							<span class="icon-[lucide--dices] size-4" aria-hidden="true"></span>
						</Button>
					</div>
				</FieldBlock>
			</div>
			{@render text(
				'token',
				'Access Token',
				'Only needed if the topic is protected on your server.',
				token,
				(next) => (token = next),
				{ placeholder: savedToken && !forgetToken ? 'Unchanged' : 'Optional', secret: true }
			)}
			{#if savedToken}
				<Toggle
					id="{id}-forget-token"
					label="Forget the Saved Token"
					help="Send without a token from now on."
					checked={forgetToken}
					disabled={saving || Boolean(token.trim())}
					onChange={(value) => (forgetToken = value)}
				/>
			{/if}
		{:else if type === 'pushover'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render text(
					'apiToken',
					'Application Token',
					'The API token of a Pushover application you create for Sylve. 30 letters and digits.',
					apiToken,
					(next) => (apiToken = next),
					{
						placeholder: original?.pushover?.hasApiToken ? 'Unchanged' : 'Application Token',
						mono: true,
						secret: true
					}
				)}
				{@render text(
					'userKey',
					'User or Group Key',
					'Your Pushover user key, or a group key to reach several people. 30 letters and digits.',
					userKey,
					(next) => (userKey = next),
					{
						placeholder: original?.pushover?.hasUserKey ? 'Unchanged' : 'User or Group Key',
						mono: true,
						secret: true
					}
				)}
			</div>
		{:else if type === 'smtp'}
			<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_7rem]">
				{@render text(
					'host',
					'SMTP Server',
					'The mail server’s host name.',
					host,
					(next) => (host = next),
					{ mono: true }
				)}
				{@render text(
					'port',
					'Port',
					'Usually 587, or 465 for TLS from the start.',
					port,
					(next) => (port = next),
					{
						mono: true
					}
				)}
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				{@render text(
					'from',
					'From Address',
					'The address the emails come from.',
					from,
					(next) => (from = next)
				)}
				{@render text(
					'password',
					'Password',
					'Only if the server needs you to sign in.',
					password,
					(next) => (password = next),
					{ placeholder: savedPassword && !forgetPassword ? 'Unchanged' : 'Optional', secret: true }
				)}
			</div>
			{#if savedPassword}
				<Toggle
					id="{id}-forget-password"
					label="Forget the Saved Password"
					help="Send without signing in from now on."
					checked={forgetPassword}
					disabled={saving || Boolean(password.trim())}
					onChange={(value) => (forgetPassword = value)}
				/>
			{/if}
			<FieldBlock
				id="{id}-recipients"
				label="Recipients"
				help="One email address per line."
				error={problem('recipients')}
			>
				{#snippet extra()}
					{#if suggestions.length}
						<Select.Root
							type="single"
							value=""
							disabled={saving}
							onValueChange={(value) => {
								if (value) recipients = [...list, value].join('\n');
							}}
						>
							<Select.Trigger
								class="text-muted-foreground hover:text-foreground h-6 gap-1 border-none px-1.5 text-xs shadow-none"
								aria-label="Add a user’s email"
							>
								Add a User’s Email
							</Select.Trigger>
							<Select.Content class="z-60" align="end">
								{#each suggestions as email (email)}
									<Select.Item value={email} label={email}>{email}</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
					{/if}
				{/snippet}
				<Textarea
					id="{id}-recipients"
					value={recipients}
					placeholder="Recipients"
					rows={3}
					spellcheck={false}
					autocomplete="off"
					class="max-h-40 font-mono text-xs placeholder:font-sans"
					disabled={saving}
					oninput={(event) => (recipients = event.currentTarget.value)}
					onblur={() => (touched.recipients = true)}
					aria-invalid={problem('recipients') ? true : undefined}
				/>
			</FieldBlock>
		{:else if type === 'discord'}
			{@render text(
				'webhook',
				'Webhook URL',
				'In Discord, open the channel’s settings, then Integrations › Webhooks, and copy the URL.',
				webhook,
				(next) => (webhook = next),
				{ mono: true }
			)}
		{/if}

		<div class="grid gap-3 {type === 'smtp' ? 'sm:grid-cols-2' : ''}">
			{#if type === 'smtp'}
				<Toggle
					id="{id}-tls"
					label="Use STARTTLS"
					help="Encrypt the connection after connecting. Turn it off only for servers that don’t support it."
					checked={tls}
					disabled={saving}
					onChange={(value) => (tls = value)}
				/>
			{/if}
			<Toggle
				id="{id}-enabled"
				label="Send Notifications"
				help="Turn it off to stop sending here without deleting it."
				checked={enabled}
				disabled={saving}
				onChange={(value) => (enabled = value)}
			/>
		</div>
	{/if}
</EditDialog>
