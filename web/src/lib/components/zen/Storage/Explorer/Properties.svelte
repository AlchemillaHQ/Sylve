<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		getFileAccounts,
		getFileProperties,
		getFileUsage,
		renameFileOrFolder,
		setFilePermissions
	} from '$lib/api/system/file-explorer';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import type {
		FileAccounts,
		FileNode,
		FilePermissionsChange,
		FileProperties,
		FileUsage
	} from '$lib/types/system/file-explorer';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import {
		formatMode,
		nodeKindChar,
		parseMode,
		PERMISSION_BITS,
		PERMISSION_CLASSES,
		protectionReason,
		SPECIAL_BITS,
		symbolicMode
	} from '$lib/utils/explorer';
	import { handleAPIError, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import AccountPicker from './AccountPicker.svelte';
	import {
		changeBlock,
		entryIcon,
		entryName,
		explorerErrorMessage,
		isFolder,
		nameProblem,
		typeLabel
	} from './explorer';

	let {
		hostname,
		entry,
		taken,
		onClose,
		onDone
	}: {
		hostname: string;
		entry: FileNode;
		taken: Set<string>;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => entry);
	const current = entryName(target.id);
	const folder = isFolder(target);
	const measured = folder && !target.broken;
	const lifetime = new AbortController();
	onDestroy(() => lifetime.abort());

	type Item = { label: string; value: string; mono?: boolean; warning?: boolean };

	let info = $state<FileProperties | null>(null);
	let infoError = $state('');
	let usage = $state<FileUsage | null>(null);
	let usageError = $state('');
	let accounts = $state<FileAccounts | null>(null);

	let name = $state(current);
	let owner = $state(target.owner ?? '');
	let group = $state(target.group ?? '');
	let mode = $state(parseMode(target.mode) ?? 0);
	let modeText = $state(target.mode ?? '');
	let recursive = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let stopRequest = $state<(() => void) | null>(null);

	let base = $derived({
		owner: info?.owner ?? target.owner ?? '',
		group: info?.group ?? target.group ?? '',
		mode: parseMode(info?.mode ?? target.mode) ?? 0
	});
	let renameBlock = $derived(changeBlock(target));
	let permissionsBlock = $derived(
		target.link
			? 'It’s a symbolic link. Change what it points to instead.'
			: info?.permissionsProtected
				? protectionReason(info.permissionsProtected, target.mount)
				: !info
					? infoError || 'Loading…'
					: ''
	);
	let recursiveBlock = $derived(
		info?.recursiveProtected ? protectionReason(info.recursiveProtected, target.mount) : ''
	);
	let problem = $derived(renameBlock ? '' : nameProblem(name, taken, current));
	let modeProblem = $derived(
		parseMode(modeText) === null ? 'Use up to 4 octal digits, like 0755' : ''
	);
	let renamed = $derived(!renameBlock && name.trim() !== current);
	let permissionsChanged = $derived(
		!permissionsBlock &&
			(owner !== base.owner || group !== base.group || mode !== base.mode || recursive)
	);
	let changed = $derived(renamed || permissionsChanged);
	let invalid = $derived(Boolean(problem || (permissionsChanged && modeProblem)));

	let general = $derived<Item[]>(
		(
			[
				{ label: 'Path', value: target.id, mono: true },
				{ label: 'Type', value: typeLabel(target), warning: target.broken },
				!folder && !target.special && !target.broken
					? {
							label: 'Size',
							value: `${formatBytesBinary(target.size ?? 0)} (${(target.size ?? 0).toLocaleString()} bytes)`
						}
					: null,
				!folder && info?.allocated !== undefined
					? { label: 'On Disk', value: formatBytesBinary(info.allocated) }
					: null,
				target.link ? { label: 'Link Target', value: target.link, mono: true } : null,
				target.mount ? { label: 'Mounted Here', value: target.mount, mono: true } : null,
				{
					label: 'Created',
					value: info ? (info.created?.toLocaleString() ?? 'Not Recorded') : '…'
				},
				{ label: 'Modified', value: (info?.date ?? target.date).toLocaleString() },
				{ label: 'Accessed', value: info ? info.accessed.toLocaleString() : '…' }
			] as (Item | null)[]
		).filter((item): item is Item => item !== null)
	);

	async function load() {
		const signal = lifetime.signal;
		const tasks: Promise<void>[] = [
			getFileProperties(target.id, hostname, signal).then((result) => {
				if (isAPIResponse(result)) {
					infoError = explorerErrorMessage(result, 'The properties could not be read.');
					return;
				}
				const untouched = owner === base.owner && group === base.group && mode === base.mode;
				info = result;
				if (!untouched) return;
				owner = result.owner ?? '';
				group = result.group ?? '';
				mode = parseMode(result.mode) ?? 0;
				modeText = result.mode ?? '';
			}),
			getFileAccounts(hostname, signal).then((result) => {
				accounts = isAPIResponse(result) ? { users: [], groups: [] } : result;
			})
		];
		if (measured) {
			tasks.push(
				getFileUsage(target.id, hostname, signal).then((result) => {
					if (isAPIResponse(result)) {
						usageError = explorerErrorMessage(result, 'Its contents couldn’t be measured.');
						return;
					}
					usage = result;
				})
			);
		}
		const results = await Promise.allSettled(tasks);
		for (const result of results) {
			if (result.status === 'rejected' && !isRequestCancellation(result.reason))
				throw result.reason;
		}
	}
	void load();

	function setBit(bit: number, on: boolean) {
		mode = on ? mode | bit : mode & ~bit;
		modeText = formatMode(mode);
	}

	function typeMode(value: string) {
		modeText = value;
		const parsed = parseMode(value);
		if (parsed !== null) mode = parsed;
	}

	async function copyPath() {
		try {
			await navigator.clipboard.writeText(target.id);
			toast.success('Path copied', { position: 'bottom-center' });
		} catch {
			toast.error('The path couldn’t be copied', { position: 'bottom-center' });
		}
	}

	function permissionsChange(): FilePermissionsChange {
		if (recursive) return { owner, group, mode: formatMode(mode), recursive: true };
		return {
			owner: owner !== base.owner ? owner : undefined,
			group: group !== base.group ? group : undefined,
			mode: mode !== base.mode ? formatMode(mode) : undefined
		};
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (saving || !changed || invalid) return;
		saving = true;
		saveError = '';
		const controller = new AbortController();
		const signal = AbortSignal.any([controller.signal, lifetime.signal]);
		const value = name.trim();
		const messages: string[] = [];
		try {
			if (permissionsChanged) {
				if (recursive) stopRequest = () => controller.abort();
				const result = await setFilePermissions(target.id, permissionsChange(), hostname, signal);
				stopRequest = null;
				if (isAPIResponse(result)) {
					handleAPIError(result);
					saveError = explorerErrorMessage(result, 'The permissions could not be changed.');
					onDone();
					return;
				}
				messages.push(
					recursive
						? `Permissions applied to ${result.updated.toLocaleString()} ${result.updated === 1 ? 'item' : 'items'}`
						: `Permissions of ${current} changed`
				);
				if (result.failed > 0)
					toast.warning(
						`${result.failed.toLocaleString()} ${result.failed === 1 ? 'item' : 'items'} inside couldn’t be changed`,
						{ position: 'bottom-center' }
					);
				if (result.mounts > 0)
					toast.info(
						`${result.mounts} mounted file ${result.mounts === 1 ? 'system was' : 'systems were'} skipped. Change ${result.mounts === 1 ? 'it' : 'them'} separately.`,
						{ position: 'bottom-center' }
					);
				if (renamed) {
					recursive = false;
					const refreshed = await getFileProperties(target.id, hostname, lifetime.signal);
					if (!isAPIResponse(refreshed)) info = refreshed;
				}
			}
			if (renamed) {
				const response = await renameFileOrFolder(target.id, value, hostname);
				if (response.status !== 'success') {
					handleAPIError(response);
					saveError = explorerErrorMessage(response, 'It could not be renamed.');
					onDone();
					return;
				}
				messages.push(`Renamed to ${value}`);
			}
			toast.success(messages.join('. '), { position: 'bottom-center' });
			onDone();
			onClose();
		} catch (error) {
			if (!isRequestCancellation(error)) throw error;
			if (lifetime.signal.aborted) return;
			saveError = 'Stopped. Anything already changed stays changed.';
			onDone();
		} finally {
			stopRequest = null;
			saving = false;
		}
	}
</script>

{#snippet details(items: Item[])}
	<dl class="grid gap-x-6 gap-y-4 rounded-md border p-4 text-sm sm:grid-cols-2">
		{#each items as item (item.label)}
			<div class="min-w-0 {item.label === 'Path' ? 'sm:col-span-2' : ''}">
				<dt class="text-muted-foreground text-xs">{item.label}</dt>
				<dd
					class="mt-1 flex items-start gap-1 break-all {item.mono
						? 'font-mono text-xs leading-5'
						: ''} {item.warning ? 'font-medium text-amber-600 dark:text-amber-400' : ''}"
				>
					<span class="min-w-0 flex-1">{item.value}</span>
					{#if item.label === 'Path'}
						<Button
							variant="ghost"
							size="icon"
							class="-my-1.5 size-7 shrink-0"
							aria-label="Copy the path"
							title="Copy the path"
							onclick={copyPath}
						>
							<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>
						</Button>
					{/if}
				</dd>
			</div>
		{/each}
	</dl>
{/snippet}

{#snippet contents()}
	<section class="space-y-2" aria-busy={!usage && !usageError}>
		<h3 class="text-sm font-medium">Contents</h3>
		<div class="rounded-md border p-4 text-sm">
			{#if usage}
				<dl class="grid gap-x-6 gap-y-4 sm:grid-cols-3">
					<div>
						<dt class="text-muted-foreground text-xs">Items</dt>
						<dd class="mt-1 tabular-nums">
							{usage.files.toLocaleString()}
							{usage.files === 1 ? 'file' : 'files'}, {usage.folders.toLocaleString()}
							{usage.folders === 1 ? 'folder' : 'folders'}
						</dd>
					</div>
					<div>
						<dt class="text-muted-foreground text-xs">Size</dt>
						<dd class="mt-1 tabular-nums" title="{usage.bytes.toLocaleString()} bytes">
							{formatBytesBinary(usage.bytes)}
						</dd>
					</div>
					<div>
						<dt class="text-muted-foreground text-xs">On Disk</dt>
						<dd class="mt-1 tabular-nums">{formatBytesBinary(usage.allocated)}</dd>
					</div>
				</dl>
				{#if usage.mounts > 0 || usage.unreadable > 0}
					<p class="text-muted-foreground mt-3 text-xs leading-relaxed">
						{#if usage.mounts > 0}
							Doesn’t include {usage.mounts === 1
								? 'the file system'
								: `the ${usage.mounts} file systems`} mounted inside it.
						{/if}
						{#if usage.unreadable > 0}
							{usage.unreadable.toLocaleString()}
							{usage.unreadable === 1 ? 'item' : 'items'} couldn’t be read.
						{/if}
					</p>
				{/if}
			{:else if usageError}
				<p class="text-muted-foreground">{usageError}</p>
			{:else}
				<p class="text-muted-foreground flex items-center gap-2" role="status">
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Counting what’s inside… Large folders can take a while.
				</p>
			{/if}
		</div>
	</section>
{/snippet}

{#snippet permissionGrid()}
	{@const locked = saving || Boolean(permissionsBlock)}
	<div class="overflow-hidden rounded-md border">
		<table class="w-full text-sm" aria-describedby={folder ? `${id}-mode-help` : undefined}>
			<thead class="bg-muted/40 text-muted-foreground text-xs">
				<tr>
					<th scope="col" class="px-3 py-2 text-left font-medium">Access</th>
					{#each PERMISSION_BITS as bit (bit.bit)}
						<th scope="col" class="w-16 px-2 py-2 text-center font-medium sm:w-20">{bit.label}</th>
					{/each}
				</tr>
			</thead>
			<tbody class="divide-y">
				{#each PERMISSION_CLASSES as who (who.shift)}
					<tr>
						<th scope="row" class="min-w-0 px-3 py-2 text-left font-medium">
							{who.label}
							<span class="text-muted-foreground block truncate text-xs font-normal">
								{who.shift === 6 ? owner : who.shift === 3 ? group : 'Everyone else'}
							</span>
						</th>
						{#each PERMISSION_BITS as bit (bit.bit)}
							{@const value = bit.bit << who.shift}
							<td class="px-2 py-2">
								<div class="flex justify-center">
									<Checkbox
										aria-label="{who.label} {bit.label}"
										checked={(mode & value) !== 0}
										disabled={locked}
										onCheckedChange={(checked) => setBit(value, checked === true)}
									/>
								</div>
							</td>
						{/each}
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
	{#if folder}
		<p id="{id}-mode-help" class="text-muted-foreground text-xs leading-relaxed">
			For a folder, Read lists what’s in it, Write adds and removes items, and Execute opens it.
		</p>
	{/if}
{/snippet}

{#snippet specialBits()}
	<div class="flex flex-wrap gap-x-5 gap-y-2">
		{#each SPECIAL_BITS as special (special.bit)}
			<div class="flex items-center gap-2">
				<Checkbox
					id="{id}-special-{special.bit}"
					checked={(mode & special.bit) !== 0}
					disabled={saving || Boolean(permissionsBlock)}
					onCheckedChange={(checked) => setBit(special.bit, checked === true)}
				/>
				<Label for="{id}-special-{special.bit}" class="text-sm font-normal">{special.label}</Label>
			</div>
		{/each}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={save} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{entryIcon(target)} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">{current}</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">Properties of {target.id}.</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
			<ScrollArea
				class="flex min-h-0 flex-auto flex-col"
				fade
				scrollbarYClasses="hidden"
				viewportProps={{ class: 'h-auto min-h-0 w-full flex-auto overscroll-contain' }}
			>
				<div class="space-y-5 p-4">
					<div class="space-y-3">
						<FieldBlock
							id="{id}-name"
							label="Name"
							error={problem}
							help={renameBlock ? `${renameBlock} It can’t be renamed here.` : ''}
						>
							<Input
								id="{id}-name"
								bind:value={name}
								autocomplete="off"
								spellcheck={false}
								disabled={saving || Boolean(renameBlock)}
								aria-invalid={problem ? true : undefined}
								aria-describedby={problem ? `${id}-name-error` : undefined}
							/>
						</FieldBlock>
						{@render details(general)}
					</div>
					{#if measured}
						{@render contents()}
					{/if}
					<div class="space-y-3">
						{#if permissionsBlock && info}
							<p class="bg-muted/40 rounded-md border px-3 py-2.5 text-sm leading-relaxed">
								{permissionsBlock} Its owner, group and permissions can’t be changed here.
							</p>
						{:else if infoError}
							<p class="text-destructive text-sm" role="alert">{infoError}</p>
						{/if}
						<div class="grid gap-4 sm:grid-cols-2">
							<FieldBlock id="{id}-owner" label="Owner">
								<AccountPicker
									id="{id}-owner"
									kind="user"
									value={owner}
									options={accounts?.users ?? []}
									loading={!accounts}
									disabled={saving || Boolean(permissionsBlock)}
									onChange={(value) => (owner = value)}
								/>
							</FieldBlock>
							<FieldBlock id="{id}-group" label="Group">
								<AccountPicker
									id="{id}-group"
									kind="group"
									value={group}
									options={accounts?.groups ?? []}
									loading={!accounts}
									disabled={saving || Boolean(permissionsBlock)}
									onChange={(value) => (group = value)}
								/>
							</FieldBlock>
						</div>
						{@render permissionGrid()}
						<FieldBlock
							id="{id}-mode"
							label="Mode"
							error={modeProblem}
							note={parseMode(modeText) === null ? '' : symbolicMode(mode, nodeKindChar(target))}
						>
							<Input
								id="{id}-mode"
								value={modeText}
								oninput={(event) => typeMode(event.currentTarget.value)}
								class="font-mono"
								inputmode="numeric"
								maxlength={4}
								autocomplete="off"
								spellcheck={false}
								disabled={saving || Boolean(permissionsBlock)}
								aria-invalid={modeProblem ? true : undefined}
							/>
						</FieldBlock>
						{@render specialBits()}
						{#if folder && !target.link}
							<Toggle
								id="{id}-recursive"
								label="Apply to Everything Inside"
								help="Gives everything inside the same owner and group, and makes the same permission changes to it. Execute is only added to folders and to files that are already executable. Other mounted file systems inside aren’t changed."
								checked={recursive}
								disabled={saving || Boolean(permissionsBlock)}
								blocked={recursiveBlock}
								onChange={(value) => (recursive = value)}
							/>
						{/if}
					</div>
					{#if renameBlock}
						<section class="space-y-2">
							<h3 class="text-sm font-medium">Protection</h3>
							<p class="rounded-md border p-4 text-sm leading-relaxed">
								{renameBlock} It can’t be renamed, moved or deleted here.
							</p>
						</section>
					{/if}
				</div>
			</ScrollArea>
			{#if saveError}
				<div class="shrink-0 border-t px-4 py-3" role="alert">
					<p class="text-destructive text-sm break-words">{saveError}</p>
				</div>
			{/if}
			<div class="flex shrink-0 items-center justify-end gap-3 border-t p-4">
				{#if stopRequest}
					<Button variant="outline" class="h-9" onclick={() => stopRequest?.()}>Stop</Button>
				{/if}
				<Button type="submit" class="h-9 gap-2" disabled={saving || !changed || invalid}>
					{#if saving}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Saving…
					{:else}
						Save Changes
					{/if}
				</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
