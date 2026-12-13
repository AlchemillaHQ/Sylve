<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { wireGuardClients } from '$lib/api/network/wireguard';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { WireGuardClient } from '$lib/types/network/wireguard';
	import { isRequestCancellation } from '$lib/utils/http';
	import {
		generateKeypair,
		generatePresharedKey,
		publicKeyFromPrivate
	} from '$lib/utils/network/wireguard';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import { lines } from '../Server/server';
	import {
		CLIENT_ERRORS,
		clientDraft,
		clientProblems,
		clientRequest,
		freeFIB,
		fullTunnels,
		NOT_FOUND,
		parseConfig,
		requestError,
		type ClientDraft,
		type ClientField
	} from './clients';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		client,
		clients,
		fibs,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		client?: WireGuardClient;
		clients: WireGuardClient[];
		fibs: number;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Action = { icon: string; text: string; run: () => void };

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => client);
	const others = untrack(() => clients);
	const tables = untrack(() => fibs);
	const initial = clientDraft(saved);

	let draft = $state<ClientDraft>({ ...initial });
	let touched = $state<Partial<Record<ClientField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let pasting = $state(false);
	let imported = $state<{ source: string; before: ClientDraft } | null>(null);
	let fileInput = $state<HTMLInputElement>();
	let revealed = $state<Partial<Record<'privateKey' | 'preSharedKey', boolean>>>({});
	let serverErrors = $state<Partial<Record<ClientField, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let issues = $derived(clientProblems(draft, others, tables, saved?.id));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(clientRequest(draft)) !== JSON.stringify(clientRequest(initial))
	);
	let publicKey = $derived(
		draft.privateKey.trim()
			? publicKeyFromPrivate(draft.privateKey.trim())
			: (saved?.publicKey ?? '')
	);

	onDestroy(() => lifetime.abort());

	function problem(field: ClientField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === String(draft[field])) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	function pickTable() {
		const tunnels = fullTunnels(lines(draft.allowedIPs), draft.routeAllowedIPs);
		if ((tunnels.v4 || tunnels.v6) && draft.fib.trim() === '0') {
			draft.fib = String(freeFIB(others, tables, saved?.id));
		}
	}

	function applyConfig(text: string, source: string) {
		const parsed = parseConfig(text);
		if (!Object.keys(parsed).length) {
			toast.error(`No WireGuard settings found in ${source}`, { position: 'bottom-center' });
			return;
		}
		imported = { source, before: { ...draft } };
		draft = { ...draft, ...parsed };
		pasting = false;
		pickTable();
	}

	function undoImport() {
		if (!imported) return;
		draft = { ...imported.before };
		imported = null;
	}

	async function importFile(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		try {
			applyConfig(await file.text(), file.name);
		} catch {
			toast.error(`${file.name} couldn’t be read`, { position: 'bottom-center' });
		}
	}

	function reset() {
		draft = { ...initial };
		imported = null;
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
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
		const payload = clientRequest(draft);
		const fallback = saved ? 'The client couldn’t be saved.' : 'The client couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await wireGuardClients.edit(saved.id, payload, options)
				: await wireGuardClients.create(payload, options);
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
			const detail = CLIENT_ERRORS[errorCode(response)];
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

{#snippet tool(action: Action)}
	<Button
		type="button"
		variant="secondary"
		size="sm"
		class="h-6 gap-1.5 px-2 text-xs"
		disabled={locked}
		onclick={action.run}
	>
		<span class="{action.icon} size-3.5" aria-hidden="true"></span>
		{action.text}
	</Button>
{/snippet}

{#snippet header(field: ClientField, text: string, help: string, action?: Action)}
	{@const error = problem(field)}
	<div class="flex min-h-6 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{field}">{text}</Label>
			{#if error}
				<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		<div class="flex items-center gap-1">
			{#if action && !readOnly}
				{@render tool(action)}
			{/if}
			{@render hint(text, help)}
		</div>
	</div>
{/snippet}

{#snippet field(
	key: 'name' | 'endpointHost' | 'endpointPort' | 'listenPort' | 'peerPublicKey' | 'mtu' | 'metric',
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

{#snippet networks(key: 'allowedIPs' | 'addresses', placeholder: string)}
	<Textarea
		id="{id}-{key}"
		value={draft[key]}
		rows={2}
		{placeholder}
		class="font-mono text-sm"
		disabled={locked}
		spellcheck={false}
		oninput={(event) => (draft[key] = event.currentTarget.value)}
		onblur={() => {
			touched[key] = true;
			if (key === 'allowedIPs') pickTable();
		}}
		aria-invalid={problem(key) ? true : undefined}
		aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
	/>
{/snippet}

{#snippet secret(key: 'privateKey' | 'preSharedKey', placeholder: string)}
	<div class="relative">
		<Input
			id="{id}-{key}"
			type={revealed[key] ? 'text' : 'password'}
			value={draft[key]}
			{placeholder}
			class="pr-10 font-mono"
			disabled={locked}
			autocomplete="new-password"
			spellcheck={false}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => (touched[key] = true)}
			aria-invalid={problem(key) ? true : undefined}
			aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
		/>
		<Button
			type="button"
			variant="ghost"
			size="icon"
			class="text-muted-foreground absolute top-0 right-0 size-9"
			aria-label={revealed[key] ? 'Hide' : 'Show'}
			aria-pressed={revealed[key] ? 'true' : 'false'}
			onclick={() => (revealed[key] = !revealed[key])}
		>
			<span
				class="{revealed[key] ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
				aria-hidden="true"
			></span>
		</Button>
	</div>
{/snippet}

{#snippet toggle(
	key: 'routeAllowedIPs' | 'persistentKeepalive' | 'enabled',
	text: string,
	help: string
)}
	<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
		<div class="flex min-w-0 items-center gap-2.5">
			<Checkbox
				id="{id}-{key}"
				checked={draft[key]}
				disabled={locked}
				onCheckedChange={(value) => {
					draft[key] = value === true;
					if (key === 'routeAllowedIPs') pickTable();
				}}
			/>
			<Label for="{id}-{key}" class="leading-snug">{text}</Label>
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
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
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
							{saved ? (readOnly ? saved.name : `Edit Client — ${saved.name}`) : 'New Client'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						A tunnel from this node to a remote WireGuard server.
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
					'aria-label': 'Client settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					{#if !readOnly}
						<input
							bind:this={fileInput}
							type="file"
							accept=".conf,.txt"
							class="hidden"
							onchange={importFile}
						/>
						<div class="space-y-2">
							<div
								class="flex min-h-9 flex-wrap items-center justify-between gap-x-3 gap-y-1.5 rounded-md border px-3 py-1.5 {imported
									? 'border-emerald-500/40 bg-emerald-500/5'
									: ''}"
								role={imported ? 'status' : undefined}
							>
								<div class="flex min-w-0 items-center gap-2.5">
									{#if imported}
										<span
											class="icon-[lucide--file-check] size-4 shrink-0 text-emerald-600 dark:text-emerald-400"
											aria-hidden="true"
										></span>
										<span class="min-w-0 truncate text-sm">
											Filled in from <span class="font-medium">{imported.source}</span>
										</span>
									{:else}
										<span
											class="icon-[lucide--file-input] text-muted-foreground size-4 shrink-0"
											aria-hidden="true"
										></span>
										<span class="text-sm">Import a Config</span>
										{@render hint(
											'Import a Config',
											'Fill in the fields from the .conf file the remote server gave you.'
										)}
									{/if}
								</div>
								<div class="flex items-center gap-1">
									{#if imported}
										{@render tool({ icon: 'icon-[lucide--undo-2]', text: 'Undo', run: undoImport })}
									{/if}
									{@render tool({
										icon: 'icon-[lucide--upload]',
										text: 'Upload File',
										run: () => fileInput?.click()
									})}
									{@render tool({
										icon: 'icon-[lucide--clipboard-paste]',
										text: pasting ? 'Cancel' : 'Paste Text',
										run: () => (pasting = !pasting)
									})}
								</div>
							</div>
							{#if pasting}
								<Textarea
									rows={4}
									placeholder="Paste the Config Here"
									class="font-mono text-xs"
									aria-label="WireGuard config"
									spellcheck={false}
									onpaste={(event) => {
										const text = event.clipboardData?.getData('text') ?? '';
										if (!text) return;
										event.preventDefault();
										applyConfig(text, 'pasted text');
									}}
									onblur={(event) => {
										if (event.currentTarget.value.trim()) {
											applyConfig(event.currentTarget.value, 'pasted text');
										}
									}}
								/>
							{/if}
						</div>
					{/if}
					<div class="min-w-0 space-y-2">
						{@render header(
							'name',
							'Name',
							'How the tunnel is shown in Sylve, like Office or Cloud Provider.'
						)}
						{@render field('name', 'Tunnel Name')}
					</div>
					<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_9rem]">
						<div class="min-w-0 space-y-2">
							{@render header(
								'endpointHost',
								'Remote Host',
								'The remote WireGuard server, by host name or IP address, like vpn.example.com.'
							)}
							{@render field('endpointHost', 'Host Name or Address', { mono: true })}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'endpointPort',
								'Remote Port',
								'The UDP port the remote server listens on.'
							)}
							{@render field('endpointPort', '1–65535', { mono: true, numeric: true })}
						</div>
					</div>
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="min-w-0 space-y-2">
							{@render header(
								'addresses',
								'Addresses',
								'This node’s addresses inside the tunnel, one per line, as the remote server assigned them, like 10.0.0.2/32.'
							)}
							{@render networks('addresses', 'One Address per Line')}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'allowedIPs',
								'Allowed IPs',
								'Networks reached through the tunnel, one per line. 0.0.0.0/0 and ::/0 send everything, which needs its own routing table.',
								{
									icon: 'icon-[lucide--globe]',
									text: 'Everything',
									run: () => {
										draft.allowedIPs = '0.0.0.0/0\n::/0';
										touched.allowedIPs = true;
										pickTable();
									}
								}
							)}
							{@render networks('allowedIPs', 'One Network per Line')}
						</div>
					</div>
					<div class="grid gap-2 {saved ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}">
						{@render toggle(
							'routeAllowedIPs',
							'Add Routes',
							'Adds routes so traffic for the Allowed IPs goes through the tunnel. Turn it off to route it yourself.'
						)}
						{@render toggle(
							'persistentKeepalive',
							'Keep Alive',
							'Sends a small packet every 25 seconds, so the tunnel stays open behind NAT.'
						)}
						{#if !saved}
							{@render toggle(
								'enabled',
								'Enabled',
								'Start the tunnel as soon as it’s added. You can enable or disable it later from the list.'
							)}
						{/if}
					</div>
					<section class="space-y-4 border-t pt-4">
						<div class="min-w-0 space-y-2">
							{@render header(
								'peerPublicKey',
								'Remote Public Key',
								'The remote server’s public key, from its config or its administrator.'
							)}
							{@render field('peerPublicKey', 'The Remote Server’s Key', { mono: true })}
						</div>
						<div class="min-w-0 space-y-2">
							<div class="flex min-h-6 items-center justify-between gap-2">
								<Label for="{id}-publicKey">Public Key</Label>
								{@render hint(
									'Public Key',
									'Worked out from the private key. Give it to the remote server so it accepts this node.'
								)}
							</div>
							<Input
								id="{id}-publicKey"
								value={publicKey}
								readonly
								placeholder="Shown Once a Private Key Is Set"
								class="font-mono"
								spellcheck={false}
							/>
						</div>
						{#if !readOnly}
							<div class="grid gap-4 sm:grid-cols-2">
								<div class="min-w-0 space-y-2">
									{@render header(
										'privateKey',
										'Private Key',
										'This node’s key for the tunnel. Generate one, or use the one from the remote server’s config.',
										{
											icon: 'icon-[lucide--key-round]',
											text: 'Generate',
											run: async () => {
												draft.privateKey = (await generateKeypair()).privateKey;
												touched.privateKey = true;
											}
										}
									)}
									{@render secret('privateKey', 'Paste or Generate')}
								</div>
								<div class="min-w-0 space-y-2">
									{@render header(
										'preSharedKey',
										'Pre-Shared Key',
										'An optional extra secret both sides share. It must match the remote server’s. Leave it empty for none.',
										{
											icon: 'icon-[lucide--key-round]',
											text: 'Generate',
											run: () => {
												draft.preSharedKey = generatePresharedKey();
												touched.preSharedKey = true;
											}
										}
									)}
									{@render secret('preSharedKey', 'Optional')}
								</div>
							</div>
						{/if}
					</section>
					<section class="grid gap-4 border-t pt-4 sm:grid-cols-4">
						<div class="min-w-0 space-y-2">
							{@render header(
								'listenPort',
								'Listen Port',
								'The local UDP port. Leave it empty to pick a free one each time the tunnel starts.'
							)}
							{@render field('listenPort', 'Any', { mono: true, numeric: true })}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'mtu',
								'MTU',
								'The largest packet the tunnel carries. 1280 works almost everywhere; IPv6 needs at least 1280.'
							)}
							{@render field('mtu', '576–9000', { mono: true, numeric: true })}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'metric',
								'Metric',
								'The interface metric. Lower wins when routes through several interfaces compete.'
							)}
							{@render field('metric', '0', { mono: true, numeric: true })}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'fib',
								'FIB',
								'The routing table the tunnel’s routes go into. Table 0 is the one the host uses, so a full tunnel needs another table; point jails or rules at it.'
							)}
							<Select.Root
								type="single"
								value={draft.fib}
								onValueChange={(next) => {
									draft.fib = next;
									touched.fib = true;
								}}
								disabled={locked}
							>
								<Select.Trigger
									id="{id}-fib"
									class="bg-background dark:hover:bg-input/30 w-full font-mono"
									aria-invalid={problem('fib') ? true : undefined}
									aria-describedby={problem('fib') ? `${id}-fib-error` : undefined}
								>
									{draft.fib}
								</Select.Trigger>
								<Select.Content>
									{#each Array.from( { length: Math.max(tables, 1) }, (_, index) => String(index) ) as table (table)}
										<Select.Item value={table} label={table} class="font-mono">
											{table}{table === '0' ? ' (Host)' : ''}
										</Select.Item>
									{/each}
								</Select.Content>
							</Select.Root>
						</div>
					</section>
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			{#if readOnly}
				<p class="text-muted-foreground shrink-0 border-t p-4 text-sm">
					You can view this client but not change it.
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
							{saved ? 'Save Changes' : 'Add Client'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
