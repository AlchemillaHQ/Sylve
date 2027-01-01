<script lang="ts">
	import { page } from '$app/state';
	import {
		getLoginConfig,
		revokeJWT,
		startOIDCLogin,
		type LoginRealm,
		type SecondFactorChallenge
	} from '$lib/api/auth';
	import { cleanSecondFactorCode, type SecondFactorMethod } from '$lib/api/auth/twoFactor';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Card from '$lib/components/ui/card/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { mode } from 'mode-watcher';
	import { onDestroy, onMount, tick } from 'svelte';
	import { languageArr, storage } from '$lib';
	import { loadLocale } from 'wuchale/load-utils';
	import type { Locales } from '$lib/types/common';
	import { watch } from 'runed';
	import { PinInput } from 'bits-ui';

	interface Props {
		onLogin: (
			username: string,
			password: string,
			type: string,
			remember: boolean,
			toLoginPath: string
		) => void | Promise<void>;
		onPasskeyLogin: (remember: boolean, toLoginPath: string) => void | Promise<void>;
		onSecondFactor: (method: SecondFactorMethod, code: string) => Promise<void>;
		onCancelSecondFactor: () => void;
		secondFactor: SecondFactorChallenge | null;
		loading: boolean;
		loadingPasskey: boolean;
	}

	let toLoginPath = $derived(page.url.pathname);
	let {
		onLogin,
		onPasskeyLogin,
		onSecondFactor,
		onCancelSecondFactor,
		secondFactor,
		loading = $bindable(),
		loadingPasskey = $bindable()
	}: Props = $props();

	let code = $state('');
	let codeMethod = $state<SecondFactorMethod>('totp');
	let codeInput = $state<HTMLInputElement | null>(null);

	watch(
		() => secondFactor?.requestId,
		() => {
			code = '';
			codeMethod = 'totp';
		}
	);

	$effect(() => {
		codeInput?.focus();
	});

	let codeComplete = $derived(codeMethod === 'totp' ? code.length === 6 : code !== '');

	async function submitSecondFactor() {
		if (loading || !secondFactor || !codeComplete) return;
		await onSecondFactor(codeMethod, code);
		if (secondFactor) {
			code = '';
			await tick();
			codeInput?.focus();
		}
	}

	function switchCodeMethod() {
		codeMethod = codeMethod === 'totp' ? 'recovery' : 'totp';
		code = '';
		codeInput?.focus();
	}

	let username = $state('');
	let password = $state('');
	let passwordVisible = $state(false);
	let language = $derived(storage.language ?? 'en');
	let authType = $state('sylve');
	let remember = $state(false);
	let pamEnabled = $state(true);
	let realms = $state<LoginRealm[]>([]);
	let realmsNeedHTTPS = $state(false);
	let redirecting = $state(false);
	// The default realm decides which fields show, so the form waits for it rather than reflowing.
	let configLoaded = $state(false);
	let oidcRealm = $derived(realms.find((realm) => authType === `oidc:${realm.name}`));

	watch(
		() => language,
		(language) => {
			if (language) {
				loadLocale((language || 'en') as Locales);
				storage.language = language;
			}
		}
	);

	watch(
		() => page.url.search,
		(search) => {
			if (search.includes('loggedOut')) {
				revokeJWT();
			}
		}
	);

	watch(
		() => pamEnabled,
		(enabled) => {
			if (!enabled && authType === 'pam') {
				authType = 'sylve';
			}
		}
	);

	async function submitPasswordLogin() {
		if (loading || loadingPasskey || redirecting) return;
		if (oidcRealm) {
			redirecting = await startOIDCLogin(oidcRealm.name, toLoginPath);
			return;
		}

		try {
			await onLogin(username, password, authType, remember, toLoginPath);
		} catch (error) {
			console.error('Login error:', error);
		}
	}

	async function submitPasskeyLogin() {
		if (loading || loadingPasskey) return;

		try {
			await onPasskeyLogin(remember, toLoginPath);
		} catch (error) {
			console.error('Passkey login error:', error);
		}
	}

	async function handleKeydown(event: KeyboardEvent) {
		if (secondFactor && event.target instanceof Element && event.target.closest('button')) return;
		if (event.key === 'Enter' && !loading && !loadingPasskey) {
			event.preventDefault();
			if (secondFactor) {
				await submitSecondFactor();
			} else {
				await submitPasswordLogin();
			}
		}
	}

	onMount(() => {
		window.addEventListener('keydown', handleKeydown);

		void (async () => {
			const loginConfig = await getLoginConfig();
			pamEnabled = loginConfig.pamEnabled;
			realmsNeedHTTPS = window.location.protocol !== 'https:' && loginConfig.realms.length > 0;
			realms = realmsNeedHTTPS ? [] : loginConfig.realms;
			const preferred = realms.find((realm) => realm.default);
			if (preferred && authType === 'sylve') {
				authType = `oidc:${preferred.name}`;
			}
			configLoaded = true;
		})();
	});

	onDestroy(() => {
		window.removeEventListener('keydown', handleKeydown);
	});
