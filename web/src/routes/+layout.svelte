<script lang="ts">
	import '@fontsource/noto-sans';
	import '@fontsource/noto-sans/700.css';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { IsDocumentVisible, IsIdle, watch } from 'runed';
	import { fade } from 'svelte/transition';
	import { preloadData, onNavigate } from '$app/navigation';
	import {
		finishOIDCLogin,
		finishSecondFactor,
		isTokenValid,
		login,
		loginWithPasskey,
		isInitialized,
		OIDC_CALLBACK_PATH,
		takeOIDCReturnPath,
		type SecondFactorChallenge
	} from '$lib/api/auth';
	import type { SecondFactorMethod } from '$lib/api/auth/twoFactor';
	import { toast } from 'svelte-sonner';
	import Login from '$lib/components/custom/Login.svelte';
	import Throbber from '$lib/components/custom/Throbber.svelte';
	import ThrobberOverlay from '$lib/components/custom/ThrobberOverlay.svelte';
	import Shell from '$lib/components/skeleton/Shell.svelte';
	import ZenShell from '$lib/components/zen/Shell.svelte';
	import ZenThrobber from '$lib/components/zen/Throbber.svelte';
	import { entering, homePath, ui } from '$lib/stores/interface.svelte';
	import { Toaster } from '$lib/components/ui/sonner/index.js';
	import { addTabulatorFilters } from '$lib/utils/table';
	import { mode, ModeWatcher, setMode } from 'mode-watcher';
	import { onMount, type Component } from 'svelte';
	import '../locales/main.loader.svelte.js';
	import Initialize from '$lib/components/custom/Initialization/Initialize.svelte';
	import { sleep } from '$lib/utils';
	import '../app.css';
	import { storage } from '$lib';
	import { loadLocale } from 'wuchale/load-utils';
	import type { Locales } from '$lib/types/common.js';
	import { page } from '$app/state';
	import Reboot from '$lib/components/custom/Initialization/Reboot.svelte';
	import { getLocalBasicSettings } from '$lib/api/system/settings.js';
	import { ProgressBar } from '@prgm/sveltekit-progress-bar';
	import About from '$lib/components/custom/About.svelte';
	import { startSSEEvents, stopSSEEvents } from '$lib/api/events';
	import { clearPermissions, loadPermissions } from '$lib/stores/permissions.svelte';
	import { onDestroy } from 'svelte';
	import { connection } from '$lib/stores/api.svelte';
	import { handleCommandKeydown } from '$lib/system.js';
	import Index from '$lib/components/custom/Command/Index.svelte';
	import { resolve } from '$app/paths';
	import {
		setEnabledServicesForHostname,
		syncActiveEnabledServices
	} from '$lib/utils/enabled-services';
	import { useSafeGoto } from '$lib/hooks/navigation.svelte';
	import { isAPIResponse } from '$lib/utils/http.js';
	import ErrorDetailModal from '$lib/components/custom/Dialog/ErrorDetailModal.svelte';
	import { initializeDemoRuntime, isDemoMode } from '$lib/demo/runtime';

	let { children } = $props();
	initializeDemoRuntime();
	let DemoHostRuntimeComponent = $state<Component<{ hostname?: string }> | null>(null);

	let initialized = $state<boolean | null>(isDemoMode ? true : null);
	let rebooted = $state<boolean>(isDemoMode);

	let loading = $state({
		throbber: !isDemoMode && page.url.pathname === OIDC_CALLBACK_PATH,
		login: false,
		passkey: false,
		initialization: false
	});
	let showZenThrobber = $derived(entering.zen || (loading.throbber && ui.zen));

	$effect(() => {
		document.documentElement.classList.toggle('high-contrast', ui.highContrast);
	});

	function handleDemoMessage(event: MessageEvent) {
		if (
			!isDemoMode ||
			event.source !== window.parent ||
			event.data?.type !== 'sylve-demo-theme' ||
			(event.data.theme !== 'light' && event.data.theme !== 'dark')
		) {
			return;
		}

		setMode(event.data.theme);
	}

	onMount(async () => {
		loadLocale((storage.language || 'en') as Locales);
		addTabulatorFilters();

		if (isDemoMode) {
			void import('$lib/components/custom/Terminal/DemoHostRuntime.svelte').then(
				(module) => (DemoHostRuntimeComponent = module.default)
			);
			window.addEventListener('message', handleDemoMessage);
			initialized = true;
			rebooted = true;

			if (page.url.pathname === '/') {
				await preloadData(homePath());
				await useSafeGoto(homePath(), { replaceState: true });
			}

			requestAnimationFrame(() => {
				requestAnimationFrame(() => {
					window.parent.postMessage({ type: 'sylve-demo-ready' }, '*');
				});
			});
			return;
		}

		if (page.url.pathname === OIDC_CALLBACK_PATH && (await handleOIDCCallback())) {
			return;
		}

		const validToken = await isTokenValid();

		if (validToken) {
			void startSSEEvents();

			loading.initialization = true;
			loading.throbber = true;

			let [isInit, isRebooted] = [false, false];

			try {
				[isInit, isRebooted] = await isInitialized();
				initialized = isInit;
				rebooted = isRebooted;
			} catch {
				initialized = false;
				rebooted = false;
			}

			loading.initialization = false;

			if (initialized && rebooted && page.url.pathname === '/') {
				await preloadData(homePath());
				await useSafeGoto(homePath(), { replaceState: true });
			}

			const minimumThrobberDelay = sleep(1500);

			try {
				if (initialized && rebooted) {
					const basicSettings = await getLocalBasicSettings();

					if (isAPIResponse(basicSettings)) {
						console.error('Failed to fetch basic settings:', basicSettings);
					} else {
						setEnabledServicesForHostname(
							storage.localHostname || storage.hostname,
							basicSettings.services
						);
						syncActiveEnabledServices(page.url.pathname);
					}
				}
			} catch (error) {
				console.error('Failed to fetch basic settings:', error);
			} finally {
				await minimumThrobberDelay;
				loading.throbber = false;
			}
		} else {
			stopSSEEvents();
			storage.token = '';
			storage.localHostname = '';
			storage.enabledServices = null;
			storage.enabledServicesByHostname = {};
			initialized = null;
			rebooted = false;
		}
	});

	onDestroy(() => {
		if (isDemoMode) window.removeEventListener('message', handleDemoMessage);
		if (!isDemoMode) stopSSEEvents();
	});

	async function afterLogin(toLoginPath: string) {
		loading.throbber = true;
		loading.initialization = true;

		try {
			try {
				[initialized, rebooted] = await isInitialized();
			} catch (error) {
				console.error('Initialization check error:', error);
				initialized = false;
				rebooted = false;
			}

			await useSafeGoto(resolve('/'));

			if (!initialized || !rebooted) {
				return;
			}

			const basicSettings = await getLocalBasicSettings();
			if (isAPIResponse(basicSettings)) {
				console.error('Failed to fetch basic settings:', basicSettings);
				return;
			}

			setEnabledServicesForHostname(
				storage.localHostname || storage.hostname,
				basicSettings.services
			);
			syncActiveEnabledServices(page.url.pathname);

			let target = toLoginPath;

			if (!target) {
				target = page.url.pathname;
			}

			if (target === '/') {
				target = homePath();
			}

			await preloadData(target);
			await useSafeGoto(target, { replaceState: true });
		} finally {
			loading.initialization = false;
			await sleep(1500);
			loading.throbber = false;
		}
	}

	async function handleOIDCCallback(): Promise<boolean> {
		const params = page.url.searchParams;
		const code = params.get('code') ?? '';
		const state = params.get('state') ?? '';
		const refused = params.get('error');
		const returnPath = takeOIDCReturnPath();
		await useSafeGoto(resolve('/'), { replaceState: true });

		if (refused || !code || !state) {
			console.warn('OIDC sign-in refused:', refused, params.get('error_description'));
			toast.error('The identity provider did not complete the sign-in', {
				position: 'bottom-center'
			});
			loading.throbber = false;
			return false;
		}

		const signedIn = await finishOIDCLogin(code, state);
		if (signedIn) {
			await afterLogin(returnPath);
		} else {
			loading.throbber = false;
		}
		return signedIn;
	}

	let secondFactor = $state<{ challenge: SecondFactorChallenge; path: string } | null>(null);

	async function handleSecondFactor(method: SecondFactorMethod, code: string) {
		if (!secondFactor || loading.login) return;
		loading.login = true;
		const pending = secondFactor;
		const outcome = await finishSecondFactor(pending.challenge.requestId, method, code);
		if (outcome === 'restart') {
			secondFactor = null;
		}
		loading.login = false;
		if (outcome === 'ok') {
			await afterLogin(pending.path);
		}
	}

	async function handleLogin(
		username: string,
		password: string,
		type: string,
		remember: boolean,
		toLoginPath: string = ''
	) {
		let isError = false;
		loading.login = true;

		try {
			const result = await login(username, password, type, remember);
			if (typeof result === 'object') {
				isError = true;
				secondFactor = { challenge: result, path: toLoginPath };
				loading.login = false;
				return;
			}
			if (result) {
				loading.login = false;
				await afterLogin(toLoginPath);
				return;
			} else {
				isError = true;
				loading.login = false;
			}
		} catch {
			isError = true;
			loading.login = false;
		} finally {
			if (!isError) {
				await sleep(800);
			}
		}

		loading.login = false;
		await sleep(800);
		loading.throbber = false;
		return;
	}

	async function handlePasskeyLogin(remember: boolean, toLoginPath: string = '') {
		let isError = false;
		loading.passkey = true;

		try {
			const result = await loginWithPasskey(remember);
			if (typeof result === 'object') {
				isError = true;
				secondFactor = { challenge: result, path: toLoginPath };
				loading.passkey = false;
				return;
			}
			if (result) {
				loading.passkey = false;
				await afterLogin(toLoginPath);
				return;
			} else {
				isError = true;
				loading.passkey = false;
			}
		} catch {
			isError = true;
			loading.passkey = false;
		} finally {
			if (!isError) {
				await sleep(800);
			}
		}

		loading.passkey = false;
		await sleep(800);
		loading.throbber = false;
	}

	const visible = new IsDocumentVisible();
	const idle = new IsIdle({ timeout: 10000 });

	watch(
		() => visible.current,
		(current) => {
			storage.visible = current;
		}
	);

	watch(
		() => idle.current,
		(current) => {
			storage.idle = current;
		}
	);

	watch(
		() => storage.token,
		(token) => {
			if (isDemoMode) return;
			if (token) {
				void startSSEEvents();
				void loadPermissions();
			} else {
				stopSSEEvents();
				clearPermissions();
			}
		}
	);

	onNavigate((navigation) => {
		if (showZenThrobber || entering.classic) return;
		if (!document.startViewTransition) return;
		if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;

		return new Promise((resolve) => {
			document.startViewTransition(async () => {
				resolve();
				await navigation.complete;
			});
		});
	});

	let busy = $state(false);
	let restartPlanned = $derived(connection.plannedRestart !== null);
