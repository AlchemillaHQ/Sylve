<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNextGuestID } from '$lib/api/cluster/cluster';
	import { createJailFromTemplate, type CreateJailFromTemplateRequest } from '$lib/api/jail/jail';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { Jail, JailTemplate } from '$lib/types/jail/jail';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse } from '$lib/utils/http';
	import { isValidVMName } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { jailTemplateTasks } from './tasks.svelte';
	import { createError } from './templates';

	let {
		hostname,
		template,
		jails,
		onClose
	}: {
		hostname: string;
		template: JailTemplate;
		jails: Jail[];
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const source = untrack(() => template);
	const base =
		isValidVMName(source.sourceJailName) && source.sourceJailName.length <= 15
			? source.sourceJailName
			: 'jail';

	let count = $state('1');
	let first = $state('');
	let name = $state('');
	let named = $state(false);
	let prefix = $state(base);
	let pools = $state.raw<{ name: string; free: number }[] | null>(null);
	let pool = $state('');
	let touched = $state<Record<string, boolean>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	getNextGuestID()
		.then((next) => {
			if (!closed && !first) first = String(next);
		})
		.catch(() => {});
	getPoolsResult(false, { hostname: untrack(() => hostname) })
		.then((result) => {
			if (closed) return;
			pools = Array.isArray(result)
				? result.map((entry) => ({ name: entry.name, free: entry.free }))
				: [];
			pool = pools.some((entry) => entry.name === source.pool)
				? source.pool
				: (pools[0]?.name ?? '');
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
	let created = $derived(
		single ? [effective.trim()] : ids.map((ctId) => `${prefix.trim()}-${ctId}`)
	);

	let issues = $derived({
		count: !count.trim() ? 'Required' : how === null ? 'Use 1–200' : '',
		first: firstIssue(),
		name: nameIssue(),
		pool: poolIssue()
	});
	let invalid = $derived(Object.values(issues).some(Boolean));

	function firstIssue(): string {
		if (!first.trim()) return 'Required';
		if (start === null) return 'Use 1–9999';
		const last = start + (how ?? 1) - 1;
		if (last > 9999) return `The last ID would be ${last}`;
		const used = ids.find((ctId) => jails.some((jail) => jail.ctId === ctId));
		if (used !== undefined) return `${used} is in use`;
		const denied = ids.find((ctId) => !allowed('Guest.Allocate', `/jail/${ctId}`));
		if (denied !== undefined) return `You can’t create jail ${denied}`;
		return '';
	}

	function nameIssue(): string {
		const value = single ? effective.trim() : prefix.trim();
		if (!value) return 'Required';
		if (!isValidVMName(value)) return 'Use letters, digits, hyphens and underscores';
		if (!single && value.length > 15) return 'Use at most 15 characters';
		const taken = created.find((entry) => jails.some((jail) => jail.name === entry));
		if (taken) return single ? 'Another jail has this name' : `${taken} is taken`;
		return '';
	}

	function poolIssue(): string {
		if (pools === null) return '';
		if (!pool) return 'Required';
		if (!allowed('Datastore.AllocateSpace', `/storage/${pool}`)) return `You can’t use ${pool}`;
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		const key = field === 'name' ? (single ? 'name' : 'prefix') : field;
		if (typing(`${id}-${key}`)) return '';
		if (issue === 'Required' || field === 'name') {
			if (!attempted && !touched[key]) return '';
		}
		return attempted || issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !how || !start) return;
		const request: CreateJailFromTemplateRequest = single
			? { mode: 'single', ctid: start, name: effective.trim(), pool }
			: { mode: 'multiple', startCtid: start, count: how, namePrefix: prefix.trim(), pool };
		const names = created;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const result = await createJailFromTemplate(source.id, request, hostname);
			if (closed) return;
			if (isAPIResponse(result)) {
				saveError = createError(result, 'The jails couldn’t be created.');
				saveDetail = technicalDetail(result);
				return;
			}
			jailTemplateTasks.add({
				id: result.taskId,
				hostname,
				kind: 'create',
				name: source.name,
				guestId: source.id,
				count: names.length,
				first: names[0]
			});
			toast.success(
				names.length === 1 ? `Creating ${names[0]}…` : `Creating ${names.length} jails…`,
				{ position: 'bottom-center' }
			);
			onClose();
		} catch {
			if (!closed) saveError = 'The jails couldn’t be created.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Create Jails from {source.name}"
	icon="icon-[hugeicons--prison]"
	description="Make new jails with this template’s files and settings."
	size="sm:max-w-xl"
	action={single ? 'Create Jail' : `Create ${how} Jails`}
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
			help="Up to 200 jails at once. They get consecutive IDs."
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
				placeholder="Jail Name"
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
			help="Each jail is named the prefix, a hyphen and its ID. Up to 15 characters."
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
		id="{id}-pool"
		label="Pool"
		help="Where each new jail’s copy of the template’s files goes. Every jail gets its own full copy."
		error={shown('pool')}
	>
		<Select.Root
			type="single"
			value={pool}
			onValueChange={(value) => {
				pool = value;
				touched = { ...touched, pool: true };
			}}
			disabled={saving || pools === null}
		>
			<Select.Trigger
				id="{id}-pool"
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-invalid={shown('pool') ? true : undefined}
			>
				<span class="truncate {pool ? '' : 'text-muted-foreground'}">
					{pools === null ? 'Loading…' : pool || 'Choose a Pool'}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each pools ?? [] as entry (entry.name)}
					<Select.Item value={entry.name} label={entry.name}>
						{entry.name}
						<span class="text-muted-foreground ml-auto text-xs">
							{formatBytesBinary(entry.free, { fallback: '0 B' })} free
						</span>
					</Select.Item>
				{:else}
					<p class="text-muted-foreground px-2 py-1.5 text-sm">No pools on this node.</p>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
</EditDialog>
