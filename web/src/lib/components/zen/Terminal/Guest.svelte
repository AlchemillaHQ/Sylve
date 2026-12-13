<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { nodePath } from '$lib/api/common';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { isMac } from '$lib/hooks/is-mac.svelte';
	import { sha256, toHex } from '$lib/utils/string';
	import { swatches } from '$lib/utils/terminal';
	import { Xterm, XtermAddon } from '@battlefieldduck/xterm-svelte';
	import type {
		ITerminalInitOnlyOptions,
		ITerminalOptions,
		Terminal
	} from '@battlefieldduck/xterm-svelte';
	import { PersistedState, useDebounce, useResizeObserver, watch } from 'runed';
	import { onMount, untrack, type Snippet } from 'svelte';
	import ColorPicker from 'svelte-awesome-color-picker';

	type FitAddonInstance = InstanceType<Awaited<ReturnType<typeof XtermAddon.FitAddon>>['FitAddon']>;
	type ControlState = {
		type: 'control-state';
		hasControl: boolean;
		controllerUsername: string;
		observerCount: number;
	};

	let {
		path,
		hostname,
		storagePrefix,
		legacyPrefix,
		name,
		subject,
		label,
		available,
		pending,
		controlled,
		leading,
		trailing
	}: {
		path: string;
		hostname: string;
		storagePrefix: string;
		legacyPrefix: string;
		name: string;
		subject: string;
		label: string;
		available: boolean;
		pending: boolean;
		controlled: boolean;
		leading?: Snippet;
		trailing?: Snippet;
	} = $props();

	const DEFAULT_THEME = { background: '#282c34', foreground: '#FFFFFF', fontSize: 14 };
	const id = $props.id();

	function key(suffix: string): string {
		const scoped = untrack(() => `${storagePrefix}-${suffix}`);
		const legacy = untrack(() => `${legacyPrefix}-${suffix}`);
		if (typeof localStorage !== 'undefined' && localStorage.getItem(scoped) === null) {
			const value = localStorage.getItem(legacy);
			if (value !== null) localStorage.setItem(scoped, value);
		}
		return scoped;
	}

	const userDisconnected = new PersistedState(key('state'), false);
	const theme = new PersistedState(key('theme'), DEFAULT_THEME);
	const initialTheme = untrack(() => ({
		background: theme.current.background || DEFAULT_THEME.background,
		foreground: theme.current.foreground || DEFAULT_THEME.foreground,
		fontSize: theme.current.fontSize || DEFAULT_THEME.fontSize
	}));

	const options: ITerminalOptions & ITerminalInitOnlyOptions = {
		cursorBlink: true,
		cursorStyle: 'bar',
		disableStdin: true,
		scrollback: 10000,
		fontFamily: 'Monaco, Menlo, "Courier New", monospace',
		fontSize: initialTheme.fontSize,
		theme: { background: initialTheme.background, foreground: initialTheme.foreground }
	};

	let hash = $state('');
	let settingsOpen = $state(false);
	let fontSize = $state(initialTheme.fontSize);
	let background = $state(initialTheme.background);
	let foreground = $state(initialTheme.foreground);

	let terminal = $state<Terminal>();
	let readyTerminal = $state<Terminal>();
	let fitAddon: FitAddonInstance | null = null;
	let ws: WebSocket | null = null;
	let wrapper = $state<HTMLElement | null>(null);
	let connection = $state<'disconnected' | 'connecting' | 'connected'>('disconnected');
	let interrupted = $state(false);
	let hasControl = $state(false);
	let controller = $state('');
	let observers = $state(0);
	let takeoverOpen = $state(false);
	let takeoverPending = $state(false);
	let token = 0;
	let retries = 0;
	let retryTimer: ReturnType<typeof setTimeout> | undefined;
	let connectTimer: ReturnType<typeof setTimeout> | undefined;
	let destroyed = false;

	let controlLabel = $derived(
		!controlled
			? 'Connected'
			: hasControl
				? 'You have control'
				: controller
					? `Controlled by ${controller}`
					: 'View only'
	);

	function fitAndSend() {
		if (!terminal || !fitAddon) return;
		try {
			fitAddon.fit();
		} catch {
			return;
		}
		sendSize(terminal.cols, terminal.rows);
	}

	function setFontSize(size: number) {
		const clamped = Math.max(8, Math.min(24, Math.round(Number.isFinite(size) ? size : 14)));
		fontSize = clamped;
		theme.current.fontSize = clamped;
		if (!terminal) return;
		terminal.options.fontSize = clamped;
		fitAndSend();
	}

	const applyFontSize = useDebounce(() => setFontSize(fontSize), 200);
	const applyColors = useDebounce(() => {
		if (theme.current.background === background && theme.current.foreground === foreground) return;
		theme.current.background = background;
		theme.current.foreground = foreground;
		if (terminal) terminal.options.theme = { background, foreground };
	}, 300);

	function resetTheme() {
		background = DEFAULT_THEME.background;
		foreground = DEFAULT_THEME.foreground;
		applyColors();
		setFontSize(DEFAULT_THEME.fontSize);
	}

	function controlState(text: string): ControlState | null {
		let value: unknown;
		try {
			value = JSON.parse(text);
		} catch {
			return null;
		}
		if (!value || typeof value !== 'object') return null;
		const state = value as Partial<ControlState>;
		const valid =
			state.type === 'control-state' &&
			typeof state.hasControl === 'boolean' &&
			typeof state.controllerUsername === 'string' &&
			typeof state.observerCount === 'number' &&
			Number.isInteger(state.observerCount) &&
			state.observerCount >= 0;
		return valid ? (state as ControlState) : null;
	}

	function resetControl() {
		hasControl = false;
		controller = '';
		observers = 0;
		takeoverOpen = false;
		takeoverPending = false;
		if (terminal) terminal.options.disableStdin = true;
	}

	function applyControl(state: ControlState) {
		const gained = !hasControl && state.hasControl;
		hasControl = state.hasControl;
		controller = state.controllerUsername;
		observers = state.observerCount;
		takeoverPending = false;
		if (state.hasControl) takeoverOpen = false;
		if (terminal) terminal.options.disableStdin = !state.hasControl;
		if (!gained) return;
		const active = token;
		const activeTerminal = terminal;
		requestAnimationFrame(() => {
			requestAnimationFrame(() => {
				if (destroyed || active !== token || terminal !== activeTerminal) return;
				fitAndSend();
				activeTerminal?.focus();
			});
		});
	}

	function sendSize(cols: number, rows: number) {
		if (!hasControl || !ws || ws.readyState !== WebSocket.OPEN) return;
		ws.send(new TextEncoder().encode('\x01' + JSON.stringify({ cols, rows })));
	}

	function takeControl() {
		if (!controlled || hasControl || takeoverPending || !ws || ws.readyState !== WebSocket.OPEN) {
			return;
		}
		takeoverPending = true;
		try {
			ws.send(new Uint8Array([2]));
		} catch {
			takeoverPending = false;
		}
	}

	function socketActive() {
		return connection === 'connected' || connection === 'connecting';
	}

	function cleanup() {
		clearTimeout(retryTimer);
		clearTimeout(connectTimer);
		retryTimer = undefined;
		connectTimer = undefined;
		token += 1;
		connection = 'disconnected';
		interrupted = false;
		resetControl();
		const socket = ws;
		ws = null;
		if (socket) {
			socket.onopen = null;
			socket.onmessage = null;
			socket.onerror = null;
			socket.onclose = null;
			socket.close();
		}
	}

	function disconnect() {
		userDisconnected.current = true;
		cleanup();
	}

	function resetForStateChange() {
		userDisconnected.current = false;
		retries = 0;
		cleanup();
		terminal?.reset();
	}

	function reconnect() {
		if (socketActive()) return;
		cleanup();
		retries = 0;
		userDisconnected.current = false;
		connect();
	}

	function connect() {
		if (destroyed || userDisconnected.current || !terminal || terminal !== readyTerminal) return;
		if (pending || !available || !hash || socketActive()) return;

		interrupted = false;
		resetControl();

		const url = `${nodePath(path, hostname)}?auth=${encodeURIComponent(toHex(JSON.stringify({ hash })))}`;
		const active = ++token;
		const activeTerminal = terminal;
		const socket = new WebSocket(url);
		socket.binaryType = 'arraybuffer';
		ws = socket;
		connection = 'connecting';

		socket.onopen = () => {
			if (destroyed || active !== token || terminal !== activeTerminal) return;
			clearTimeout(connectTimer);
			connectTimer = undefined;
			connection = 'connected';
			interrupted = false;
			activeTerminal.reset();
			if (!controlled) {
				applyControl({
					type: 'control-state',
					hasControl: true,
					controllerUsername: '',
					observerCount: 0
				});
				return;
			}
			requestAnimationFrame(() => {
				requestAnimationFrame(() => {
					if (destroyed || active !== token || terminal !== activeTerminal) return;
					fitAndSend();
				});
			});
		};

		socket.onmessage = (event) => {
			if (destroyed || active !== token || terminal !== activeTerminal) return;
			try {
				if (event.data instanceof ArrayBuffer) {
					activeTerminal.write(new Uint8Array(event.data));
				} else if (typeof event.data === 'string') {
					const message = controlled ? controlState(event.data) : null;
					if (message) applyControl(message);
					else activeTerminal.write(event.data);
				}
			} catch {
				return;
			}
		};

		const end = () => {
			if (active !== token) return;
			cleanup();
			if (destroyed || userDisconnected.current || pending || !available) return;
			if (retries < 3) {
				retries += 1;
				retryTimer = setTimeout(() => {
					retryTimer = undefined;
					connect();
				}, 1000);
			} else {
				interrupted = true;
			}
		};
		socket.onclose = socket.onerror = end;
		connectTimer = setTimeout(end, 10000);
	}

	function onData(input: string) {
		if (!hasControl || !ws || ws.readyState !== WebSocket.OPEN) return;
		ws.send(new TextEncoder().encode('\x00' + input));
	}

	async function onLoad(loaded: Terminal) {
		cleanup();
		readyTerminal?.dispose();
		readyTerminal = undefined;
		fitAddon = null;
		terminal = loaded;
		const { FitAddon } = await XtermAddon.FitAddon();
		if (destroyed || terminal !== loaded || !available) {
			loaded.dispose();
			return;
		}
		fitAddon = new FitAddon();
		loaded.loadAddon(fitAddon);
		loaded.options.fontSize = theme.current.fontSize || DEFAULT_THEME.fontSize;
		loaded.options.theme = {
			background: theme.current.background,
			foreground: theme.current.foreground
		};
		loaded.attachCustomKeyEventHandler((event) => {
			const zoom = isMac ? event.metaKey : event.ctrlKey;
			const other = isMac ? event.ctrlKey : event.metaKey;
			if (event.type === 'keydown' && zoom && !event.altKey && !other) {
				if (event.key === '+' || event.key === '=') {
					event.preventDefault();
					setFontSize((theme.current.fontSize || DEFAULT_THEME.fontSize) + 1);
					return false;
				}
				if (event.key === '-' || event.key === '_') {
					event.preventDefault();
					setFontSize((theme.current.fontSize || DEFAULT_THEME.fontSize) - 1);
					return false;
				}
			}
			return true;
		});
		retries = 0;
		readyTerminal = loaded;
		requestAnimationFrame(() => {
			requestAnimationFrame(() => {
				if (!destroyed && terminal === loaded) fitAndSend();
			});
		});
	}

	function beforeUnload(event: BeforeUnloadEvent) {
		if (ws && ws.readyState === WebSocket.OPEN) {
			event.preventDefault();
			event.returnValue = '';
		}
	}

	useResizeObserver(
		() => wrapper,
		() => fitAndSend()
	);

	watch(
		() => [available, pending, readyTerminal, hash] as const,
		([isAvailable, isPending]) => {
			if (!isAvailable) {
				resetForStateChange();
				readyTerminal?.dispose();
				readyTerminal = undefined;
				fitAddon = null;
				terminal = undefined;
				return;
			}
			if (isPending) {
				resetForStateChange();
				return;
			}
			connect();
		},
		{ lazy: true }
	);

	onMount(() => {
		void sha256(storage.token || '', 1).then((value) => {
			if (!destroyed) hash = value;
		});
		window.addEventListener('beforeunload', beforeUnload);
		return () => {
			destroyed = true;
			window.removeEventListener('beforeunload', beforeUnload);
			cleanup();
			applyFontSize.cancel?.();
			applyColors.cancel?.();
			terminal?.dispose();
			readyTerminal = undefined;
			fitAddon = null;
			terminal = undefined;
		};
	});