</script>

<div class="fixed inset-0 flex items-center justify-center px-3" class:invisible={!configLoaded}>
	<Card.Root class="w-full max-w-lg rounded-lg shadow-lg">
		<Card.Header class="flex flex-row items-center justify-center gap-2">
			{#if mode.current === 'dark'}
				<img src="/logo/white.svg" alt="Sylve Logo" class="mt-2 h-8 w-auto" />
			{:else}
				<img src="/logo/black.svg" alt="Sylve Logo" class="h-8 w-auto" />
			{/if}
			<!-- @wc-ignore -->
			<p class="ml-2 text-xl font-medium tracking-[.45em] text-gray-800 dark:text-white">SYLVE</p>
		</Card.Header>

		{#if secondFactor}
			<Card.Content class="flex flex-col items-center gap-6 px-8 pt-2 text-center">
				<div class="space-y-1.5">
					<h2 class="text-lg font-semibold">
						{codeMethod === 'totp' ? 'Enter your code' : 'Use a recovery code'}
					</h2>
					<p class="text-muted-foreground text-sm text-balance">
						{codeMethod === 'totp'
							? 'Open your authenticator app and enter the 6-digit code.'
							: 'Enter one of the recovery codes you saved when you set up 2FA.'}
					</p>
				</div>

				{#if codeMethod === 'totp'}
					<PinInput.Root
						bind:value={code}
						bind:inputRef={codeInput}
						inputId="second-factor-code"
						aria-label="Code"
						maxlength={6}
						pattern="^\d+$"
						pasteTransformer={(text) => text.replace(/\D/g, '')}
						disabled={loading}
						onComplete={() => void submitSecondFactor()}
						class="flex items-center gap-3 has-disabled:opacity-50"
					>
						{#snippet children({ cells })}
							{#each [cells.slice(0, 3), cells.slice(3)] as group, index (index)}
								{#if index > 0}
									<span class="bg-border h-px w-3" aria-hidden="true"></span>
								{/if}
								<div class="flex">
									{#each group as cell, position (position)}
										<PinInput.Cell
											{cell}
											class="border-input dark:bg-input/30 data-[active]:border-ring data-[active]:ring-ring/50 relative flex size-12 items-center justify-center border-y border-r font-mono text-xl font-medium transition-[color,box-shadow] first:rounded-l-md first:border-l last:rounded-r-md data-[active]:z-10 data-[active]:ring-[3px]"
										>
											{cell.char}
											{#if cell.hasFakeCaret}
												<span
													class="bg-foreground pointer-events-none absolute h-5 w-px animate-pulse"
													aria-hidden="true"
												></span>
											{/if}
										</PinInput.Cell>
									{/each}
								</div>
							{/each}
						{/snippet}
					</PinInput.Root>
				{:else}
					<Input
						id="second-factor-code"
						aria-label="Recovery code"
						class="placeholder:text-muted-foreground/40 h-12 w-64 text-center font-mono text-lg tracking-widest"
						type="text"
						placeholder="xxxxx-xxxxx"
						autocomplete="one-time-code"
						spellcheck={false}
						bind:value={() => code, (value) => (code = cleanSecondFactorCode('recovery', value))}
						bind:ref={codeInput}
						disabled={loading}
					/>
				{/if}

				<Button
					onclick={submitSecondFactor}
					disabled={loading || !codeComplete}
					class="h-10 w-full rounded-md bg-blue-700 text-white hover:bg-blue-600"
				>
					{#if loading}
						<span class="icon-[line-md--loading-loop] h-4 w-4"></span>
					{:else}
						Verify
					{/if}
				</Button>

				<div class="flex w-full items-center justify-between gap-2">
					<Button
						variant="outline"
						size="sm"
						class="rounded-md"
						onclick={onCancelSecondFactor}
						disabled={loading}
					>
						<span class="icon-[lucide--arrow-left] size-4" aria-hidden="true"></span>
						Back
					</Button>
					<Button
						variant="outline"
						size="sm"
						class="rounded-md"
						onclick={switchCodeMethod}
						disabled={loading}
					>
						<span
							class={codeMethod === 'totp'
								? 'icon-[lucide--key-round] size-4'
								: 'icon-[lucide--smartphone] size-4'}
							aria-hidden="true"
						></span>
						{codeMethod === 'totp' ? 'Use a recovery code' : 'Use your authenticator app'}
					</Button>
				</div>
			</Card.Content>
		{:else}
			<Card.Content class="space-y-4 p-6">
				{#if !oidcRealm}
					<div class="flex items-center gap-2">
						<Label for="username" class="w-44">Username</Label>
						<Input
							id="username"
							class="h-8 w-full"
							type="text"
							placeholder="Enter your username"
							bind:value={username}
							autocomplete="off"
							required
						/>
					</div>
					<div class="flex items-center gap-2">
						<Label for="password" class="w-44">Password</Label>
						<div class="relative w-full">
							<Input
								id="password"
								type={passwordVisible ? 'text' : 'password'}
								placeholder="●●●●●●●●"
								autocomplete="off"
								class="h-8 w-full pr-9"
								bind:value={password}
								required
							/>
							<button
								type="button"
								class="text-muted-foreground hover:text-foreground focus-visible:ring-ring absolute inset-y-0 right-0 flex w-9 items-center justify-center rounded-r-md transition-colors focus-visible:ring-2 focus-visible:outline-none"
								onclick={() => (passwordVisible = !passwordVisible)}
								aria-label={passwordVisible ? 'Hide password' : 'Show password'}
								aria-pressed={passwordVisible}
							>
								<span
									class={passwordVisible
										? 'icon-[lucide--eye-off] size-4'
										: 'icon-[lucide--eye] size-4'}
									aria-hidden="true"
								></span>
							</button>
						</div>
					</div>
				{/if}

				<div class="flex items-center gap-2">
					<Label for="realm" class="w-44">Realm</Label>
					<Select.Root type="single" bind:value={authType}>
						<Select.Trigger class="h-8 w-full">
							{#if oidcRealm}
								{oidcRealm.label}
							{:else if authType === 'pam' && pamEnabled}
								PAM
							{:else}
								Sylve
							{/if}
						</Select.Trigger>
						<Select.Content>
							{#if pamEnabled}
								<Select.Item value="pam">PAM</Select.Item>
							{/if}
							<Select.Item value="sylve">Sylve</Select.Item>
							{#each realms as realm (realm.name)}
								<Select.Item value={`oidc:${realm.name}`}>{realm.label}</Select.Item>
							{/each}
						</Select.Content>
					</Select.Root>
				</div>
				{#if realmsNeedHTTPS}
					<p class="text-muted-foreground text-xs">
						Signing in through an identity provider needs HTTPS. Open Sylve at its HTTPS address to
						use it.
					</p>
				{/if}

				<!-- @wc-ignore -->
				<div class="flex items-center gap-2" title="Language selection is disabled for now">
					<Label for="language" class="w-44">Language</Label>
					<Select.Root type="single" bind:value={language}>
						<Select.Trigger class="h-8 w-full">
							{languageArr.find((lang) => lang.value === language)?.label || 'Select Language'}
						</Select.Trigger>
						<Select.Content>
							<Select.Item value="zh-CN">Simplified Chinese (简体中文)</Select.Item>
							<Select.Item value="cs">Czech (Čeština)</Select.Item>
							<Select.Item value="en">English</Select.Item>
							<Select.Item value="de">German (Deutsch)</Select.Item>
							<Select.Item value="hi">Hindi (हिन्दी)</Select.Item>
							<Select.Item value="mal">Malayalam (മലയാളം)</Select.Item>
						</Select.Content>
					</Select.Root>
				</div>
			</Card.Content>

			<Card.Footer class="flex items-center justify-between">
				<div class="flex items-center space-x-2">
					{#if !oidcRealm}
						<Checkbox id="remember" bind:checked={remember} />
						<Label for="remember" class="text-sm font-medium">Remember Me</Label>
					{/if}
				</div>
				<div class="flex items-center gap-2">
					<Button
						onclick={submitPasskeyLogin}
						disabled={loading || loadingPasskey}
						size="sm"
						variant="outline"
						class="rounded-md"
					>
						{#if loadingPasskey}
							<span class="apple-fp" aria-hidden="true">
								<svg class="apple-fp-svg" viewBox="0 0 24 24" fill="none" role="presentation">
									<g class="fp-ghost">
										<path d="M12 3.4C8.4 3.4 5.5 6.3 5.5 9.9V12" />
										<path d="M12 5.7c2.4 0 4.3 1.9 4.3 4.3v2" />
										<path d="M8.4 9.9v2.5c0 2 1.6 3.6 3.6 3.6s3.6-1.6 3.6-3.6V9.9" />
										<path d="M4 11.4v.8c0 4.4 3.6 8 8 8s8-3.6 8-8v-.8" />
										<path d="M2.8 11.2v1c0 5 4.1 9.1 9.2 9.1s9.2-4.1 9.2-9.1v-1" />
									</g>
									<g class="fp-active">
										<path
											class="fp-stroke fp-fwd"
											style="--d: 0ms"
											pathLength="100"
											d="M12 3.4C8.4 3.4 5.5 6.3 5.5 9.9V12"
										/>
										<path
											class="fp-stroke fp-rev"
											style="--d: 70ms"
											pathLength="100"
											d="M12 5.7c2.4 0 4.3 1.9 4.3 4.3v2"
										/>
										<path
											class="fp-stroke fp-fwd"
											style="--d: 140ms"
											pathLength="100"
											d="M8.4 9.9v2.5c0 2 1.6 3.6 3.6 3.6s3.6-1.6 3.6-3.6V9.9"
										/>
										<path
											class="fp-stroke fp-rev"
											style="--d: 210ms"
											pathLength="100"
											d="M4 11.4v.8c0 4.4 3.6 8 8 8s8-3.6 8-8v-.8"
										/>
										<path
											class="fp-stroke fp-fwd"
											style="--d: 280ms"
											pathLength="100"
											d="M2.8 11.2v1c0 5 4.1 9.1 9.2 9.1s9.2-4.1 9.2-9.1v-1"
										/>
									</g>
								</svg>
								<span class="apple-fp-sheen"></span>
							</span>
						{:else}
							<span class="icon-[mdi--fingerprint] mr-1 h-4 w-4"></span>
							Passkey
						{/if}
					</Button>

					{#if oidcRealm}
						<Button
							onclick={submitPasswordLogin}
							disabled={redirecting || loadingPasskey}
							size="sm"
							class="rounded-md bg-blue-700 text-white hover:bg-blue-600"
						>
							{#if redirecting}
								<span class="icon-[line-md--loading-loop] h-4 w-4"></span>
							{:else}
								Sign in with {oidcRealm.label}
							{/if}
						</Button>
					{:else}
						<Button
							onclick={submitPasswordLogin}
							disabled={loading || loadingPasskey}
							size="sm"
							class="w-20 rounded-md bg-blue-700 text-white hover:bg-blue-600"
						>
							{#if loading}
								<span class="icon-[line-md--loading-loop] h-4 w-4"></span>
							{:else}
								Login
							{/if}
						</Button>
					{/if}
				</div>
			</Card.Footer>
		{/if}
	</Card.Root>
</div>

<style>
	.apple-fp {
		position: relative;
		display: inline-flex;
		height: 1.05rem;
		width: 1.05rem;
		align-items: center;
		justify-content: center;
		margin-right: 0.42rem;
		overflow: hidden;
		border-radius: 9999px;
	}

	.apple-fp-svg {
		height: 100%;
		width: 100%;
	}

	.fp-ghost path {
		stroke: currentColor;
		stroke-width: 1.45;
		opacity: 0.2;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.fp-stroke {
		stroke: currentColor;
		stroke-width: 1.45;
		stroke-linecap: round;
		stroke-linejoin: round;
		stroke-dasharray: 100;
		stroke-dashoffset: 100;
		opacity: 0;
		animation-duration: 1.95s;
		animation-timing-function: cubic-bezier(0.42, 0, 0.2, 1);
		animation-iteration-count: infinite;
		animation-delay: var(--d);
	}

	.fp-fwd {
		animation-name: fp-fill-erase-fwd;
	}

	.fp-rev {
		animation-name: fp-fill-erase-rev;
	}

	.apple-fp-sheen {
		position: absolute;
		inset: -30% -40%;
		background: linear-gradient(
			120deg,
			rgba(255, 255, 255, 0) 38%,
			rgba(255, 255, 255, 0.85) 50%,
			rgba(255, 255, 255, 0) 62%
		);
		mix-blend-mode: screen;
		opacity: 0;
		transform: translateX(-150%) rotate(10deg);
		animation: fp-sheen 1.95s cubic-bezier(0.42, 0, 0.2, 1) infinite;
	}

	@keyframes fp-fill-erase-fwd {
		0%,
		12% {
			opacity: 0;
			stroke-dashoffset: 100;
		}

		36% {
			opacity: 0.98;
			stroke-dashoffset: 0;
		}

		58% {
			opacity: 0.92;
			stroke-dashoffset: 0;
		}

		88% {
			opacity: 0;
			stroke-dashoffset: -100;
		}

		100% {
			opacity: 0;
			stroke-dashoffset: -100;
		}
	}

	@keyframes fp-fill-erase-rev {
		0%,
		12% {
			opacity: 0;
			stroke-dashoffset: -100;
		}

		36% {
			opacity: 0.98;
			stroke-dashoffset: 0;
		}

		58% {
			opacity: 0.92;
			stroke-dashoffset: 0;
		}

		88% {
			opacity: 0;
			stroke-dashoffset: 100;
		}

		100% {
			opacity: 0;
			stroke-dashoffset: 100;
		}
	}

	@keyframes fp-sheen {
		0%,
		42% {
			opacity: 0;
			transform: translateX(-150%) rotate(10deg);
		}

		48% {
			opacity: 0.35;
		}

		64% {
			opacity: 0.42;
			transform: translateX(28%) rotate(10deg);
		}

		100% {
			opacity: 0;
			transform: translateX(180%) rotate(10deg);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.fp-stroke,
		.apple-fp-sheen {
			animation: none;
			opacity: 0.9;
			stroke-dashoffset: 0;
		}
	}
</style>
