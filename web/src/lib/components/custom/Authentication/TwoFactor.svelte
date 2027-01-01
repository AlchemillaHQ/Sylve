<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getJWTClaims } from '$lib/api/auth';
	import {
		beginTOTPEnrollment,
		beginUserTOTPEnrollment,
		cleanSecondFactorCode,
		disableTwoFactor,
		finishTOTPEnrollment,
		finishUserTOTPEnrollment,
		getTwoFactorStatus,
		getUserTwoFactorStatus,
		regenerateRecoveryCodes,
		regenerateUserRecoveryCodes,
		resetUserTwoFactor,
		twoFactorError,
		unlockUserSignIn,
		type SecondFactorMethod,
		type TOTPEnrollment,
		type TwoFactorStatus
	} from '$lib/api/auth/twoFactor';
	import QRCode from '$lib/components/custom/QRCode.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { isAPIResponse } from '$lib/utils/http';
	import { stringToTextDownload } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';

	type Target = { id: number; name: string; node: string };

	let { onClose, target }: { onClose: () => void; target?: Target } = $props();

	type Step = 'status' | 'password' | 'scan' | 'codes' | 'regenerate' | 'disable';

	const id = $props.id();
	const lifetime = new AbortController();
	const other = untrack(() => target);
	const name = other?.name ?? getJWTClaims()?.custom_claims.username ?? '';
	const options = { hostname: other?.node, signal: lifetime.signal };

	const STALE_STATES = [
		'two_factor_enrollment_expired',
		'two_factor_already_enabled',
		'two_factor_not_enabled',
		'two_factor_not_eligible'
	];
	const FINAL_REFUSALS = ['permission_denied', 'superuser_required', 'user_not_found'];

	let status = $state<TwoFactorStatus | null>(null);
	let loadFailed = $state(false);
	let refusal = $state('');
	let ready = $state(false);
	let step = $state<Step>('status');
	let password = $state('');
	let code = $state('');
	let method = $state<SecondFactorMethod>('totp');
	let enrollment = $state<TOTPEnrollment | null>(null);
	let recoveryCodes = $state<string[]>([]);
	let saved = $state(false);
	let busy = $state(false);

	let locked = $derived(busy || (step === 'codes' && !saved));
	let groupedSecret = $derived(enrollment?.secret.match(/.{1,4}/g)?.join(' ') ?? '');
	let blockedUntil = $derived(
		other && status?.signInBlockedUntil ? new Date(status.signInBlockedUntil) : null
	);
	let scope = $derived.by(() => {
		if (other) {
			if (status?.sharedAcrossCluster) {
				return `This applies when ${name} signs in to any node in the cluster.`;
			}
			return other.node
				? `This applies when ${name} signs in to ${other.node}.`
				: `This applies when ${name} signs in to this node.`;
		}
		return status?.sharedAcrossCluster
			? 'This applies when you sign in to any node in the cluster.'
			: 'This applies when you sign in to this node. Other nodes keep their own setting for this account.';
	});

	const reveal = setTimeout(() => (ready = true), 250);

	onDestroy(() => {
		lifetime.abort();
		clearTimeout(reveal);
	});

	function answeredWith(response: APIResponse, codes: string[]): boolean {
		const text = [response.message, response.error].flat().join(' ');
		return codes.some((code) => text.includes(code));
	}

	async function load() {
		loadFailed = false;
		const result = await (
			other ? getUserTwoFactorStatus(other.id, options) : getTwoFactorStatus(lifetime.signal)
		).catch(() => null);
		if (lifetime.signal.aborted) return;
		ready = true;
		if (!result || isAPIResponse(result)) {
			loadFailed = true;
			refusal = result && answeredWith(result, FINAL_REFUSALS) ? twoFactorError(result, '') : '';
			return;
		}
		status = result;
	}

	void load();

	function goTo(next: Step) {
		step = next;
		password = '';
		code = '';
		method = 'totp';
	}

	async function run<T>(
		request: () => Promise<T | APIResponse>,
		fallback: string
	): Promise<T | null> {
		if (busy) return null;
		busy = true;
		try {
			const result = await request();
			if (lifetime.signal.aborted) return null;
			if (isAPIResponse(result) && result.status !== 'success') {
				toast.error(twoFactorError(result, fallback), { position: 'bottom-center' });
				code = '';
				if (answeredWith(result, STALE_STATES)) void refresh({});
				return null;
			}
			return result as T;
		} catch {
			if (!lifetime.signal.aborted) toast.error(fallback, { position: 'bottom-center' });
			return null;
		} finally {
			if (!lifetime.signal.aborted) busy = false;
		}
	}

	async function refresh(known: Partial<TwoFactorStatus>) {
		if (status) status = { ...status, ...known };
		goTo('status');
		await load();
	}

	async function begin() {
		if (!other && !password) return;
		const result = await run(
			() =>
				other
					? beginUserTOTPEnrollment(other.id, options)
					: beginTOTPEnrollment(password, lifetime.signal),
			'Two-factor authentication couldn’t be set up.'
		);
		if (!result) return;
		enrollment = result;
		goTo('scan');
	}

	async function confirm() {
		if (!enrollment || !code.trim()) return;
		const requestId = enrollment.requestId;
		const typed = code.trim();
		const result = await run(
			() =>
				other
					? finishUserTOTPEnrollment(other.id, requestId, typed, options)
					: finishTOTPEnrollment(requestId, typed, lifetime.signal),
			'Two-factor authentication couldn’t be turned on.'
		);
		if (!result) return;
		enrollment = null;
		recoveryCodes = result.recoveryCodes;
		saved = false;
		goTo('codes');
		toast.success(
			other
				? `Two-factor authentication is on for ${name}. They were signed out.`
				: 'Two-factor authentication is on. Your other sessions were signed out.',
			{ position: 'bottom-center' }
		);
	}

	async function regenerate() {
		if (!other && !code.trim()) return;
		const typed = code.trim();
		const result = await run(
			() =>
				other
					? regenerateUserRecoveryCodes(other.id, options)
					: regenerateRecoveryCodes(typed, lifetime.signal),
			'New recovery codes couldn’t be created.'
		);
		if (!result) return;
		recoveryCodes = result.recoveryCodes;
		saved = false;
		goTo('codes');
	}

	async function disable() {
		if (!other && !code.trim()) return;
		const typed = code.trim();
		const result = await run(
			() =>
				other
					? resetUserTwoFactor(other.id, options)
					: disableTwoFactor(method, typed, lifetime.signal),
			other
				? 'Two-factor authentication couldn’t be reset.'
				: 'Two-factor authentication couldn’t be turned off.'
		);
		if (!result) return;
		toast.success(
			other
				? `Two-factor authentication reset for ${name}. They were signed out.`
				: 'Two-factor authentication is off. Your other sessions were signed out.',
			{ position: 'bottom-center' }
		);
		await refresh({ enabled: false, recoveryCodesLeft: 0 });
	}

	async function unlock() {
		if (!other) return;
		const result = await run(
			() => unlockUserSignIn(other.id, options),
			'Their sign-in couldn’t be unlocked.'
		);
		if (!result) return;
		toast.success(`Sign-in unlocked for ${name}`, { position: 'bottom-center' });
		await refresh({ signInBlockedUntil: undefined });
	}

	async function finishCodes() {
		const left = recoveryCodes.length;
		recoveryCodes = [];
		await refresh({ enabled: true, recoveryCodesLeft: left });
	}

	function codesText(): string {
		const node = other?.node ?? (storage.localHostname || storage.hostname);
		return [
			`Sylve recovery codes for ${name}${node ? `@${node}` : ''}`,
			'Each code signs you in once.',
			'',
			...recoveryCodes
		].join('\n');
	}

	async function copy(text: string, what: 'key' | 'codes') {
		try {
			await navigator.clipboard.writeText(text);
			toast.success(what === 'key' ? 'Key copied' : 'Codes copied', {
				position: 'bottom-center'
			});
		} catch {
			toast.error(what === 'key' ? 'The key couldn’t be copied' : 'The codes couldn’t be copied', {
				position: 'bottom-center'
			});
		}
	}

	function download() {
		stringToTextDownload(codesText() + '\n', 'sylve-recovery-codes.txt');
	}

	function focus(node: HTMLElement) {
		node.focus();
	}

	function submit(event: SubmitEvent, action: () => Promise<void>) {
		event.preventDefault();
		void action();
	}

	function blockedText(until: Date): string {
		const sameDay = until.toDateString() === new Date().toDateString();
		return sameDay ? until.toLocaleTimeString() : until.toLocaleString();
	}
