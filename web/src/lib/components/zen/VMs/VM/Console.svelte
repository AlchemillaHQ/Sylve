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
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import { DomainState } from '$lib/types/vm/vm';
	import { sha256, toHex } from '$lib/utils/string';
	import { mode } from 'mode-watcher';
	import { watch } from 'runed';
	import { onMount } from 'svelte';
	import Guest from '../../Terminal/Guest.svelte';
	import { isOn } from '../vms';
	import { getVMPage } from './context';

	type Kind = 'vnc' | 'serial' | 'none';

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

	let preferred = $state<'vnc' | 'serial' | null>(
		stored === 'vnc' || stored === 'serial' ? stored : null
	);
	let hash = $state('');
	let frame = $state<HTMLElement | null>(null);
	let fullscreen = $state(false);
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

	onMount(() => {
		void sha256(storage.token || '', 1).then((value) => {
			if (!destroyed) hash = value;
		});
		const onFullscreen = () => (fullscreen = document.fullscreenElement === frame && !!frame);
		document.addEventListener('fullscreenchange', onFullscreen);
		return () => {
			destroyed = true;
			document.removeEventListener('fullscreenchange', onFullscreen);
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

{#snippet switcher()}
	{#if vm?.vncEnabled && vm.serial}
		<Tabs.Root value={kind} onValueChange={choose}>
			<Tabs.List class="h-8">
				<Tabs.Trigger value="vnc" class="gap-1.5 px-3 text-xs">
					<span class="icon-[material-symbols--monitor-outline] size-4" aria-hidden="true"></span>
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
{/snippet}

{#snippet expand()}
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
		{#if kind === 'vnc'}
			<div class="flex shrink-0 flex-wrap items-center gap-2 border-b px-3 py-2">
				{@render switcher()}
				<div class="ml-auto flex items-center gap-2">{@render expand()}</div>
			</div>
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
			<Guest
				path="/api/vm/{encodeURIComponent(String(rid))}/console"
				{hostname}
				storagePrefix="node-{hostname}-vm-{rid}-console"
				legacyPrefix="vm-{rid}-console"
				name={vm.name}
				subject="VM"
				label="Serial Console"
				{available}
				pending={Boolean(pendingAction)}
				controlled
				leading={switcher}
				trailing={expand}
			/>
		{/if}
	</section>
{/if}
