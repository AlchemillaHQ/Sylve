<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setRole } from '$lib/api/auth/permissions';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { loadPermissions } from '$lib/stores/permissions.svelte';
	import type { Role } from '$lib/types/auth';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { plural } from '$lib/utils';
	import { AREAS, areaName, privileges, userError } from '../access.svelte';
	import type { AccessData } from '../data.svelte';

	let {
		role,
		from,
		data,
		uses = [],
		onClose,
		onDone
	}: {
		role?: Role;
		from?: Role;
		data: AccessData;
		uses?: string[];
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const NAME = /^[A-Za-z][A-Za-z0-9._-]{0,63}$/;
	const SHOWN = 5;
	const original = untrack(() => role);
	const source = untrack(() => from);
	const editing = original !== undefined;
	let sections = $derived.by(() => {
		const known = privileges();
		return AREAS.map((area) => ({
			area,
			name: areaName(area),
			privileges: known.filter((privilege) => privilege.area === area)
		}));
	});

	let name = $state('');
	let start = $state(source?.name ?? '');
	let selected = $state<string[]>([...(original?.privileges ?? source?.privileges ?? [])]);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let trimmed = $derived(name.trim());
	let nameIssue = $derived.by(() => {
		if (editing) return '';
		if (!trimmed) return 'Required';
		if (!NAME.test(trimmed)) return 'Start with a letter; use letters, digits, . _ and -';
		if ((data.roles ?? []).some((entry) => entry.name === trimmed)) return 'Already taken';
		return '';
	});
	let nameShown = $derived(
		typing(`${id}-name`) ? '' : attempted || (touched && nameIssue !== 'Required') ? nameIssue : ''
	);
	let privilegesShown = $derived(attempted && selected.length === 0 ? 'Pick at least one' : '');
	let changed = $derived(
		!editing || [...selected].sort().join(',') !== [...original.privileges].sort().join(',')
	);
	let starters = $derived(
		[...(data.roles ?? [])]
			.filter((entry) => entry.privileges.length > 0)
			.sort((a, b) => Number(b.builtin) - Number(a.builtin) || a.name.localeCompare(b.name))
	);

	function toggle(names: string[], on: boolean) {
		selected = on
			? [...new Set([...selected, ...names])]
			: selected.filter((entry) => !names.includes(entry));
	}

	async function submit() {
		attempted = true;
		if (saving || nameIssue || selected.length === 0 || !changed) return;
		const roleName = editing ? original.name : trimmed;
		const fallback = editing ? 'The role couldn’t be saved.' : 'The role couldn’t be created.';
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await setRole(roleName, [...selected].sort(), !editing);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = userError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(editing ? `Saved ${roleName}` : `Created ${roleName}`, {
				position: 'bottom-center'
			});
			void loadPermissions(true);
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={editing ? `Edit ${original.name}` : 'New Role'}
	icon="icon-[mdi--card-account-details-outline]"
	description={editing
		? 'Change what this role allows.'
		: 'Create a role from any set of privileges.'}
	size="sm:max-w-2xl"
	action={editing
		? uses.length
			? plural(uses.length, ['Save for # Grant', 'Save for # Grants'])
			: 'Save Changes'
		: 'Create Role'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if !editing}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-name"
				label="Name"
				help="Shown when granting it. Starts with a letter and uses letters, digits, . _ and -, up to 64 characters. It can’t be changed later."
				error={nameShown}
			>
				<Input
					id="{id}-name"
					value={name}
					placeholder="Role Name"
					autocomplete="off"
					spellcheck={false}
					disabled={saving}
					oninput={(event) => (name = event.currentTarget.value)}
					onblur={() => (touched = true)}
					aria-invalid={nameShown ? true : undefined}
					aria-describedby={nameShown ? `${id}-name-error` : undefined}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-start"
				label="Start From"
				help="Fills in the privileges of an existing role, which you can then change."
			>
				<Select.Root
					type="single"
					value={start}
					onValueChange={(value) => {
						start = value;
						const chosen = starters.find((entry) => entry.name === value);
						if (chosen) selected = [...chosen.privileges];
					}}
					disabled={saving}
				>
					<Select.Trigger id="{id}-start" class="bg-background h-9 w-full dark:hover:bg-input/30">
						<span class="truncate {start ? '' : 'text-muted-foreground'}">
							{start || 'Nothing'}
						</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each starters as entry (entry.name)}
							<Select.Item value={entry.name} label={entry.name} />
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		</div>
	{/if}

	{#if editing && uses.length}
		<FieldBlock
			id="{id}-uses"
			label="Used By"
			help="Saving changes what all of these grants allow."
			labelFor={false}
		>
			<ul
				class="grid gap-1 rounded-md border px-3 py-2.5 text-sm"
				aria-labelledby="{id}-uses-heading"
			>
				{#each uses.slice(0, SHOWN) as line, index (index)}
					<li class="truncate">{line}</li>
				{/each}
				{#if uses.length > SHOWN}
					<li class="text-muted-foreground">and {uses.length - SHOWN} more</li>
				{/if}
			</ul>
		</FieldBlock>
	{/if}

	<FieldBlock
		id="{id}-privileges"
		label="Privileges"
		help="What the role allows wherever it’s granted, and below that place when the grant applies below."
		error={privilegesShown}
		labelFor={false}
	>
		{#snippet extra()}
			<span
				class="mr-1 rounded-full px-2 py-0.5 text-xs font-medium tabular-nums {selected.length
					? 'bg-zen-highlight text-zen-highlight-foreground'
					: 'bg-muted text-muted-foreground'}"
				aria-live="polite"
			>
				{selected.length} selected
			</span>
		{/snippet}
		<div
			class="divide-y overflow-hidden rounded-md border"
			aria-labelledby="{id}-privileges-heading"
		>
			{#each sections as section (section.area)}
				{@const names = section.privileges.map((privilege) => privilege.id)}
				{@const held = names.filter((entry) => selected.includes(entry)).length}
				<div>
					<label
						for="{id}-area-{section.area}"
						class="bg-muted/40 flex cursor-pointer items-center gap-3 px-3 py-2"
					>
						<Checkbox
							id="{id}-area-{section.area}"
							checked={held === names.length}
							indeterminate={held > 0 && held < names.length}
							disabled={saving}
							onCheckedChange={(value) => toggle(names, value === true)}
						/>
						<span class="flex-1 text-sm font-medium">{section.name}</span>
						<span class="text-muted-foreground text-xs tabular-nums">{held} of {names.length}</span>
					</label>
					<ul class="divide-y">
						{#each section.privileges as privilege (privilege.id)}
							<li>
								<label
									for="{id}-p-{privilege.id}"
									class="hover:bg-muted/50 flex min-h-10 cursor-pointer items-center gap-3 py-1.5 pr-3 pl-9"
								>
									<Checkbox
										id="{id}-p-{privilege.id}"
										checked={selected.includes(privilege.id)}
										disabled={saving}
										onCheckedChange={(value) => toggle([privilege.id], value === true)}
									/>
									<span class="min-w-0 flex-1 truncate text-sm">
										{privilege.label}
										<span class="text-muted-foreground">· {privilege.description}</span>
									</span>
									<span class="text-muted-foreground hidden shrink-0 font-mono text-xs sm:inline">
										{privilege.id}
									</span>
								</label>
							</li>
						{/each}
					</ul>
				</div>
			{/each}
		</div>
	</FieldBlock>
</EditDialog>
