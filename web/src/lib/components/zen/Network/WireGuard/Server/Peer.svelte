<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { wireGuardServerPeers } from '$lib/api/network/wireguard';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';
	import { isRequestCancellation } from '$lib/utils/http';
	import {
		generateKeypair,
		generateNextClientIPs,
		generatePresharedKey,
		publicKeyFromPrivate
	} from '$lib/utils/network/wireguard';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		PEER_ERRORS,
		peerDraft,
		peerProblems,
		peerRequest,
		requestError,
		type PeerDraft,
		type PeerField
	} from './server';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		server,
		peer,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		server: WireGuardServer;
		peer?: WireGuardServerPeer;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Action = { icon: string; text: string; run: () => void };

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => peer);
	const context = untrack(() => server);
	const initial = peerDraft(context, saved);

	let draft = $state<PeerDraft>({ ...initial });
	let touched = $state<Partial<Record<PeerField, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let revealed = $state<Partial<Record<'privateKey' | 'preSharedKey', boolean>>>({});
	let serverErrors = $state<Partial<Record<PeerField, { message: string; value: string }>>>({});
	let locked = $derived(saving || readOnly);
	let issues = $derived(peerProblems(draft, context.peers, saved?.id));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(peerRequest(draft)) !== JSON.stringify(peerRequest(initial))
	);
	let publicKey = $derived(
		draft.privateKey.trim()
			? publicKeyFromPrivate(draft.privateKey.trim())
			: (saved?.publicKey ?? '')
	);

	onDestroy(() => lifetime.abort());

	function problem(field: PeerField): string {
		const rejected = serverErrors[field];
		if (rejected && rejected.value === draft[field]) return rejected.message;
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
		if (readOnly) return;
		attempted = true;
		if (saving || !valid || !changed) return;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const payload = peerRequest(draft);
		const fallback = saved ? 'The peer couldn’t be saved.' : 'The peer couldn’t be added.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await wireGuardServerPeers.edit(saved.id, payload, options)
				: await wireGuardServerPeers.add(payload, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(saved ? `${payload.name} saved` : `${payload.name} added`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			if (errorCode(response) === 'wireguard_server_peer_not_found') {
				toast.error(`${payload.name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = PEER_ERRORS[errorCode(response)];
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: draft[detail.field] };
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

{#snippet header(field: PeerField, text: string, help: string, action?: Action)}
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
			{/if}
			{@render hint(text, help)}
		</div>
	</div>
{/snippet}

{#snippet networks(field: 'clientIPs' | 'routableIPs', placeholder: string)}
	<Textarea
		id="{id}-{field}"
		value={draft[field]}
		rows={2}
		{placeholder}
		class="font-mono text-sm"
		disabled={locked}
		spellcheck={false}
		oninput={(event) => (draft[field] = event.currentTarget.value)}
		onblur={() => (touched[field] = true)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
	/>
{/snippet}

{#snippet secret(field: 'privateKey' | 'preSharedKey', placeholder: string)}
	<div class="relative">
		<Input
			id="{id}-{field}"
			type={revealed[field] ? 'text' : 'password'}
			value={draft[field]}
			{placeholder}
			class="pr-10 font-mono"
			disabled={locked}
			autocomplete="new-password"
			spellcheck={false}
			oninput={(event) => (draft[field] = event.currentTarget.value)}
			onblur={() => (touched[field] = true)}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		/>
		<Button
			type="button"
			variant="ghost"
			size="icon"
			class="text-muted-foreground absolute top-0 right-0 size-9"
			aria-label={revealed[field] ? 'Hide' : 'Show'}
			aria-pressed={revealed[field] ? 'true' : 'false'}
			onclick={() => (revealed[field] = !revealed[field])}
		>
			<span
				class="{revealed[field] ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
				aria-hidden="true"
			></span>
		</Button>
	</div>
{/snippet}

{#snippet toggle(key: 'enabled' | 'routeIPs' | 'persistentKeepalive', text: string, help: string)}
	<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
		<div class="flex min-w-0 items-center gap-2.5">
			<Checkbox
				id="{id}-{key}"
				checked={draft[key]}
				disabled={locked}
				onCheckedChange={(value) => (draft[key] = value === true)}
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
							{saved ? (readOnly ? saved.name : `Edit Peer — ${saved.name}`) : 'New Peer'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						A device or site that connects to this WireGuard server.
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
					'aria-label': 'Peer settings',
					tabindex: 0
				}}
			>
				<div class="space-y-5 p-4">
					<div class="min-w-0 space-y-2">
						{@render header(
							'name',
							'Name',
							'How the peer is shown in Sylve, like Laptop or Branch Office.'
						)}
						<Input
							id="{id}-name"
							value={draft.name}
							placeholder="Device or Site Name"
							disabled={locked}
							autocomplete="off"
							oninput={(event) => (draft.name = event.currentTarget.value)}
							onblur={() => (touched.name = true)}
							aria-invalid={problem('name') ? true : undefined}
							aria-describedby={problem('name') ? `${id}-name-error` : undefined}
						/>
					</div>
					<div class="grid gap-4 sm:grid-cols-2">
						<div class="min-w-0 space-y-2">
							{@render header(
								'clientIPs',
								'Addresses',
								'The peer’s own addresses in the tunnel, one per line, like 10.210.0.2/32. They must sit inside the server’s networks.',
								{
									icon: 'icon-[lucide--wand-sparkles]',
									text: 'Next Free',
									run: () => {
										draft.clientIPs = generateNextClientIPs(context).join('\n');
										touched.clientIPs = true;
									}
								}
							)}
							{@render networks('clientIPs', 'One Address per Line')}
						</div>
						<div class="min-w-0 space-y-2">
							{@render header(
								'routableIPs',
								'Routed Networks',
								'Optional networks behind the peer, like its home LAN, one per line. Traffic for them goes through the tunnel to this peer.'
							)}
							{@render networks('routableIPs', 'Optional')}
						</div>
					</div>
					<div class="grid gap-2 sm:grid-cols-3">
						{@render toggle(
							'routeIPs',
							'Add Routes',
							'Adds routes on this node so traffic for the peer’s addresses and routed networks goes through the tunnel.'
						)}
						{@render toggle(
							'persistentKeepalive',
							'Keep Alive',
							'Sends a small packet every 25 seconds, so a peer behind NAT stays reachable.'
						)}
						{@render toggle(
							'enabled',
							'Enabled',
							'Only enabled peers can connect. A disabled peer is kept but can’t connect.'
						)}
					</div>
					<section class="space-y-4 border-t pt-4">
						<div class="min-w-0 space-y-2">
							<div class="flex min-h-6 items-center justify-between gap-2">
								<Label for="{id}-publicKey">Public Key</Label>
								{@render hint(
									'Public Key',
									'Worked out from the private key. The server knows the peer by it.'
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
										saved
											? 'Sylve keeps it to build the peer’s config. A new key means the device needs the new config.'
											: 'Leave it empty and Sylve generates one. Sylve keeps it to build the peer’s config.',
										{
											icon: 'icon-[lucide--key-round]',
											text: 'Generate',
											run: async () => {
												draft.privateKey = (await generateKeypair()).privateKey;
												touched.privateKey = true;
											}
										}
									)}
									{@render secret('privateKey', 'Generate One')}
								</div>
								<div class="min-w-0 space-y-2">
									{@render header(
										'preSharedKey',
										'Pre-Shared Key',
										'An optional extra secret both sides share, for added protection. Leave it empty for none.',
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
				</div>
			</ScrollArea>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			{#if readOnly}
				<p class="text-muted-foreground shrink-0 border-t p-4 text-sm">
					You can view this peer but not change it.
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
							{saved ? 'Save Changes' : 'Add Peer'}
						{/if}
					</Button>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
