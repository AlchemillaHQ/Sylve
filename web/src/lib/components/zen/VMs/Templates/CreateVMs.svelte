<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNextGuestID, getNodesResult } from '$lib/api/cluster/cluster';
	import { createVMFromTemplate, type CreateVMFromTemplateRequest } from '$lib/api/vm/vm';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { VM, VMTemplate } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import { isValidVMName } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../Create/Field.svelte';
	import Toggle from '../Create/Toggle.svelte';
	import EditDialog from '../VM/EditDialog.svelte';
	import { templateTasks } from './tasks.svelte';
	import { createError, EMULATIONS, hasCloudInit } from './templates';

	let {
		hostname,
		template,
		vms,
		onClose
	}: {
		hostname: string;
		template: VMTemplate;
		vms: VM[];
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const source = untrack(() => template);
	const base = isValidVMName(source.sourceVmName) ? source.sourceVmName : 'vm';

	let count = $state('1');
	let first = $state('');
	let name = $state('');
	let named = $state(false);
	let prefix = $state(base);
	let pools = $state.raw<{ name: string; free: number }[] | null>(null);
	let choice = $state<Record<number, string>>({});
	let identity = $state(false);
	let hostPrefix = $state(base.toLowerCase().replace(/_/g, '-'));
	let touched = $state<Record<string, boolean>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let clusterIds = $state.raw<Set<number>>(new Set());

	getNextGuestID()
		.then((next) => {
			if (!closed && !first) first = String(next);
		})
		.catch(() => {});
	getNodesResult()
		.then((result) => {
			if (closed || isAPIResponse(result)) return;
			clusterIds = new Set(result.flatMap((node) => node.guestIDs ?? []));
		})
		.catch(() => {});
	getPoolsResult(false, { hostname: untrack(() => hostname) })
		.then((result) => {
			if (closed) return;
			pools = Array.isArray(result)
				? result.map((pool) => ({ name: pool.name, free: pool.free }))
				: [];
			const names = new Set(pools.map((pool) => pool.name));
			choice = Object.fromEntries(
				source.storages.map((storage) => [
					storage.sourceStorageId,
					names.has(storage.pool) ? storage.pool : (pools?.[0]?.name ?? '')
				])
			);
		})
		.catch(() => {
			if (!closed) pools = [];
		});

	function whole(value: string, min: number, max: number): number | null {
		const trimmed = value.trim();
		if (!/^\d+$/.test(trimmed)) return null;
		const parsed = Number(trimmed);
		return parsed >= min && parsed <= max ? parsed : null;
	}

	let how = $derived(whole(count, 1, 200));
	let start = $derived(whole(first, 1, 9999));
	let ids = $derived(
		how && start ? Array.from({ length: how }, (_, index) => start + index) : ([] as number[])
	);
	let single = $derived(how === null || how === 1);
	let fallbackName = $derived(start ? `${base}-${start}` : base);
	let effective = $derived(named ? name : fallbackName);
	let created = $derived(single ? [effective.trim()] : ids.map((rid) => `${prefix.trim()}-${rid}`));
	let cloudInit = $derived(hasCloudInit(source));

	let need = $derived.by(() => {
		const totals: Record<string, number> = {};
		for (const storage of source.storages) {
			const pool = choice[storage.sourceStorageId];
			if (pool) totals[pool] = (totals[pool] ?? 0) + storage.estimatedBytes * (how ?? 1);
		}
		return totals;
	});

	let issues = $derived({
		count: !count.trim() ? 'Required' : how === null ? 'Use 1–200' : '',
		first: firstIssue(),
		name: nameIssue(),
		pools: poolIssue(),
		host: !identity
			? ''
			: !hostPrefix.trim()
				? 'Required'
				: /^[a-zA-Z0-9-]+$/.test(hostPrefix.trim())
					? ''
					: 'Use letters, digits and hyphens'
	});
	let invalid = $derived(Object.values(issues).some(Boolean));

	function firstIssue(): string {
		if (!first.trim()) return 'Required';
		if (start === null) return 'Use 1–9999';
		const last = start + (how ?? 1) - 1;
		if (last > 9999) return `The last ID would be ${last}`;
		const used = ids.find((rid) => clusterIds.has(rid) || vms.some((vm) => vm.rid === rid));
		if (used !== undefined) return `${used} is in use`;
		const denied = ids.find((rid) => !allowed('Guest.Allocate', `/vm/${rid}`));
		if (denied !== undefined) return `You can’t create VM ${denied}`;
		return '';
	}

	function nameIssue(): string {
		const value = single ? effective.trim() : prefix.trim();
		if (!value) return 'Required';
		if (!isValidVMName(value)) return 'Use letters, digits, hyphens and underscores';
		const taken = created.find((entry) => vms.some((vm) => vm.name === entry));
		if (taken) return single ? 'Another VM has this name' : `${taken} is taken`;
		return '';
	}

	function poolIssue(): string {
		if (pools === null) return '';
		if (source.storages.some((storage) => !choice[storage.sourceStorageId])) {
			return 'Choose a pool for every disk';
		}
		for (const [pool, bytes] of Object.entries(need)) {
			if (!allowed('Datastore.AllocateSpace', `/storage/${pool}`)) {
				return `You can’t use ${pool}`;
			}
			const free = pools.find((entry) => entry.name === pool)?.free ?? 0;
			if (bytes > free) {
				return `${pool} has ${formatBytesBinary(free, { fallback: '0 B' })} free`;
			}
		}
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		const key = field === 'name' ? (single ? 'name' : 'prefix') : field;
		if (typing(`${id}-${key}`)) return '';
		if (issue === 'Required' || field === 'name' || field === 'host') {
			if (!attempted && !touched[key]) return '';
		}
		return attempted || issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !how || !start) return;
		const storagePools = source.storages.map((storage) => ({
			sourceStorageId: storage.sourceStorageId,
			pool: choice[storage.sourceStorageId]
		}));
		const rewrite = cloudInit && identity;
		const request: CreateVMFromTemplateRequest = single
			? { mode: 'single', rid: start, name: effective.trim(), storagePools }
			: { mode: 'multiple', startRid: start, count: how, namePrefix: prefix.trim(), storagePools };
		request.rewriteCloudInitIdentity = rewrite;
		if (rewrite) request.cloudInitPrefix = hostPrefix.trim();
		const names = created;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const result = await createVMFromTemplate(source.id, request, hostname);
			if (closed) return;
			if (isAPIResponse(result)) {
				saveError = createError(result, 'The VMs couldn’t be created.');
				saveDetail = technicalDetail(result);
				return;
			}
			templateTasks.add({
				id: result.taskId,
				hostname,
				kind: 'create',
				name: source.name,
				guestId: source.id,
				count: names.length,
				first: names[0]
			});
			toast.success(
				names.length === 1 ? `Creating ${names[0]}…` : `Creating ${names.length} VMs…`,
				{ position: 'bottom-center' }
			);
			onClose();
		} catch {
			if (!closed) saveError = 'The VMs couldn’t be created.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Create VMs from {source.name}"
	icon="icon-[material-symbols--monitor-outline]"
	description="Make new VMs with this template’s disks and settings."
	size="sm:max-w-xl"
	action={single ? 'Create VM' : `Create ${how} VMs`}
	busy="Starting…"
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-count"
			label="How Many"
			help="Up to 200 VMs at once. They get consecutive IDs."
			error={shown('count')}
		>
			<Input
				id="{id}-count"
				type="number"
				min={1}
				max={200}
				value={count}
				placeholder="Count"
				disabled={saving}
				oninput={(event) => (count = event.currentTarget.value)}
				onblur={() => (touched = { ...touched, count: true })}
				aria-invalid={shown('count') ? true : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-first"
			label={single ? 'ID' : 'First ID'}
			help="A number from 1 to 9999. VMs and jails share these IDs, and Sylve suggests the next free one."
			note={!single && start && how ? `${start}–${start + how - 1}` : ''}
			error={shown('first')}
		>
			<Input
				id="{id}-first"
				type="number"
				min={1}
				max={9999}
				value={first}
				placeholder="ID"
				disabled={saving}
				oninput={(event) => (first = event.currentTarget.value)}
				onblur={() => (touched = { ...touched, first: true })}
				aria-invalid={shown('first') ? true : undefined}
			/>
		</FieldBlock>
	</div>

	{#if single}
		<FieldBlock id="{id}-name" label="Name" error={shown('name')}>
			<Input
				id="{id}-name"
				value={effective}
				placeholder="VM Name"
				autocomplete="off"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => {
					name = event.currentTarget.value;
					named = true;
				}}
				onblur={() => (touched = { ...touched, name: true })}
				aria-invalid={shown('name') ? true : undefined}
			/>
		</FieldBlock>
	{:else}
		<FieldBlock
			id="{id}-prefix"
			label="Name Prefix"
			help="Each VM is named the prefix, a hyphen and its ID."
			note={created.length ? `${created[0]} … ${created[created.length - 1]}` : ''}
			error={shown('name')}
		>
			<Input
				id="{id}-prefix"
				value={prefix}
				placeholder="Name Prefix"
				autocomplete="off"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (prefix = event.currentTarget.value)}
				onblur={() => (touched = { ...touched, prefix: true })}
				aria-invalid={shown('name') ? true : undefined}
			/>
		</FieldBlock>
	{/if}

	<FieldBlock
		id="{id}-pools"
		label="Disk Pools"
		help="Where each new VM’s copy of the disk goes. Every VM gets its own full copy."
		error={shown('pools')}
		labelFor={false}
	>
		<ul class="space-y-2">
			{#each source.storages as storage, index (storage.sourceStorageId)}
				<li class="grid grid-cols-[minmax(0,1fr)_14rem] items-center gap-3">
					<span class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
						<span class="truncate text-sm">{storage.name || `Disk ${index + 1}`}</span>
						<span class="text-muted-foreground truncate text-xs">
							{formatBytesBinary(storage.size, { fallback: '0 B' })} · {EMULATIONS[
								storage.emulation
							] ?? storage.emulation}
						</span>
					</span>
					<Select.Root
						type="single"
						value={choice[storage.sourceStorageId] ?? ''}
						onValueChange={(value) => (choice = { ...choice, [storage.sourceStorageId]: value })}
						disabled={saving || pools === null}
					>
						<Select.Trigger
							class="bg-background h-9 w-full dark:hover:bg-input/30"
							aria-label="Pool for {storage.name || `disk ${index + 1}`}"
						>
							<span
								class="truncate {choice[storage.sourceStorageId] ? '' : 'text-muted-foreground'}"
							>
								{pools === null ? 'Loading…' : choice[storage.sourceStorageId] || 'Choose a Pool'}
							</span>
						</Select.Trigger>
						<Select.Content class="z-60">
							{#each pools ?? [] as pool (pool.name)}
								<Select.Item value={pool.name} label={pool.name}>
									{pool.name}
									<span class="text-muted-foreground ml-auto text-xs">
										{formatBytesBinary(pool.free, { fallback: '0 B' })} free
									</span>
								</Select.Item>
							{:else}
								<p class="text-muted-foreground px-2 py-1.5 text-sm">No pools on this node.</p>
							{/each}
						</Select.Content>
					</Select.Root>
				</li>
			{/each}
		</ul>
	</FieldBlock>

	{#if cloudInit}
		<Toggle
			id="{id}-identity"
			label="Give Each VM Its Own Hostname"
			help="Sets the hostname and instance ID in the template’s cloud-init metadata to the prefix, a hyphen and the VM’s ID."
			checked={identity}
			disabled={saving}
			onChange={(value) => (identity = value)}
		/>
		{#if identity}
			<FieldBlock
				id="{id}-host"
				label="Hostname Prefix"
				note={ids.length && hostPrefix.trim() ? `${hostPrefix.trim()}-${ids[0]}` : ''}
				error={shown('host')}
			>
				<Input
					id="{id}-host"
					value={hostPrefix}
					placeholder="Hostname Prefix"
					autocomplete="off"
					spellcheck={false}
					disabled={saving}
					oninput={(event) => (hostPrefix = event.currentTarget.value)}
					onblur={() => (touched = { ...touched, host: true })}
					aria-invalid={shown('host') ? true : undefined}
				/>
			</FieldBlock>
		{/if}
	{/if}
</EditDialog>
