<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { detectDownloadFilename, startDownload } from '$lib/api/utilities/downloader';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { DownloadStorageChoices } from '$lib/types/utilities/downloader';
	import { isAPIResponse } from '$lib/utils/http';
	import { addTrackersToMagnet } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		downloaderReason,
		EXTRACT_HELP,
		KIND_HELP,
		KINDS,
		nameIssue,
		RAW_HELP,
		rawBlock,
		SOURCE_LABELS,
		sourceOf,
		type Kind
	} from './downloader';
	import Storage from './Storage.svelte';

	let {
		hostname,
		choices,
		onClose,
		onStarted
	}: {
		hostname: string;
		choices: DownloadStorageChoices;
		onClose: () => void;
		onStarted: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);

	let source = $state('');
	let name = $state('');
	let kind = $state<Kind>('uncategorized');
	let pool = $state('');
	let extract = $state(false);
	let raw = $state(false);
	let ignoreTLS = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let detecting = $state(false);
	let detected = $state('');
	let error = $state('');
	let detail = $state('');
	let closed = false;

	let type = $derived(sourceOf(source));
	let magnet = $derived(type === 'magnet');
	let sourceIssue = $derived(
		!source.trim() ? 'Required' : type ? '' : 'Not a web address, magnet link or path'
	);
	let nameProblem = $derived(!magnet && name.trim() ? nameIssue(name) : '');
	let choice = $derived(choices.choices.find((entry) => entry.storagePool === pool));
	let storageIssue = $derived(choice?.available ? '' : 'Not available');
	let extractBlock = $derived(magnet ? 'Torrents can’t be extracted' : '');
	let rawBlocked = $derived(
		magnet ? 'Torrents can’t be converted' : rawBlock(name.trim() || source.trim())
	);
	let tlsBlock = $derived(type === 'http' ? '' : 'Only for web addresses');
	let extractOn = $derived(extract && !extractBlock);
	let rawOn = $derived(raw && !rawBlocked);

	onDestroy(() => (closed = true));

	function setKind(value: Kind) {
		kind = value;
		if (value === 'base-rootfs') extract = true;
	}

	async function detect() {
		if (detecting || type !== 'http') return;
		const url = source.trim();
		detecting = true;
		detected = '';
		const result = await detectDownloadFilename(url, ignoreTLS, host).catch(() => null);
		if (closed) return;
		detecting = false;
		if (source.trim() !== url) return;
		if (!result || isAPIResponse(result)) {
			detected = 'The server couldn’t be asked for a name.';
			return;
		}
		if (!result.filename) {
			detected = ignoreTLS
				? 'The server didn’t suggest a name, so the one in the address is used.'
				: 'The server didn’t suggest a name. If its certificate is self-signed, turn on Ignore TLS Errors and try again.';
			return;
		}
		name = result.filename;
	}

	async function submit() {
		attempted = true;
		if (saving || sourceIssue || nameProblem || storageIssue) return;
		saving = true;
		error = '';
		detail = '';
		const url = magnet ? addTrackersToMagnet(source.trim()) : source.trim();
		const result = await startDownload(
			url,
			kind,
			!magnet && name.trim() ? name.trim() : undefined,
			type === 'http' && ignoreTLS,
			extractOn,
			rawOn,
			host,
			pool
		).catch(() => null);
		if (closed) return;
		saving = false;
		if (!result) {
			error = 'Sylve couldn’t be reached.';
			return;
		}
		if (isAPIResponse(result)) {
			const queued = (result.data as { id?: unknown } | null | undefined)?.id;
			if (typeof queued === 'number' && queued > 0) {
				toast.warning('Added, but it couldn’t start yet. Sylve keeps trying.', {
					position: 'bottom-center'
				});
				onStarted();
				onClose();
				return;
			}
			error = downloaderReason(result, 'The download couldn’t be started.');
			detail = technicalDetail(result);
			return;
		}
		toast.success('Download started', { position: 'bottom-center' });
		onStarted();
		onClose();
	}
