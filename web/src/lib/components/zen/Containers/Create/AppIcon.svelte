<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getCatalogIcon } from '$lib/api/container/catalog';
	import { IsInViewport, resource } from 'runed';

	let {
		source,
		app,
		name,
		hostname,
		size = 'size-10'
	}: { source: string; app: string; name: string; hostname: string; size?: string } = $props();

	let element = $state<HTMLElement>();
	const visible = new IsInViewport(() => element);
	let seen = $state(false);
	$effect(() => {
		if (visible.current) seen = true;
	});

	const icon = resource(
		() => (seen ? `${hostname}/${source}/${app}` : ''),
		async (key) => (key ? await getCatalogIcon(source, app, hostname) : ''),
		{ initialValue: '' }
	);
</script>

<span
	bind:this={element}
	class="bg-muted flex {size} shrink-0 items-center justify-center overflow-hidden rounded-md"
	aria-hidden="true"
>
	{#if icon.current}
		<img src={icon.current} alt="" class="size-[75%] object-contain" />
	{:else}
		<span class="text-muted-foreground text-base font-semibold">{name.charAt(0)}</span>
	{/if}
</span>
