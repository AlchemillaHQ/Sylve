<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { editWireGuardServer, initWireGuardServer } from '$lib/api/network/wireguard';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type { SwitchList } from '$lib/types/network/switch';
	import type { WireGuardServer } from '$lib/types/network/wireguard';
	import { isRequestCancellation } from '$lib/utils/http';
	import { randomPrivateIPv4Range, randomPrivateIPv6Range } from '$lib/utils/inet';
	import { generateKeypair } from '$lib/utils/network/wireguard';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import { firewallInterfaceChoices } from '../../Firewall/rules';
	import {
		requestError,
		SETTINGS_ERRORS,
		settingsDraft,
		settingsProblems,
		settingsRequest,
		type SettingsDraft,
		type SettingsField
	} from './server';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		server,
		interfaces,
		switches,
		firewallOn,
		onClose,
		onSaved
	}: {
		hostname: string;
		server?: WireGuardServer;
		interfaces: Iface[];
		switches: SwitchList | null;
		firewallOn: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Action = { icon: string; text: string; run: () => void };

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => server);
	const initial = settingsDraft(saved);

	let draft = $state<SettingsDraft>({ ...initial });
	let touched = $state<Partial<Record<SettingsField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let revealed = $state(false);
	let serverErrors = $state<Partial<Record<SettingsField, { message: string; value: string }>>>({});
	let issues = $derived(settingsProblems(draft));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(settingsRequest(draft)) !== JSON.stringify(settingsRequest(initial))
	);
	const choices = firewallInterfaceChoices(
		untrack(() => interfaces),
		untrack(() => switches),
		[initial.masqueradeIPv4Interface, initial.masqueradeIPv6Interface].filter(Boolean)
	).filter((choice) => choice.value !== 'wgs0');
	let firewallUsed = $derived(
		draft.allowWireGuardPort ||
			Boolean(draft.masqueradeIPv4Interface || draft.masqueradeIPv6Interface)
	);

	onDestroy(() => lifetime.abort());

	function problem(field: SettingsField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === String(draft[field])) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function reset() {
		draft = { ...initial };
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const payload = settingsRequest(draft);
		const fallback = saved ? 'The settings couldn’t be saved.' : 'The server couldn’t be set up.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await editWireGuardServer(payload, options)
				: await initWireGuardServer(payload, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? 'Server settings saved' : 'WireGuard server set up', {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const detail = SETTINGS_ERRORS[errorCode(response)];
			if (detail) {
				serverErrors[detail.field] = {
					message: detail.message,
					value: String(draft[detail.field])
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
			class="z-60 max-w-72 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet header(field: SettingsField, text: string, help: string, action?: Action)}
	{@const error = problem(field)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{field}">{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		<div class="flex items-center gap-1">
			{#if action}
				<Button
					type="button"
					variant="secondary"
					size="sm"
					class="h-6 gap-1.5 px-2 text-xs"
					disabled={saving}
					onclick={action.run}
				>
					<span class="{action.icon} size-3.5" aria-hidden="true"></span>
					{action.text}
				</Button>
			{/if}
			{@render hint(text, help)}
		</div>
	</div>
{/snippet}

{#snippet masquerade(field: 'masqueradeIPv4Interface' | 'masqueradeIPv6Interface', label: string)}
	{@const selected = choices.find((choice) => choice.value === draft[field])}
	<Select.Root
		type="single"
		value={draft[field]}
		onValueChange={(next) => {
			draft[field] = next;
			touched[field] = true;
		}}
		disabled={saving}
	>
		<Select.Trigger
			id="{id}-{field}"
			class="bg-background dark:hover:bg-input/30 w-full"
			aria-label={label}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		>
			{#if selected}
				<span class="flex min-w-0 items-baseline gap-2">
					<span class="truncate">{selected.label}</span>
					{#if selected.label !== selected.value}
						<span class="text-muted-foreground truncate font-mono text-xs">{selected.value}</span>
					{/if}
				</span>
			{:else}
				<span class="text-muted-foreground">Off</span>
			{/if}
		</Select.Trigger>
		<Select.Content>
			<Select.Item value="" label="Off" />
			{#each choices as choice (choice.value)}
				<Select.Item value={choice.value} label={choice.label} disabled={Boolean(choice.blocked)}>
					<div class="grid min-w-0">
						<span class="truncate">{choice.label}</span>
						<span class="text-muted-foreground truncate text-xs">
							{choice.blocked || choice.detail}
						</span>
					</div>
				</Select.Item>
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl"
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
							class="{saved
								? 'icon-[lucide--settings]'
								: 'icon-[simple-icons--wireguard]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						{saved ? 'Server Settings' : 'Set Up WireGuard Server'}
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						The port, addresses and firewall settings of the WireGuard server.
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
					'aria-label': 'Server settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="min-w-0 space-y-2">
							{@render header(
								'port',
								'Listen Port',
								'The UDP port peers connect to. Peers need it in their Endpoint.'
							)}
							<Input
								id="{id}-port"
								value={draft.port}
								inputmode="numeric"
								placeholder="1–65535"
								disabled={saving}
								autocomplete="off"
								oninput={(event) => (draft.port = event.currentTarget.value)}
								onblur={() => (touched.port = true)}
								aria-invalid={problem('port') ? true : undefined}
								aria-describedby={problem('port') ? `${id}-port-error` : undefined}
							/>
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'mtu',
								'MTU',
								'The largest packet the tunnel carries. 1420 suits most links; lower it if large transfers stall. IPv6 needs at least 1280.'
							)}
							<Input
								id="{id}-mtu"
								value={draft.mtu}
								inputmode="numeric"
								placeholder="576–9000"
								disabled={saving}
								autocomplete="off"
								oninput={(event) => (draft.mtu = event.currentTarget.value)}
								onblur={() => (touched.mtu = true)}
								aria-invalid={problem('mtu') ? true : undefined}
								aria-describedby={problem('mtu') ? `${id}-mtu-error` : undefined}
							/>
						</div>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'addresses',
							'Addresses',
							'The server’s address in each tunnel network, one per line, like 10.210.0.1/24. Peers get addresses inside these networks.',
							{
								icon: 'icon-[lucide--dices]',
								text: 'Pick Random',
								run: () => {
									draft.addresses = `${randomPrivateIPv4Range()}\n${randomPrivateIPv6Range()}`;
									touched.addresses = true;
								}
							}
						)}
						<Textarea
							id="{id}-addresses"
							value={draft.addresses}
							rows={3}
							placeholder="One Network per Line"
							class="font-mono text-sm"
							disabled={saving}
							spellcheck={false}
							oninput={(event) => (draft.addresses = event.currentTarget.value)}
							onblur={() => (touched.addresses = true)}
							aria-invalid={problem('addresses') ? true : undefined}
							aria-describedby={problem('addresses') ? `${id}-addresses-error` : undefined}
						/>
					</div>
					<div class="min-w-0 space-y-2">
						{@render header(
							'privateKey',
							'Private Key',
							saved
								? 'Leave it empty to keep the current key. A new key changes the server’s public key, so every peer needs a new config.'
								: 'Leave it empty and Sylve generates one.',
							{
								icon: 'icon-[lucide--key-round]',
								text: 'Generate',
								run: async () => {
									draft.privateKey = (await generateKeypair()).privateKey;
									touched.privateKey = true;
								}
							}
						)}
						<div class="relative">
							<Input
								id="{id}-privateKey"
								type={revealed ? 'text' : 'password'}
								value={draft.privateKey}
								placeholder={saved ? 'Keep the Current Key' : 'Generate One'}
								class="pr-10 font-mono"
								disabled={saving}
								autocomplete="new-password"
								spellcheck={false}
								oninput={(event) => (draft.privateKey = event.currentTarget.value)}
								onblur={() => (touched.privateKey = true)}
								aria-invalid={problem('privateKey') ? true : undefined}
								aria-describedby={problem('privateKey') ? `${id}-privateKey-error` : undefined}
							/>
							<Button
								type="button"
								variant="ghost"
								size="icon"
								class="text-muted-foreground absolute top-0 right-0 size-9"
								aria-label={revealed ? 'Hide' : 'Show'}
								aria-pressed={revealed ? 'true' : 'false'}
								onclick={() => (revealed = !revealed)}
							>
								<span
									class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
									aria-hidden="true"
								></span>
							</Button>
						</div>
					</div>
					<section class="space-y-3">
						<div class="grid gap-4 sm:grid-cols-2">
							<div class="min-w-0 space-y-2">
								{@render header(
									'masqueradeIPv4Interface',
									'Masquerade IPv4',
									'Lets peers reach other networks through this interface, sharing its IPv4 address.'
								)}
								{@render masquerade('masqueradeIPv4Interface', 'Masquerade IPv4')}
							</div>
							<div class="min-w-0 space-y-2">
								{@render header(
									'masqueradeIPv6Interface',
									'Masquerade IPv6',
									'Lets peers reach other networks through this interface, sharing its IPv6 address.'
								)}
								{@render masquerade('masqueradeIPv6Interface', 'Masquerade IPv6')}
							</div>
						</div>
						<div
							class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2"
						>
							<div class="flex min-w-0 items-center gap-2.5">
								<Checkbox
									id="{id}-allow"
									checked={draft.allowWireGuardPort}
									disabled={saving}
									onCheckedChange={(value) => (draft.allowWireGuardPort = value === true)}
								/>
								<Label for="{id}-allow" class="leading-snug">Open the Port in the Firewall</Label>
							</div>
							{@render hint(
								'Open the Port in the Firewall',
								'Adds a rule that lets peers reach the listen port from any interface. Without it, the firewall may block them.'
							)}
						</div>
						{#if firewallUsed && !firewallOn}
							<p class="text-muted-foreground flex items-start gap-2 text-xs" role="note">
								<span class="icon-[lucide--info] mt-0.5 size-3.5 shrink-0" aria-hidden="true"
								></span>
								The firewall is off, so the port rule and masquerading do nothing until it’s on.
							</p>
						{/if}
					</section>
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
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
						{saved ? 'Saving…' : 'Setting Up…'}
					{:else}
						{saved ? 'Save Changes' : 'Set Up Server'}
					{/if}
				</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