</script>

{#snippet detectButton()}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger
			type="button"
			disabled={type !== 'http' || detecting || saving}
			aria-label="Ask the server for a name"
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-40"
			onclick={() => void detect()}
		>
			<span
				class="{detecting
					? 'icon-[lucide--loader-circle] animate-spin'
					: 'icon-[lucide--scan-search]'} size-3.5"
				aria-hidden="true"
			></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60"
			>Ask the Server for a Name</Tooltip.Content
		>
	</Tooltip.Root>
{/snippet}

<EditDialog
	title="New Download"
	icon="icon-[material-symbols--download]"
	description="Download a file from the web, a torrent, or a path on this node."
	{saving}
	changed={!(attempted && (sourceIssue || nameProblem || storageIssue))}
	{error}
	{detail}
	action="Start Download"
	busy="Starting…"
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-source"
		label="Source"
		help="A web address (http or https), a magnet link, or the absolute path of a file on this node."
		note={type ? SOURCE_LABELS[type] : ''}
		error={attempted ? sourceIssue : ''}
	>
		<Textarea
			id="{id}-source"
			value={source}
			placeholder="Web Address, Magnet Link or File Path"
			rows={3}
			class="font-mono text-xs break-all placeholder:font-sans placeholder:text-sm"
			disabled={saving}
			aria-invalid={attempted && sourceIssue ? true : undefined}
			oninput={(event) => {
				source = event.currentTarget.value;
				detected = '';
			}}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-name"
		label="File Name"
		help={type === 'path'
			? 'The name to store it under. Leave it empty to keep the original name.'
			: 'The name to save it as. Leave it empty to use the name the server suggests, or the one in the address.'}
		error={attempted ? nameProblem : ''}
		extra={type === 'http' ? detectButton : undefined}
	>
		<Input
			id="{id}-name"
			value={magnet ? '' : name}
			placeholder={magnet ? 'Set by the Torrent' : 'Automatic'}
			disabled={saving || magnet}
			aria-invalid={attempted && nameProblem ? true : undefined}
			oninput={(event) => {
				name = event.currentTarget.value;
				detected = '';
			}}
		/>
		{#if detected}
			<p class="text-muted-foreground text-xs" role="status">{detected}</p>
		{/if}
	</FieldBlock>
	<FieldBlock id="{id}-kind" label="Type" help={KIND_HELP} labelFor={false}>
		<Segmented
			label="Type"
			options={KINDS.map((entry) => ({ value: entry.value, label: entry.label }))}
			value={kind}
			disabled={saving}
			onChange={(value) => setKind(value as Kind)}
		/>
	</FieldBlock>
	{#if choices.choices.length > 1 || choices.error}
		<Storage
			{id}
			{choices}
			value={pool}
			error={attempted ? storageIssue : ''}
			disabled={saving}
			onChange={(value) => (pool = value)}
		/>
	{/if}
	<div class="grid gap-2">
		<Toggle
			id="{id}-extract"
			label="Extract Automatically"
			help={EXTRACT_HELP}
			checked={extractOn}
			disabled={saving}
			blocked={extractBlock}
			onChange={(value) => (extract = value)}
		/>
		<Toggle
			id="{id}-raw"
			label="Convert to RAW"
			help={RAW_HELP}
			checked={rawOn}
			disabled={saving}
			blocked={rawBlocked}
			onChange={(value) => (raw = value)}
		/>
		<Toggle
			id="{id}-tls"
			label="Ignore TLS Errors"
			help="Downloads even when the server’s certificate can’t be verified, such as a self-signed one. Only use it for servers you trust."
			checked={ignoreTLS && !tlsBlock}
			disabled={saving}
			blocked={tlsBlock}
			onChange={(value) => (ignoreTLS = value)}
		/>
	</div>
</EditDialog>
