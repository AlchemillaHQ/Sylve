<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setACLGroup } from '$lib/api/auth/permissions';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { loadPermissions } from '$lib/stores/permissions.svelte';
	import { subjectOf, type ACLGroup, type AuthRealm, type User } from '$lib/types/auth';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { mappingsOf, memberOf, userError } from '../access.svelte';

	let {
		group,
		groups,
		users,
		realms,
		node,
		onClose,
		onDone
	}: {
		group?: ACLGroup;
		groups: ACLGroup[];
		users: User[];
		realms: AuthRealm[];
		node: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => group);
	const editing = original !== undefined;
	const NAME = /^[A-Za-z][A-Za-z0-9._-]{0,63}$/;

	let name = $state(original?.name ?? '');
	let selected = $state<string[]>([...(original?.members ?? [])]);
	let filter = $state('');
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let trimmed = $derived(name.trim());
	let issue = $derived.by(() => {
		if (editing) return '';
		if (!trimmed) return 'Required';
		if (!NAME.test(trimmed)) return 'Start with a letter; use letters, digits, . _ and -';
		if (groups.some((entry) => entry.name === trimmed)) return 'Already taken';
		return '';
	});
	let problem = $derived(
		typing(`${id}-name`) ? '' : attempted || (touched && issue !== 'Required') ? issue : ''
	);
	let candidates = $derived.by(() => {
		const subjects = [...new Set([...users.map(subjectOf), ...selected])];
		return subjects
			.map((subject) => memberOf(subject, users, realms))
			.sort((a, b) => a.name.localeCompare(b.name) || a.subject.localeCompare(b.subject));
	});
	let shown = $derived.by(() => {
		const query = filter.trim().toLocaleLowerCase();
		if (!query) return candidates;
		return candidates.filter((member) =>
			`${member.name} ${member.subject} ${member.source}`.toLocaleLowerCase().includes(query)
		);
	});
	let pamUser = $derived.by(() => {
		const username = filter.trim().replace(/@pam$/, '');
		if (shown.length > 0 || !username || /[@\s]/.test(username) || username.length > 128) return '';
		return `${username}@pam`;
	});
	let links = $derived(editing ? mappingsOf(original.name, realms) : []);
	let changed = $derived(
		!editing || [...selected].sort().join('\n') !== [...(original?.members ?? [])].sort().join('\n')
	);

	function toggle(subject: string, on: boolean) {
		selected = on
			? [...new Set([...selected, subject])]
			: selected.filter((entry) => entry !== subject);
	}

	function addPamUser() {
		if (!pamUser) return;
		toggle(pamUser, true);
		filter = '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		const groupName = editing ? original.name : trimmed;
		const fallback = editing ? 'The members couldn’t be saved.' : 'The group couldn’t be created.';
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await setACLGroup(groupName, [...selected].sort(), !editing);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = userError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(editing ? `Saved ${groupName}` : `Created ${groupName}`, {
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
	title={editing ? `Edit ${original.name}` : 'New Group'}
	icon={editing ? 'icon-[lucide--users]' : 'icon-[lucide--user-round-plus]'}
	description={editing ? 'Choose who belongs to this group.' : 'Create a permission group.'}
	size="sm:max-w-xl"
	action={editing ? 'Save Changes' : 'Create Group'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if !editing}
		<FieldBlock
			id="{id}-name"
			label="Name"
			help="Used in grants. Starts with a letter and uses letters, digits, . _ and -, up to 64 characters. It can’t be changed later."
			error={problem}
		>
			<Input
				id="{id}-name"
				value={name}
				placeholder="Group Name"
				autocomplete="off"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (name = event.currentTarget.value)}
				onblur={() => (touched = true)}
				aria-invalid={problem ? true : undefined}
				aria-describedby={problem ? `${id}-name-error` : undefined}
			/>
		</FieldBlock>
	{/if}

	<FieldBlock
		id="{id}-filter"
		label="Members"
		help="Members get every grant given to the group. The list shows the Sylve, PAM and realm users on {node ||
			'this node'}. To add a PAM user who only exists on another node, type their username."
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
		<div class="overflow-hidden rounded-md border">
			<div class="border-b p-2">
				<Input
					id="{id}-filter"
					type="search"
					value={filter}
					placeholder="Filter Users"
					autocomplete="off"
					class="h-8"
					disabled={saving}
					oninput={(event) => (filter = event.currentTarget.value)}
					onkeydown={(event) => {
						if (event.key === 'Enter') {
							event.preventDefault();
							addPamUser();
						}
					}}
				/>
			</div>
			<ul class="max-h-72 divide-y overflow-y-auto overscroll-contain" aria-label="Users">
				{#each shown as member, index (member.subject)}
					<li>
						<label
							for="{id}-member-{index}"
							class="hover:bg-muted/50 flex min-h-12 cursor-pointer items-center gap-3 px-3 py-1.5"
						>
							<Checkbox
								id="{id}-member-{index}"
								checked={selected.includes(member.subject)}
								disabled={saving}
								onCheckedChange={(value) => toggle(member.subject, value === true)}
							/>
							<span class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
								<span class="truncate text-sm">{member.name}</span>
								<span class="text-muted-foreground truncate font-mono text-xs"
									>{member.subject}</span
								>
							</span>
							<span class="text-muted-foreground shrink-0 text-xs">
								{member.user ? member.source : 'Not on this node'}
							</span>
						</label>
					</li>
				{:else}
					{#if pamUser}
						<li>
							<button
								type="button"
								class="hover:bg-muted/50 focus-visible:bg-muted/50 flex min-h-12 w-full cursor-pointer items-center gap-3 px-3 py-1.5 text-left focus-visible:outline-none"
								disabled={saving}
								onclick={addPamUser}
							>
								<span
									class="icon-[lucide--plus] text-muted-foreground size-4 shrink-0"
									aria-hidden="true"
								></span>
								<span class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
									<span class="truncate text-sm">Add <span class="font-mono">{pamUser}</span></span>
									<span class="text-muted-foreground truncate text-xs"
										>PAM user on another node</span
									>
								</span>
							</button>
						</li>
					{:else}
						<li class="text-muted-foreground px-3 py-2.5 text-sm">
							{filter.trim() ? 'No users match.' : 'There are no users yet.'}
						</li>
					{/if}
				{/each}
			</ul>
		</div>
	</FieldBlock>

	{#if links.length}
		<FieldBlock
			id="{id}-links"
			label="Added by Realms"
			help="Realm users in these provider groups are members automatically, without being listed above. Change this on the Realms page."
			labelFor={false}
		>
			<ul
				class="grid gap-1 rounded-md border px-3 py-2.5 text-sm"
				aria-labelledby="{id}-links-heading"
			>
				{#each links as link (`${link.realm}:${link.claim}`)}
					<li>
						{link.realm} users in <span class="font-mono text-xs">{link.claim}</span>
					</li>
				{/each}
			</ul>
		</FieldBlock>
	{/if}
</EditDialog>