</script>

<div class="flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-2">
	{@render leading?.()}
	<span
		class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs"
		role="status"
		aria-live="polite"
	>
		<span
			class="size-2 shrink-0 rounded-full {connection === 'connected'
				? 'bg-emerald-500'
				: connection === 'connecting' || pending
					? 'bg-amber-500'
					: 'bg-muted-foreground/50'}"
			aria-hidden="true"
		></span>
		<span class="truncate">
			{#if pending}
				Waiting for the {subject}…
			{:else if connection === 'connected'}
				{controlLabel}{observers > 1 ? ` · ${observers} Connected` : ''}
			{:else if connection === 'connecting'}
				Connecting…
			{:else}
				Disconnected
			{/if}
		</span>
	</span>

	<div class="ml-auto flex items-center gap-2">
		{#if controlled && connection === 'connected' && !hasControl}
			<Button
				variant="outline"
				size="sm"
				class="h-8 gap-1.5"
				disabled={takeoverPending}
				onclick={() => (takeoverOpen = true)}
			>
				<span
					class="{takeoverPending
						? 'icon-[lucide--loader-circle] animate-spin'
						: 'icon-[lucide--keyboard]'} size-4"
					aria-hidden="true"
				></span>
				{takeoverPending ? 'Taking Control…' : 'Take Control'}
			</Button>
		{/if}
		{#if connection === 'connected'}
			<Button variant="outline" size="sm" class="h-8 gap-1.5" onclick={disconnect}>
				<span class="icon-[lucide--unplug] size-4" aria-hidden="true"></span>
				Disconnect
			</Button>
		{:else}
			<Button
				variant="outline"
				size="sm"
				class="h-8 gap-1.5"
				disabled={connection === 'connecting' || pending || !readyTerminal}
				onclick={reconnect}
			>
				<span class="icon-[lucide--plug] size-4" aria-hidden="true"></span>
				Connect
			</Button>
		{/if}
		<Button
			variant="outline"
			size="icon"
			class="size-8"
			aria-label="Clear the terminal"
			title="Clear the terminal"
			onclick={() => {
				terminal?.clear();
				terminal?.focus();
			}}
		>
			<span class="icon-[lucide--brush-cleaning] size-4" aria-hidden="true"></span>
		</Button>
		<Button
			variant="outline"
			size="icon"
			class="size-8"
			aria-label="Terminal settings"
			title="Terminal settings"
			onclick={() => (settingsOpen = true)}
		>
			<span class="icon-[lucide--settings-2] size-4" aria-hidden="true"></span>
		</Button>
		{@render trailing?.()}
	</div>
</div>

<div class="relative flex min-h-0 flex-1 flex-col">
	{#if interrupted && connection === 'disconnected' && !userDisconnected.current && !pending}
		<p
			class="shrink-0 border-b border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300"
			role="alert"
		>
			The {label.toLowerCase()} connection dropped. Select Connect to try again.
		</p>
	{/if}
	{#if userDisconnected.current}
		<div
			class="text-muted-foreground flex min-h-0 flex-1 flex-col items-center justify-center gap-3 text-center text-sm"
		>
			<span class="icon-[lucide--unplug] size-8" aria-hidden="true"></span>
			<p>You disconnected from the {label.toLowerCase()}.</p>
		</div>
	{/if}
	<div
		bind:this={wrapper}
		class="terminal-wrapper min-h-0 w-full flex-1 overflow-hidden p-1"
		class:hidden={userDisconnected.current}
		style:background-color={theme.current.background}
	>
		<Xterm
			class="h-full w-full caret-transparent focus:outline-none"
			style="outline: none;"
			role="application"
			aria-label="{label} for {name}"
			tabindex={-1}
			{options}
			bind:terminal
			{onLoad}
			{onData}
			onpointerdown={() => terminal?.focus()}
		/>
	</div>
</div>

{#if settingsOpen}
	<Dialog.Root
		open
		onOpenChange={(open) => {
			if (!open) settingsOpen = false;
		}}
	>
		<Dialog.Content
			class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-md"
			showCloseButton={false}
		>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="icon-[lucide--settings-2] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						Terminal Settings
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						Font size and colors for this {subject}’s {label.toLowerCase()}.
					</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
			<div class="min-h-0 flex-1 space-y-5 overflow-y-auto p-4">
				<div class="grid gap-2">
					<Label for="{id}-font-size">Font Size</Label>
					<Input
						id="{id}-font-size"
						type="number"
						min={8}
						max={24}
						value={fontSize}
						oninput={(event) => {
							fontSize = Number(event.currentTarget.value);
							applyFontSize();
						}}
					/>
				</div>
				<div class="color-pickers grid grid-cols-2 gap-4">
					<ColorPicker bind:hex={background} {swatches} onInput={applyColors} label="Background" />
					<ColorPicker bind:hex={foreground} {swatches} onInput={applyColors} label="Text" />
				</div>
			</div>
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				<Button variant="ghost" onclick={resetTheme}>Reset</Button>
				<Button onclick={() => (settingsOpen = false)}>Done</Button>
			</div>
		</Dialog.Content>
	</Dialog.Root>
{/if}

{#if controlled}
	<AlertDialog.Root bind:open={takeoverOpen}>
		<AlertDialog.Content class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0">
			<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
				<AlertDialog.Header class="min-w-0 text-left">
					<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="icon-[lucide--keyboard] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						Take control of the {label.toLowerCase()}?
					</AlertDialog.Title>
				</AlertDialog.Header>
				<AlertDialog.Cancel disabled={takeoverPending}>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</AlertDialog.Cancel>
			</div>
			<div class="min-h-0 flex-1 overflow-y-auto p-4">
				<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
					Your typing goes to the {subject} from now on{#if controller}, and <span
							class="text-foreground font-medium">{controller}</span
						> can only watch{/if}. Everyone connected keeps seeing the same output.
				</AlertDialog.Description>
			</div>
			<AlertDialog.Footer class="shrink-0 border-t p-4">
				<Button disabled={takeoverPending} onclick={takeControl}>Take Control</Button>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}

<style>
	:global(.terminal-wrapper .xterm) {
		height: 100%;
		padding: 0;
	}

	:global(.terminal-wrapper .xterm-viewport) {
		background-color: transparent !important;
	}

	:global(.color-pickers .alpha) {
		display: none;
	}

	:global(.color-pickers .color) {
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.25);
	}

	:global(.color-pickers .color:focus-visible),
	:global(.color-pickers input:focus-visible ~ .color) {
		outline-color: var(--ring);
	}
</style>
