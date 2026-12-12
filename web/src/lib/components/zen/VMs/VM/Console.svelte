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
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import { isMac } from '$lib/hooks/is-mac.svelte';
	import { DomainState } from '$lib/types/vm/vm';
	import { sha256, toHex } from '$lib/utils/string';
	import { swatches } from '$lib/utils/terminal';
	import { Xterm, XtermAddon } from '@battlefieldduck/xterm-svelte';
	import type {
		ITerminalInitOnlyOptions,
		ITerminalOptions,
		Terminal
	} from '@battlefieldduck/xterm-svelte';
	import { mode } from 'mode-watcher';
	import { PersistedState, useDebounce, useResizeObserver, watch } from 'runed';
	import { onMount, untrack } from 'svelte';
	import ColorPicker from 'svelte-awesome-color-picker';
	import { isOn } from '../vms';
	import { getVMPage } from './context';

	type Kind = 'vnc' | 'serial' | 'none';
	type FitAddonInstance = InstanceType<Awaited<ReturnType<typeof XtermAddon.FitAddon>>['FitAddon']>;
	type ControlState = {
		type: 'control-state';
		hasControl: boolean;
		controllerUsername: string;
		observerCount: number;
	};

	const DEFAULT_THEME = { background: '#282c34', foreground: '#FFFFFF', fontSize: 14 };

	const page = getVMPage();
	const { hostname, rid } = page;

	function key(suffix: string): string {
		const scoped = `node-${hostname}-vm-${rid}-console-${suffix}`;
		if (typeof localStorage !== 'undefined' && localStorage.getItem(scoped) === null) {
			const legacy = localStorage.getItem(`vm-${rid}-console-${suffix}`);
			if (legacy !== null) localStorage.setItem(scoped, legacy);
		}
		return scoped;
	}

	const stored =
		typeof localStorage === 'undefined' ? null : localStorage.getItem(key('preferred'));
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

	let preferred = $state<'vnc' | 'serial' | null>(
		stored === 'vnc' || stored === 'serial' ? stored : null
	);
	let hash = $state('');
	let frame = $state<HTMLElement | null>(null);
	let fullscreen = $state(false);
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

	let vncLoading = $state(true);
	let vncSettling = $state(false);

	let vm = $derived(page.vm);
	let available = $derived(vm ? isOn(vm) : false);
	let pendingAction = $derived(vm?.pendingAction ?? '');
	let kind = $derived.by<Kind>(() => {
		if (!vm) return 'none';
		if (vm.vncEnabled && vm.serial) return preferred === 'serial' ? 'serial' : 'vnc';
		if (vm.vncEnabled) return 'vnc';
		if (vm.serial) return 'serial';
		return 'none';
	});
	let vncReady = $derived(
		available &&
			kind === 'vnc' &&
			(!pendingAction ||
				(Boolean(vm?.vncWait) && (pendingAction === 'start' || pendingAction === 'reboot')))
	);
	let vncSource = $derived.by(() => {
		if (!vm?.vncEnabled || !hash) return '';
		const path = nodePath(`/api/vnc/${encodeURIComponent(String(vm.vncPort))}`, hostname);
		const params = new URLSearchParams({
			path: `${path}?auth=${toHex(JSON.stringify({ hash }))}`,
			password: vm.vncPassword,
			resize: 'scale',
			show_dot: 'true',
			reconnect: 'true',
			reconnect_delay: '1000',
			theme: mode.current ?? 'system'
		});
		return `/vnc/vnc.html?${params.toString()}`;
	});
	let controlLabel = $derived(
		hasControl ? 'You have control' : controller ? `Controlled by ${controller}` : 'View only'
	);
	let unavailable = $derived.by((): { icon: string; title: string; detail: string } | null => {
		if (!vm) return null;
		const off = 'icon-[lucide--power-off]';
		if (vm.stateUnknown) {
			return { icon: off, title: 'State Unknown', detail: 'Libvirt isn’t reachable right now.' };
		}
		if (vm.orphaned) {
			return {
				icon: off,
				title: 'Missing From Libvirt',
				detail: 'Re-register the VM to use its console.'
			};
		}
		if (kind === 'none') {
			return {
				icon: 'icon-[lucide--monitor-off]',
				title: 'No Console',
				detail: 'Turn on VNC or serial in the VM’s hardware.'
			};
		}
		if (available) return null;
		if (vm.state === DomainState.DomainCrashed) {
			return { icon: off, title: 'VM Crashed', detail: 'Start it again to use the console.' };
		}
		return { icon: off, title: 'VM Stopped', detail: 'Start it to use the console.' };
	});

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
		if (hasControl || takeoverPending || !ws || ws.readyState !== WebSocket.OPEN) return;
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
		if (pendingAction || kind !== 'serial' || !available || !hash || socketActive()) return;

		interrupted = false;
		resetControl();

		const path = nodePath(`/api/vm/${encodeURIComponent(String(rid))}/console`, hostname);
		const url = `${path}?auth=${encodeURIComponent(toHex(JSON.stringify({ hash })))}`;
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
					const message = controlState(event.data);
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
			if (destroyed || userDisconnected.current || pendingAction || !available) return;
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
		if (destroyed || terminal !== loaded || kind !== 'serial' || !available) {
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

	function choose(value: string) {
		if (value !== 'vnc' && value !== 'serial') return;
		preferred = value;
		localStorage.setItem(key('preferred'), value);
	}

	async function toggleFullscreen() {
		if (!frame) return;
		try {
			if (document.fullscreenElement) await document.exitFullscreen();
			else await frame.requestFullscreen();
		} catch {
			return;
		}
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
		() => [vncReady, vncSource] as const,
		([ready, source]) => {
			vncLoading = true;
			vncSettling = false;
			if (!ready || !source) return;
			let settleTimer: ReturnType<typeof setTimeout> | undefined;
			const loadTimer = setTimeout(() => {
				vncLoading = false;
				settleTimer = setTimeout(() => (vncSettling = false), 800);
			}, 600);
			vncSettling = true;
			return () => {
				clearTimeout(loadTimer);
				clearTimeout(settleTimer);
			};
		}
	);

	watch(
		() => [available, Boolean(pendingAction), kind, readyTerminal, hash] as const,
		([isAvailable, pending, current]) => {
			if (!isAvailable || current !== 'serial') {
				if (!isAvailable) resetForStateChange();
				else cleanup();
				readyTerminal?.dispose();
				readyTerminal = undefined;
				fitAddon = null;
				terminal = undefined;
				return;
			}
			if (pending) {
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
		const onFullscreen = () => (fullscreen = document.fullscreenElement === frame && !!frame);
		window.addEventListener('beforeunload', beforeUnload);
		document.addEventListener('fullscreenchange', onFullscreen);
		return () => {
			destroyed = true;
			window.removeEventListener('beforeunload', beforeUnload);
			document.removeEventListener('fullscreenchange', onFullscreen);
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

{#snippet notice(icon: string, title: string, detail = '')}
	<div
		class="bg-card flex flex-col items-center gap-3 rounded-lg border px-6 py-16 text-center"
		role="status"
	>
		<span class="{icon} text-muted-foreground size-8" aria-hidden="true"></span>
		<div class="grid gap-1">
			<p class="font-medium">{title}</p>
			{#if detail}
				<p class="text-muted-foreground max-w-md text-sm text-pretty">{detail}</p>
			{/if}
		</div>
	</div>
{/snippet}

{#snippet spinner()}
	<div class="absolute inset-0 z-10 flex items-center justify-center bg-black">
		<span class="icon-[lucide--loader-circle] size-8 animate-spin text-white/70" aria-hidden="true"
		></span>
		<span class="sr-only">Connecting</span>
	</div>
{/snippet}

{#if !vm}
	{@render notice('icon-[lucide--loader-circle] animate-spin', 'Loading…')}
{:else if unavailable}
	{@render notice(unavailable.icon, unavailable.title, unavailable.detail)}
{:else}
	<section
		bind:this={frame}
		class="bg-card flex flex-col overflow-hidden {fullscreen
			? 'h-dvh'
			: 'h-[max(26rem,calc(100dvh-13rem))] rounded-lg border'}"
		aria-label="Console for {vm.name}"
	>
		<div class="flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-2">
			{#if vm.vncEnabled && vm.serial}
				<Tabs.Root value={kind} onValueChange={choose}>
					<Tabs.List class="h-8">
						<Tabs.Trigger value="vnc" class="gap-1.5 px-3 text-xs">
							<span class="icon-[material-symbols--monitor-outline] size-4" aria-hidden="true"
							></span>
							VNC
						</Tabs.Trigger>
						<Tabs.Trigger value="serial" class="gap-1.5 px-3 text-xs">
							<span class="icon-[lucide--terminal] size-4" aria-hidden="true"></span>
							Serial
						</Tabs.Trigger>
					</Tabs.List>
				</Tabs.Root>
			{:else}
				<span class="flex items-center gap-1.5 px-1 text-sm font-medium">
					<span
						class="{kind === 'vnc'
							? 'icon-[material-symbols--monitor-outline]'
							: 'icon-[lucide--terminal]'} text-muted-foreground size-4"
						aria-hidden="true"
					></span>
					{kind === 'vnc' ? 'VNC' : 'Serial'}
				</span>
			{/if}

			{#if kind === 'serial'}
				<span
					class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs"
					role="status"
					aria-live="polite"
				>
					<span
						class="size-2 shrink-0 rounded-full {connection === 'connected'
							? 'bg-emerald-500'
							: connection === 'connecting' || pendingAction
								? 'bg-amber-500'
								: 'bg-muted-foreground/50'}"
						aria-hidden="true"
					></span>
					<span class="truncate">
						{#if pendingAction}
							Waiting for the VM…
						{:else if connection === 'connected'}
							{controlLabel}{observers > 1 ? ` · ${observers} Connected` : ''}
						{:else if connection === 'connecting'}
							Connecting…
						{:else}
							Disconnected
						{/if}
					</span>
				</span>
			{/if}

			<div class="ml-auto flex items-center gap-2">
				{#if kind === 'serial'}
					{#if connection === 'connected' && !hasControl}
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
							disabled={connection === 'connecting' || !!pendingAction || !readyTerminal}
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
				{/if}
				<Button
					variant="outline"
					size="icon"
					class="size-8"
					aria-label={fullscreen ? 'Exit full screen' : 'Full screen'}
					title={fullscreen ? 'Exit full screen' : 'Full screen'}
					onclick={() => void toggleFullscreen()}
				>
					<span
						class="{fullscreen ? 'icon-[lucide--minimize]' : 'icon-[lucide--maximize]'} size-4"
						aria-hidden="true"
					></span>
				</Button>
			</div>
		</div>

		{#if kind === 'vnc'}
			<div class="relative flex min-h-0 flex-1 flex-col bg-black">
				{#if vncReady && !vncLoading && vncSource}
					<iframe class="w-full flex-1 border-0" src={vncSource} title="VNC console for {vm.name}"
					></iframe>
				{/if}
				{#if vncLoading || vncSettling}
					{@render spinner()}
				{/if}
			</div>
		{:else}
			<div class="relative flex min-h-0 flex-1 flex-col">
				{#if interrupted && connection === 'disconnected' && !userDisconnected.current && !pendingAction}
					<p
						class="shrink-0 border-b border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300"
						role="alert"
					>
						The serial connection dropped. Select Connect to try again.
					</p>
				{/if}
				{#if userDisconnected.current}
					<div
						class="text-muted-foreground flex min-h-0 flex-1 flex-col items-center justify-center gap-3 text-center text-sm"
					>
						<span class="icon-[lucide--unplug] size-8" aria-hidden="true"></span>
						<p>You disconnected from the serial console.</p>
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
						aria-label="Serial console for {vm.name}"
						tabindex={-1}
						{options}
						bind:terminal
						{onLoad}
						{onData}
						onpointerdown={() => terminal?.focus()}
					/>
				</div>
			</div>
		{/if}
	</section>
{/if}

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
						Font size and colors for this VM’s serial console.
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
					<Label for="vm-{rid}-font-size">Font Size</Label>
					<Input
						id="vm-{rid}-font-size"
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

<AlertDialog.Root bind:open={takeoverOpen}>
	<AlertDialog.Content class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0">
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--keyboard] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Take control of the serial console?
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
				Your typing goes to the VM from now on{#if controller}, and <span
						class="text-foreground font-medium">{controller}</span
					> can only watch{/if}. Everyone connected keeps seeing the same output.
			</AlertDialog.Description>
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button disabled={takeoverPending} onclick={takeControl}>Take Control</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>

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
