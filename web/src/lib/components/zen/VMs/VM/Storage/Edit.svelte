<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storageUpdate, type StorageUpdateRequest } from '$lib/api/vm/storage';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { VM, VMStorage, VMStorageEmulationType } from '$lib/types/vm/vm';
	import {
		formatBytesBinary,
		normalizeSizeInputExact,
		parseSizeInputToBytes
	} from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { whole } from '../../Create/create';
	import FieldBlock from '../../Create/Field.svelte';
	import Toggle from '../../Create/Toggle.svelte';
	import EditDialog from '../EditDialog.svelte';
	import {
		DISK_EMULATIONS,
		EMULATIONS,
		isDisk,
		MEDIA_EMULATIONS,
		storageProblem,
		TARGET,
		TYPES,
		usedBootOrders,
		type Field,
		type PoolChoice
	} from './storage';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		storage,
		pools,
		hostAdmin,
		onClose,
		onSaved
	}: {
		hostname: string;
		vm: VM;
		storage: VMStorage;
		pools: PoolChoice[];
		hostAdmin: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const owner = untrack(() => vm);
	const device = untrack(() => storage);
	const disk = isDisk(device);
	const folder = device.type === 'filesystem';
	const choices = disk ? DISK_EMULATIONS : MEDIA_EMULATIONS;
	const pool = untrack(() => pools.find((entry) => entry.name === device.pool));
	let adminOnly = $derived(folder && !hostAdmin ? 'Only host administrators can change this' : '');

	let draft = $state({
		name: device.name ?? '',
		size: disk ? (normalizeSizeInputExact(device.size) ?? formatBytesBinary(device.size)) : '',
		emulation: device.emulation as VMStorageEmulationType,
		bootOrder: String(device.bootOrder ?? 0),
		target: device.filesystemTarget,
		readOnly: device.readOnly
	});
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let bytes = $derived(parseSizeInputToBytes(draft.size));
	let order = $derived(whole(draft.bootOrder, 0, 1_000_000));
	let changes = $derived.by(() => {
		const next: StorageUpdateRequest = {};
		const name = draft.name.trim();
		if (name !== (device.name ?? '')) next.name = name;
		if (disk && bytes !== null && bytes !== device.size) next.size = bytes;
		if (!folder && draft.emulation !== device.emulation) next.emulation = draft.emulation;
		if (!folder && order !== null && order !== device.bootOrder) next.bootOrder = order;
		if (folder && draft.target.trim() !== device.filesystemTarget) {
			next.filesystemTarget = draft.target.trim();
		}
		if (folder && draft.readOnly !== device.readOnly) next.readOnly = draft.readOnly;
		return next;
	});
	let changed = $derived(Object.keys(changes).length > 0 || (disk && bytes === null));

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const name = draft.name.trim();
		if (!name) found.name = 'Required';
		else if (name.length > 128) found.name = 'Max 128 characters';
		if (disk) {
			if (!draft.size.trim()) found.size = 'Required';
			else if (bytes === null || bytes <= 0) found.size = 'Use a size like 32 GiB';
			else if (bytes < device.size) found.size = 'Disks can only grow';
			else if (pool?.free !== null && pool?.free !== undefined && bytes - device.size > pool.free) {
				found.size = 'It’s more than the pool has free';
			}
		}
		if (!folder) {
			if (order === null) found.bootOrder = 'Use 0 or more';
			else if (usedBootOrders(owner, device.id).includes(order)) {
				found.bootOrder = 'Already in use';
			}
		}
		if (folder) {
			const tag = draft.target.trim();
			if (!tag) found.target = 'Required';
			else if (!TARGET.test(tag)) {
				found.target = /^[A-Za-z0-9]/.test(tag)
					? 'Letters, digits, . _ - only'
					: 'Start with a letter or digit';
			} else if (
				owner.storages.some(
					(entry) =>
						entry.id !== device.id && entry.type === 'filesystem' && entry.filesystemTarget === tag
				)
			) {
				found.target = 'Another folder uses this tag';
			}
		}
		return found;
	});

	function value(field: Field): string {
		if (field === 'name') return draft.name;
		if (field === 'size') return draft.size;
		if (field === 'bootOrder') return draft.bootOrder;
		if (field === 'target') return draft.target;
		if (field === 'emulation') return draft.emulation;
		return '';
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

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0 || Object.keys(changes).length === 0) return;
		saving = true;
		saveError = '';
		try {
			const result = await storageUpdate(owner.rid, device.id, changes, { hostname });
			if (closed) return;
			if (!isAPIResponse(result)) {
				toast.success(`${draft.name.trim()} saved`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const issue = storageProblem(result, 'The changes couldn’t be saved.');
			if (issue.field) {
				rejected = { field: issue.field, message: issue.message, value: value(issue.field) };
			} else {
				saveError = issue.message;
			}
		} catch {
			if (!closed) saveError = 'The changes couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet text(field: Field, placeholder: string, mono = false, blocked = '')}
	<Input
		id="{id}-{field}"
		value={value(field)}
		{placeholder}
		autocomplete="off"
		spellcheck={false}
		class={mono ? 'font-mono' : ''}
		disabled={saving || Boolean(blocked)}
		title={blocked || undefined}
		oninput={(event) => {
			const next = event.currentTarget.value;
			if (field === 'name') draft.name = next;
			else if (field === 'size') draft.size = next;
			else if (field === 'bootOrder') draft.bootOrder = next;
			else if (field === 'target') draft.target = next;
		}}
		onblur={() => touched.add(field)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={described(field)}
	/>
{/snippet}

<EditDialog
	title="Edit {TYPES[device.type].label} — {device.name || 'Unnamed'}"
	icon={TYPES[device.type].icon}
	description="Settings for this storage device."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-name"
			label="Name"
			help="How the device is shown in Sylve."
			error={problem('name')}
		>
			{@render text('name', 'Name for the Device')}
		</FieldBlock>
		{#if folder}
			<FieldBlock
				id="{id}-target"
				label="Mount Tag"
				help="The name the guest mounts, like mount -t 9p <tag> /mnt. It starts with a letter or digit and uses letters, digits, dots, hyphens and underscores."
				error={problem('target')}
			>
				{@render text('target', 'Mount Tag', true, adminOnly)}
			</FieldBlock>
		{:else}
			<FieldBlock
				id="{id}-emulation"
				label="Emulation"
				help="The controller the guest sees. NVMe and VirtIO are fastest; AHCI suits older guests."
				error={problem('emulation')}
			>
				<Select.Root
					type="single"
					value={draft.emulation}
					onValueChange={(next) => (draft.emulation = next as VMStorageEmulationType)}
					disabled={saving}
				>
					<Select.Trigger id="{id}-emulation" class="bg-background dark:hover:bg-input/30 w-full">
						{EMULATIONS[draft.emulation]}
					</Select.Trigger>
					<Select.Content>
						{#each choices as choice (choice)}
							<Select.Item value={choice} label={EMULATIONS[choice]} />
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{/if}
	</div>
	{#if folder}
		<Toggle
			id="{id}-readOnly"
			label="Read-Only"
			help="The guest can read the folder but not change it."
			checked={draft.readOnly}
			disabled={saving}
			blocked={adminOnly}
			onChange={(next) => (draft.readOnly = next)}
		/>
	{:else}
		<div class="grid gap-4 sm:grid-cols-2">
			{#if disk}
				<FieldBlock
					id="{id}-size"
					label="Size"
					help="Disks can grow but never shrink. Growing doesn’t resize the guest’s partitions.{pool?.free !==
						null && pool?.free !== undefined
						? ` ${formatBytesBinary(pool.free)} free on ${pool.name}.`
						: ''}"
					error={problem('size')}
				>
					{@render text('size', 'Size')}
				</FieldBlock>
			{/if}
			<FieldBlock
				id="{id}-bootOrder"
				label="Boot Order"
				help="Lower numbers boot first. Each device needs its own number."
				error={problem('bootOrder')}
			>
				{@render text('bootOrder', '0 or More', true)}
			</FieldBlock>
		</div>
	{/if}
</EditDialog>
