<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		beginPasskeyRegistration,
		deleteUserPasskey,
		finishPasskeyRegistration,
		listUserPasskeys
	} from '$lib/api/auth/passkeys';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { isDemoMode } from '$lib/demo/runtime';
	import type { Passkey, User } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import {
		buildRegistrationOptions,
		isPasskeySupported,
		serializeCredential
	} from '$lib/utils/passkeys';
	import { dateToAgo } from '$lib/utils/time';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import { typing } from '../../../typing.svelte';
	import BlockedButton from '../../Backups/BlockedButton.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { displayName, userError } from '../access.svelte';

	let {
		user,
		node,
		self,
		noAccess,
		onClose
	}: {
		user: User;
		node: string;
		self: boolean;
		noAccess: boolean;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => user);
	const lifetime = new AbortController();
	let passkeys = $state.raw<Passkey[] | null>(null);
	let loadFailed = $state(false);
	let label = $state('');
	let attempted = $state(false);
	let registering = $state(false);
	let removing = $state('');
	let asking = $state('');
	let failure = $state('');
	let detail = $state('');

	onDestroy(() => lifetime.abort());

	let name = $derived(displayName(owner));
	let issue = $derived(
		!label.trim()
			? 'Required'
			: Array.from(label.trim()).length > 128
				? 'At most 128 characters'
				: ''
	);
	let problem = $derived(
		typing(`${id}-label`) ? '' : attempted || (label && issue !== 'Required') ? issue : ''
	);
	let block = $derived.by(() => {
		if (!owner.passkeyEligible) return 'Only accounts with a Sylve password can have passkeys';
		if (noAccess) return `Without access, ${name} can’t sign in with a passkey yet`;
		if (!isDemoMode && !isPasskeySupported()) {
			return 'Passkeys need Sylve to be opened over HTTPS in a browser that supports them';
		}
		if (passkeys === null) return loadFailed ? 'The passkeys couldn’t be loaded' : 'Loading…';
		if (removing) return 'Wait until the passkey is removed';
		return '';
	});

	async function load() {
		loadFailed = false;
		const result = await listUserPasskeys(owner.id, {
			hostname: node,
			signal: lifetime.signal
		}).catch(() => null);
		if (lifetime.signal.aborted) return;
		if (Array.isArray(result)) {
			passkeys = result;
		} else {
			loadFailed = true;
		}
	}

	void load();

	function fail(message: string, response?: Parameters<typeof technicalDetail>[0]) {
		failure = message;
		detail = response ? technicalDetail(response) : '';
	}

	async function register() {
		attempted = true;
		if (registering || issue || block) return;
		registering = true;
		failure = '';
		detail = '';
		try {
			const begin = await beginPasskeyRegistration(owner.id, {
				hostname: node,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(begin)) {
				fail(userError(begin, 'The passkey couldn’t be started.'), begin);
				return;
			}
			const credential = isDemoMode
				? { id: `demo-${Date.now().toString(36)}`, type: 'public-key' }
				: await navigator.credentials.create({
						publicKey: buildRegistrationOptions(begin.publicKey),
						signal: lifetime.signal
					});
			if (lifetime.signal.aborted) return;
			if (!isDemoMode && !(credential instanceof PublicKeyCredential)) {
				fail('The device didn’t create a passkey.');
				return;
			}
			const finish = await finishPasskeyRegistration(
				begin.requestId,
				isDemoMode ? credential : serializeCredential(credential as PublicKeyCredential),
				label.trim(),
				{ hostname: node, signal: lifetime.signal }
			);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(finish)) {
				fail(userError(finish, 'The passkey couldn’t be saved.'), finish);
				return;
			}
			toast.success(`Passkey ${label.trim()} added`, { position: 'bottom-center' });
			label = '';
			attempted = false;
			await load();
		} catch (error) {
			if (lifetime.signal.aborted) return;
			if (error instanceof DOMException && error.name === 'NotAllowedError') {
				fail('The passkey request was cancelled or timed out.');
			} else if (error instanceof DOMException && error.name === 'InvalidStateError') {
				fail('This device already has a passkey for this user.');
			} else {
				fail('The passkey couldn’t be added.');
			}
		} finally {
			if (!lifetime.signal.aborted) registering = false;
		}
	}

	async function remove(passkey: Passkey) {
		if (removing) return;
		removing = passkey.credentialId;
		failure = '';
		detail = '';
		try {
			const response = await deleteUserPasskey(owner.id, passkey.credentialId, {
				hostname: node,
				signal: lifetime.signal
			}).catch(() => null);
			if (lifetime.signal.aborted) return;
			if (!response || isAPIResponse(response)) {
				const message = response
					? userError(response, 'The passkey couldn’t be removed.')
					: 'The passkey couldn’t be removed.';
				fail(message, response ?? undefined);
				return;
			}
			toast.success(passkey.label ? `Passkey ${passkey.label} removed` : 'Passkey removed', {
				position: 'bottom-center'
			});
			asking = '';
			await load();
		} finally {
			if (!lifetime.signal.aborted) removing = '';
		}
	}
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !removing) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
		escapeKeydownBehavior={removing ? 'ignore' : 'close'}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[mdi--fingerprint] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Passkeys · {name}</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">Add or remove passkeys for {name}.</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close disabled={Boolean(removing)}>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						disabled={Boolean(removing)}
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
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-4 p-4">
				<form
					novalidate
					onsubmit={(event) => {
						event.preventDefault();
						void register();
					}}
				>
					<FieldBlock
						id="{id}-label"
						label="New Passkey"
						help={self
							? 'Creates a passkey on this device or a security key, so you can sign in without a password. Name it after the device.'
							: `Creates a passkey on this device or a security key, so ${name} can sign in with it instead of a password. Name it after the device.`}
						error={problem}
					>
						<div class="flex items-center gap-2">
							<Input
								id="{id}-label"
								value={label}
								placeholder="Passkey Name"
								autocomplete="off"
								disabled={registering || Boolean(block)}
								class="min-w-0 flex-1"
								oninput={(event) => (label = event.currentTarget.value)}
								aria-invalid={problem ? true : undefined}
								aria-describedby={problem ? `${id}-label-error` : undefined}
							/>
							{#if registering}
								<Button class="h-9 gap-2" disabled>
									<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
									></span>
									Waiting…
								</Button>
							{:else}
								<BlockedButton
									label="Add"
									icon="icon-[lucide--plus]"
									reason={block}
									onclick={() => void register()}
								/>
							{/if}
						</div>
					</FieldBlock>
				</form>

				{#if failure}
					<div class="space-y-2" role="alert">
						<p class="text-destructive text-sm break-words">{failure}</p>
						{#if detail}
							<details class="text-muted-foreground text-xs">
								<summary class="cursor-pointer select-none">Technical Details</summary>
								<p class="mt-1 font-mono break-all">{detail}</p>
							</details>
						{/if}
					</div>
				{/if}

				<section aria-label="Passkeys" class="overflow-hidden rounded-md border">
					{#if passkeys === null && loadFailed}
						<div class="flex items-center justify-between gap-3 px-3 py-2.5 text-sm">
							<span class="text-muted-foreground">The passkeys couldn’t be loaded.</span>
							<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
						</div>
					{:else if passkeys === null}
						<div class="space-y-1.5 px-3 py-3" role="status">
							<span class="sr-only">Loading the passkeys</span>
							<span class="bg-muted block h-4 w-1/2 animate-pulse rounded" aria-hidden="true"
							></span>
							<span class="bg-muted block h-3 w-1/3 animate-pulse rounded" aria-hidden="true"
							></span>
						</div>
					{:else if passkeys.length === 0}
						<p class="text-muted-foreground px-3 py-2.5 text-sm">
							{#if self}
								You have no passkeys yet.
							{:else}
								{name} has no passkeys yet.
							{/if}
						</p>
					{:else}
						<ul class="divide-y">
							{#each passkeys as passkey (passkey.credentialId)}
								<li class="flex min-h-14 items-center gap-3 px-3 py-2">
									<span
										class="icon-[lucide--key-round] text-muted-foreground size-4 shrink-0"
										aria-hidden="true"
									></span>
									<div class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
										<span class="truncate text-sm font-medium">{passkey.label || 'Unnamed'}</span>
										<span class="text-muted-foreground truncate text-xs">
											<span title={new Date(passkey.createdAt).toLocaleString()}
												>Added {dateToAgo(passkey.createdAt)}</span
											>
											·
											<span class="font-mono" title={passkey.credentialId}
												>{passkey.credentialId}</span
											>
										</span>
									</div>
									{#if asking === passkey.credentialId}
										<div class="flex shrink-0 items-center gap-2">
											<Button
												variant="ghost"
												size="sm"
												class="h-8"
												disabled={Boolean(removing)}
												onclick={() => (asking = '')}
											>
												Keep
											</Button>
											<Button
												variant="destructive"
												size="sm"
												class="h-8 gap-1.5"
												disabled={Boolean(removing)}
												onclick={() => void remove(passkey)}
											>
												{#if removing === passkey.credentialId}
													<span
														class="icon-[lucide--loader-circle] size-3.5 animate-spin"
														aria-hidden="true"
													></span>
													Removing…
												{:else}
													Remove
												{/if}
											</Button>
										</div>
									{:else}
										<Button
											variant="ghost"
											size="icon"
											class="text-muted-foreground hover:text-destructive size-8 shrink-0"
											disabled={Boolean(removing) || registering}
											onclick={() => (asking = passkey.credentialId)}
											aria-label="Remove passkey {passkey.label || passkey.credentialId}"
										>
											<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
										</Button>
									{/if}
								</li>
							{/each}
						</ul>
					{/if}
				</section>
			</div>
		</ScrollArea>
	</Dialog.Content>
</Dialog.Root>
