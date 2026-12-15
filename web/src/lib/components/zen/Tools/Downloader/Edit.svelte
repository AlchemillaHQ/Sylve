<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateDownload } from '$lib/api/utilities/downloader';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { Download } from '$lib/types/utilities/downloader';
	import { isAPIResponse } from '$lib/utils/http';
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
		fileOnDisk,
		KIND_HELP,
		kindOf,
		KINDS,
		nameIssue,
		RAW_HELP,
		rawBlock,
		sourceText,
		titleOf,
		type Kind
	} from './downloader';

	let {
		hostname,
		download,
		onClose,
		onSaved
	}: {
		hostname: string;
		download: Download;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const original = untrack(() => download);
	const torrent = original.type === 'torrent';
	const extracted = original.extractedPath ?? '';
	const initial = {
		name: original.name,
		kind: kindOf(original),
		extract: original.automaticExtraction || Boolean(extracted),
		raw: original.automaticRawConversion || extracted.endsWith('.raw')
	};

	let name = $state(initial.name);
	let kind = $state<Kind>(initial.kind);
	let extract = $state(initial.extract);
	let raw = $state(initial.raw);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let closed = false;

	let nameProblem = $derived(!name.trim() ? 'Required' : nameIssue(name));
	let changed = $derived(
		name.trim() !== initial.name ||
			kind !== initial.kind ||
			extract !== initial.extract ||
			raw !== initial.raw
	);
	let extractBlock = $derived(
		torrent
			? 'Torrents can’t be extracted'
			: extracted
				? 'It’s already extracted'
				: original.status !== 'done' && !initial.extract
					? 'Only finished downloads can be extracted'
					: ''
	);
	let rawBlocked = $derived(
		torrent
			? 'Torrents can’t be converted'
			: extracted.endsWith('.raw')
				? 'It’s already converted'
				: original.status !== 'done' && !initial.raw
					? 'Only finished downloads can be converted'
					: rawBlock(fileOnDisk(original))
	);
	let processes = $derived(
		!extracted &&
			((extract && !original.automaticExtraction) || (raw && !original.automaticRawConversion))
	);

	onDestroy(() => (closed = true));

	function setKind(value: Kind) {
		kind = value;
		if (value === 'base-rootfs' && !extractBlock) extract = true;
	}

	async function submit() {
		attempted = true;
		if (saving || nameProblem || !changed) return;
		const patch: Parameters<typeof updateDownload>[1] = {};
		if (name.trim() !== initial.name) patch.name = name.trim();
		if (kind !== initial.kind) patch.uType = kind;
		if (extract !== initial.extract) patch.automaticExtraction = extract;
		if (raw !== initial.raw) patch.automaticRawConversion = raw;
		saving = true;
		error = '';
		detail = '';
		const result = await updateDownload(original.id, patch, host).catch(() => null);
		if (closed) return;
		saving = false;
		if (!result) {
			error = 'Sylve couldn’t be reached.';
			return;
		}
		if (isAPIResponse(result)) {
			error = downloaderReason(result, 'The changes couldn’t be saved.');
			detail = technicalDetail(result);
			return;
		}
		toast.success(processes ? `Processing ${titleOf(result)}` : `Saved ${titleOf(result)}`, {
			position: 'bottom-center'
		});
		onSaved();
		onClose();
	}
</script>

<EditDialog
	title="Edit {titleOf(original)}"
	icon="icon-[lucide--pencil]"
	description="Change how Sylve names, files and processes this download."
	{saving}
	changed={changed && !(attempted && nameProblem)}
	{error}
	{detail}
	onSubmit={() => void submit()}
	{onClose}
>
	<dl class="bg-muted/40 grid gap-2 rounded-md border px-3 py-2.5 text-sm">
		<div class="grid gap-0.5">
			<dt class="text-muted-foreground text-xs">Source</dt>
			<dd class="font-mono text-xs break-all">{sourceText(original)}</dd>
		</div>
		<div class="grid gap-0.5">
			<dt class="text-muted-foreground text-xs">Storage</dt>
			<dd>{original.storagePool || 'Default'}</dd>
		</div>
		{#if extracted}
			<div class="grid gap-0.5">
				<dt class="text-muted-foreground text-xs">Extracted To</dt>
				<dd class="font-mono text-xs break-all">{extracted}</dd>
			</div>
		{/if}
	</dl>
	<FieldBlock
		id="{id}-name"
		label="Name"
		help={torrent
			? 'The name Sylve shows for this torrent. Its files keep their own names.'
			: 'The name Sylve shows and gives the file when you save it to a computer. The stored file keeps its name.'}
		error={attempted ? nameProblem : ''}
	>
		<Input
			id="{id}-name"
			bind:value={name}
			placeholder="File Name"
			disabled={saving}
			aria-invalid={attempted && nameProblem ? true : undefined}
		/>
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
	<div class="grid gap-2">
		<Toggle
			id="{id}-extract"
			label="Extract Automatically"
			help={EXTRACT_HELP}
			checked={extract}
			disabled={saving}
			blocked={extractBlock}
			onChange={(value) => (extract = value)}
		/>
		<Toggle
			id="{id}-raw"
			label="Convert to RAW"
			help={RAW_HELP}
			checked={raw}
			disabled={saving}
			blocked={rawBlocked}
			onChange={(value) => (raw = value)}
		/>
	</div>
	{#if processes}
		<p class="text-muted-foreground text-xs leading-5">
			Saving starts {extract && !original.automaticExtraction
				? raw && !original.automaticRawConversion
					? 'extracting and converting it'
					: 'extracting it'
				: 'converting it'} right away.
		</p>
	{/if}
</EditDialog>