</script>

<Dialog.Root
	open={ready}
	onOpenChange={(open) => {
		if (!open && !locked) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-md"
		showCloseButton={false}
		escapeKeydownBehavior={locked ? 'ignore' : 'close'}
		interactOutsideBehavior={locked ? 'ignore' : 'close'}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span class="icon-[lucide--shield-check] size-5 shrink-0" aria-hidden="true"></span>
					<span class="min-w-0 break-all">
						Two-Factor Authentication{other ? ` · ${name}` : ''}
					</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					{other
						? `Set up, reset or unlock two-factor authentication for ${name}.`
						: 'Turn two-factor authentication on or off for your account.'}
				</Dialog.Description>
			</Dialog.Header>
			<Button
				variant="ghost"
				size="icon"
				class="size-9 shrink-0"
				disabled={locked}
				onclick={onClose}
			>
				<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
				<span class="sr-only">Close</span>
			</Button>
		</div>

		<div class="space-y-4 overflow-y-auto p-4">
			{#if step === 'status'}
				{#if status === null && loadFailed && refusal}
					<p class="text-muted-foreground text-sm">{refusal}</p>
				{:else if status === null && loadFailed}
					<div class="flex items-center justify-between gap-3 text-sm">
						<span class="text-muted-foreground">The status couldn’t be loaded.</span>
						<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
					</div>
				{:else if status === null}
					<div class="space-y-2" role="status">
						<span class="sr-only">Loading</span>
						<span class="bg-muted block h-4 w-1/2 animate-pulse rounded" aria-hidden="true"></span>
						<span class="bg-muted block h-3 w-2/3 animate-pulse rounded" aria-hidden="true"></span>
					</div>
				{:else}
					{#if blockedUntil}
						<div
							class="flex items-center justify-between gap-3 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm"
						>
							<span>
								Sign-in is blocked until {blockedText(blockedUntil)} after too many failed attempts.
							</span>
							<Button variant="outline" size="sm" disabled={busy} onclick={() => void unlock()}>
								Unlock
							</Button>
						</div>
					{/if}
					{#if status.enabled}
						<div class="flex items-center gap-2 text-sm">
							<span class="icon-[lucide--circle-check] size-4 text-green-600" aria-hidden="true"
							></span>
							<span class="font-medium">On</span>
							<span class="text-muted-foreground">
								· {status.recoveryCodesLeft}
								{status.recoveryCodesLeft === 1 ? 'recovery code' : 'recovery codes'} left
							</span>
						</div>
						<p class="text-muted-foreground text-sm">{scope}</p>
						<div class="flex flex-wrap justify-end gap-2">
							<Button variant="outline" disabled={busy} onclick={() => goTo('regenerate')}>
								New Recovery Codes
							</Button>
							<Button variant="destructive" disabled={busy} onclick={() => goTo('disable')}>
								{other ? 'Reset' : 'Turn Off'}
							</Button>
						</div>
					{:else if !status.eligible}
						<p class="text-muted-foreground text-sm">
							{#if other}
								{name} can’t use two-factor authentication. Accounts from an identity provider use the
								provider’s sign-in checks, and accounts without password sign-in don’t need it.
							{:else}
								Your account can’t use two-factor authentication. Accounts from an identity provider
								use the provider’s sign-in checks, and accounts without password sign-in don’t need
								it.
							{/if}
						</p>
					{:else if other}
						<p class="text-sm">
							{name} doesn’t use two-factor authentication. You can set it up for them: you’ll see their
							key and recovery codes, so pass them on securely.
						</p>
						<p class="text-muted-foreground text-sm">{scope}</p>
						<div class="flex justify-end">
							<Button disabled={busy} onclick={() => void begin()}>
								{#if busy}
									<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
									></span>
								{/if}
								Set Up
							</Button>
						</div>
					{:else}
						<p class="text-sm">
							After your password, sign-ins will ask for a code from an authenticator app or a
							hardware token.
						</p>
						<p class="text-muted-foreground text-sm">{scope}</p>
						<div class="flex justify-end">
							<Button disabled={busy} onclick={() => goTo('password')}>Turn On</Button>
						</div>
					{/if}
				{/if}
			{:else if step === 'password'}
				<form novalidate class="space-y-4" onsubmit={(event) => submit(event, begin)}>
					<div class="space-y-2">
						<Label for="{id}-password">Existing Password</Label>
						<Input
							id="{id}-password"
							{@attach focus}
							type="password"
							class="placeholder:text-muted-foreground/40"
							placeholder="●●●●●●●●"
							autocomplete="current-password"
							bind:value={password}
							readonly={busy}
						/>
					</div>
					{@render actions('Continue', !password)}
				</form>
			{:else if step === 'scan' && enrollment}
				<form novalidate class="space-y-4" onsubmit={(event) => submit(event, confirm)}>
					<p class="text-center text-sm text-balance">
						Scan with {other ? 'their' : 'your'} authenticator app, then enter its code.
					</p>
					<div class="flex justify-center">
						<div class="rounded-md bg-white p-2">
							<QRCode id="{id}-qr" value={enrollment.uri} size={192} />
						</div>
					</div>
					<div class="space-y-1">
						<p class="text-muted-foreground text-xs">Can’t scan it? Enter this key instead</p>
						<div class="flex">
							<code
								class="border-input dark:bg-input/30 flex min-h-9 min-w-0 flex-1 items-center rounded-l-md border px-3 py-1.5 font-mono text-xs break-all"
								>{groupedSecret}</code
							>
							<Button
								variant="secondary"
								class="border-input h-auto min-h-9 shrink-0 rounded-l-none border border-l-0 px-3"
								title="Copy key"
								onclick={() => void copy(enrollment?.secret ?? '', 'key')}
							>
								<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
								<span class="sr-only">Copy key</span>
							</Button>
						</div>
					</div>
					{@render codeField('totp')}
					{@render actions('Turn On', !code.trim())}
				</form>
			{:else if step === 'codes'}
				<p class="text-sm">
					{other
						? `Give these recovery codes to ${name}. Each one signs them in once if they lose their authenticator. They won’t be shown again.`
						: 'Save these recovery codes somewhere safe. Each one signs you in once if you lose your authenticator. They won’t be shown again.'}
				</p>
				<ul class="bg-muted grid grid-cols-2 gap-x-6 gap-y-1 rounded-md p-3 font-mono text-sm">
					{#each recoveryCodes as recoveryCode (recoveryCode)}
						<li>{recoveryCode}</li>
					{/each}
				</ul>
				<div class="flex flex-wrap gap-2">
					<Button variant="outline" size="sm" onclick={() => void copy(codesText(), 'codes')}>
						<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
						Copy
					</Button>
					<Button variant="outline" size="sm" onclick={download}>
						<span class="icon-[lucide--download] size-4" aria-hidden="true"></span>
						Download
					</Button>
				</div>
				<div class="flex items-center gap-2">
					<Checkbox id="{id}-saved" bind:checked={saved} />
					<Label for="{id}-saved" class="text-sm">
						{other ? 'I’ve passed these codes on' : 'I’ve saved these codes'}
					</Label>
				</div>
				<div class="flex justify-end">
					<Button disabled={!saved} onclick={() => void finishCodes()}>Done</Button>
				</div>
			{:else if step === 'regenerate'}
				<form novalidate class="space-y-4" onsubmit={(event) => submit(event, regenerate)}>
					<p class="text-sm">
						{#if other}
							{name}’s current recovery codes will stop working. You’ll see the new ones and pass
							them on.
						{:else}
							Enter a code from your authenticator app. Your current recovery codes will stop
							working.
						{/if}
					</p>
					{#if !other}
						{@render codeField('totp')}
					{/if}
					{@render actions('Create Codes', !other && !code.trim())}
				</form>
			{:else if step === 'disable'}
				<form novalidate class="space-y-4" onsubmit={(event) => submit(event, disable)}>
					{#if other}
						<p class="text-sm">
							{name} is signed out right away and can sign in with just their password until two-factor
							authentication is set up again. Use this when they’ve lost their authenticator and their
							recovery codes.
						</p>
						{@render actions('Reset 2FA', false, true)}
					{:else}
						<p class="text-sm">
							{method === 'totp'
								? 'Enter a code from your authenticator app to turn two-factor authentication off.'
								: 'Enter one of your recovery codes to turn two-factor authentication off.'}
						</p>
						{@render codeField(method)}
						<button
							type="button"
							class="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline"
							disabled={busy}
							onclick={() => {
								method = method === 'totp' ? 'recovery' : 'totp';
								code = '';
							}}
						>
							{method === 'totp'
								? 'Use a recovery code instead'
								: 'Use your authenticator app instead'}
						</button>
						{@render actions('Turn Off', !code.trim(), true)}
					{/if}
				</form>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>

{#snippet codeField(kind: SecondFactorMethod)}
	<div class="space-y-2">
		<Label for="{id}-code">{kind === 'totp' ? 'Code' : 'Recovery Code'}</Label>
		<Input
			id="{id}-code"
			{@attach focus}
			class="font-mono tracking-widest"
			autocomplete="one-time-code"
			inputmode={kind === 'totp' ? 'numeric' : 'text'}
			placeholder={kind === 'totp' ? '123456' : 'xxxxx-xxxxx'}
			spellcheck={false}
			bind:value={() => code, (value) => (code = cleanSecondFactorCode(kind, value))}
			readonly={busy}
		/>
	</div>
{/snippet}

{#snippet actions(label: string, incomplete: boolean, destructive = false)}
	<div class="flex justify-end">
		<Button
			type="submit"
			variant={destructive ? 'destructive' : 'default'}
			disabled={busy || incomplete}
		>
			{#if busy}
				<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
			{/if}
			{label}
		</Button>
	</div>
{/snippet}
