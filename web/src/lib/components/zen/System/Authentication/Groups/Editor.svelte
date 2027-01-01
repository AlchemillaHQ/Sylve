<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createGroup, updateGroupMembers } from '$lib/api/auth/groups';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { Group, User } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { displayName } from '../../../Datacenter/Permissions/access.svelte';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import {
		keepReason,
		membersOf,
		nameProblem,
		primaryFor,
		problemOf,
		unixUsers,
		type Field
	} from './groups';

	let {
		hostname,
		group,
		groups,
		users,
		onClose,
		onSaved
	}: {
		hostname: string;
		group?: Group;
		groups: Group[];
		users: User[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const original = untrack(() => group);
	const editing = original !== undefined;
	const people = untrack(() => unixUsers(users));
	const initial = original ? membersOf(original) : [];
	const implicit = original
		? untrack(() => primaryFor(original, users)).filter((name) => !initial.includes(name))
		: [];

	let name = $state('');
	let query = $state('');
	const chosen = new SvelteSet<string>(initial);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let serverError = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	function lockOf(user: User): string {
		if (implicit.includes(user.username)) return 'Their primary group';
		if (original && initial.includes(user.username)) return keepReason(original, user);
		if (user.externallyManaged) return 'Managed outside Sylve';
		return '';
	}

	let shown = $derived(
		people.filter((user) => {
			const text = query.trim().toLocaleLowerCase();
			if (!text) return true;
			return `${user.username} ${user.fullName}`.toLocaleLowerCase().includes(text);
		})
	);
	let members = $derived(people.map((user) => user.username).filter((entry) => chosen.has(entry)));
	let snapshot = $derived(`${name}\n${members.join(',')}`);
	let issues = $derived({
		name: editing ? '' : nameProblem(name, groups),
		members: !editing && members.length === 0 ? 'Pick at least one' : ''
	});
	let valid = $derived(!issues.name && !issues.members);
	let changed = $derived(
		!editing ||
			members.length !== initial.length ||
			members.some((entry) => !initial.includes(entry))
	);

	function problem(field: Field): string {
		if (serverError && serverError.field === field && serverError.value === snapshot) {
			return serverError.message;
		}
		const issue = issues[field];
		if (field === 'name' && typing(`${id}-name`)) return '';
		if (attempted) return issue;
		return field === 'name' && touched && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid) return;
		if (!changed) {
			onClose();
			return;
		}
		const label = original?.name ?? name.trim();
		const fallback = editing
			? `${label}’s members couldn’t be saved.`
			: `The ${label} group couldn’t be created.`;
		const value = snapshot;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = original
				? await updateGroupMembers(original.id, members, { hostname: host })
				: await createGroup(label, members, { hostname: host });
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, fallback);
				if (found.field) serverError = { field: found.field, message: found.message, value };
				else {
					saveError = found.message;
					saveDetail = found.detail;
				}
				return;
			}
			toast.success(editing ? `Saved ${label}’s members` : `Created the ${label} group`, {
				position: 'bottom-center'
			});
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={original ? `Members of ${original.name}` : 'New Group'}
	icon={editing ? 'icon-[lucide--users]' : 'icon-[mdi--account-group]'}
	description={editing
		? 'Choose who belongs to this Unix group.'
		: 'Create a Unix group on this node.'}
	size="sm:max-w-xl"
	action={editing ? 'Save Members' : 'Create Group'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	changed={!(attempted && !valid)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if !editing}
		<FieldBlock
			id="{id}-name"
			label="Name"
			help="Up to 32 letters, digits, - and _. It can’t be renamed later."
			error={problem('name')}
		>
			<Input
				id="{id}-name"
				value={name}
				placeholder="Name"
				autocomplete="off"
				autocapitalize="none"
				spellcheck={false}
				class="font-mono placeholder:font-sans"
				disabled={saving}
				oninput={(event) => (name = event.currentTarget.value)}
				onblur={() => (touched = true)}
				aria-invalid={problem('name') ? true : undefined}
			/>
		</FieldBlock>
	{/if}
	<FieldBlock
		id="{id}-members"
		label="Members"
		help="Unix users on this node. Users stay in their primary group, and root stays in wheel."
		note={`${members.length + implicit.length} of ${people.length}`}
		error={problem('members')}
		labelFor={false}
	>
		{#if people.length > 8}
			<Input
				value={query}
				placeholder="Search users…"
				autocomplete="off"
				spellcheck={false}
				class="mb-2"
				oninput={(event) => (query = event.currentTarget.value)}
				aria-label="Search users"
			/>
		{/if}
		<ul
			id="{id}-members"
			class="max-h-72 divide-y overflow-y-auto rounded-md border"
			aria-labelledby="{id}-members-heading"
		>
			{#each shown as user (user.username)}
				{@const lock = lockOf(user)}
				{@const checked = chosen.has(user.username) || implicit.includes(user.username)}
				<li>
					<label
						class="flex min-h-11 items-center gap-3 px-3 py-2 {lock
							? 'cursor-help'
							: 'hover:bg-muted/50 cursor-pointer'}"
						title={lock || undefined}
					>
						<Checkbox
							{checked}
							disabled={saving || Boolean(lock)}
							onCheckedChange={(value) => {
								if (value === true) chosen.add(user.username);
								else chosen.delete(user.username);
							}}
						/>
						<span class="min-w-0 flex-1">
							<span class="block truncate text-sm {lock ? 'text-muted-foreground' : ''}">
								{displayName(user)}
							</span>
							{#if user.fullName.trim()}
								<span class="text-muted-foreground block truncate font-mono text-xs">
									{user.username}
								</span>
							{/if}
						</span>
						{#if lock}
							<span class="text-muted-foreground shrink-0 text-xs">{lock}</span>
						{/if}
					</label>
				</li>
			{:else}
				<li class="text-muted-foreground px-3 py-4 text-center text-sm">
					{people.length ? 'No users match.' : 'No Unix users yet.'}
				</li>
			{/each}
		</ul>
	</FieldBlock>
</EditDialog>
