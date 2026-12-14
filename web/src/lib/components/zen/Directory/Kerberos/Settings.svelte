<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getActiveDirectory, getKerberosSettings } from '$lib/api/directory-services';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { ActiveDirectory, KerberosSettings } from '$lib/types/directory-services';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import DefaultsEditor from './DefaultsEditor.svelte';
	import Heading from './Heading.svelte';
	import { effectiveDefaults, recall, remember } from './kerberos';

	let { hostname }: { hostname: string } = $props();

	type Memory = { settings: KerberosSettings; ad: ActiveDirectory | null };

	const host = untrack(() => hostname);
	const remembered = recall<Memory>('settings', host);

	let settings = $state.raw<KerberosSettings | null>(remembered?.settings ?? null);
	let ad = $state.raw<ActiveDirectory | null>(remembered?.ad ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<'lib' | 'app' | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let editBlock = $derived(
		!canModify ? 'You can’t change Kerberos settings' : settings ? '' : 'Loading…'
	);
	let effective = $derived(
		settings ? effectiveDefaults(settings.libDefaults, ad?.domain ?? '') : []
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [next, directory] = await Promise.all([
				getKerberosSettings({ hostname: host }).catch(() => null),
				getActiveDirectory({ hostname: host }).catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !next;
			if (next) settings = next;
			if (directory) ad = directory;
			if (settings) remember<Memory>('settings', host, { settings, ad });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	onDestroy(() => (closed = true));
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

<svelte:head><title>Kerberos Settings · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<Heading
		icon="icon-[mdi--cog-outline]"
		page="Settings"
		{loading}
		failed={failed ? 'The Kerberos settings couldn’t be loaded.' : ''}
		onRefresh={() => void load()}
	/>

	{#if settings}
		<div class="grid gap-4">
			<Panel title="Library Defaults" icon="icon-[lucide--library]" divided>
				{#snippet aside()}
					<EditButton blocked={editBlock} onclick={() => (dialog = 'lib')} />
				{/snippet}
				<div role="table" aria-label="Library defaults in effect">
					<div role="row" class="text-muted-foreground grid grid-cols-2 gap-x-6 pb-1.5 text-xs">
						<span role="columnheader">Setting</span>
						<span role="columnheader">Value</span>
					</div>
					<div role="rowgroup" class="divide-y border-t">
						{#each effective as entry, index (index)}
							<div role="row" class="grid grid-cols-2 items-baseline gap-x-6 py-2">
								<span role="cell" class="truncate font-mono text-xs leading-5" title={entry.key}>
									{entry.key}
								</span>
								<span role="cell" class="flex min-w-0 items-baseline gap-2">
									<span class="min-w-0 font-mono text-xs leading-5 break-all">{entry.value}</span>
									{#if entry.custom}
										<span class="bg-muted shrink-0 rounded px-1.5 text-xs leading-5">Custom</span>
									{/if}
								</span>
							</div>
						{/each}
					</div>
				</div>
			</Panel>

			<Panel title="Application Defaults" icon="icon-[lucide--app-window]" divided>
				{#snippet aside()}
					<EditButton blocked={editBlock} onclick={() => (dialog = 'app')} />
				{/snippet}
				{#if settings.appDefaults.trim()}
					<pre
						class="font-mono text-xs leading-5 break-all whitespace-pre-wrap">{settings.appDefaults.trim()}</pre>
				{:else}
					<p class="text-muted-foreground text-sm">None. Applications use the library defaults.</p>
				{/if}
			</Panel>
		</div>
	{:else if !failed}
		<div class="grid gap-4" role="status">
			<span class="sr-only">Loading Kerberos settings</span>
			{#each ['Library Defaults', 'Application Defaults'] as title (title)}
				<Panel {title} icon="icon-[lucide--info]" divided>
					<div class="grid gap-2.5">
						{#each [0, 1, 2] as index (index)}
							<div class="grid grid-cols-2 gap-6">
								{@render bar('h-4 w-32')}
								{@render bar('h-4 w-20')}
							</div>
						{/each}
					</div>
				</Panel>
			{/each}
		</div>
	{/if}
</div>

{#if dialog && settings}
	<DefaultsEditor
		hostname={host}
		{settings}
		kind={dialog}
		onClose={() => (dialog = null)}
		onSaved={() => void load()}
	/>
{/if}
