<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import type { GuardProtection, GuardSettings } from '$lib/types/services/guard';
	import { broadProxiesText } from './guard';

	let {
		settings,
		protections
	}: { settings: GuardSettings; protections: GuardProtection[] | null } = $props();

	const WARNING = 'text-amber-600 dark:text-amber-400';

	let lines = $derived.by(() => {
		const lines: { icon: string; tone: string; body: string }[] = [];
		if (!settings.running) {
			lines.push({
				icon: 'icon-[lucide--circle-x]',
				tone: 'text-destructive',
				body: settings.error ? `Guard isn’t running: ${settings.error}` : 'Guard isn’t running.'
			});
		} else if (protections?.length && protections.every((protection) => !protection.enabled)) {
			lines.push({
				icon: 'icon-[lucide--circle-pause]',
				tone: 'text-muted-foreground',
				body: 'Every protection is off, so Guard isn’t watching anything. Turn one on in Settings.'
			});
		}
		if (settings.running && settings.error) {
			lines.push({
				icon: 'icon-[lucide--triangle-alert]',
				tone: WARNING,
				body: `Guard hit a problem: ${settings.error}`
			});
		}
		const broadProxies = broadProxiesText(settings.broadTrustedProxies);
		if (broadProxies) {
			lines.push({ icon: 'icon-[lucide--triangle-alert]', tone: WARNING, body: broadProxies });
		}
		return lines;
	});
</script>

{#if lines.length}
	<div class="bg-card mb-4 grid gap-2 rounded-lg border px-4 py-3 text-sm" role="status">
		{#each lines as line (line.body)}
			<p class="flex min-w-0 items-start gap-2.5">
				<span class="{line.icon} {line.tone} mt-0.5 size-4 shrink-0" aria-hidden="true"></span>
				<span class="min-w-0 break-words">{line.body}</span>
			</p>
		{/each}
	</div>
{/if}
