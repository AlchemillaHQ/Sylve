<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { MdnsSettings } from '$lib/types/network/mdns';
	import { advertisedName } from './mdns';

	let { settings }: { settings: MdnsSettings } = $props();

	let wanted = $derived(advertisedName(settings));
	let renamed = $derived(
		settings.running &&
			Boolean(settings.advertisedHostname) &&
			settings.advertisedHostname.toLowerCase() !== wanted.toLowerCase()
	);
</script>

{#snippet line(icon: string, tone: string, body: string)}
	<p class="flex min-w-0 items-start gap-2.5">
		<span class="{icon} {tone} mt-0.5 size-4 shrink-0" aria-hidden="true"></span>
		<span class="min-w-0 break-words">{body}</span>
	</p>
{/snippet}

<div class="bg-card mb-4 grid gap-2 rounded-lg border px-4 py-3 text-sm" role="status">
	{#if settings.error}
		{@render line(
			'icon-[lucide--circle-x]',
			'text-destructive',
			`Advertising stopped: ${settings.error}`
		)}
	{:else if settings.running}
		<p class="flex min-w-0 items-center gap-2.5">
			<span class="size-2 shrink-0 rounded-full bg-emerald-500" aria-hidden="true"></span>
			<span class="min-w-0 break-words">
				Advertising as <span class="font-mono font-medium"
					>{settings.advertisedHostname || wanted}.local</span
				>
			</span>
		</p>
	{:else}
		{@render line(
			'icon-[lucide--circle-pause]',
			'text-muted-foreground',
			'Nothing to advertise yet. Add a record, or share a folder with Samba.'
		)}
	{/if}
	{#if renamed}
		{@render line(
			'icon-[lucide--triangle-alert]',
			'text-amber-600 dark:text-amber-400',
			`Another device already uses ${wanted}.local, so this node answers as ${settings.advertisedHostname}.local.`
		)}
	{/if}
	{#if settings.missingInterfaces.length}
		{@render line(
			'icon-[lucide--triangle-alert]',
			'text-amber-600 dark:text-amber-400',
			`${settings.missingInterfaces.join(', ')} ${settings.missingInterfaces.length === 1 ? 'is' : 'are'} no longer on this node, so nothing is advertised there.`
		)}
	{/if}
</div>
