<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { abortDownloaderUpload, completeDownloaderUpload } from '$lib/api/utilities/downloader';
	import FilePond from '$lib/components/custom/FilePond.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { isDemoMode } from '$lib/demo/runtime';
	import type { DownloadStorageChoices } from '$lib/types/utilities/downloader';
	import { isTarArchiveName } from '$lib/utils/downloader-processing';
	import {
		getFilePondRequestHeaders,
		getFilePondRequestURL,
		parseFilePondUploadID
	} from '$lib/utils/filepond';
	import { isAPIResponse } from '$lib/utils/http';
	import type {
		FilePond as Pond,
		FilePondErrorDescription,
		FilePondFile,
		ProcessServerConfigFunction
	} from 'filepond';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import {
		completionFailure,
		EXTRACT_HELP,
		KIND_HELP,
		KINDS,
		RAW_HELP,
		uploadFailure,
		type Kind
	} from './downloader';
	import Storage from './Storage.svelte';

	type Failure = { key: string; uploadId: string; name: string; reason: string; retrying: boolean };

	let {
		hostname,
		choices,
		onClose,
		onAdded
	}: {
		hostname: string;
		choices: DownloadStorageChoices;
		onClose: () => void;
		onAdded: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const idleLabel = 'Drop files here or <span class="filepond--label-action">browse</span>';
	const active = new SvelteSet<string>();

	let kind = $state<Kind>('uncategorized');
	let extract = $state(false);
	let raw = $state(false);
	let pool = $state('');
	let added = $state(0);
	let failures = $state<Failure[]>([]);
	let pond = $state<Pond>();
	let closed = false;

	let busy = $derived(active.size > 0 || failures.some((failure) => failure.retrying));
	let ready = $derived(isDemoMode || Boolean(storage.token?.trim()));
	let choice = $derived(choices.choices.find((entry) => entry.storagePool === pool));
	let storageBlock = $derived(choice?.available ? '' : 'This storage isn’t available');

	onDestroy(() => {
		closed = true;
		discardAll();
	});

	function setKind(value: Kind) {
		kind = value;
		if (value === 'base-rootfs') extract = true;
	}

	async function complete(name: string, uploadId: string): Promise<string> {
		const result = await completeDownloaderUpload(
			uploadId,
			kind,
			extract,
			raw && !isTarArchiveName(name),
			host
		).catch(() => null);
		if (!result) return 'Sylve couldn’t be reached';
		if (isAPIResponse(result)) return completionFailure(result);
		return '';
	}

	async function finish(file: FilePondFile) {
		const uploadId = typeof file.serverId === 'string' ? file.serverId.trim() : '';
		const reason = uploadId
			? await complete(file.filename, uploadId)
			: 'The upload receipt is missing';
		active.delete(file.id);
		if (closed) return;
		if (!reason) {
			added += 1;
			onAdded();
			return;
		}
		failures.push({ key: file.id, uploadId, name: file.filename, reason, retrying: false });
		if (pond?.getFile(file.id)) void pond.removeFile(file.id, { revert: false });
	}

	async function retry(failure: Failure) {
		if (failure.retrying || !failure.uploadId) return;
		failure.retrying = true;
		const reason = await complete(failure.name, failure.uploadId);
		if (closed) return;
		failure.retrying = false;
		if (!reason) {
			failures = failures.filter((entry) => entry.key !== failure.key);
			added += 1;
			onAdded();
			return;
		}
		failure.reason = reason;
	}

	function discard(failure: Failure) {
		if (failure.uploadId) void abortDownloaderUpload(failure.uploadId, host).catch(() => null);
		failures = failures.filter((entry) => entry.key !== failure.key);
	}

	function discardAll() {
		for (const failure of failures) {
			if (failure.uploadId) void abortDownloaderUpload(failure.uploadId, host).catch(() => null);
		}
		failures = [];
	}

	const processDemoUpload: ProcessServerConfigFunction = (
		_fieldName,
		file,
		_metadata,
		load,
		error,
		progress,
		abort
	) => {
		let cancelled = false;
		const target = pool;
		void import('$lib/demo/admin-fixtures')
			.then(({ stageDemoDownloaderUpload }) => {
				if (cancelled) return;
				progress(true, file.size, file.size);
				load(stageDemoDownloaderUpload(host, file.name, file.size, target));
			})
			.catch(() => {
				if (!cancelled) error('The upload failed');
			});
		return {
			abort: () => {
				cancelled = true;
				abort();
			}
		};
	};

	let server = $derived({
		process: isDemoMode
			? processDemoUpload
			: {
					url: getFilePondRequestURL(
						`/api/utilities/downloader-uploads?storagePool=${encodeURIComponent(pool)}`,
						host
					),
					method: 'POST' as const,
					headers: getFilePondRequestHeaders(),
					onload: (response: string) => parseFilePondUploadID(response),
					onerror: (response: string) => uploadFailure(response)
				}
	});

	function close() {
		if (busy) return;
		discardAll();
		onClose();
	}
</script>

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) close();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
		interactOutsideBehavior={busy ? 'ignore' : 'close'}
		aria-busy={busy}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--upload] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Upload Files
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					Upload files from this computer to the downloader.
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close disabled={busy}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={busy}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			<div class="space-y-4 p-4">
				<FieldBlock id="{id}-kind" label="Type" help={KIND_HELP} labelFor={false}>
					<Segmented
						label="Type"
						options={KINDS.map((entry) => ({ value: entry.value, label: entry.label }))}
						value={kind}
						disabled={busy}
						onChange={(value) => setKind(value as Kind)}
					/>
				</FieldBlock>
				{#if choices.choices.length > 1 || choices.error}
					<Storage
						{id}
						{choices}
						value={pool}
						disabled={busy}
						onChange={(value) => (pool = value)}
					/>
				{/if}
				<div class="grid gap-2">
					<Toggle
						id="{id}-extract"
						label="Extract Automatically"
						help={EXTRACT_HELP}
						checked={extract}
						disabled={busy}
						onChange={(value) => (extract = value)}
					/>
					<Toggle
						id="{id}-raw"
						label="Convert to RAW"
						help="{RAW_HELP} Tar archives are only extracted."
						checked={raw}
						disabled={busy}
						onChange={(value) => (raw = value)}
					/>
				</div>
				{#if !ready}
					<p class="text-destructive text-sm" role="alert">
						Uploading needs a fresh sign-in. Sign in again, then try again.
					</p>
				{:else if storageBlock}
					<p class="text-destructive text-sm" role="alert">
						{storageBlock}. Pick another storage to upload.
					</p>
				{:else}
					<FilePond
						bind:instance={pond}
						name="filepond"
						{server}
						instantUpload
						allowMultiple
						allowRevert={false}
						maxParallelUploads={2}
						credits={false}
						labelIdle={idleLabel}
						onprocessfilestart={(file: FilePondFile) => active.add(file.id)}
						onprocessfile={(error: FilePondErrorDescription | null, file: FilePondFile) => {
							if (error) {
								active.delete(file.id);
								return;
							}
							void finish(file);
						}}
						onprocessfileabort={(file: FilePondFile) => active.delete(file.id)}
					/>
				{/if}
				{#if failures.length}
					<ul class="divide-y rounded-md border" aria-label="Files that couldn’t be added">
						{#each failures as failure (failure.key)}
							<li class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 text-sm">
								<div class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
									<span class="truncate font-medium" title={failure.name}>{failure.name}</span>
									<span class="text-destructive truncate text-xs" title={failure.reason}>
										Couldn’t be added ({failure.reason})
									</span>
								</div>
								<div class="flex shrink-0 items-center gap-2">
									<Button
										variant="outline"
										size="sm"
										class="h-8"
										disabled={failure.retrying || !failure.uploadId}
										onclick={() => void retry(failure)}
									>
										{failure.retrying ? 'Retrying…' : 'Retry'}
									</Button>
									<Button
										variant="ghost"
										size="sm"
										class="h-8"
										disabled={failure.retrying}
										onclick={() => discard(failure)}
									>
										Discard
									</Button>
								</div>
							</li>
						{/each}
					</ul>
				{/if}
				{#if active.size}
					<p class="text-muted-foreground text-sm" role="status">
						Uploading {active.size}
						{active.size === 1 ? 'file' : 'files'}. Closing becomes available when they finish or
						are cancelled.
					</p>
				{/if}
			</div>
		</ScrollArea>
		<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
			<p class="text-muted-foreground text-sm" aria-live="polite">
				{added === 0 ? 'Nothing added yet' : `${added} added to the downloader`}
			</p>
			<Button class="h-9" disabled={busy} onclick={close}>Done</Button>
		</div>
	</Dialog.Content>
</Dialog.Root>
