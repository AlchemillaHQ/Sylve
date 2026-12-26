<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		createStorageFromImage,
		storageAttach,
		type StorageAttachRequest
	} from '$lib/api/vm/storage';
	import { deriveNameFromImage } from '$lib/components/custom/VM/Hardware/Storage/storage-dialog';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { APIResponse } from '$lib/types/common';
	import type { VM, VMStorage, VMStorageEmulationType } from '$lib/types/vm/vm';
	import type { Dataset } from '$lib/types/zfs/dataset';
	import { formatBytesBinary, parseSizeInputToBytes } from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import type { DownloadImageOption } from '$lib/utils/utilities/downloader';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { whole } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import Toggle from '../../Create/Toggle.svelte';
	import EditDialog from '../EditDialog.svelte';
	import Picker from './Picker.svelte';
	import {
		attachedDatasets,
		DISK_EMULATIONS,
		EMULATIONS,
		KINDS,
		MEDIA_EMULATIONS,
		nextBootOrder,
		storageProblem,
		TARGET,
		usedBootOrders,
		type Choice,
		type Field,
		type Kind,
		type PoolChoice,
		type Readable,
		type Writable
	} from './storage';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		kind,
		pools,
		images,
		filesystems,
		volumes,
		others,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		kind: Kind;
		pools: PoolChoice[];
		images: DownloadImageOption[];
		filesystems: Dataset[];
		volumes: Dataset[];
		others: VM[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => vm);
	const mode = untrack(() => kind);
	const details = KINDS[mode];
	const usable = untrack(() => pools.filter((pool) => !pool.blocked));
	const disks = target.storages.filter(
		(storage) => storage.type === 'zvol' || storage.type === 'raw'
	).length;

	let draft = $state({
		name: mode === 'empty' ? `Disk ${disks + 1}` : '',
		backing: 'zvol' as 'zvol' | 'raw',
		pool: usable.length === 1 ? usable[0].name : '',
		size: '',
		emulation: (mode === 'media' ? 'ahci-cd' : 'nvme') as VMStorageEmulationType,
		bootOrder: String(nextBootOrder(target)),
		image: '',
		dataset: '',
		target: '',
		readOnly: false,
		source: 'zvol' as 'zvol' | 'raw',
		rawPath: ''
	});
	let named = $state(mode === 'empty');
	let poolPicked = $state(false);
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	$effect(() => {
		if (!saving || mode !== 'image') return;
		const warn = (event: BeforeUnloadEvent) => event.preventDefault();
		window.addEventListener('beforeunload', warn);
		return () => window.removeEventListener('beforeunload', warn);
	});

	let usesPool = $derived(mode === 'empty' || mode === 'image' || mode === 'import');
	let usesDataset = $derived(mode === 'folder' || (mode === 'import' && draft.source === 'zvol'));
	let importedVolume = $derived(
		mode === 'import' && draft.source === 'zvol'
			? volumes.find((dataset) => dataset.guid === draft.dataset)
			: undefined
	);
	let importPoolHelp = $derived(
		!importedVolume || !draft.pool
			? 'The ZFS pool the volume ends up on. Its own pool moves it; another pool copies it.'
			: importedVolume.pool === draft.pool
				? `The volume moves into Sylve’s storage on ${draft.pool}, so its current name goes away.`
				: `The volume is copied to ${draft.pool}. The original on ${importedVolume.pool} stays as it is.`
	);
	let bootable = $derived(mode !== 'folder');
	let attached = $derived(attachedDatasets([target, ...others]));

	let poolChoices = $derived<Choice[]>(
		pools.map((pool) => ({
			value: pool.name,
			label: pool.name,
			detail: pool.free === null ? undefined : `${formatBytesBinary(pool.free)} Free`,
			reason: pool.blocked
		}))
	);
	let imageChoices = $derived<Choice[]>(
		images
			.filter((image) => mode === 'media' || image.kind === 'disk')
			.map((image) => ({
				value: image.value,
				label: image.label,
				detail: image.kind === 'iso' ? 'ISO Image' : 'Disk Image',
				reason: image.disabled ? image.description || 'It can’t be used yet' : ''
			}))
	);
	let datasetChoices = $derived<Choice[]>(
		(mode === 'folder' ? filesystems : volumes).map((dataset) => {
			const owner = mode === 'import' ? attached.get(dataset.guid) : undefined;
			const size = Number(dataset.properties?.volsize ?? dataset.used);
			return {
				value: dataset.guid,
				label: dataset.name,
				detail:
					mode === 'folder'
						? dataset.mountpoint || undefined
						: Number.isFinite(size) && size > 0
							? formatBytesBinary(size)
							: undefined,
				reason: owner ? `Used by ${owner}` : ''
			};
		})
	);

	let pool = $derived(pools.find((entry) => entry.name === draft.pool));
	let bytes = $derived(parseSizeInputToBytes(draft.size));
	let order = $derived(whole(draft.bootOrder, 0, 1_000_000));
	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const name = draft.name.trim();
		if (!name) found.name = 'Required';
		else if (name.length > 128) found.name = 'Max 128 characters';
		if (usesPool) {
			if (!draft.pool) found.pool = 'Required';
			else if (!pool) found.pool = 'It isn’t on this node';
			else if (pool.blocked) found.pool = pool.blocked;
		}
		if (mode === 'empty' || (mode === 'image' && draft.size.trim())) {
			if (!draft.size.trim()) found.size = 'Required';
			else if (bytes === null || bytes <= 0) found.size = 'Use a size like 16 GiB';
			else if (pool?.free !== null && pool?.free !== undefined && bytes > pool.free) {
				found.size = 'It’s more than the pool has free';
			}
		}
		if (bootable) {
			if (order === null) found.bootOrder = 'Use 0 or more';
			else if (usedBootOrders(target).includes(order)) {
				found.bootOrder = 'Already in use';
			}
		}
		if (mode === 'image' || mode === 'media') {
			const image = imageChoices.find((choice) => choice.value === draft.image);
			if (!draft.image) found.image = 'Required';
			else if (!image) found.image = 'It’s no longer downloaded';
			else if (image.reason) found.image = image.reason;
		}
		if (usesDataset) {
			const dataset = datasetChoices.find((choice) => choice.value === draft.dataset);
			if (!draft.dataset) found.dataset = 'Required';
			else if (!dataset) found.dataset = 'It no longer exists';
			else if (dataset.reason) found.dataset = dataset.reason;
		}
		if (mode === 'folder') {
			const tag = draft.target.trim();
			if (!tag) found.target = 'Required';
			else if (!TARGET.test(tag)) {
				found.target = /^[A-Za-z0-9]/.test(tag)
					? 'Letters, digits, . _ - only'
					: 'Start with a letter or digit';
			} else if (
				target.storages.some(
					(storage) => storage.type === 'filesystem' && storage.filesystemTarget === tag
				)
			) {
				found.target = 'Another folder uses this tag';
			}
		}
		if (mode === 'import' && draft.source === 'raw') {
			const path = draft.rawPath.trim();
			if (!path) found.rawPath = 'Required';
			else if (!path.startsWith('/')) found.rawPath = 'Use an absolute path';
		}
		return found;
	});

	function value(field: Field): string {
		const values: Record<Field, string> = {
			name: draft.name,
			pool: draft.pool,
			size: draft.size,
			emulation: draft.emulation,
			bootOrder: draft.bootOrder,
			image: draft.image,
			dataset: draft.dataset,
			target: draft.target,
			rawPath: draft.rawPath
		};
		return values[field];
	}

	function problem(field: Field): string {
		if (rejected?.field === field && rejected.value === value(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	function rename(label: string) {
		if (!named) draft.name = deriveNameFromImage(label.split('/').at(-1) ?? label);
	}

	function request(): Promise<VMStorage | APIResponse> {
		const name = draft.name.trim();
		const bootOrder = order ?? undefined;
		const options = { hostname };
		if (mode === 'image') {
			return createStorageFromImage(
				target.rid,
				{
					downloadUUID: draft.image,
					name,
					pool: draft.pool,
					storageType: draft.backing,
					size: bytes ?? undefined,
					emulation: draft.emulation as Writable,
					bootOrder
				},
				options
			);
		}
		let body: StorageAttachRequest;
		if (mode === 'empty') {
			body = {
				attachType: 'new',
				storageType: draft.backing,
				pool: draft.pool,
				size: bytes ?? 0,
				emulation: draft.emulation as Writable,
				name,
				bootOrder
			};
		} else if (mode === 'media') {
			body = {
				attachType: 'import',
				storageType: 'image',
				downloadUUID: draft.image,
				emulation: draft.emulation as Readable,
				name,
				bootOrder
			};
		} else if (mode === 'folder') {
			body = {
				attachType: 'new',
				storageType: 'filesystem',
				emulation: 'virtio-9p',
				dataset: draft.dataset,
				filesystemTarget: draft.target.trim(),
				readOnly: draft.readOnly,
				name
			};
		} else if (draft.source === 'zvol') {
			body = {
				attachType: 'import',
				storageType: 'zvol',
				pool: draft.pool,
				dataset: draft.dataset,
				emulation: draft.emulation as Writable,
				name,
				bootOrder
			};
		} else {
			body = {
				attachType: 'import',
				storageType: 'raw',
				pool: draft.pool,
				rawPath: draft.rawPath.trim(),
				emulation: draft.emulation as Writable,
				name,
				bootOrder
			};
		}
		return storageAttach(target.rid, body, options);
	}

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0) return;
		saving = true;
		saveError = '';
		try {
			const result = await request();
			if (closed) return;
			if (!isAPIResponse(result)) {
				toast.success(`${draft.name.trim()} added to ${target.name}`, {
					position: 'bottom-center'
				});
				onSaved();
				onClose();
				return;
			}
			const issue = storageProblem(result, 'The storage couldn’t be added.');
			if (issue.field) {
				rejected = { field: issue.field, message: issue.message, value: value(issue.field) };
			} else {
				saveError = issue.message;
			}
		} catch {
			if (!closed) saveError = 'The storage couldn’t be added.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, placeholder: string, mono = false)}
	<Input
		id="{id}-{field}"
		value={value(field)}
		{placeholder}
		autocomplete="off"
		spellcheck={false}
		class={mono ? 'font-mono' : ''}
		disabled={saving}
		oninput={(event) => {
			const next = event.currentTarget.value;
			if (field === 'name') {
				draft.name = next;
				named = true;
			} else if (field === 'size') draft.size = next;
			else if (field === 'bootOrder') draft.bootOrder = next;
			else if (field === 'target') draft.target = next;
			else if (field === 'rawPath') draft.rawPath = next;
		}}
		onblur={() => touched.add(field)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={described(field)}
	/>
{/snippet}

{#snippet select(
	field: string,
	current: string,
	options: { value: string; label: string }[],
	onChange: (value: string) => void
)}
	<Select.Root type="single" value={current} onValueChange={onChange} disabled={saving}>
		<Select.Trigger id="{id}-{field}" class="bg-background dark:hover:bg-input/30 w-full">
			{options.find((option) => option.value === current)?.label ?? 'Choose One'}
		</Select.Trigger>
		<Select.Content class="max-h-72">
			{#each options as option (option.value)}
				<Select.Item value={option.value} label={option.label} />
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet poolField(help: string)}
	<FieldBlock id="{id}-pool" label="Pool" {help} error={problem('pool')}>
		<Picker
			id="{id}-pool"
			value={draft.pool}
			choices={poolChoices}
			placeholder="Choose a Pool"
			search="Search pools…"
			empty="No pools on this node."
			icon="icon-[lucide--database]"
			disabled={saving}
			invalid={Boolean(problem('pool'))}
			describedby={described('pool')}
			onChange={(next) => {
				draft.pool = next;
				poolPicked = true;
				touched.add('pool');
			}}
		/>
	</FieldBlock>
{/snippet}

{#snippet emulationField(choices: VMStorageEmulationType[])}
	<FieldBlock
		id="{id}-emulation"
		label="Emulation"
		help="The controller the guest sees. NVMe and VirtIO are fastest; AHCI suits older guests."
		error={problem('emulation')}
	>
		{@render select(
			'emulation',
			draft.emulation,
			choices.map((choice) => ({ value: choice, label: EMULATIONS[choice] })),
			(next) => (draft.emulation = next as VMStorageEmulationType)
		)}
	</FieldBlock>
{/snippet}

{#snippet bootField()}
	<FieldBlock
		id="{id}-bootOrder"
		label="Boot Order"
		help="Lower numbers boot first. Each device needs its own number."
		error={problem('bootOrder')}
	>
		{@render text('bootOrder', '0 or More', true)}
	</FieldBlock>
{/snippet}

{#snippet nameField()}
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="How the device is shown in Sylve."
		error={problem('name')}
	>
		{@render text('name', 'Name for the Device')}
	</FieldBlock>
{/snippet}

<EditDialog
	title="{details.title} — {target.name}"
	icon={details.icon}
	description="{details.title} to {target.name}."
	size="sm:max-w-2xl"
	action={details.action}
	busy={details.saving}
	{saving}
	changed
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if mode === 'image' || mode === 'media'}
		<FieldBlock
			id="{id}-image"
			label="Image"
			help={mode === 'image'
				? 'A downloaded disk image. It’s copied into a new writable disk; the download stays as it is.'
				: 'A downloaded ISO or disk image, attached read-only without copying.'}
			error={problem('image')}
		>
			<Picker
				id="{id}-image"
				value={draft.image}
				choices={imageChoices}
				placeholder="Choose a Downloaded Image"
				search="Search downloads…"
				empty="No usable images. Download one in Tools › Downloader first."
				icon="icon-[lucide--disc-3]"
				disabled={saving}
				invalid={Boolean(problem('image'))}
				describedby={described('image')}
				onChange={(next) => {
					draft.image = next;
					touched.add('image');
					rename(imageChoices.find((choice) => choice.value === next)?.label ?? '');
				}}
			/>
		</FieldBlock>
	{/if}

	{#if mode === 'import'}
		<FieldBlock
			id="{id}-source"
			label="Source"
			help="An existing ZFS volume, or a RAW image file anywhere on the host."
		>
			{@render select(
				'source',
				draft.source,
				[
					{ value: 'zvol', label: 'Existing ZFS Volume' },
					{ value: 'raw', label: 'RAW File on the Host' }
				],
				(next) => (draft.source = next as 'zvol' | 'raw')
			)}
		</FieldBlock>
	{/if}

	{#if usesDataset}
		<FieldBlock
			id="{id}-dataset"
			label={mode === 'folder' ? 'File System' : 'Volume'}
			help={mode === 'folder'
				? 'A ZFS file system shared with the guest over VirtIO 9P.'
				: 'A ZFS volume that isn’t attached to another VM.'}
			error={problem('dataset')}
		>
			<Picker
				id="{id}-dataset"
				value={draft.dataset}
				choices={datasetChoices}
				placeholder={mode === 'folder' ? 'Choose a File System' : 'Choose a Volume'}
				search={mode === 'folder' ? 'Search file systems…' : 'Search volumes…'}
				empty={mode === 'folder' ? 'No file systems on this node.' : 'No volumes on this node.'}
				icon={mode === 'folder' ? 'icon-[lucide--folder]' : 'icon-[lucide--hard-drive]'}
				disabled={saving}
				invalid={Boolean(problem('dataset'))}
				describedby={described('dataset')}
				onChange={(next) => {
					draft.dataset = next;
					touched.add('dataset');
					rename(datasetChoices.find((choice) => choice.value === next)?.label ?? '');
					const volume = mode === 'import' ? volumes.find((entry) => entry.guid === next) : null;
					if (volume && !poolPicked) draft.pool = volume.pool;
				}}
			/>
		</FieldBlock>
	{/if}

	{#if mode === 'import' && draft.source === 'zvol'}
		{@render poolField(importPoolHelp)}
	{/if}

	{#if mode === 'import' && draft.source === 'raw'}
		<div class="grid gap-4 sm:grid-cols-2">
			{@render poolField('The ZFS pool that holds the disk.')}
			<FieldBlock
				id="{id}-rawPath"
				label="File Path"
				help="The absolute path of the RAW image on the host."
				error={problem('rawPath')}
			>
				{@render text('rawPath', '/path/to/disk.img', true)}
			</FieldBlock>
		</div>
	{/if}

	<div
		class="grid gap-4 {mode === 'media' || mode === 'import' ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}"
	>
		{@render nameField()}
		{#if mode === 'folder'}
			<FieldBlock
				id="{id}-target"
				label="Mount Tag"
				help="The name the guest mounts, like mount -t 9p <tag> /mnt. It starts with a letter or digit and uses letters, digits, dots, hyphens and underscores."
				error={problem('target')}
			>
				{@render text('target', 'Mount Tag', true)}
			</FieldBlock>
		{:else}
			{@render emulationField(mode === 'media' ? MEDIA_EMULATIONS : DISK_EMULATIONS)}
		{/if}
		{#if mode === 'media' || mode === 'import'}
			{@render bootField()}
		{/if}
	</div>

	{#if mode === 'empty' || mode === 'image'}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-backing"
				label="Backing"
				help="A ZFS volume, or a RAW file in its own dataset. Volumes are usually faster."
			>
				{@render select(
					'backing',
					draft.backing,
					[
						{ value: 'zvol', label: 'ZFS Volume' },
						{ value: 'raw', label: 'RAW File' }
					],
					(next) => (draft.backing = next as 'zvol' | 'raw')
				)}
			</FieldBlock>
			{@render poolField('The ZFS pool that holds the disk.')}
		</div>
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-size"
				label="Size"
				help={mode === 'image'
					? 'Leave it empty to use the image’s own size. A bigger size doesn’t grow the guest’s partitions.'
					: 'How big the disk is, like 32 GiB. Disks can grow later but never shrink.'}
				error={problem('size')}
			>
				{@render text('size', mode === 'image' ? 'Image Size' : 'Size')}
			</FieldBlock>
			{@render bootField()}
		</div>
	{:else if mode === 'folder'}
		<Toggle
			id="{id}-readOnly"
			label="Read-Only"
			help="The guest can read the folder but not change it."
			checked={draft.readOnly}
			disabled={saving}
			onChange={(next) => (draft.readOnly = next)}
		/>
	{/if}
</EditDialog>
