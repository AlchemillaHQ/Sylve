<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { containerTitle } from '$lib/types/container/container';
	import { onMount } from 'svelte';
	import Guest from '../../Terminal/Guest.svelte';
	import { isRunning } from '../containers';
	import { getContainerPage } from './context';

	const LIFECYCLE = [
		'start',
		'stop',
		'restart',
		'kill',
		'create',
		'create-stack',
		'update',
		'upgrade',
		'upgrade-stack',
		'rollback',
		'migrate'
	];

	const page = getContainerPage();
	const { hostname, ocId } = page;

	let frame = $state<HTMLElement | null>(null);
	let fullscreen = $state(false);

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live);
	let available = $derived(item ? isRunning(item) : false);
	let pending = $derived(LIFECYCLE.includes(live?.pending ?? ''));
	let unavailable = $derived.by((): { icon: string; title: string; detail: string } | null => {
		if (!item || !live || available) return null;
		const off = 'icon-[lucide--power-off]';
		if (
			['start', 'restart', 'create', 'create-stack', 'update', 'upgrade', 'rollback'].includes(
				live.pending
			) ||
			item.state === 'creating'
		) {
			return {
				icon: 'icon-[lucide--loader-circle] animate-spin',
				title: 'Container Starting',
				detail: 'The console opens once it’s running.'
			};
		}
		return { icon: off, title: 'Container Stopped', detail: 'Start it to use the console.' };
	});

	async function toggleFullscreen() {
		if (!frame) return;
		try {
			if (document.fullscreenElement) await document.exitFullscreen();
			else await frame.requestFullscreen();
		} catch {
			return;
		}
	}

	onMount(() => {
		const onFullscreen = () => (fullscreen = document.fullscreenElement === frame && !!frame);
		document.addEventListener('fullscreenchange', onFullscreen);
		return () => document.removeEventListener('fullscreenchange', onFullscreen);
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

{#snippet heading()}
	<span class="flex items-center gap-1.5 px-1 text-sm font-medium">
		<span class="icon-[lucide--terminal] text-muted-foreground size-4" aria-hidden="true"></span>
		Console
	</span>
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

{#if !container || !live}
	{@render notice('icon-[lucide--loader-circle] animate-spin', 'Loading…')}
{:else if unavailable}
	{@render notice(unavailable.icon, unavailable.title, unavailable.detail)}
{:else}
	<section
		bind:this={frame}
		class="bg-card flex flex-col overflow-hidden {fullscreen
			? 'h-dvh'
			: 'h-[max(26rem,calc(100dvh-13rem))] rounded-lg border'}"
		aria-label="Console for {containerTitle(container)}"
	>
		<Guest
			path="/api/container/{encodeURIComponent(String(ocId))}/console"
			{hostname}
			storagePrefix="node-{hostname}-container-{ocId}-console"
			legacyPrefix="container-{ocId}-console"
			name={containerTitle(container)}
			subject="container"
			label="Console"
			{available}
			{pending}
			controlled={false}
			leading={heading}
			trailing={expand}
		/>
	</section>
{/if}
