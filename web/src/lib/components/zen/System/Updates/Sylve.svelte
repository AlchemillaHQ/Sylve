<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { resolve } from '$app/paths';
	import { checkSylveRelease } from '$lib/api/system/updates';
	import SylveIcon from '$lib/components/custom/SylveIcon.svelte';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import PanelButton from '$lib/components/zen/Dashboard/PanelButton.svelte';
	import { hostUpdateReason, sylveReleaseReason } from '$lib/types/system/updates';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { format } from 'date-fns';
	import { untrack } from 'svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import Channel from './Channel.svelte';
	import { useUpdatesData } from './data.svelte';
	import Operation from './Operation.svelte';
	import Status from './Status.svelte';
	import { ago, channelOf, SUPERUSER_ONLY, unreachable } from './updates';

	type Line = { text: string; alert?: boolean };

	const STANDALONE = '/usr/local/sbin/sylve';

	let { hostname }: { hostname: string } = $props();

	let editing = $state(false);
	let checking = $state(false);
	let checkError = $state('');

	const { data } = useUpdatesData(
		untrack(() => hostname),
		() => editing || checking
	);

	let view = $derived(data.view);
	let sylve = $derived(view?.sylve ?? null);
	let release = $derived(view?.release ?? null);
	let packaged = $derived(sylve?.mode === 'package');
	let standalone = $derived(sylve?.mode === 'standalone');
	let previewOnly = $derived(
		Boolean(sylve && !standalone && !packaged && sylve.path && sylve.path !== STANDALONE)
	);
	let checkable = $derived(standalone || previewOnly);
	let channel = $derived(channelOf(view?.releaseChannel ?? 'rolling'));
	let releaseError = $derived(checkError || view?.releaseError || '');
	let offered = $derived(
		Boolean(release && !releaseError && (view?.releaseAvailable || previewOnly))
	);
	let modeBlock = $derived(
		!sylve
			? ''
			: packaged
				? 'Sylve is installed from a package, so it updates with the host packages'
				: checkable
					? ''
					: hostUpdateReason(sylve.reason || 'sylve_build_unknown')
	);
	let checkBlock = $derived(
		!data.canChange ? SUPERUSER_ONLY : !view ? data.loadError || 'Loading…' : modeBlock
	);
	let channelBlock = $derived(
		!data.canChange
			? SUPERUSER_ONLY
			: !view
				? data.loadError || 'Loading…'
				: modeBlock || data.block
	);
	let updateBlock = $derived(
		data.changeBlock ||
			(previewOnly ? hostUpdateReason(sylve?.reason || 'sylve_standalone_path_required') : '')
	);
	let latest = $derived.by(() => {
		if (!view || !sylve) return '';
		if (packaged) return 'From Packages';
		if (!checkable) return 'Unavailable';
		if (releaseError && !releaseError.startsWith('sylve_')) return 'Check Failed';
		if (release && (offered || releaseError)) return release.version;
		if (!view.releaseCheckedAt) return 'Not Checked';
		return release?.sha256 === sylve.sha256 ? 'Up to Date' : 'Nothing Newer';
	});
	let installedLine = $derived.by((): Line => {
		if (!sylve) return { text: '' };
		const parts = [
			sylve.builtAt ? `Built ${day(sylve.builtAt)}` : '',
			sylve.commit.slice(0, 7),
			packaged ? 'From a Package' : standalone ? 'Standalone' : previewOnly ? 'Manual Build' : ''
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});
	let latestLine = $derived.by((): Line => {
		if (!view || !sylve) return { text: '' };
		if (packaged) return { text: 'Sylve updates with the host packages' };
		if (!checkable) return { text: modeBlock, alert: true };
		if (releaseError) {
			const reason = unreachable(releaseError)
				? 'Sylve couldn’t be reached.'
				: sylveReleaseReason(releaseError, release?.freebsd, view.releaseUserland);
			return {
				text: releaseError.startsWith('sylve_') ? reason : `Check failed: ${reason}`,
				alert: true
			};
		}
		if (!view.releaseCheckedAt) {
			return { text: `See what the ${channel.name.toLowerCase()} channel has` };
		}
		const parts = [
			channel.name,
			release && offered ? `Built ${day(release.builtAt)}` : '',
			`Checked ${ago(view.releaseCheckedAt)}`
		];
		return { text: parts.filter(Boolean).join(' · ') };
	});

	async function check() {
		if (checkBlock || checking) return;
		const signal = data.lifetime.signal;
		checking = true;
		checkError = '';
		try {
			const result = await checkSylveRelease({ hostname: data.hostname, signal });
			if (signal.aborted) return;
			if (isAPIResponse(result)) checkError = result.message || 'release_fetch_failed';
			await data.load();
		} catch (error) {
			if (!signal.aborted && !isRequestCancellation(error)) checkError = 'release_fetch_failed';
		} finally {
			if (!signal.aborted) checking = false;
		}
	}

	function day(value: string): string {
		return format(new Date(value), 'MMM d, yyyy');
	}
</script>

{#snippet line(value: Line)}
	<p
		class="mt-1 truncate text-xs {value.alert ? 'text-destructive' : 'text-muted-foreground'}"
		title={value.text || undefined}
	>
		{value.text}
	</p>
{/snippet}

{#snippet value(text: string, muted: boolean)}
	<p
		class="truncate text-xl leading-8 font-semibold tracking-tight {muted
			? 'text-muted-foreground'
			: ''}"
	>
		{text}
	</p>
{/snippet}

{#snippet skeleton()}
	<span class="bg-muted block h-8 w-24 animate-pulse rounded-md" aria-hidden="true"></span>
{/snippet}

{#snippet notice(icon: string, text: string)}
	<div class="bg-card flex items-center gap-3 rounded-lg border px-4 py-3 text-sm" role="status">
		<span class="{icon} size-4 shrink-0" aria-hidden="true"></span>
		<p class="min-w-0 flex-1">{text}</p>
	</div>
{/snippet}

<svelte:head><title>Sylve · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><SylveIcon class="size-5" /></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Updates</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Sylve</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<Button
			variant="outline"
			size="icon"
			class="size-9"
			disabled={data.loading}
			onclick={() => void data.load()}
			aria-label="Refresh"
		>
			<span
				class="icon-[lucide--refresh-cw] size-4"
				class:animate-spin={data.loading}
				aria-hidden="true"
			></span>
		</Button>
	</header>

	<div class="grid gap-4">
		<Status {data} />

		{#if packaged}
			<div
				class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--package] text-muted-foreground size-4 shrink-0"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					Sylve is installed from a package, so it updates with the host packages.
				</p>
				<Button
					variant="outline"
					size="sm"
					href={resolve('/[node]/system/updates/packages', { node: data.hostname })}
				>
					Open Packages
				</Button>
			</div>
		{:else if previewOnly && sylve}
			{@render notice(
				'icon-[lucide--info] text-muted-foreground',
				`Sylve runs from ${sylve.path}, so it can’t update itself. Checks still show what’s published.`
			)}
		{:else if sylve && !standalone && modeBlock}
			{@render notice(
				'icon-[lucide--triangle-alert] text-amber-600 dark:text-amber-400',
				modeBlock
			)}
		{/if}

		<div class="grid gap-4 @3xl:grid-cols-3">
			<Panel title="Installed" icon="icon-[lucide--box]" class="@container">
				{#if !sylve}
					{@render skeleton()}
				{:else}
					{@render value(sylve.version || 'Unknown', !sylve.version)}
				{/if}
				{@render line(installedLine)}
			</Panel>

			<Panel title="Latest Release" icon="icon-[lucide--cloud-download]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Check Now"
						icon="icon-[lucide--refresh-cw]"
						blocked={checkBlock}
						busy={checking ? 'Checking…' : ''}
						onclick={() => void check()}
					/>
				{/snippet}
				{#if !view}
					{@render skeleton()}
				{:else}
					{@render value(latest, !offered)}
				{/if}
				{@render line(latestLine)}
			</Panel>

			<Panel title="Release Channel" icon="icon-[lucide--git-branch]" class="@container">
				{#snippet aside()}
					<PanelButton
						label="Edit"
						icon="icon-[lucide--pencil]"
						blocked={channelBlock}
						onclick={() => (editing = true)}
					/>
				{/snippet}
				{#if !view}
					{@render skeleton()}
				{:else}
					{@render value(channel.name, packaged)}
				{/if}
				{@render line({ text: view ? channel.summary : '' })}
			</Panel>
		</div>

		{#if offered && release}
			<section class="bg-card rounded-lg border p-4">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<h2 class="flex min-w-0 items-center gap-2.5 font-semibold">
						<SylveIcon class="size-5" />
						<span class="truncate">{previewOnly ? 'Latest Build' : 'Update Available'}</span>
					</h2>
					{#if updateBlock}
						<Tooltip.Root delayDuration={300}>
							<Tooltip.Trigger>
								{#snippet child({ props })}
									<Button {...props} class="h-9 cursor-help gap-2 opacity-50" aria-disabled="true">
										<span class="icon-[lucide--download] size-4" aria-hidden="true"></span>
										Update Sylve…
										<span class="sr-only">: {updateBlock}</span>
									</Button>
								{/snippet}
							</Tooltip.Trigger>
							<Tooltip.Content side="top" class="max-w-64 text-left text-pretty">
								{updateBlock}
							</Tooltip.Content>
						</Tooltip.Root>
					{:else}
						<Button class="h-9 gap-2" onclick={() => void data.run('sylve-preview')}>
							<span class="icon-[lucide--download] size-4" aria-hidden="true"></span>
							Update Sylve…
						</Button>
					{/if}
				</div>
				<dl class="mt-4 grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-3 @3xl:grid-cols-5">
					<Fact label="Version" value={release.version} />
					<Fact label="Commit" value={release.commit.slice(0, 12)} mono />
					<Fact label="Built" value={format(new Date(release.builtAt), 'MMM d, yyyy, HH:mm')} />
					<Fact label="Built For" value="FreeBSD {release.freebsd}" />
					<Fact label="Download" value={formatBytesBinary(release.size, { fallback: '—' })} />
				</dl>
				{#if !previewOnly}
					<p class="text-muted-foreground mt-4 text-xs">
						Sylve checks the build again and shows what happens before anything is installed.
					</p>
				{/if}
			</section>
		{/if}
	</div>
</div>

{#if editing && view}
	<Channel
		hostname={data.hostname}
		channel={view.releaseChannel}
		onClose={() => (editing = false)}
		onSaved={() => void check()}
	/>
{/if}

{#key data.task}
	{#if data.task > 0}
		<Operation
			hostname={data.hostname}
			jobId={data.task}
			canChange={data.canChange}
			bootEnvironmentSupported={view?.bootEnvironmentSupported ?? false}
			executable={sylve?.path ?? ''}
			onChanged={data.load}
			onClose={() => {
				data.task = 0;
				void data.load();
			}}
		/>
	{/if}
{/key}
