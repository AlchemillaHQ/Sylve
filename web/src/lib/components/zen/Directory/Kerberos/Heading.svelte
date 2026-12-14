<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { Snippet } from 'svelte';

	let {
		icon,
		page,
		loading,
		failed,
		onRefresh,
		actions
	}: {
		icon: string;
		page: string;
		loading: boolean;
		failed: string;
		onRefresh: () => void;
		actions?: Snippet;
	} = $props();
</script>

<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
	<div class="flex min-w-0 items-center gap-3">
		<span
			class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
			aria-hidden="true"><span class="{icon} size-5"></span></span
		>
		<Breadcrumb.Root class="min-w-0">
			<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
				<Breadcrumb.Item>
					<span class="text-lg font-medium tracking-tight sm:text-xl">Kerberos</span>
				</Breadcrumb.Item>
				<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
				<Breadcrumb.Item class="min-w-0">
					<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
						<Breadcrumb.Page class="font-semibold">{page}</Breadcrumb.Page>
					</h1>
				</Breadcrumb.Item>
			</Breadcrumb.List>
		</Breadcrumb.Root>
	</div>
	<div class="flex items-center gap-2">
		{@render actions?.()}
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={loading}
			onclick={onRefresh}
			aria-label="Refresh {page.toLowerCase()}"
		>
			<span class="icon-[lucide--refresh-cw] size-4" class:animate-spin={loading} aria-hidden="true"
			></span>
		</Button>
	</div>
</header>

{#if failed}
	<div
		class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
		role="status"
	>
		<span
			class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">{failed}</p>
		<Button variant="outline" size="sm" disabled={loading} onclick={onRefresh}>Try Again</Button>
	</div>
{/if}