</script>

<svelte:head>
	<!-- @wc-ignore -->
	<title>Sylve</title>
</svelte:head>

<svelte:document onkeydown={handleCommandKeydown} />

<Toaster />
<ErrorDetailModal />
<ModeWatcher />
{#if isDemoMode && DemoHostRuntimeComponent}
	<DemoHostRuntimeComponent hostname={storage.hostname || 'leto'} />
{/if}

{#if showZenThrobber}
	<ZenThrobber />
{/if}

{#if entering.classic}
	<ThrobberOverlay />
{/if}

<Tooltip.Provider>
	{#if loading.throbber}
		{#if !ui.zen}
			<Throbber />
		{/if}
	{:else if storage.token && !loading.throbber && !loading.login}
		{#if initialized === null}
			<!-- Waiting for initialization state -->
		{:else if initialized === false || rebooted === false}
			{#if !initialized}
				<div transition:fade|global={{ duration: 400 }}>
					<Initialize bind:initialized />
				</div>
			{:else if !rebooted}
				<div transition:fade|global={{ duration: 400 }}>
					<Reboot />
				</div>
			{/if}
		{:else}
			<div transition:fade|global={{ duration: 400 }}>
				<ProgressBar
					id="top-loader"
					viewTransitionName="top-loader"
					class={mode.current === 'dark' ? 'text-white' : 'text-green-500'}
					zIndex={9999}
					bind:busy
				/>
				{#if ui.zen}
					<ZenShell>
						<Index />
						{@render children()}
					</ZenShell>
				{:else}
					<Shell>
						<Index />
						{@render children()}
					</Shell>
				{/if}
				{#if connection.sseConnected === false}
					<div
						transition:fade={{ duration: 300 }}
						class="fixed inset-0 z-10000 flex flex-col items-center justify-center bg-black/70 backdrop-blur-sm"
					>
						<div
							class="flex flex-col items-center gap-3 rounded-xl border bg-background/90 px-10 py-8 shadow-2xl"
						>
							<span
								class={restartPlanned
									? 'icon-[mdi--restart] h-16 w-16 animate-spin'
									: 'icon-[mdi--connection] h-16 w-16'}
							></span>
							<p class="text-xl font-semibold text-foreground">
								{restartPlanned ? 'Restarting Sylve' : 'Connection lost'}
							</p>
							<p class="text-sm text-muted-foreground">
								{connection.plannedRestart?.message ?? 'Trying to reconnect to the server…'}
							</p>
							<div class="mt-1 flex gap-1">
								<span
									class="inline-block h-2 w-2 animate-bounce rounded-full [animation-delay:0ms]"
									class:bg-primary={restartPlanned}
									class:bg-red-500={!restartPlanned}
								></span>
								<span
									class="inline-block h-2 w-2 animate-bounce rounded-full [animation-delay:150ms]"
									class:bg-primary={restartPlanned}
									class:bg-red-500={!restartPlanned}
								></span>
								<span
									class="inline-block h-2 w-2 animate-bounce rounded-full [animation-delay:300ms]"
									class:bg-primary={restartPlanned}
									class:bg-red-500={!restartPlanned}
								></span>
							</div>
						</div>
					</div>
				{/if}
			</div>
		{/if}
	{:else}
		<div transition:fade|global={{ duration: 400 }} onoutroend={() => (secondFactor = null)}>
			<Login
				onLogin={handleLogin}
				onPasskeyLogin={handlePasskeyLogin}
				onSecondFactor={handleSecondFactor}
				onCancelSecondFactor={() => (secondFactor = null)}
				secondFactor={secondFactor?.challenge ?? null}
				loading={loading.login}
				loadingPasskey={loading.passkey}
			/>
		</div>
	{/if}
</Tooltip.Provider>

<About bind:open={storage.openAbout} />

<style>
	:global(#top-loader) {
		height: 0.5px !important;
	}

	:global(#top-loader .svelte-progress-bar-leader) {
		display: none;
	}

	:global(::view-transition-group(top-loader-bar)),
	:global(::view-transition-old(top-loader-bar)),
	:global(::view-transition-new(top-loader-bar)) {
		animation: none;
	}

	:global(::view-transition-old(top-loader-bar)),
	:global(::view-transition-new(top-loader-bar)) {
		width: 100%;
		height: 100%;
		object-fit: fill;
		overflow: clip;
		mix-blend-mode: normal;
	}

	:global(::view-transition-old(root)),
	:global(::view-transition-new(root)) {
		animation-duration: 150ms;
	}
</style>
